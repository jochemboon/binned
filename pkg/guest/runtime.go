package guest

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"binbrowse/pkg/gfx"
	"binbrowse/pkg/proto"
)

// App is the minimal interface implemented by a compiled "web binary" running inside the MicroVM.
type App interface {
	Init(rt *Runtime)
	OnResize(w, h int)
	OnMouseMove(x, y int, buttons uint8)
	OnMouseButton(x, y int, button uint8, down bool)
	OnKey(keycode uint32, r rune, down bool, mods uint8)
	OnTick(now time.Time)
	Render(c *gfx.Canvas)
}

// Runtime manages the guest MicroVM environment:
//   - Bootstraps /proc, /sys, /dev when running as PID 1
//   - Maps ivshmem-plain PCI BAR2 for zero-copy double-buffered rendering
//   - Speaks the binary capability protocol over /dev/vport0p1 (virtio-serial)
type Runtime struct {
	Width  int
	Height int
	URL    string
	Kernel string
	PID    int

	shmFile       *os.File
	shm           []byte
	ctl           *os.File
	ctlMu         sync.Mutex
	lastPresented uint32
	frameSeq      uint64
	lastRenderAt  time.Time

	dirty atomic.Bool

	fetchMu      sync.Mutex
	nextFetchID  uint32
	pendingFetch map[uint32]chan FetchResult

	events chan proto.Frame
	quit   chan struct{}
}

type FetchResult struct {
	Status int
	Body   []byte
	Err    error
}

// Run boots the guest runtime and drives the given App until shutdown.
func Run(app App, tickInterval time.Duration) {
	rt, err := boot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[guest] fatal boot error: %v\n", err)
		powerOff()
		return
	}
	defer rt.Close()

	// Announce readiness to the browser host.
	_ = rt.sendFrame(proto.MsgReady, proto.EncodeReady(proto.ReadyMsg{
		PID:    uint32(rt.PID),
		Kernel: rt.Kernel,
	}))

	// Wait for Host Hello (viewport dimensions + URL).
	helloFrame, err := proto.ReadFrame(rt.ctl)
	if err != nil || helloFrame.Type != proto.MsgHello {
		fmt.Fprintf(os.Stderr, "[guest] failed to read hello: %v\n", err)
		powerOff()
		return
	}
	hello, err := proto.DecodeHello(helloFrame.Payload)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[guest] bad hello: %v\n", err)
		powerOff()
		return
	}
	rt.Width = int(hello.Width)
	rt.Height = int(hello.Height)
	rt.URL = hello.URL
	if rt.Width <= 0 || rt.Width > proto.MaxWidth {
		rt.Width = proto.DefaultWidth
	}
	if rt.Height <= 0 || rt.Height > proto.MaxHeight {
		rt.Height = proto.DefaultHeight
	}

	// Start async IPC reader loop so Fetch() calls don't deadlock the event loop.
	go rt.readLoop()

	app.Init(rt)
	rt.dirty.Store(true)
	rt.renderAndPresent(app)

	var ticker *time.Ticker
	var tickCh <-chan time.Time
	if tickInterval > 0 {
		ticker = time.NewTicker(tickInterval)
		defer ticker.Stop()
		tickCh = ticker.C
	}

	const minFrameInterval = 6 * time.Millisecond
	var deferTimer *time.Timer
	var deferCh <-chan time.Time

	presentIfDue := func() {
		if !rt.dirty.Load() {
			return
		}
		if since := time.Since(rt.lastRenderAt); since < minFrameInterval {
			if deferTimer == nil {
				deferTimer = time.NewTimer(minFrameInterval - since)
				deferCh = deferTimer.C
			}
			return
		}
		if deferTimer != nil {
			deferTimer.Stop()
			deferTimer = nil
			deferCh = nil
		}
		rt.renderAndPresent(app)
	}

	for {
		select {
		case <-rt.quit:
			if deferTimer != nil {
				deferTimer.Stop()
			}
			powerOff()
			return
		case f := <-rt.events:
			rt.dispatchEvent(app, f)
			// Coalesce bursty mouse events before repainting.
		drain:
			for {
				select {
				case f2 := <-rt.events:
					rt.dispatchEvent(app, f2)
				default:
					break drain
				}
			}
			presentIfDue()
		case <-deferCh:
			deferTimer = nil
			deferCh = nil
			if rt.dirty.Load() {
				rt.renderAndPresent(app)
			}
		case now := <-tickCh:
			app.OnTick(now)
			if rt.dirty.Load() {
				if deferTimer != nil {
					deferTimer.Stop()
					deferTimer = nil
					deferCh = nil
				}
				rt.renderAndPresent(app)
			}
		}
	}
}

func (rt *Runtime) dispatchEvent(app App, f proto.Frame) {
	switch f.Type {
	case proto.MsgMouseMove:
		if m, err := proto.DecodeMouseMove(f.Payload); err == nil {
			app.OnMouseMove(int(m.X), int(m.Y), m.Buttons)
		}
	case proto.MsgMouseButton:
		if m, err := proto.DecodeMouseButton(f.Payload); err == nil {
			app.OnMouseButton(int(m.X), int(m.Y), m.Button, m.Down)
		}
	case proto.MsgKey:
		if m, err := proto.DecodeKey(f.Payload); err == nil {
			app.OnKey(m.Keycode, m.Rune, m.Down, m.Mods)
		}
	case proto.MsgResize:
		if m, err := proto.DecodeResize(f.Payload); err == nil {
			w := clampInt(int(m.Width), proto.MinWidth, proto.MaxWidth)
			h := clampInt(int(m.Height), proto.MinHeight, proto.MaxHeight)
			for w*h*4 > proto.SHMSlotSize {
				w = (w * 9) / 10
				h = (h * 9) / 10
			}
			if w != rt.Width || h != rt.Height {
				rt.Width = w
				rt.Height = h
				app.OnResize(w, h)
				rt.dirty.Store(true)
			}
		}
	case proto.MsgShutdown:
		select {
		case <-rt.quit:
		default:
			close(rt.quit)
		}
	}
}

// RequestRedraw marks the current frame dirty so it will be rendered & swapped.
func (rt *Runtime) RequestRedraw() {
	rt.dirty.Store(true)
}

// SetTitle updates the browser host window/tab title.
func (rt *Runtime) SetTitle(title string) {
	_ = rt.sendFrame(proto.MsgSetTitle, []byte(title))
}

// Navigate asks the browser host to destroy this MicroVM and load a new binary URL.
func (rt *Runtime) Navigate(url string) {
	_ = rt.sendFrame(proto.MsgNavigate, []byte(url))
}

// Log sends a console log line to the browser host.
func (rt *Runtime) Log(format string, args ...any) {
	_ = rt.sendFrame(proto.MsgLog, []byte(fmt.Sprintf(format, args...)))
}

// GPUUploadMesh uploads an interleaved 3D triangle mesh directly to the host GPU VRAM.
func (rt *Runtime) GPUUploadMesh(meshID uint32, verts []proto.GPUVertex) {
	_ = rt.sendFrame(proto.MsgGPUUploadMesh, proto.EncodeGPUUploadMesh(proto.GPUUploadMeshMsg{
		MeshID:   meshID,
		Vertices: verts,
	}))
}

// GPUSubmitScene submits a lightweight per-frame hardware 3D draw command to the host GPU.
func (rt *Runtime) GPUSubmitScene(scene proto.GPUSceneMsg) {
	rt.frameSeq++
	scene.Seq = rt.frameSeq
	var buf [64]byte
	proto.EncodeGPUSceneInto(buf[:], scene)
	_ = rt.sendFrame(proto.MsgGPUScene, buf[:])
}

// SetMouseLock asks the browser host to toggle relative FPS mouse capture (Esc always releases).
func (rt *Runtime) SetMouseLock(locked bool) {
	var b [1]byte
	if locked {
		b[0] = 1
	}
	_ = rt.sendFrame(proto.MsgMouseLock, b[:])
}

// Fetch performs a capability-proxied HTTP GET via the browser host (the MicroVM has no NIC).
func (rt *Runtime) Fetch(path string) FetchResult {
	rt.fetchMu.Lock()
	rt.nextFetchID++
	id := rt.nextFetchID
	ch := make(chan FetchResult, 1)
	rt.pendingFetch[id] = ch
	rt.fetchMu.Unlock()

	err := rt.sendFrame(proto.MsgFetchReq, proto.EncodeFetchReq(proto.FetchReqMsg{
		ReqID: id,
		Path:  path,
	}))
	if err != nil {
		return FetchResult{Err: err}
	}
	select {
	case res := <-ch:
		return res
	case <-time.After(5 * time.Second):
		rt.fetchMu.Lock()
		delete(rt.pendingFetch, id)
		rt.fetchMu.Unlock()
		return FetchResult{Err: errors.New("fetch timed out")}
	}
}

func (rt *Runtime) pickFreeSlot() uint32 {
	hostBusy := atomic.LoadUint32((*uint32)(unsafe.Pointer(&rt.shm[proto.SHMHostBusyOff])))
	// With 3 slots, at least one slot is guaranteed != lastPresented AND != hostBusy.
	for s := uint32(0); s < proto.SHMSlotCount; s++ {
		if s != rt.lastPresented && s != hostBusy {
			return s
		}
	}
	return (rt.lastPresented + 1) % proto.SHMSlotCount
}

func (rt *Runtime) renderAndPresent(app App) {
	rt.dirty.Store(false)
	rt.lastRenderAt = time.Now()
	slot := rt.pickFreeSlot()
	off, err := proto.SHMSlotOffset(slot)
	if err != nil {
		return
	}
	need := rt.Width * rt.Height * 4
	if off+need > len(rt.shm) {
		return
	}
	canvas := gfx.NewCanvas(rt.Width, rt.Height, rt.shm[off:off+need])
	app.Render(canvas)

	rt.frameSeq++
	// Update shared memory header metadata (first 64 bytes).
	copy(rt.shm[0:8], proto.SHMMagic[:])
	binary.LittleEndian.PutUint32(rt.shm[8:12], uint32(rt.Width))
	binary.LittleEndian.PutUint32(rt.shm[12:16], uint32(rt.Height))
	binary.LittleEndian.PutUint32(rt.shm[16:20], uint32(rt.Width*4))
	binary.LittleEndian.PutUint32(rt.shm[20:24], slot)
	binary.LittleEndian.PutUint64(rt.shm[24:32], rt.frameSeq)

	rt.lastPresented = slot

	_ = rt.sendFrame(proto.MsgPresent, proto.EncodePresent(proto.PresentMsg{
		BufIdx: slot,
		Width:  uint32(rt.Width),
		Height: uint32(rt.Height),
		Seq:    rt.frameSeq,
	}))
}

func (rt *Runtime) sendFrame(msgType uint8, payload []byte) error {
	rt.ctlMu.Lock()
	defer rt.ctlMu.Unlock()
	return proto.WriteFrame(rt.ctl, msgType, payload)
}

func (rt *Runtime) readLoop() {
	br := bufio.NewReaderSize(rt.ctl, 64*1024)
	for {
		f, err := proto.ReadFrame(br)
		if err != nil {
			select {
			case <-rt.quit:
			default:
				close(rt.quit)
			}
			return
		}
		if f.Type == proto.MsgFetchResp {
			if resp, err := proto.DecodeFetchResp(f.Payload); err == nil {
				rt.fetchMu.Lock()
				ch, ok := rt.pendingFetch[resp.ReqID]
				if ok {
					delete(rt.pendingFetch, resp.ReqID)
				}
				rt.fetchMu.Unlock()
				if ok {
					ch <- FetchResult{Status: int(resp.Status), Body: resp.Body}
				}
			}
			continue
		}
		if f.Type == proto.MsgShutdown {
			select {
			case <-rt.quit:
			default:
				close(rt.quit)
			}
			return
		}
		select {
		case rt.events <- f:
		default:
			// Drop stale motion events if queue is saturated.
		}
	}
}

func (rt *Runtime) Close() {
	if rt.shm != nil {
		_ = syscall.Munmap(rt.shm)
	}
	if rt.shmFile != nil {
		_ = rt.shmFile.Close()
	}
	if rt.ctl != nil {
		_ = rt.ctl.Close()
	}
}

func boot() (*Runtime, error) {
	if os.Getpid() == 1 {
		_ = os.MkdirAll("/proc", 0o755)
		_ = os.MkdirAll("/sys", 0o755)
		_ = os.MkdirAll("/dev", 0o755)
		_ = syscall.Mount("proc", "/proc", "proc", 0, "")
		_ = syscall.Mount("sysfs", "/sys", "sysfs", 0, "")
		_ = syscall.Mount("devtmpfs", "/dev", "devtmpfs", 0, "")
	}

	shmFile, shm, err := mapIVShmem()
	if err != nil {
		return nil, fmt.Errorf("map ivshmem: %w", err)
	}

	ctl, err := openVirtioSerial()
	if err != nil {
		_ = syscall.Munmap(shm)
		_ = shmFile.Close()
		return nil, fmt.Errorf("open virtio-serial: %w", err)
	}

	kernel := "linux"
	if rel, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		kernel = strings.TrimSpace(string(rel))
	}

	return &Runtime{
		PID:           os.Getpid(),
		Kernel:        kernel,
		shmFile:       shmFile,
		shm:           shm,
		ctl:           ctl,
		lastPresented: proto.SHMNoBusySlot,
		pendingFetch:  make(map[uint32]chan FetchResult),
		events:        make(chan proto.Frame, 128),
		quit:          make(chan struct{}),
	}, nil
}

func mapIVShmem() (*os.File, []byte, error) {
	devs, err := filepath.Glob("/sys/bus/pci/devices/*")
	if err != nil {
		return nil, nil, err
	}
	for _, d := range devs {
		v, _ := os.ReadFile(filepath.Join(d, "vendor"))
		dev, _ := os.ReadFile(filepath.Join(d, "device"))
		if strings.TrimSpace(string(v)) == "0x1af4" && strings.TrimSpace(string(dev)) == "0x1110" {
			_ = os.WriteFile(filepath.Join(d, "enable"), []byte("1"), 0o644)
			r2 := filepath.Join(d, "resource2")
			f, err := os.OpenFile(r2, os.O_RDWR, 0)
			if err != nil {
				return nil, nil, err
			}
			mem, err := syscall.Mmap(int(f.Fd()), 0, proto.SHMTotalSize, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
			if err != nil {
				_ = f.Close()
				return nil, nil, err
			}
			return f, mem, nil
		}
	}
	return nil, nil, errors.New("ivshmem PCI device (0x1af4:0x1110) not found")
}

func openVirtioSerial() (*os.File, error) {
	// Wait briefly for devtmpfs to expose /dev/vport0p1.
	for i := 0; i < 100; i++ {
		if f, err := os.OpenFile("/dev/vport0p1", os.O_RDWR, 0); err == nil {
			return f, nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil, errors.New("/dev/vport0p1 did not appear")
}

func powerOff() {
	if os.Getpid() == 1 {
		_ = syscall.Reboot(syscall.LINUX_REBOOT_CMD_POWER_OFF)
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
