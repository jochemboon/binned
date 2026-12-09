package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"binbrowse/pkg/proto"
	"binbrowse/pkg/target"
)

const (
	vmRAMMB    = 384
	vmRAMBytes = vmRAMMB * 1024 * 1024
)

type snapshotManifest struct {
	RAMSHA256   string `json:"ram_sha256"`
	StateSHA256 string `json:"state_sha256"`
}

// SnapshotPool manages per-target Copy-on-Write SnapshotManagers across supported architectures.
type SnapshotPool struct {
	rtCfg *RuntimeConfig
	cache *BinaryCache

	mu   sync.Mutex
	mgrs map[target.Target]*SnapshotManager
}

func NewSnapshotPool(rtCfg *RuntimeConfig, cache *BinaryCache) *SnapshotPool {
	return &SnapshotPool{
		rtCfg: rtCfg,
		cache: cache,
		mgrs:  make(map[target.Target]*SnapshotManager),
	}
}

// ForTarget returns the SnapshotManager for t if t supports Zygote CoW snapshotting
// (Linux guest with an available matching-arch Zygote ELF). Returns nil otherwise.
func (sp *SnapshotPool) ForTarget(t target.Target) *SnapshotManager {
	if sp == nil || sp.rtCfg == nil {
		return nil
	}
	env, ok := sp.rtCfg.TargetEnvFor(t)
	if !ok || env.Target.OS != target.OSLinux || env.KernelPath == "" || len(env.ZygoteELF) == 0 {
		return nil
	}
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if mgr, exists := sp.mgrs[t]; exists {
		return mgr
	}
	mgr := NewSnapshotManagerForTarget(env, sp.cache)
	sp.mgrs[t] = mgr
	return mgr
}

// SnapshotManager creates a single reusable QEMU Copy-on-Write MicroVM snapshot on disk
// (350 KB vmstate + sparse CoW RAM file) so every new tab/navigation restores a brand-new,
// isolated MicroVM in ~55ms with ZERO idle standby QEMU processes and shared CoW kernel pages.
type SnapshotManager struct {
	env          *TargetEnv
	cache        *BinaryCache
	ramPath      string
	statePath    string
	manifestPath string

	mu            sync.Mutex
	failed        bool
	ramVerified   bool
	ramIno        uint64
	ramHasIno     bool
	ramMtimeNano  int64
	wantStateHash string
}

// NewSnapshotManager constructs a SnapshotManager for the host/default Linux kernel (legacy helper).
func NewSnapshotManager(kernelPath string, cache *BinaryCache) *SnapshotManager {
	rtCfg := NewSingleTargetRuntime(kernelPath, target.Target{OS: target.OSLinux, Arch: target.HostArch()})
	return NewSnapshotManagerForTarget(rtCfg.PreferredTarget(), cache)
}

func NewSnapshotManagerForTarget(env *TargetEnv, cache *BinaryCache) *SnapshotManager {
	h := sha256.New()
	h.Write([]byte(env.Target.String() + "|" + env.KernelPath + "|" + env.AccelFlag + "|384M|v3-multiarch|"))
	h.Write(env.ZygoteELF)
	key := hex.EncodeToString(h.Sum(nil))[:16]
	return &SnapshotManager{
		env:          env,
		cache:        cache,
		ramPath:      filepath.Join(cache.dir, "snap-"+key+".ram"),
		statePath:    filepath.Join(cache.dir, "snap-"+key+".vmstate"),
		manifestPath: filepath.Join(cache.dir, "snap-"+key+".sha256.json"),
	}
}

func (sm *SnapshotManager) verifySnapshotLocked() bool {
	fi1, e1 := os.Lstat(sm.ramPath)
	fi2, e2 := os.Lstat(sm.statePath)
	fi3, e3 := os.Lstat(sm.manifestPath)
	if e1 != nil || e2 != nil || e3 != nil {
		return false
	}
	if !checkPrivateFileOwnership(fi1) || !checkPrivateFileOwnership(fi2) || !checkPrivateFileOwnership(fi3) {
		return false
	}
	if fi1.Size() != vmRAMBytes || fi2.Size() <= 1024 {
		return false
	}
	raw, err := os.ReadFile(sm.manifestPath)
	if err != nil {
		return false
	}
	var mf snapshotManifest
	if err := json.Unmarshal(raw, &mf); err != nil {
		return false
	}
	if !isValidSHA256Hex(mf.RAMSHA256) || !isValidSHA256Hex(mf.StateSHA256) {
		return false
	}
	// Always verify the small (~350 KB) vmstate file before feeding it to QEMU migrate-incoming.
	if _, err := verifyFileSHA256(sm.statePath, mf.StateSHA256); err != nil {
		return false
	}
	ino, hasIno := fileInode(fi1)
	if !sm.ramVerified || !hasIno || !sm.ramHasIno || ino != sm.ramIno || fi1.ModTime().UnixNano() != sm.ramMtimeNano {
		if _, err := verifyFileSHA256(sm.ramPath, mf.RAMSHA256); err != nil {
			return false
		}
		sm.ramIno = ino
		sm.ramHasIno = hasIno
		sm.ramMtimeNano = fi1.ModTime().UnixNano()
		sm.ramVerified = true
	}
	sm.wantStateHash = mf.StateSHA256
	return true
}

func (sm *SnapshotManager) baseQEMUArgs(initrdPath, ramMemPath string, ramShare bool) ([]string, string) {
	args, hotplugBus := buildQEMUMachineArgs(sm.env, ramMemPath, ramShare, true)
	args = append(args,
		"-kernel", sm.env.KernelPath,
		"-initrd", initrdPath,
		"-append", linuxKernelCmdline(sm.env.Target.Arch),
	)
	return args, hotplugBus
}

// EnsureSnapshot ensures the reusable CoW Zygote snapshot exists on disk and passes integrity verification.
func (sm *SnapshotManager) EnsureSnapshot(ctx context.Context) error {
	if sm == nil || sm.env == nil || len(sm.env.ZygoteELF) == 0 {
		return errors.New("zygote snapshot unavailable for this target")
	}
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if sm.verifySnapshotLocked() {
		return nil
	}
	if sm.failed {
		return errors.New("snapshot creation previously failed")
	}

	t0 := time.Now()
	initrdPath, err := sm.cache.ZygoteInitrdPathFor(sm.env.Target.Arch, sm.env.ZygoteELF)
	if err != nil {
		return err
	}

	rnd, err := randomHex(12)
	if err != nil {
		return err
	}
	tmpRam := fmt.Sprintf("%s.tmp-%s", sm.ramPath, rnd)
	tmpState := fmt.Sprintf("%s.tmp-%s", sm.statePath, rnd)
	ln, ctlChardev, ctlCleanup, err := listenControlEndpoint("snap-ctl")
	if err != nil {
		return err
	}
	qmpArg, qmpNet, qmpAddr, qmpCleanup, err := allocateQMPEndpoint("snap-qmp")
	if err != nil {
		_ = ln.Close()
		if ctlCleanup != "" {
			_ = os.Remove(ctlCleanup)
		}
		return err
	}
	defer func() {
		_ = ln.Close()
		if ctlCleanup != "" {
			_ = os.Remove(ctlCleanup)
		}
		if qmpCleanup != "" {
			_ = os.Remove(qmpCleanup)
		}
		_ = os.Remove(tmpRam)
		_ = os.Remove(tmpState)
	}()

	args, _ := sm.baseQEMUArgs(initrdPath, tmpRam, true)
	args = append(args,
		"-chardev", ctlChardev,
		"-device", "virtserialport,chardev=ctl,name=vmbrowser.ctl",
		"-qmp", qmpArg,
	)

	cmd := exec.CommandContext(ctx, sm.env.QEMUBinary, args...)
	setChildPdeathsig(cmd)
	stderrBuf := newCappedSafeBuffer(maxStderrCapBytes)
	cmd.Stderr = stderrBuf
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start template qemu (%s): %w (%s)", sm.env.QEMUBinary, err, stderrBuf.String())
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	// Wait for Zygote's MsgZygoteReady over virtio-serial.
	connCh := make(chan net.Conn, 1)
	go func() {
		c, e := ln.Accept()
		if e == nil {
			connCh <- c
		}
	}()

	var conn net.Conn
	select {
	case conn = <-connCh:
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(25 * time.Second):
		return fmt.Errorf("template VM (%s) timed out connecting: %s", sm.env.Target, stderrBuf.String())
	}
	defer conn.Close()

	_ = conn.SetReadDeadline(time.Now().Add(25 * time.Second))
	f, err := proto.ReadFrame(conn)
	if err != nil || f.Type != proto.MsgZygoteReady {
		return fmt.Errorf("template VM bad ready frame: type=%d err=%v stderr=%s", f.Type, err, stderrBuf.String())
	}
	// Let zygote enter blocking read() cleanly before pausing vCPUs.
	time.Sleep(40 * time.Millisecond)

	qmp, err := dialQMP(ctx, qmpNet, qmpAddr, 5*time.Second)
	if err != nil {
		return fmt.Errorf("dial template qmp: %w", err)
	}
	defer qmp.Close()

	if err := qmp.Cmd("stop", nil); err != nil {
		return fmt.Errorf("qmp stop: %w", err)
	}
	if err := qmp.Cmd("migrate-set-capabilities", map[string]any{
		"capabilities": []map[string]any{{"capability": "x-ignore-shared", "state": true}},
	}); err != nil {
		return fmt.Errorf("qmp x-ignore-shared: %w", err)
	}
	if err := qmp.Cmd("migrate", map[string]any{"uri": "file:" + tmpState}); err != nil {
		return fmt.Errorf("qmp migrate: %w", err)
	}
	if err := qmp.WaitMigrate(10 * time.Second); err != nil {
		return fmt.Errorf("qmp migrate wait: %w", err)
	}

	// Terminate template VM before hashing and atomically publishing the immutable snapshot files.
	_ = cmd.Process.Kill()
	_ = cmd.Wait()

	_ = os.Chmod(tmpRam, 0o600)
	_ = os.Chmod(tmpState, 0o600)
	ramHash, _, err := hashFileSHA256(tmpRam)
	if err != nil {
		return fmt.Errorf("hash snapshot ram: %w", err)
	}
	stateHash, _, err := hashFileSHA256(tmpState)
	if err != nil {
		return fmt.Errorf("hash snapshot vmstate: %w", err)
	}

	if err := os.Rename(tmpRam, sm.ramPath); err != nil {
		return err
	}
	if err := os.Rename(tmpState, sm.statePath); err != nil {
		_ = os.Remove(sm.ramPath)
		return err
	}
	mfBytes, err := json.Marshal(snapshotManifest{RAMSHA256: ramHash, StateSHA256: stateHash})
	if err != nil {
		return err
	}
	if err := atomicWriteFile(sm.manifestPath, mfBytes, 0o600); err != nil {
		return err
	}
	if fi, err := os.Lstat(sm.ramPath); err == nil {
		ino, hasIno := fileInode(fi)
		sm.ramIno = ino
		sm.ramHasIno = hasIno
		sm.ramMtimeNano = fi.ModTime().UnixNano()
		sm.ramVerified = true
	}
	sm.wantStateHash = stateHash
	log.Printf("[snapshot] created reusable CoW MicroVM snapshot (%s/%s) in %dms (%s)", sm.env.Target, sm.env.AccelLabel, time.Since(t0).Milliseconds(), filepath.Base(sm.statePath))
	return nil
}

// RestoreVM spawns a brand-new, isolated MicroVM backed by MAP_PRIVATE CoW snapshot RAM (~55ms)
// and hotplugs a fresh per-VM ivshmem-plain device — zero idle standby VMs needed!
func (sm *SnapshotManager) RestoreVM(ctx context.Context, width, height int) (*TabVM, error) {
	if err := sm.EnsureSnapshot(ctx); err != nil {
		return nil, err
	}
	initrdPath, err := sm.cache.ZygoteInitrdPathFor(sm.env.Target.Arch, sm.env.ZygoteELF)
	if err != nil {
		return nil, err
	}

	_ = vmCounter.Add(1)
	shmFile, shmPath, shm, err := createExclusiveSHM()
	if err != nil {
		return nil, err
	}

	ln, ctlChardev, ctlCleanup, err := listenControlEndpoint("ctl")
	if err != nil {
		_ = hostMunmapSHM(shm)
		shmFile.Close()
		_ = os.Remove(shmPath)
		return nil, fmt.Errorf("listen control endpoint: %w", err)
	}
	qmpArg, qmpNet, qmpAddr, qmpCleanup, err := allocateQMPEndpoint("qmp")
	if err != nil {
		_ = ln.Close()
		if ctlCleanup != "" {
			_ = os.Remove(ctlCleanup)
		}
		_ = hostMunmapSHM(shm)
		shmFile.Close()
		_ = os.Remove(shmPath)
		return nil, err
	}
	if qmpCleanup != "" {
		defer os.Remove(qmpCleanup)
	}

	args, hotplugBus := sm.baseQEMUArgs(initrdPath, sm.ramPath, false) // share=off => MAP_PRIVATE Copy-on-Write!
	args = append(args,
		"-chardev", ctlChardev,
		"-device", "virtserialport,chardev=ctl,name=vmbrowser.ctl",
		"-incoming", "defer",
		"-qmp", qmpArg,
	)

	cmd := exec.Command(sm.env.QEMUBinary, args...)
	setChildPdeathsig(cmd)
	stderrBuf := newCappedSafeBuffer(maxStderrCapBytes)
	cmd.Stderr = stderrBuf

	vmCtx, vmCancel := context.WithCancel(context.Background())
	vm := &TabVM{
		width:         width,
		height:        height,
		shm:           shm,
		shmFile:       shmFile,
		shmPath:       shmPath,
		sockPath:      ctlCleanup,
		listener:      ln,
		outCh:         make(chan proto.Frame, 256),
		doneCh:        make(chan struct{}),
		cmd:           cmd,
		waitDone:      make(chan struct{}),
		ctx:           vmCtx,
		cancel:        vmCancel,
		fetchSem:      make(chan struct{}, maxConcurrentFetches),
		startTime:     time.Now(),
		gpuMeshes:     make(map[uint32]GPUMeshData),
		firstFrameCh:  make(chan struct{}),
		zygoteReadyCh: make(chan struct{}),
		execAckCh:     make(chan struct{}, 2),
		stats: VMStats{
			Accel:      sm.env.AccelLabel,
			GuestOS:    string(sm.env.Target.OS),
			GuestArch:  string(sm.env.Target.Arch),
			KernelPath: sm.env.KernelPath,
			StatusText: "Restoring CoW MicroVM...",
		},
	}

	if err := cmd.Start(); err != nil {
		close(vm.waitDone)
		vm.Close()
		return nil, fmt.Errorf("start restore qemu (%s): %w (%s)", sm.env.QEMUBinary, err, stderrBuf.String())
	}

	go vm.acceptAndServe()
	go func() {
		defer close(vm.waitDone)
		_ = cmd.Wait()
		if !vm.closed.Load() && stderrBuf.Len() > 0 {
			log.Printf("[vm qemu exit] %s", strings.TrimSpace(stderrBuf.String()))
		}
	}()

	qmp, err := dialQMP(ctx, qmpNet, qmpAddr, 5*time.Second)
	if err != nil {
		vm.Close()
		return nil, fmt.Errorf("dial restore qmp: %w (%s)", err, stderrBuf.String())
	}
	defer qmp.Close()

	if err := qmp.Cmd("migrate-set-capabilities", map[string]any{
		"capabilities": []map[string]any{{"capability": "x-ignore-shared", "state": true}},
	}); err != nil {
		vm.Close()
		return nil, fmt.Errorf("restore cap: %w", err)
	}
	if err := qmp.Cmd("migrate-incoming", map[string]any{"uri": "file:" + sm.statePath}); err != nil {
		vm.Close()
		return nil, fmt.Errorf("restore incoming: %w", err)
	}
	if err := qmp.WaitMigrate(10 * time.Second); err != nil {
		vm.Close()
		return nil, fmt.Errorf("restore wait: %w (%s)", err, stderrBuf.String())
	}
	if err := qmp.Cmd("object-add", map[string]any{
		"qom-type": "memory-backend-file",
		"id":       "fbmem",
		"mem-path": shmPath,
		"size":     proto.SHMTotalSize,
		"share":    true,
	}); err != nil {
		vm.Close()
		return nil, fmt.Errorf("hotplug fbmem: %w", err)
	}
	devArgs := map[string]any{
		"driver": "ivshmem-plain",
		"id":     "iv0",
		"memdev": "fbmem",
	}
	if hotplugBus != "" {
		devArgs["bus"] = hotplugBus
	}
	if err := qmp.Cmd("device_add", devArgs); err != nil {
		vm.Close()
		return nil, fmt.Errorf("hotplug ivshmem: %w", err)
	}
	if err := qmp.Cmd("cont", nil); err != nil {
		vm.Close()
		return nil, fmt.Errorf("restore cont: %w", err)
	}

	// Zygote is already live and blocked in read(ctl_fd) inside the restored snapshot.
	vm.zygoteReadyOnce.Do(func() { close(vm.zygoteReadyCh) })
	return vm, nil
}

// --- Minimal QMP JSON-lines client ---

type qmpClient struct {
	conn net.Conn
	br   *bufio.Reader
}

func dialQMP(ctx context.Context, network, addr string, timeout time.Duration) (*qmpClient, error) {
	deadline := time.Now().Add(timeout)
	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		c, err := net.DialTimeout(network, addr, 200*time.Millisecond)
		if err == nil {
			qc := &qmpClient{conn: c, br: bufio.NewReader(c)}
			_ = c.SetDeadline(time.Now().Add(timeout))
			if _, err := qc.br.ReadBytes('\n'); err != nil { // QMP greeting
				c.Close()
				return nil, err
			}
			if err := qc.Cmd("qmp_capabilities", nil); err != nil {
				c.Close()
				return nil, err
			}
			return qc, nil
		}
		if time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(3 * time.Millisecond)
	}
}

func (q *qmpClient) Close() {
	if q != nil && q.conn != nil {
		_ = q.conn.Close()
	}
}

func (q *qmpClient) call(cmd string, args map[string]any) (map[string]any, error) {
	req := map[string]any{"execute": cmd}
	if args != nil {
		req["arguments"] = args
	}
	b, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	b = append(b, '\n')
	if _, err := q.conn.Write(b); err != nil {
		return nil, err
	}
	for {
		line, err := q.br.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		var resp map[string]any
		if err := json.Unmarshal(line, &resp); err != nil {
			continue
		}
		if _, isEvent := resp["event"]; isEvent {
			continue
		}
		if errObj, hasErr := resp["error"]; hasErr {
			return nil, fmt.Errorf("qmp %s error: %v", cmd, errObj)
		}
		if ret, ok := resp["return"].(map[string]any); ok {
			return ret, nil
		}
		return map[string]any{}, nil
	}
}

func (q *qmpClient) Cmd(cmd string, args map[string]any) error {
	_, err := q.call(cmd, args)
	return err
}

func (q *qmpClient) WaitMigrate(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		ret, err := q.call("query-migrate", nil)
		if err != nil {
			return err
		}
		st, _ := ret["status"].(string)
		if st == "completed" {
			return nil
		}
		if st == "failed" || st == "cancelled" {
			return fmt.Errorf("migration %s: %v", st, ret["error-desc"])
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("migration timed out (status=%s)", st)
		}
		time.Sleep(2 * time.Millisecond)
	}
}
