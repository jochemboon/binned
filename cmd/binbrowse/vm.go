package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"binbrowse/pkg/cpio"
	"binbrowse/pkg/proto"
	"binbrowse/pkg/target"
	"binbrowse/pkg/zygote"
)

type VMStats struct {
	URL          string
	Origin       string
	Title        string
	Accel        string // "KVM", "HVF", "WHPX", "NVMM", or "TCG"
	GuestOS      string // "linux", "freebsd", "netbsd", "openbsd", "unikernel"
	GuestArch    string // "x86_64", "aarch64", "riscv64", "ppc64le", "loongarch64"
	SHA256       string
	BinaryBytes  int
	CacheHit     bool
	WarmPoolHit  bool
	KernelPath   string
	GuestKernel  string
	GuestPID     uint32
	FetchMs      int64
	PackMs       int64
	BootMs       int64
	FirstPaintMs int64
	FrameSeq     uint64
	PresentSeq   uint64
	GuestFPS     float64
	GPUActive    bool
	GPUMeshes    int
	GPUTriangles int
	StatusText   string
	FetchCount   uint64
}

type GPUMeshData struct {
	MeshID    uint32
	VertCount uint32
	RawFloats []byte
	Version   uint64
}

type GLStreamPacket struct {
	Data   []byte
	Flags  uint32
	Width  int
	Height int
	Seq    uint64
}

type VMCallbacks struct {
	OnPresent   func(seq uint64)
	OnTitle     func(title string)
	OnNavigate  func(targetURL string)
	OnStatus    func(status string)
	OnFetch     func(path string, status int)
	OnLog       func(line string)
	OnMouseLock func(locked bool)
}

// TabVM owns one isolated QEMU MicroVM + its zero-copy ivshmem framebuffer + virtio-serial IPC.
type TabVM struct {
	width  int
	height int

	mu        sync.RWMutex
	stats     VMStats
	frontBuf  uint32
	frontW    int
	frontH    int
	hasFrame  bool
	shm       []byte
	shmFile   *os.File
	shmPath   string
	sockPath  string
	listener  net.Listener
	conn      net.Conn
	connMu    sync.Mutex
	outCh     chan proto.Frame
	doneCh    chan struct{}
	cmd         *exec.Cmd
	waitDone    chan struct{}
	closed      atomic.Bool
	ctx         context.Context
	cancel      context.CancelFunc
	fetchSem    chan struct{}
	startTime   time.Time
	fpsWindow   time.Time
	fpsFrames   uint64

	gpuActive      bool
	gpuScene       proto.GPUSceneMsg
	gpuMeshes      map[uint32]GPUMeshData
	gpuMeshBytes   int
	gpuMeshVer     uint64

	glStreamActive   bool
	glQueue          []GLStreamPacket
	glQueueBytes     int
	glLastFrame      []byte
	glSpareBuf       []byte
	glLastFrameW     int
	glLastFrameH     int
	glLastFrameReady bool

	cb VMCallbacks

	readyOnce       sync.Once
	firstFrameOnce  sync.Once
	firstFrameCh    chan struct{}
	zygoteReadyOnce sync.Once
	zygoteReadyCh   chan struct{}
	execAckCh       chan struct{}
	execStreamBytes int

	lastUserInputNano atomic.Int64
	lastGuestNavNano  atomic.Int64
	logWindowNano     int64
	logWindowCount    int
}

type zygoteCacheEntry struct {
	path string
	sha  string
}

// BinaryCache stores content-addressed ELF binaries on disk by SHA-256 (zero pinned Go heap!),
// reusing persistent HTTP keep-alive connections with transparent gzip decompression.
type BinaryCache struct {
	dir          string
	remoteClient *http.Client
	localClient  *http.Client
	mu           sync.Mutex
	saveMu       sync.Mutex
	urlHash      map[string]string
	zygotes      map[target.Arch]zygoteCacheEntry
}

func NewBinaryCache(dir string) (*BinaryCache, error) {
	if err := ensurePrivateDir(dir); err != nil {
		return nil, err
	}
	makeClient := func(allowLocal bool) *http.Client {
		tr := &http.Transport{
			DialContext:         newSafeDialer(allowLocal).DialContext,
			MaxIdleConns:        16,
			MaxIdleConnsPerHost: 8,
			IdleConnTimeout:     90 * time.Second,
		}
		return &http.Client{
			Transport: tr,
			Timeout:   30 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("too many redirects")
				}
				scheme := strings.ToLower(req.URL.Scheme)
				if scheme != "http" && scheme != "https" {
					return errors.New("disallowed redirect scheme")
				}
				if !allowLocal && isHostLocal(req.URL.Hostname()) {
					return errors.New("blocked redirect to local/private host")
				}
				return nil
			},
		}
	}
	bc := &BinaryCache{
		dir:          dir,
		remoteClient: makeClient(false),
		localClient:  makeClient(true),
		urlHash:      make(map[string]string),
		zygotes:      make(map[target.Arch]zygoteCacheEntry),
	}
	// Restore persisted URL -> ETag/SHA-256 index, validating every hash is exact 64 lowercase hex chars.
	if raw, err := os.ReadFile(filepath.Join(dir, "url-index.json")); err == nil {
		var loaded map[string]string
		if err := json.Unmarshal(raw, &loaded); err == nil {
			for k, v := range loaded {
				if isValidSHA256Hex(v) {
					bc.urlHash[k] = v
				}
			}
		}
	}
	return bc, nil
}

func (bc *BinaryCache) saveIndexLocked() {
	cp := make(map[string]string, len(bc.urlHash))
	for k, v := range bc.urlHash {
		if isValidSHA256Hex(v) {
			cp[k] = v
		}
	}
	dir := bc.dir
	go func() {
		bc.saveMu.Lock()
		defer bc.saveMu.Unlock()
		if b, err := json.Marshal(cp); err == nil {
			_ = atomicWriteFile(filepath.Join(dir, "url-index.json"), b, 0o600)
		}
	}()
}

// ZygoteInitrdPath returns the path to the x86_64 Zygote MicroVM initramfs (legacy helper).
func (bc *BinaryCache) ZygoteInitrdPath() (string, error) {
	return bc.ZygoteInitrdPathFor(target.ArchX86_64, zygote.ELF)
}

// ZygoteInitrdPathFor returns the path to the pre-packed Zygote MicroVM initramfs for arch,
// verifying its SHA-256 integrity on disk before use.
func (bc *BinaryCache) ZygoteInitrdPathFor(arch target.Arch, zygoteELF []byte) (string, error) {
	if len(zygoteELF) == 0 {
		return "", fmt.Errorf("no Zygote ELF available for %s", arch)
	}
	bc.mu.Lock()
	if cur, ok := bc.zygotes[arch]; ok && cur.path != "" && cur.sha != "" {
		bc.mu.Unlock()
		if _, err := verifyFileSHA256(cur.path, cur.sha); err == nil {
			return cur.path, nil
		}
	} else {
		bc.mu.Unlock()
	}

	cpioBytes, err := cpio.PackInitramfs(zygoteELF)
	if err != nil {
		return "", err
	}
	cpioSum := sha256.Sum256(cpioBytes)
	cpioHex := hex.EncodeToString(cpioSum[:])
	elfSum := sha256.Sum256(zygoteELF)
	path := filepath.Join(bc.dir, fmt.Sprintf("zygote-%s-%s.cpio", arch, hex.EncodeToString(elfSum[:8])))

	if _, err := verifyFileSHA256(path, cpioHex); err != nil {
		if err := atomicWriteFile(path, cpioBytes, 0o600); err != nil {
			return "", err
		}
	}

	bc.mu.Lock()
	bc.zygotes[arch] = zygoteCacheEntry{path: path, sha: cpioHex}
	bc.mu.Unlock()
	return path, nil
}

// DirectInitrdPath packs a fetched guest ELF directly as /init into an uncompressed newc CPIO initramfs
// for cold-booting architectures without an embedded Zygote binary (e.g. aarch64, riscv64, ppc64le).
func (bc *BinaryCache) DirectInitrdPath(elfPath, shaHex string) (string, int64, error) {
	t0 := time.Now()
	if !isValidSHA256Hex(shaHex) {
		return "", 0, errors.New("invalid ELF sha256 for direct initrd")
	}
	outPath := filepath.Join(bc.dir, "initrd-"+shaHex+".cpio")
	if fi, err := os.Lstat(outPath); err == nil && checkPrivateFileOwnership(fi) && fi.Size() > 128 {
		now := time.Now()
		_ = os.Chtimes(outPath, now, now)
		return outPath, time.Since(t0).Milliseconds(), nil
	}
	elfBytes, err := os.ReadFile(elfPath)
	if err != nil {
		return "", 0, fmt.Errorf("read cached ELF for CPIO packing: %w", err)
	}
	cpioBytes, err := cpio.PackInitramfs(elfBytes)
	if err != nil {
		return "", 0, fmt.Errorf("pack CPIO initramfs: %w", err)
	}
	if err := atomicWriteFile(outPath, cpioBytes, 0o600); err != nil {
		return "", 0, err
	}
	bc.enforceQuota(outPath)
	return outPath, time.Since(t0).Milliseconds(), nil
}

// enforceQuota evicts oldest cached .elf and initrd-*.cpio files when total cache size exceeds maxDiskCacheBytes.
func (bc *BinaryCache) enforceQuota(keepPath string) {
	entries, err := os.ReadDir(bc.dir)
	if err != nil {
		return
	}
	type fileRec struct {
		path    string
		size    int64
		modTime time.Time
	}
	var files []fileRec
	var total int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		isCacheBlob := strings.HasSuffix(name, ".elf") || (strings.HasPrefix(name, "initrd-") && strings.HasSuffix(name, ".cpio"))
		if !isCacheBlob {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		full := filepath.Join(bc.dir, name)
		files = append(files, fileRec{path: full, size: fi.Size(), modTime: fi.ModTime()})
		total += fi.Size()
	}
	if total <= maxDiskCacheBytes {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.Before(files[j].modTime)
	})
	for _, f := range files {
		if total <= maxDiskCacheBytes {
			break
		}
		if f.path == keepPath {
			continue
		}
		if err := os.Remove(f.path); err == nil {
			total -= f.size
		}
	}
}

func isAllowedELFContentType(ct string) bool {
	ct = strings.TrimSpace(strings.ToLower(ct))
	if ct == "" {
		return true
	}
	if idx := strings.IndexByte(ct, ';'); idx >= 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	switch ct {
	case "application/x-binbrowse-elf", "application/octet-stream", "application/x-executable", "application/x-elf":
		return true
	default:
		return false
	}
}

// FetchELFPath downloads (or revalidates via ETag) an ELF binary for the host's default Linux target.
func (bc *BinaryCache) FetchELFPath(ctx context.Context, targetURL string) (elfPath, finalURL, shaHex string, binBytes int, cacheHit bool, fetchMs int64, err error) {
	prefs := []target.Preference{{OS: target.OSLinux, Arch: target.HostArch(), Q: 1.0}}
	elfPath, finalURL, shaHex, _, binBytes, cacheHit, fetchMs, err = bc.FetchELFPathForTargets(ctx, targetURL, prefs, nil)
	return elfPath, finalURL, shaHex, binBytes, cacheHit, fetchMs, err
}

// FetchELFPathForTargets downloads (or revalidates via ETag) an ELF binary negotiated via Accept /
// X-BinBrowse-Arch / X-BinBrowse-OS directly to disk cache, with strict ELF64 header validation,
// target allowlist checking, SHA-256 verification, size limits, and post-redirect URL tracking.
func (bc *BinaryCache) FetchELFPathForTargets(
	ctx context.Context,
	targetURL string,
	prefs []target.Preference,
	allowed map[target.Target]bool,
) (elfPath, finalURL, shaHex string, elfTarget target.Target, binBytes int, cacheHit bool, fetchMs int64, err error) {
	tFetch := time.Now()
	cleanURL, err := validateNavigationURL(targetURL, "")
	if err != nil {
		return "", "", "", target.Target{}, 0, false, 0, err
	}
	parsedTarget, _ := url.Parse(cleanURL)
	client := bc.remoteClient
	if parsedTarget != nil && isHostLocal(parsedTarget.Hostname()) {
		client = bc.localClient
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cleanURL, nil)
	if err != nil {
		return "", "", "", target.Target{}, 0, false, 0, err
	}
	acceptHeader := target.FormatAcceptHeader(prefs)
	req.Header.Set("Accept", acceptHeader)
	if archHdr := target.FormatArchHeader(prefs); archHdr != "" {
		req.Header.Set("X-BinBrowse-Arch", archHdr)
	}
	if osHdr := target.FormatOSHeader(prefs); osHdr != "" {
		req.Header.Set("X-BinBrowse-OS", osHdr)
	}

	cacheKey := acceptHeader + "|" + cleanURL
	bc.mu.Lock()
	knownHash := bc.urlHash[cacheKey]
	if knownHash == "" {
		knownHash = bc.urlHash[cleanURL]
	}
	bc.mu.Unlock()
	if !isValidSHA256Hex(knownHash) {
		knownHash = ""
	}
	if knownHash != "" {
		req.Header.Set("If-None-Match", `"`+knownHash+`"`)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", "", "", target.Target{}, 0, false, 0, fmt.Errorf("fetch %s: %w", cleanURL, err)
	}
	defer resp.Body.Close()

	finalURL = cleanURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}

	if resp.StatusCode == http.StatusNotModified && knownHash != "" {
		elfPath = filepath.Join(bc.dir, knownHash+".elf")
		if sz, verr := verifyFileSHA256(elfPath, knownHash); verr == nil && sz > 0 && sz <= maxELFBytes {
			if info, ierr := target.InspectELF64File(elfPath); ierr == nil {
				if resolved, rerr := target.ResolveELFTarget(info, resp.Header.Get("X-BinBrowse-OS")); rerr == nil {
					if allowed == nil || allowed[resolved] {
						now := time.Now()
						_ = os.Chtimes(elfPath, now, now)
						fetchMs = time.Since(tFetch).Milliseconds()
						return elfPath, finalURL, knownHash, resolved, int(sz), true, fetchMs, nil
					}
				}
			}
		}
		// Local cache file missing, tampered, or wrong target: drop stale hash and re-fetch unconditionally.
		bc.mu.Lock()
		delete(bc.urlHash, cacheKey)
		delete(bc.urlHash, cleanURL)
		bc.mu.Unlock()
		_ = os.Remove(elfPath)
		return bc.FetchELFPathForTargets(ctx, cleanURL, prefs, allowed)
	}

	if resp.StatusCode == http.StatusNotAcceptable {
		avail := strings.TrimSpace(resp.Header.Get("X-BinBrowse-Available"))
		if avail != "" {
			return "", "", "", target.Target{}, 0, false, time.Since(tFetch).Milliseconds(), fmt.Errorf("HTTP 406 from %s: no compatible ELF for this host (server offers: %s)", finalURL, avail)
		}
		return "", "", "", target.Target{}, 0, false, time.Since(tFetch).Milliseconds(), fmt.Errorf("HTTP 406 Not Acceptable from %s", finalURL)
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", "", target.Target{}, 0, false, 0, fmt.Errorf("HTTP %d from %s", resp.StatusCode, finalURL)
	}
	if !isAllowedELFContentType(resp.Header.Get("Content-Type")) {
		return "", "", "", target.Target{}, 0, false, 0, fmt.Errorf("unexpected Content-Type %q for ELF binary", resp.Header.Get("Content-Type"))
	}

	// Stream response directly to a private temporary file while hashing (0 MB heap spike even for 47 MB quake3.elf!).
	tmpFile, err := os.CreateTemp(bc.dir, "dl-*.tmp")
	if err != nil {
		return "", "", "", target.Target{}, 0, false, 0, err
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	_ = tmpFile.Chmod(0o600)

	// Read up to maxELFBytes+1 so oversized / gzip-bomb responses error loudly instead of silently truncating.
	limited := io.LimitReader(resp.Body, maxELFBytes+1)
	var hdr [64]byte
	if _, err := io.ReadFull(limited, hdr[:]); err != nil {
		return "", "", "", target.Target{}, 0, false, time.Since(tFetch).Milliseconds(), fmt.Errorf("short ELF response: %w", err)
	}
	elfTarget, err = validateELF64Header(hdr[:], resp.Header.Get("X-BinBrowse-OS"))
	if err != nil {
		return "", "", "", target.Target{}, 0, false, time.Since(tFetch).Milliseconds(), err
	}
	if allowed != nil && !allowed[elfTarget] {
		return "", "", "", target.Target{}, 0, false, time.Since(tFetch).Milliseconds(), fmt.Errorf("unsupported/unconfigured ELF target %s on this host", elfTarget)
	}

	h := sha256.New()
	_, _ = h.Write(hdr[:])
	if _, err := tmpFile.Write(hdr[:]); err != nil {
		return "", "", "", target.Target{}, 0, false, 0, err
	}
	nRest, err := io.Copy(tmpFile, io.TeeReader(limited, h))
	if err != nil {
		return "", "", "", target.Target{}, 0, false, 0, err
	}
	totalBytes := int64(len(hdr)) + nRest
	if totalBytes > maxELFBytes {
		return "", "", "", target.Target{}, 0, false, time.Since(tFetch).Milliseconds(), fmt.Errorf("ELF response exceeds maximum allowed size (%d MiB)", maxELFBytes/(1024*1024))
	}
	if err := tmpFile.Close(); err != nil {
		return "", "", "", target.Target{}, 0, false, 0, err
	}
	fetchMs = time.Since(tFetch).Milliseconds()
	binBytes = int(totalBytes)
	shaHex = hex.EncodeToString(h.Sum(nil))
	elfPath = filepath.Join(bc.dir, shaHex+".elf")

	if sz, verr := verifyFileSHA256(elfPath, shaHex); verr == nil && sz == totalBytes {
		now := time.Now()
		_ = os.Chtimes(elfPath, now, now)
		cacheHit = true
	} else {
		if err := os.Rename(tmpPath, elfPath); err != nil {
			return "", "", "", target.Target{}, 0, false, fetchMs, err
		}
		cleanupTmp = false
	}

	// Refine OS from PT_NOTE if EI_OSABI was 0 and server omitted X-BinBrowse-OS.
	if resp.Header.Get("X-BinBrowse-OS") == "" {
		if info, ierr := target.InspectELF64File(elfPath); ierr == nil {
			elfTarget = info.Target()
			if allowed != nil && !allowed[elfTarget] {
				return "", "", "", target.Target{}, 0, false, fetchMs, fmt.Errorf("unsupported/unconfigured ELF target %s on this host", elfTarget)
			}
		}
	}

	bc.mu.Lock()
	bc.urlHash[cacheKey] = shaHex
	if finalURL != cleanURL {
		bc.urlHash[acceptHeader+"|"+finalURL] = shaHex
	}
	bc.saveIndexLocked()
	bc.mu.Unlock()
	bc.enforceQuota(elfPath)
	return elfPath, finalURL, shaHex, elfTarget, binBytes, cacheHit, fetchMs, nil
}

func DetectKernel(override string) (string, error) {
	if p, ok := detectKernelForTarget(target.Target{OS: target.OSLinux, Arch: target.HostArch()}, override, defaultCacheDir()); ok {
		return p, nil
	}
	return "", errors.New("no readable guest Linux kernel found; pass --kernel or place kernel in kernels/<os>/<arch>/")
}

func HasKVM() bool {
	_, _, ok := detectNativeAccel()
	return ok
}

var vmCounter atomic.Uint64

type directBootMeta struct {
	URL         string
	Origin      string
	SHA256      string
	BinaryBytes int
	CacheHit    bool
	FetchMs     int64
	PackMs      int64
	StartTime   time.Time
	Callbacks   VMCallbacks
}

// startMicroVMForTarget spawns a hardened QEMU MicroVM for any supported (Guest OS, Guest Arch) target.
// bootMode is one of: "zygote", "direct-cpio", "unikernel", "bsd-image".
func startMicroVMForTarget(env *TargetEnv, bootMode, elfOrKernelPath, initrdPath string, width, height int, meta *directBootMeta) (*TabVM, error) {
	if env == nil || env.QEMUBinary == "" {
		return nil, errors.New("no QEMU runtime configured for target")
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

	args, _ := buildQEMUMachineArgs(env, "", false, false)
	switch bootMode {
	case "zygote", "direct-cpio":
		args = append(args,
			"-kernel", env.KernelPath,
			"-initrd", initrdPath,
			"-append", linuxKernelCmdline(env.Target.Arch),
		)
	case "unikernel":
		args = append(args, "-kernel", elfOrKernelPath)
	case "bsd-image":
		if isDiskImagePath(env.KernelPath) {
			args = append(args, "-drive", fmt.Sprintf("file=%s,if=virtio,readonly=on,snapshot=on", env.KernelPath))
		} else {
			args = append(args, "-kernel", env.KernelPath)
			if initrdPath != "" {
				args = append(args, "-initrd", initrdPath)
			}
		}
	default:
		_ = ln.Close()
		if ctlCleanup != "" {
			_ = os.Remove(ctlCleanup)
		}
		_ = hostMunmapSHM(shm)
		shmFile.Close()
		_ = os.Remove(shmPath)
		return nil, fmt.Errorf("unknown MicroVM boot mode %q", bootMode)
	}

	args = append(args,
		"-chardev", ctlChardev,
		"-device", "virtserialport,chardev=ctl,name=vmbrowser.ctl",
		"-object", fmt.Sprintf("memory-backend-file,id=fbmem,share=on,mem-path=%s,size=%d", shmPath, proto.SHMTotalSize),
		"-device", "ivshmem-plain,memdev=fbmem",
	)

	cmd := exec.Command(env.QEMUBinary, args...)
	setChildPdeathsig(cmd)
	stderrBuf := newCappedSafeBuffer(maxStderrCapBytes)
	cmd.Stderr = stderrBuf

	vmCtx, vmCancel := context.WithCancel(context.Background())
	startTime := time.Now()
	stats := VMStats{
		Accel:      env.AccelLabel,
		GuestOS:    string(env.Target.OS),
		GuestArch:  string(env.Target.Arch),
		KernelPath: env.KernelPath,
		StatusText: fmt.Sprintf("Booting %s MicroVM (%s)...", env.Target, env.AccelLabel),
	}
	if bootMode == "unikernel" {
		stats.KernelPath = elfOrKernelPath
	}
	var cb VMCallbacks
	if meta != nil {
		if !meta.StartTime.IsZero() {
			startTime = meta.StartTime
		}
		stats.URL = meta.URL
		stats.Origin = meta.Origin
		stats.Title = meta.URL
		stats.SHA256 = meta.SHA256
		stats.BinaryBytes = meta.BinaryBytes
		stats.CacheHit = meta.CacheHit
		stats.FetchMs = meta.FetchMs
		stats.PackMs = meta.PackMs
		cb = meta.Callbacks
	}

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
		startTime:     startTime,
		gpuMeshes:     make(map[uint32]GPUMeshData),
		cb:            cb,
		firstFrameCh:  make(chan struct{}),
		zygoteReadyCh: make(chan struct{}),
		execAckCh:     make(chan struct{}, 2),
		stats:         stats,
	}

	if err := cmd.Start(); err != nil {
		close(vm.waitDone)
		vm.Close()
		return nil, fmt.Errorf("start qemu (%s): %w (%s)", env.QEMUBinary, err, stderrBuf.String())
	}

	go vm.acceptAndServe()
	go func() {
		defer close(vm.waitDone)
		_ = cmd.Wait()
		if !vm.closed.Load() && stderrBuf.Len() > 0 {
			log.Printf("[vm qemu exit] %s", strings.TrimSpace(stderrBuf.String()))
		}
	}()

	return vm, nil
}

// LaunchTabVM is a backward-compatible wrapper around LaunchTabVMForRuntime for single-kernel callers.
func LaunchTabVM(ctx context.Context, targetURL, kernelPath string, cache *BinaryCache, snap *SnapshotManager, width, height int, cb VMCallbacks) (*TabVM, error) {
	rtCfg := NewSingleTargetRuntime(kernelPath, target.Target{OS: target.OSLinux, Arch: target.HostArch()})
	pool := NewSnapshotPool(rtCfg, cache)
	if snap != nil && snap.env != nil {
		pool.mu.Lock()
		pool.mgrs[snap.env.Target] = snap
		pool.mu.Unlock()
	}
	return LaunchTabVMForRuntime(ctx, targetURL, rtCfg, cache, pool, width, height, cb)
}

// LaunchTabVMForRuntime negotiates the best ELF binary for this host, speculatively restores a
// Copy-on-Write MicroVM snapshot in parallel when available, and boots any supported guest OS/arch
// (Linux Zygote CoW, Linux direct CPIO cold-boot, Unikernel direct -kernel, or BSD guest image).
func LaunchTabVMForRuntime(
	ctx context.Context,
	targetURL string,
	rtCfg *RuntimeConfig,
	cache *BinaryCache,
	snaps *SnapshotPool,
	width, height int,
	cb VMCallbacks,
) (*TabVM, error) {
	cleanURL, err := validateNavigationURL(targetURL, "")
	if err != nil {
		return nil, fmt.Errorf("invalid URL %q: %w", targetURL, err)
	}
	if rtCfg == nil || len(rtCfg.Ordered) == 0 {
		return nil, errors.New("no executable QEMU/kernel targets configured on this host")
	}
	navStart := time.Now()

	if cb.OnStatus != nil {
		cb.OnStatus("Loading " + cleanURL + "...")
	}

	type fetchRes struct {
		elfPath   string
		finalURL  string
		sha       string
		elfTarget target.Target
		binBytes  int
		cacheHit  bool
		fetchMs   int64
		err       error
	}
	fetchCh := make(chan fetchRes, 1)
	go func() {
		p, fin, sha, tgt, n, hit, ms, e := cache.FetchELFPathForTargets(ctx, cleanURL, rtCfg.Preferences, rtCfg.AllowedTargets())
		fetchCh <- fetchRes{elfPath: p, finalURL: fin, sha: sha, elfTarget: tgt, binBytes: n, cacheHit: hit, fetchMs: ms, err: e}
	}()

	// Speculatively restore a CoW MicroVM snapshot for the top preferred target in parallel with HTTP fetch.
	var (
		specVM     *TabVM
		specTarget target.Target
		specHit    bool
	)
	if pref := rtCfg.PreferredTarget(); pref != nil && snaps != nil {
		if mgr := snaps.ForTarget(pref.Target); mgr != nil {
			if restored, rerr := mgr.RestoreVM(ctx, width, height); rerr == nil {
				specVM = restored
				specTarget = pref.Target
				specHit = true
			} else if ctx.Err() == nil {
				log.Printf("[snapshot] restore (%s) failed (%v), falling back to cold boot", pref.Target, rerr)
			}
		}
	}

	fr := <-fetchCh
	if fr.err != nil {
		if specVM != nil {
			specVM.Close()
		}
		return nil, fr.err
	}
	if err := ctx.Err(); err != nil {
		if specVM != nil {
			specVM.Close()
		}
		return nil, err
	}

	env, ok := rtCfg.TargetEnvFor(fr.elfTarget)
	if !ok {
		if specVM != nil {
			specVM.Close()
		}
		return nil, fmt.Errorf("no QEMU/kernel runtime configured for %s ELF", fr.elfTarget)
	}

	// Bind URL and Origin strictly to the final post-redirect URL (HIGH-4).
	effectiveURL := fr.finalURL
	if effectiveURL == "" {
		effectiveURL = cleanURL
	}
	parsedFinal, err := url.Parse(effectiveURL)
	if err != nil || parsedFinal.Scheme == "" || parsedFinal.Host == "" {
		if specVM != nil {
			specVM.Close()
		}
		return nil, fmt.Errorf("invalid final URL %q", effectiveURL)
	}
	origin := strings.ToLower(parsedFinal.Scheme) + "://" + parsedFinal.Host

	bootMeta := &directBootMeta{
		URL:         effectiveURL,
		Origin:      origin,
		SHA256:      fr.sha,
		BinaryBytes: fr.binBytes,
		CacheHit:    fr.cacheHit,
		FetchMs:     fr.fetchMs,
		StartTime:   navStart,
		Callbacks:   cb,
	}

	var (
		vm           *TabVM
		snapHit      bool
		needExecFeed bool
	)

	// Case 1: Speculative CoW snapshot matches the fetched ELF target!
	if specVM != nil && specTarget == fr.elfTarget {
		vm = specVM
		snapHit = specHit
		needExecFeed = true
		specVM = nil
	} else if specVM != nil {
		// Server returned a different (OS, Arch) than our speculative snapshot: discard speculative VM cleanly.
		specVM.Close()
		specVM = nil
	}

	// Case 2: No speculative VM matched; boot the exact runtime for fr.elfTarget.
	if vm == nil {
		switch env.Target.OS {
		case target.OSUnikernel:
			if cb.OnStatus != nil {
				cb.OnStatus(fmt.Sprintf("Booting %s unikernel (%s)...", env.Target, env.AccelLabel))
			}
			vm, err = startMicroVMForTarget(env, "unikernel", fr.elfPath, "", width, height, bootMeta)
			if err != nil {
				return nil, err
			}
			return vm, nil

		case target.OSLinux:
			// Try per-target CoW snapshot first if Zygote exists for this arch.
			if snaps != nil {
				if mgr := snaps.ForTarget(env.Target); mgr != nil {
					if restored, rerr := mgr.RestoreVM(ctx, width, height); rerr == nil {
						vm = restored
						snapHit = true
						needExecFeed = true
					}
				}
			}
			// Cold Zygote boot if Zygote exists for this arch.
			if vm == nil && len(env.ZygoteELF) > 0 {
				if initrdPath, ierr := cache.ZygoteInitrdPathFor(env.Target.Arch, env.ZygoteELF); ierr == nil {
					vm, err = startMicroVMForTarget(env, "zygote", env.KernelPath, initrdPath, width, height, bootMeta)
					if err == nil {
						select {
						case <-vm.zygoteReadyCh:
							needExecFeed = true
						case <-ctx.Done():
							vm.Close()
							return nil, ctx.Err()
						case <-time.After(30 * time.Second):
							vm.Close()
							return nil, fmt.Errorf("timed out waiting for %s Zygote MicroVM", env.Target)
						}
					}
				}
			}
			// Direct CPIO cold-boot fallback: pack the fetched ELF directly as /init (works on ALL Linux arches!).
			if vm == nil {
				initrdPath, packMs, perr := cache.DirectInitrdPath(fr.elfPath, fr.sha)
				if perr != nil {
					return nil, perr
				}
				bootMeta.PackMs = packMs
				if cb.OnStatus != nil {
					cb.OnStatus(fmt.Sprintf("Cold-booting %s MicroVM (%s)...", env.Target, env.AccelLabel))
				}
				vm, err = startMicroVMForTarget(env, "direct-cpio", env.KernelPath, initrdPath, width, height, bootMeta)
				if err != nil {
					return nil, err
				}
				return vm, nil
			}

		default:
			// FreeBSD / NetBSD / OpenBSD guest image or kernel.
			var initrdPath string
			if !isDiskImagePath(env.KernelPath) {
				var packMs int64
				initrdPath, packMs, err = cache.DirectInitrdPath(fr.elfPath, fr.sha)
				if err != nil {
					return nil, err
				}
				bootMeta.PackMs = packMs
			}
			if cb.OnStatus != nil {
				cb.OnStatus(fmt.Sprintf("Booting %s MicroVM (%s)...", env.Target, env.AccelLabel))
			}
			vm, err = startMicroVMForTarget(env, "bsd-image", env.KernelPath, initrdPath, width, height, bootMeta)
			if err != nil {
				return nil, err
			}
			if !isDiskImagePath(env.KernelPath) {
				return vm, nil
			}
			// Disk-image BSD guest: wait for Zygote-style MsgZygoteReady before streaming ELF into ivshmem.
			select {
			case <-vm.zygoteReadyCh:
				needExecFeed = true
			case <-ctx.Done():
				vm.Close()
				return nil, ctx.Err()
			case <-time.After(30 * time.Second):
				vm.Close()
				return nil, fmt.Errorf("timed out waiting for %s guest loader ready", env.Target)
			}
		}
	}

	vm.mu.Lock()
	vm.width = width
	vm.height = height
	vm.cb = cb
	vm.startTime = navStart
	vm.stats.URL = effectiveURL
	vm.stats.Origin = origin
	vm.stats.Title = effectiveURL
	vm.stats.GuestOS = string(env.Target.OS)
	vm.stats.GuestArch = string(env.Target.Arch)
	vm.stats.SHA256 = fr.sha
	vm.stats.BinaryBytes = fr.binBytes
	vm.stats.CacheHit = fr.cacheHit
	vm.stats.WarmPoolHit = snapHit
	vm.stats.FetchMs = fr.fetchMs
	vm.stats.PackMs = 0
	if snapHit {
		vm.stats.StatusText = fmt.Sprintf("Restored %s CoW MicroVM (sha256:%s...)...", env.Target, fr.sha[:12])
	} else {
		vm.stats.StatusText = fmt.Sprintf("Starting %s app in MicroVM (sha256:%s...)...", env.Target, fr.sha[:12])
	}
	atomic.StoreUint32((*uint32)(unsafe.Pointer(&vm.shm[proto.SHMHostBusyOff])), proto.SHMNoBusySlot)
	atomic.StoreUint64((*uint64)(unsafe.Pointer(&vm.shm[proto.SHMGLConsumedSeqOff])), 0)
	vm.mu.Unlock()

	if cb.OnStatus != nil {
		cb.OnStatus(vm.stats.StatusText)
	}

	if !needExecFeed {
		return vm, nil
	}

	// Stream the ELF straight from disk cache into zero-copy ivshmem (0 MB Go heap allocation!).
	elfFile, err := os.Open(fr.elfPath)
	if err != nil {
		vm.Close()
		return nil, err
	}
	defer elfFile.Close()

	totalLen := fr.binBytes
	maxStreamed := 0
	for off := 0; off < totalLen; {
		n := totalLen - off
		if n > proto.SHMExecMaxChunk {
			n = proto.SHMExecMaxChunk
		}
		if n > maxStreamed {
			maxStreamed = n
		}
		done := off+n >= totalLen
		vm.mu.RLock()
		if vm.shm == nil {
			vm.mu.RUnlock()
			vm.Close()
			return nil, errors.New("vm closed during ELF stream")
		}
		_, rerr := io.ReadFull(elfFile, vm.shm[proto.SHMExecOffset:proto.SHMExecOffset+n])
		vm.mu.RUnlock()
		if rerr != nil {
			vm.Close()
			return nil, fmt.Errorf("read cached ELF: %w", rerr)
		}

		if err := vm.sendFrame(proto.MsgExecChunk, proto.EncodeExecChunk(proto.ExecChunkMsg{
			ShmOffset: proto.SHMExecOffset,
			ChunkLen:  uint32(n),
			TotalLen:  uint32(totalLen),
			Done:      done,
		})); err != nil {
			vm.Close()
			return nil, err
		}
		off += n
		if !done {
			select {
			case <-vm.execAckCh:
			case <-vm.doneCh:
				return nil, errors.New("vm exited during ELF chunk transfer")
			case <-ctx.Done():
				vm.Close()
				return nil, ctx.Err()
			case <-time.After(10 * time.Second):
				vm.Close()
				return nil, errors.New("timed out waiting for Zygote chunk ack")
			}
		}
	}

	vm.mu.Lock()
	vm.execStreamBytes = maxStreamed
	vm.mu.Unlock()

	return vm, nil
}

func (vm *TabVM) acceptAndServe() {
	conn, err := vm.listener.Accept()
	if err != nil {
		return
	}
	vm.connMu.Lock()
	if vm.closed.Load() {
		vm.connMu.Unlock()
		conn.Close()
		return
	}
	vm.conn = conn
	vm.connMu.Unlock()

	go vm.writeLoop(conn)

	br := bufio.NewReaderSize(conn, 64*1024)
	for {
		f, err := proto.ReadFrame(br)
		if err != nil {
			return
		}
		if vm.closed.Load() {
			return
		}
		vm.handleGuestFrame(f)
	}
}

func (vm *TabVM) writeLoop(conn net.Conn) {
	for {
		select {
		case <-vm.doneCh:
			return
		case f := <-vm.outCh:
			if vm.closed.Load() {
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(1 * time.Second))
			if err := proto.WriteFrame(conn, f.Type, f.Payload); err != nil {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() && !vm.closed.Load() {
					continue
				}
				return
			}
		}
	}
}

func (vm *TabVM) handleGuestFrame(f proto.Frame) {
	switch f.Type {
	case proto.MsgZygoteReady:
		if ready, err := proto.DecodeReady(f.Payload); err == nil {
			cleanKernel := sanitizeGuestString(ready.Kernel, 128)
			vm.mu.Lock()
			vm.stats.GuestPID = ready.PID
			vm.stats.GuestKernel = cleanKernel
			vm.mu.Unlock()
		}
		vm.zygoteReadyOnce.Do(func() {
			close(vm.zygoteReadyCh)
		})

	case proto.MsgExecAck:
		select {
		case vm.execAckCh <- struct{}{}:
		default:
		}

	case proto.MsgReady:
		ready, err := proto.DecodeReady(f.Payload)
		if err != nil {
			return
		}
		// Ignore duplicate MsgReady frames (INFO-1).
		vm.readyOnce.Do(func() {
			cleanKernel := sanitizeGuestString(ready.Kernel, 128)
			bootMs := time.Since(vm.startTime).Milliseconds()
			vm.mu.Lock()
			// Reclaim shared memory pages used for ELF transfer immediately before the app starts rendering!
			if vm.execStreamBytes > 0 && vm.shmFile != nil {
				punchSHMHole(vm.shmFile, proto.SHMExecOffset, int64(vm.execStreamBytes))
				vm.execStreamBytes = 0
			}
			vm.stats.GuestPID = ready.PID
			vm.stats.GuestKernel = cleanKernel
			vm.stats.BootMs = bootMs
			if vm.stats.WarmPoolHit {
				vm.stats.StatusText = fmt.Sprintf("MicroVM ready (PID %d, CoW snapshot) in %dms", ready.PID, bootMs)
			} else {
				vm.stats.StatusText = fmt.Sprintf("MicroVM ready (PID %d, %s) in %dms", ready.PID, cleanKernel, bootMs)
			}
			targetURL := vm.stats.URL
			warmHit := vm.stats.WarmPoolHit
			w, h := vm.width, vm.height
			vm.mu.Unlock()

			log.Printf("[vm] guest ready: pid=%d kernel=%s boot=%dms cow_snap=%v url=%s", ready.PID, cleanKernel, bootMs, warmHit, targetURL)
			_ = vm.sendFrame(proto.MsgHello, proto.EncodeHello(proto.HelloMsg{
				Width:  uint32(w),
				Height: uint32(h),
				URL:    targetURL,
			}))
		})

	case proto.MsgPresent:
		p, err := proto.DecodePresent(f.Payload)
		if err != nil {
			return
		}
		if p.BufIdx >= proto.SHMSlotCount {
			return
		}
		// Enforce strict unsigned bounds before multiplying to prevent signed int64 overflow panic (HIGH-1).
		if p.Width == 0 || p.Height == 0 || p.Width > proto.MaxWidth || p.Height > proto.MaxHeight {
			return
		}
		need := uint64(p.Width) * uint64(p.Height) * 4
		if need > proto.SHMSlotSize {
			return
		}
		fw := int(p.Width)
		fh := int(p.Height)
		vm.mu.Lock()
		vm.frontBuf = p.BufIdx
		vm.frontW = fw
		vm.frontH = fh
		vm.hasFrame = true
		vm.stats.FrameSeq = p.Seq
		vm.stats.PresentSeq++
		now := time.Now()
		if vm.fpsWindow.IsZero() {
			vm.fpsWindow = now
		}
		vm.fpsFrames++
		if dt := now.Sub(vm.fpsWindow); dt >= 500*time.Millisecond {
			vm.stats.GuestFPS = float64(vm.fpsFrames) / dt.Seconds()
			vm.fpsWindow = now
			vm.fpsFrames = 0
		}
		if vm.stats.FirstPaintMs == 0 {
			vm.stats.FirstPaintMs = time.Since(vm.startTime).Milliseconds()
			vm.stats.StatusText = "Running"
		}
		vm.mu.Unlock()

		vm.firstFrameOnce.Do(func() {
			close(vm.firstFrameCh)
		})
		if vm.cb.OnPresent != nil {
			vm.cb.OnPresent(p.Seq)
		}

	case proto.MsgSetTitle:
		title := sanitizeGuestString(string(f.Payload), maxTitleBytes)
		vm.mu.Lock()
		vm.stats.Title = title
		vm.mu.Unlock()
		if vm.cb.OnTitle != nil {
			vm.cb.OnTitle(title)
		}

	case proto.MsgNavigate:
		// Gate guest-initiated navigation on recent user activation + rate limit + URL/origin policy (HIGH-4).
		nowNs := time.Now().UnixNano()
		lastInput := vm.lastUserInputNano.Load()
		if lastInput == 0 || time.Duration(nowNs-lastInput) > 5*time.Second {
			log.Printf("[vm] blocked guest navigate without recent user activation")
			return
		}
		lastNav := vm.lastGuestNavNano.Load()
		if lastNav != 0 && time.Duration(nowNs-lastNav) < 500*time.Millisecond {
			log.Printf("[vm] rate-limited guest navigate")
			return
		}
		rawTarget := strings.TrimSpace(string(f.Payload))
		resolved := vm.resolveURL(rawTarget)
		vm.mu.RLock()
		curOrigin := vm.stats.Origin
		vm.mu.RUnlock()
		validated, err := validateNavigationURL(resolved, curOrigin)
		if err != nil {
			log.Printf("[vm] blocked guest navigate %q: %v", sanitizeGuestString(rawTarget, 128), err)
			return
		}
		vm.lastGuestNavNano.Store(nowNs)
		log.Printf("[vm] guest requested navigate: %q -> %q", sanitizeGuestString(rawTarget, 128), validated)
		if vm.cb.OnNavigate != nil {
			vm.cb.OnNavigate(validated)
		}

	case proto.MsgFetchReq:
		req, err := proto.DecodeFetchReq(f.Payload)
		if err != nil {
			return
		}
		sem := vm.fetchSem
		if sem != nil {
			select {
			case sem <- struct{}{}:
				go func() {
					defer func() { <-sem }()
					vm.handleCapabilityFetch(req)
				}()
			default:
				_ = vm.sendFrame(proto.MsgFetchResp, proto.EncodeFetchResp(proto.FetchRespMsg{
					ReqID:  req.ReqID,
					Status: http.StatusTooManyRequests,
					Body:   []byte("too many concurrent fetch requests"),
				}))
			}
		} else {
			go vm.handleCapabilityFetch(req)
		}

	case proto.MsgLog:
		nowNs := time.Now().UnixNano()
		vm.mu.Lock()
		if vm.logWindowNano == 0 || nowNs-vm.logWindowNano >= int64(time.Second) {
			vm.logWindowNano = nowNs
			vm.logWindowCount = 0
		}
		vm.logWindowCount++
		allowed := vm.logWindowCount <= 60
		vm.mu.Unlock()
		if !allowed {
			return
		}
		msg := sanitizeGuestString(string(f.Payload), maxLogBytes)
		if msg == "" {
			return
		}
		log.Printf("[vm console] %s", msg)
		if vm.cb.OnLog != nil {
			vm.cb.OnLog("[guest] " + msg)
		}

	case proto.MsgGPUUploadMesh:
		meshID, vertCount, raw, err := proto.DecodeGPUUploadMesh(f.Payload)
		if err != nil {
			return
		}
		vm.mu.Lock()
		existing, exists := vm.gpuMeshes[meshID]
		if !exists && len(vm.gpuMeshes) >= maxGPUMeshCount {
			vm.mu.Unlock()
			return
		}
		newTotalBytes := vm.gpuMeshBytes - len(existing.RawFloats) + len(raw)
		if newTotalBytes > maxGPUMeshTotalBytes {
			vm.mu.Unlock()
			return
		}
		var buf []byte
		if len(raw) > 0 {
			buf = make([]byte, len(raw))
			copy(buf, raw)
		}
		vm.gpuMeshBytes = newTotalBytes
		vm.gpuMeshVer++
		vm.gpuMeshes[meshID] = GPUMeshData{
			MeshID:    meshID,
			VertCount: vertCount,
			RawFloats: buf,
			Version:   vm.gpuMeshVer,
		}
		vm.stats.GPUMeshes = len(vm.gpuMeshes)
		totalTris := 0
		for _, m := range vm.gpuMeshes {
			totalTris += int(m.VertCount) / 3
		}
		vm.stats.GPUTriangles = totalTris
		vm.mu.Unlock()

	case proto.MsgMouseLock:
		locked := len(f.Payload) > 0 && f.Payload[0] != 0
		if vm.cb.OnMouseLock != nil {
			vm.cb.OnMouseLock(locked)
		}

	case proto.MsgGPUScene:
		sc, err := proto.DecodeGPUScene(f.Payload)
		if err != nil {
			return
		}
		vm.mu.Lock()
		vm.gpuActive = true
		vm.gpuScene = sc
		vm.stats.GPUActive = true
		vm.stats.FrameSeq = sc.Seq
		now := time.Now()
		if vm.fpsWindow.IsZero() {
			vm.fpsWindow = now
		}
		vm.fpsFrames++
		if dt := now.Sub(vm.fpsWindow); dt >= 500*time.Millisecond {
			vm.stats.GuestFPS = float64(vm.fpsFrames) / dt.Seconds()
			vm.fpsWindow = now
			vm.fpsFrames = 0
		}
		if vm.stats.FirstPaintMs == 0 {
			vm.stats.FirstPaintMs = time.Since(vm.startTime).Milliseconds()
			vm.stats.StatusText = "Running (Hardware GPU)"
		}
		vm.mu.Unlock()

		vm.firstFrameOnce.Do(func() {
			close(vm.firstFrameCh)
		})
		if vm.cb.OnPresent != nil {
			vm.cb.OnPresent(sc.Seq)
		}

	case proto.MsgGLSubmit:
		sub, err := proto.DecodeGLSubmit(f.Payload)
		if err != nil {
			return
		}
		if sub.Slot >= proto.SHMGLSlotCount || sub.ByteLen > proto.SHMGLSlotSize {
			return
		}
		off, err := proto.SHMGLSlotOffset(sub.Slot)
		if err != nil {
			return
		}
		isFrame := (sub.Flags & proto.GLSubmitFrame) != 0
		isRes := (sub.Flags & proto.GLSubmitResource) != 0

		// Reuse pre-allocated scratch buffer for pure draw frames to avoid ~50 MB/s Go heap GC churn.
		var copied []byte
		if isFrame && !isRes {
			vm.mu.Lock()
			if cap(vm.glSpareBuf) >= int(sub.ByteLen) {
				copied = vm.glSpareBuf[:sub.ByteLen]
				vm.glSpareBuf = nil
			}
			vm.mu.Unlock()
		}
		if copied == nil {
			copied = make([]byte, sub.ByteLen)
		}

		vm.mu.RLock()
		if vm.shm != nil && off+int(sub.ByteLen) <= len(vm.shm) {
			copy(copied, vm.shm[off:off+int(sub.ByteLen)])
			atomic.StoreUint64((*uint64)(unsafe.Pointer(&vm.shm[proto.SHMGLConsumedSeqOff])), sub.Seq)
		} else {
			copied = nil
		}
		vm.mu.RUnlock()
		if copied == nil {
			return
		}

		pkt := GLStreamPacket{
			Data:   copied,
			Flags:  sub.Flags,
			Width:  int(sub.Width),
			Height: int(sub.Height),
			Seq:    sub.Seq,
		}

		vm.mu.Lock()
		vm.glStreamActive = true
		vm.stats.GPUActive = true
		// Coalesce pure draw frames if the host has not drained yet, while bounding queue depth & bytes (HIGH-2).
		if isFrame && !isRes && len(vm.glQueue) > 0 {
			last := &vm.glQueue[len(vm.glQueue)-1]
			if (last.Flags&proto.GLSubmitFrame) != 0 && (last.Flags&proto.GLSubmitResource) == 0 {
				vm.glQueueBytes -= len(last.Data)
				if cap(last.Data) > cap(vm.glSpareBuf) {
					vm.glSpareBuf = last.Data[:0]
				}
				*last = pkt
				vm.glQueueBytes += len(pkt.Data)
			} else if len(vm.glQueue) < maxGLQueuePackets && vm.glQueueBytes+len(pkt.Data) <= maxGLQueueBytes {
				vm.glQueue = append(vm.glQueue, pkt)
				vm.glQueueBytes += len(pkt.Data)
			}
		} else if len(vm.glQueue) < maxGLQueuePackets && vm.glQueueBytes+len(pkt.Data) <= maxGLQueueBytes {
			vm.glQueue = append(vm.glQueue, pkt)
			vm.glQueueBytes += len(pkt.Data)
		}
		if isFrame {
			vm.stats.FrameSeq = sub.Seq
			vm.stats.PresentSeq++
			now := time.Now()
			if vm.fpsWindow.IsZero() {
				vm.fpsWindow = now
			}
			vm.fpsFrames++
			if dt := now.Sub(vm.fpsWindow); dt >= 500*time.Millisecond {
				vm.stats.GuestFPS = float64(vm.fpsFrames) / dt.Seconds()
				vm.fpsWindow = now
				vm.fpsFrames = 0
			}
			if vm.stats.FirstPaintMs == 0 {
				vm.stats.FirstPaintMs = time.Since(vm.startTime).Milliseconds()
				vm.stats.StatusText = "Running (Hardware OpenGL Stream)"
			}
		}
		vm.mu.Unlock()

		if isFrame {
			vm.firstFrameOnce.Do(func() {
				close(vm.firstFrameCh)
			})
			if vm.cb.OnPresent != nil {
				vm.cb.OnPresent(sub.Seq)
			}
		}
	}
}

func (vm *TabVM) resolveURL(raw string) string {
	vm.mu.RLock()
	baseStr := vm.stats.URL
	vm.mu.RUnlock()
	base, err := url.Parse(baseStr)
	if err != nil {
		return raw
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return base.ResolveReference(ref).String()
}

// handleCapabilityFetch enforces same-origin policy, disables redirects, checks post-DNS IPs,
// redacts transport errors, and proxies HTTP GET on behalf of the NIC-less MicroVM (CRIT-1).
func (vm *TabVM) handleCapabilityFetch(req proto.FetchReqMsg) {
	vm.mu.RLock()
	origin := vm.stats.Origin
	vm.mu.RUnlock()

	cleanPath, err := validateCapabilityFetchPath(req.Path)
	if err != nil {
		_ = vm.sendFrame(proto.MsgFetchResp, proto.EncodeFetchResp(proto.FetchRespMsg{
			ReqID:  req.ReqID,
			Status: http.StatusForbidden,
			Body:   []byte("same-origin policy: only relative /paths allowed"),
		}))
		return
	}

	parsedOrigin, err := url.Parse(origin)
	if err != nil || (parsedOrigin.Scheme != "http" && parsedOrigin.Scheme != "https") || parsedOrigin.Host == "" {
		_ = vm.sendFrame(proto.MsgFetchResp, proto.EncodeFetchResp(proto.FetchRespMsg{
			ReqID:  req.ReqID,
			Status: http.StatusForbidden,
			Body:   []byte("invalid tab origin"),
		}))
		return
	}

	fullURL := parsedOrigin.Scheme + "://" + parsedOrigin.Host + cleanPath
	reqCtx := vm.ctx
	if reqCtx == nil {
		reqCtx = context.Background()
	}
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, fullURL, nil)
	if err != nil {
		_ = vm.sendFrame(proto.MsgFetchResp, proto.EncodeFetchResp(proto.FetchRespMsg{
			ReqID:  req.ReqID,
			Status: http.StatusBadRequest,
			Body:   []byte("invalid fetch request"),
		}))
		return
	}

	client := getCapabilityHTTPClient(origin)
	resp, err := client.Do(httpReq)
	if err != nil {
		_ = vm.sendFrame(proto.MsgFetchResp, proto.EncodeFetchResp(proto.FetchRespMsg{
			ReqID:  req.ReqID,
			Status: http.StatusBadGateway,
			Body:   []byte("upstream fetch failed"),
		}))
		return
	}
	defer resp.Body.Close()

	// Reject HTTP redirects rather than following them across origins or internal IPs.
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		_ = vm.sendFrame(proto.MsgFetchResp, proto.EncodeFetchResp(proto.FetchRespMsg{
			ReqID:  req.ReqID,
			Status: http.StatusForbidden,
			Body:   []byte("same-origin policy: redirects blocked"),
		}))
		return
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxCapFetchBodyBytes))
	vm.mu.Lock()
	vm.stats.FetchCount++
	vm.mu.Unlock()

	log.Printf("[vm capability-fetch] %s -> HTTP %d (%d bytes)", fullURL, resp.StatusCode, len(body))
	if vm.cb.OnFetch != nil {
		vm.cb.OnFetch(cleanPath, resp.StatusCode)
	}
	_ = vm.sendFrame(proto.MsgFetchResp, proto.EncodeFetchResp(proto.FetchRespMsg{
		ReqID:  req.ReqID,
		Status: uint16(resp.StatusCode),
		Body:   body,
	}))
}

func (vm *TabVM) SendMouseMove(x, y int, buttons uint8) {
	_ = vm.sendFrame(proto.MsgMouseMove, proto.EncodeMouseMove(proto.MouseMoveMsg{
		X: int32(x), Y: int32(y), Buttons: buttons,
	}))
}

func (vm *TabVM) SendMouseButton(x, y int, button uint8, down bool) {
	if down {
		vm.lastUserInputNano.Store(time.Now().UnixNano())
	}
	_ = vm.sendFrame(proto.MsgMouseButton, proto.EncodeMouseButton(proto.MouseButtonMsg{
		X: int32(x), Y: int32(y), Button: button, Down: down,
	}))
}

func (vm *TabVM) SendMouseWheel(dx, dy int) {
	_ = vm.sendFrame(proto.MsgMouseWheel, proto.EncodeMouseWheel(proto.MouseWheelMsg{
		DX: int32(dx), DY: int32(dy),
	}))
}

func (vm *TabVM) SendKey(keycode uint32, r rune, down bool, mods uint8) {
	if down {
		vm.lastUserInputNano.Store(time.Now().UnixNano())
	}
	_ = vm.sendFrame(proto.MsgKey, proto.EncodeKey(proto.KeyMsg{
		Keycode: keycode, Rune: r, Down: down, Mods: mods,
	}))
}

func (vm *TabVM) SendResize(w, h int) {
	if w < proto.MinWidth {
		w = proto.MinWidth
	}
	if w > proto.MaxWidth {
		w = proto.MaxWidth
	}
	if h < proto.MinHeight {
		h = proto.MinHeight
	}
	if h > proto.MaxHeight {
		h = proto.MaxHeight
	}
	for w*h*4 > proto.SHMSlotSize {
		w = (w * 9) / 10
		h = (h * 9) / 10
	}
	vm.mu.Lock()
	vm.width = w
	vm.height = h
	vm.mu.Unlock()
	_ = vm.sendFrame(proto.MsgResize, proto.EncodeResize(proto.ResizeMsg{
		Width:  uint32(w),
		Height: uint32(h),
	}))
}

func (vm *TabVM) sendFrame(msgType uint8, payload []byte) error {
	if vm.closed.Load() {
		return errors.New("vm closed")
	}
	f := proto.Frame{Type: msgType, Payload: payload}
	// Never block the caller (especially the SDL UI thread).
	select {
	case vm.outCh <- f:
		return nil
	default:
		// If channel is full and this is a high-frequency motion event, drop it cleanly.
		if msgType == proto.MsgMouseMove {
			return nil
		}
		// For critical events (clicks, hello, fetch), drop one oldest queued item and enqueue.
		select {
		case <-vm.outCh:
		default:
		}
		select {
		case vm.outCh <- f:
		default:
		}
		return nil
	}
}

func (vm *TabVM) WaitFirstFrame(ctx context.Context, timeout time.Duration) error {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-vm.firstFrameCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return errors.New("timed out waiting for MicroVM first frame")
	}
}

func (vm *TabVM) Stats() VMStats {
	vm.mu.RLock()
	defer vm.mu.RUnlock()
	st := vm.stats
	// Decay displayed guest FPS to 0 if the guest is idle (no frames for >1.5s).
	if !vm.fpsWindow.IsZero() && time.Since(vm.fpsWindow) > 1500*time.Millisecond && vm.fpsFrames == 0 {
		st.GuestFPS = 0
	}
	return st
}

// GPUSnapshot returns the latest GPU scene state and any meshes whose version > lastVer.
func (vm *TabVM) GPUSnapshot(lastVer uint64) (active bool, scene proto.GPUSceneMsg, newMeshes []GPUMeshData, curVer uint64) {
	vm.mu.RLock()
	defer vm.mu.RUnlock()
	active = vm.gpuActive
	scene = vm.gpuScene
	curVer = vm.gpuMeshVer
	if curVer > lastVer {
		for _, m := range vm.gpuMeshes {
			if m.Version > lastVer {
				newMeshes = append(newMeshes, m)
			}
		}
	}
	return active, scene, newMeshes, curVer
}

// DrainGLStream atomically drains queued GL stream packets for the Host GL thread.
// Resource-bearing packets are returned in strict FIFO order so texture mutations are never dropped,
// while frameData always holds the latest complete frame to render.
func (vm *TabVM) DrainGLStream() (active bool, resPackets [][]byte, frameData []byte, frameW, frameH int, skipFrameRes bool) {
	vm.mu.Lock()
	defer vm.mu.Unlock()
	if !vm.glStreamActive {
		return false, nil, nil, 0, 0, false
	}
	lastFrameIdx := -1
	for i := range vm.glQueue {
		if (vm.glQueue[i].Flags & proto.GLSubmitFrame) != 0 {
			lastFrameIdx = i
		}
	}
	if lastFrameIdx >= 0 {
		for i := 0; i < lastFrameIdx; i++ {
			if (vm.glQueue[i].Flags & proto.GLSubmitResource) != 0 {
				resPackets = append(resPackets, vm.glQueue[i].Data)
			}
		}
		lf := vm.glQueue[lastFrameIdx]
		if vm.glLastFrame != nil && cap(vm.glLastFrame) > cap(vm.glSpareBuf) {
			vm.glSpareBuf = vm.glLastFrame[:0]
		}
		vm.glLastFrame = lf.Data
		vm.glLastFrameW = lf.Width
		vm.glLastFrameH = lf.Height
		vm.glLastFrameReady = true
		// Any trailing resource-only packets after lastFrameIdx (rare) also execute.
		if lastFrameIdx+1 < len(vm.glQueue) {
			// Execute lf's resources before trailing resources by putting lf in resPackets if needed,
			// or simply drain trailing resource packets too.
			for i := lastFrameIdx + 1; i < len(vm.glQueue); i++ {
				if (vm.glQueue[i].Flags & proto.GLSubmitResource) != 0 {
					resPackets = append(resPackets, vm.glQueue[i].Data)
				}
			}
		}
		vm.glQueue = vm.glQueue[:0]
		vm.glQueueBytes = 0
		return true, resPackets, vm.glLastFrame, vm.glLastFrameW, vm.glLastFrameH, false
	}
	// No new frame arrived, drain any pending resource-only uploads (e.g. during level load).
	for i := range vm.glQueue {
		if (vm.glQueue[i].Flags & proto.GLSubmitResource) != 0 {
			resPackets = append(resPackets, vm.glQueue[i].Data)
		}
	}
	vm.glQueue = vm.glQueue[:0]
	vm.glQueueBytes = 0
	if vm.glLastFrameReady {
		return true, resPackets, vm.glLastFrame, vm.glLastFrameW, vm.glLastFrameH, true
	}
	return true, resPackets, nil, 0, 0, true
}

// FrameSize returns the dimensions of the current front framebuffer without exposing the mmap slice.
func (vm *TabVM) FrameSize() (w, h int, ok bool) {
	vm.mu.RLock()
	defer vm.mu.RUnlock()
	if !vm.hasFrame || vm.shm == nil || vm.frontW <= 0 || vm.frontH <= 0 {
		return 0, 0, false
	}
	return vm.frontW, vm.frontH, true
}

// WithFrontPixels runs fn with a direct zero-copy slice into the mmap'd ivshmem front buffer
// while holding the VM read lock and publishing HostBusySlot atomically so the guest's
// triple-buffer allocator never overwrites a slot mid-upload.
func (vm *TabVM) WithFrontPixels(fn func(pix []byte, w, h int)) bool {
	vm.mu.RLock()
	defer vm.mu.RUnlock()
	if !vm.hasFrame || vm.shm == nil || vm.frontW <= 0 || vm.frontH <= 0 ||
		vm.frontW > proto.MaxWidth || vm.frontH > proto.MaxHeight {
		return false
	}
	off, err := proto.SHMSlotOffset(vm.frontBuf)
	if err != nil {
		return false
	}
	need64 := uint64(vm.frontW) * uint64(vm.frontH) * 4
	if need64 == 0 || need64 > proto.SHMSlotSize {
		return false
	}
	need := int(need64)
	if off < 0 || off+need > len(vm.shm) {
		return false
	}
	busyPtr := (*uint32)(unsafe.Pointer(&vm.shm[proto.SHMHostBusyOff]))
	atomic.StoreUint32(busyPtr, vm.frontBuf)
	defer atomic.StoreUint32(busyPtr, proto.SHMNoBusySlot)
	fn(vm.shm[off:off+need], vm.frontW, vm.frontH)
	return true
}

// SavePNG dumps the current zero-copy ivshmem front buffer to a PNG file safely under vm.mu.RLock.
func (vm *TabVM) SavePNG(path string) error {
	var img *image.RGBA
	ok := vm.WithFrontPixels(func(pix []byte, w, h int) {
		img = &image.RGBA{
			Pix:    append([]byte(nil), pix...),
			Stride: w * 4,
			Rect:   image.Rect(0, 0, w, h),
		}
	})
	if !ok || img == nil {
		return errors.New("no frame rendered yet")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func (vm *TabVM) Close() {
	if !vm.closed.CompareAndSwap(false, true) {
		return
	}
	if vm.cancel != nil {
		vm.cancel()
	}
	close(vm.doneCh)

	vm.connMu.Lock()
	if vm.conn != nil {
		_ = vm.conn.SetWriteDeadline(time.Now().Add(30 * time.Millisecond))
		_ = proto.WriteFrame(vm.conn, proto.MsgShutdown, nil)
		_ = vm.conn.Close()
		vm.conn = nil
	}
	vm.connMu.Unlock()

	if vm.listener != nil {
		_ = vm.listener.Close()
	}
	if vm.cmd != nil && vm.cmd.Process != nil {
		_ = vm.cmd.Process.Kill()
		if vm.waitDone != nil {
			select {
			case <-vm.waitDone:
			case <-time.After(500 * time.Millisecond):
			}
		}
	}

	vm.mu.Lock()
	if vm.shm != nil {
		_ = hostMunmapSHM(vm.shm)
		vm.shm = nil
	}
	if vm.shmFile != nil {
		_ = vm.shmFile.Close()
		vm.shmFile = nil
	}
	vm.mu.Unlock()

	if vm.shmPath != "" {
		_ = os.Remove(vm.shmPath)
	}
	if vm.sockPath != "" {
		_ = os.Remove(vm.sockPath)
	}
}
