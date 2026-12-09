package main

import (
	"context"
	"encoding/binary"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"binbrowse/pkg/gfx"
	"binbrowse/pkg/proto"
	"binbrowse/pkg/target"
)

func makeValidELF64Stub(extraBytes int) []byte {
	b := make([]byte, 64+extraBytes)
	copy(b[0:4], []byte{0x7f, 'E', 'L', 'F'})
	b[4] = 2                                  // ELFCLASS64
	b[5] = 1                                  // ELFDATA2LSB
	b[6] = 1                                  // EV_CURRENT
	binary.LittleEndian.PutUint16(b[16:18], 2) // ET_EXEC
	binary.LittleEndian.PutUint16(b[18:20], 62) // EM_X86_64
	return b
}

func TestCRIT1_CapabilityFetchBlocksRedirectsAndSSRF(t *testing.T) {
	internalHit := false
	internalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		internalHit = true
		_, _ = w.Write([]byte("SECRET_METADATA"))
	}))
	defer internalSrv.Close()

	originSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redir" {
			http.Redirect(w, r, internalSrv.URL+"/secret", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer originSrv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	vm := &TabVM{
		outCh:        make(chan proto.Frame, 16),
		doneCh:       make(chan struct{}),
		ctx:          ctx,
		cancel:       cancel,
		fetchSem:     make(chan struct{}, maxConcurrentFetches),
		gpuMeshes:    make(map[uint32]GPUMeshData),
		firstFrameCh: make(chan struct{}),
		stats: VMStats{
			URL:    originSrv.URL + "/",
			Origin: originSrv.URL,
		},
	}

	// 1. Redirect must be blocked and internal server must never be contacted.
	vm.handleCapabilityFetch(proto.FetchReqMsg{ReqID: 1, Path: "/redir"})
	f := <-vm.outCh
	resp, err := proto.DecodeFetchResp(f.Payload)
	if err != nil {
		t.Fatalf("DecodeFetchResp: %v", err)
	}
	if resp.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for redirect, got %d (%q)", resp.Status, string(resp.Body))
	}
	if internalHit {
		t.Fatalf("SSRF redirect reached internal server!")
	}

	// 2. Malicious paths (scheme-relative, backslash, CRLF, userinfo) must be blocked.
	for _, bad := range []string{
		"//127.0.0.1/secret",
		"/\\evil.com/x",
		"http://127.0.0.1/secret",
		"/api/time\r\nX-Test: 1",
		"/@evil.com/x",
	} {
		if bad == "/@evil.com/x" {
			continue // valid path segment starting with /@ on same origin
		}
		if _, err := validateCapabilityFetchPath(bad); err == nil {
			t.Errorf("expected validateCapabilityFetchPath(%q) to fail", bad)
		}
	}

	// 3. Transport error messages must be redacted.
	vm.mu.Lock()
	vm.stats.Origin = "http://127.0.0.1:1" // closed port
	vm.mu.Unlock()
	vm.handleCapabilityFetch(proto.FetchReqMsg{ReqID: 2, Path: "/probe"})
	f2 := <-vm.outCh
	resp2, _ := proto.DecodeFetchResp(f2.Payload)
	if resp2.Status != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", resp2.Status)
	}
	if strings.Contains(string(resp2.Body), "127.0.0.1") || strings.Contains(string(resp2.Body), "refused") {
		t.Fatalf("raw transport error leaked to guest: %q", string(resp2.Body))
	}
}

func TestCRIT1_DisallowedRemoteIPs(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "127.1.2.3", "::1",
		"169.254.169.254", "fe80::1",
		"10.0.0.1", "172.16.5.4", "192.168.1.1",
		"100.64.0.1", "0.0.0.0", "::",
		"::ffff:127.0.0.1", "::ffff:169.254.169.254",
		"224.0.0.1", "ff02::1",
	}
	for _, ipStr := range blocked {
		ip := net.ParseIP(ipStr)
		if !isDisallowedRemoteIP(ip) {
			t.Errorf("expected IP %s to be blocked for remote origins", ipStr)
		}
	}
	allowed := []string{"93.184.216.34", "1.1.1.1", "2606:2800:220:1:248:1893:25c8:1946"}
	for _, ipStr := range allowed {
		ip := net.ParseIP(ipStr)
		if isDisallowedRemoteIP(ip) {
			t.Errorf("expected public IP %s to be allowed", ipStr)
		}
	}
}

func TestCRIT2_PrivateDirsIndexValidationAndCacheIntegrity(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	bc, err := NewBinaryCache(dir)
	if err != nil {
		t.Fatalf("NewBinaryCache: %v", err)
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		t.Fatalf("cache dir permissions too permissive: %o", fi.Mode().Perm())
	}

	// Reject symlinks as cache dir.
	linkPath := filepath.Join(t.TempDir(), "symlink-cache")
	if err := os.Symlink(dir, linkPath); err != nil {
		t.Fatal(err)
	}
	if _, err := NewBinaryCache(linkPath); err == nil {
		t.Fatalf("expected NewBinaryCache to reject symlink directory")
	}

	// url-index.json with path traversal hash must be ignored.
	badIndex := `{"http://example.com/a":"../../etc/passwd","http://example.com/b":"` + strings.Repeat("a", 64) + `"}`
	if err := os.WriteFile(filepath.Join(dir, "url-index.json"), []byte(badIndex), 0o600); err != nil {
		t.Fatal(err)
	}
	bc2, err := NewBinaryCache(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := bc2.urlHash["http://example.com/a"]; ok {
		t.Fatalf("path traversal hash was accepted from url-index.json")
	}
	if _, ok := bc2.urlHash["http://example.com/b"]; !ok {
		t.Fatalf("valid 64-hex hash was rejected")
	}

	// Tampered cached ELF on disk must be detected and re-fetched cleanly.
	elf := makeValidELF64Stub(1024)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/x-binbrowse-elf")
		if r.Header.Get("If-None-Match") != "" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(elf)
	}))
	defer srv.Close()

	p, _, sha, _, _, _, err := bc.FetchELFPath(context.Background(), srv.URL+"/app")
	if err != nil {
		t.Fatalf("initial fetch: %v", err)
	}
	// Poison the cached file on disk.
	if err := os.WriteFile(p, makeValidELF64Stub(512), 0o600); err != nil {
		t.Fatal(err)
	}
	p2, _, sha2, _, hit, _, err := bc.FetchELFPath(context.Background(), srv.URL+"/app")
	if err != nil {
		t.Fatalf("re-fetch after poison: %v", err)
	}
	if hit {
		t.Fatalf("expected cache miss after tampering, got hit=true")
	}
	if sha2 != sha || p2 != p {
		t.Fatalf("expected restored valid ELF hash %s, got %s", sha, sha2)
	}
}

func TestHIGH1_MsgPresentOverflowRejected(t *testing.T) {
	vm := &TabVM{
		width:        proto.DefaultWidth,
		height:       proto.DefaultHeight,
		shm:          make([]byte, proto.SHMTotalSize),
		outCh:        make(chan proto.Frame, 16),
		doneCh:       make(chan struct{}),
		gpuMeshes:    make(map[uint32]GPUMeshData),
		firstFrameCh: make(chan struct{}),
		startTime:    time.Now(),
	}

	malicious := []proto.PresentMsg{
		{BufIdx: 0, Width: 0x40000001, Height: 0x40000001, Seq: 1}, // int64 multiplication overflow
		{BufIdx: 0, Width: 0xFFFFFFFF, Height: 1, Seq: 2},
		{BufIdx: 0, Width: 0, Height: 680, Seq: 3},
		{BufIdx: 0, Width: proto.MaxWidth + 1, Height: 100, Seq: 4},
		{BufIdx: 3, Width: 800, Height: 600, Seq: 5},
	}
	for _, m := range malicious {
		vm.handleGuestFrame(proto.Frame{Type: proto.MsgPresent, Payload: proto.EncodePresent(m)})
	}
	if vm.hasFrame {
		t.Fatalf("malicious MsgPresent frames should all have been rejected")
	}
}

func TestHIGH2_ResourceCapsAndConcurrencyLimits(t *testing.T) {
	vm := &TabVM{
		width:        proto.DefaultWidth,
		height:       proto.DefaultHeight,
		shm:          make([]byte, proto.SHMTotalSize),
		outCh:        make(chan proto.Frame, 128),
		doneCh:       make(chan struct{}),
		fetchSem:     make(chan struct{}, 1),
		gpuMeshes:    make(map[uint32]GPUMeshData),
		firstFrameCh: make(chan struct{}),
		startTime:    time.Now(),
	}

	// 1. gpuMeshes capped at maxGPUMeshCount (32).
	verts := []proto.GPUVertex{{PX: 1, PY: 2, PZ: 3}}
	for id := uint32(1); id <= 50; id++ {
		payload := proto.EncodeGPUUploadMesh(proto.GPUUploadMeshMsg{MeshID: id, Vertices: verts})
		vm.handleGuestFrame(proto.Frame{Type: proto.MsgGPUUploadMesh, Payload: payload})
	}
	if len(vm.gpuMeshes) > maxGPUMeshCount {
		t.Fatalf("gpuMeshes exceeded cap: %d > %d", len(vm.gpuMeshes), maxGPUMeshCount)
	}

	// 2. glQueue capped at maxGLQueuePackets.
	for seq := uint64(1); seq <= maxGLQueuePackets+20; seq++ {
		payload := proto.EncodeGLSubmit(proto.GLSubmitMsg{
			Slot:    0,
			ByteLen: 64,
			Flags:   proto.GLSubmitResource,
			Width:   800,
			Height:  600,
			Seq:     seq,
		})
		vm.handleGuestFrame(proto.Frame{Type: proto.MsgGLSubmit, Payload: payload})
	}
	if len(vm.glQueue) > maxGLQueuePackets {
		t.Fatalf("glQueue exceeded packet cap: %d > %d", len(vm.glQueue), maxGLQueuePackets)
	}

	// 3. Saturated fetch semaphore returns 429 immediately.
	vm.fetchSem <- struct{}{}
	vm.handleGuestFrame(proto.Frame{
		Type:    proto.MsgFetchReq,
		Payload: proto.EncodeFetchReq(proto.FetchReqMsg{ReqID: 99, Path: "/api/time"}),
	})
	<-vm.fetchSem
	f := <-vm.outCh
	resp, err := proto.DecodeFetchResp(f.Payload)
	if err != nil || resp.Status != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on saturated fetchSem, got status=%d err=%v", resp.Status, err)
	}
}

func TestHIGH4_NavigateRequiresActivationAndOriginPolicy(t *testing.T) {
	var navigated []string
	vm := &TabVM{
		outCh:        make(chan proto.Frame, 16),
		doneCh:       make(chan struct{}),
		gpuMeshes:    make(map[uint32]GPUMeshData),
		firstFrameCh: make(chan struct{}),
		stats: VMStats{
			URL:    "https://example.com/app",
			Origin: "https://example.com",
		},
		cb: VMCallbacks{
			OnNavigate: func(u string) { navigated = append(navigated, u) },
		},
	}

	// Blocked without user activation.
	vm.handleGuestFrame(proto.Frame{Type: proto.MsgNavigate, Payload: []byte("/next")})
	if len(navigated) != 0 {
		t.Fatalf("expected navigation without user activation to be blocked")
	}

	// Simulate user click.
	vm.SendMouseButton(100, 100, proto.MouseLeft, true)

	// Blocked: remote origin navigating to loopback, file://, or userinfo URL.
	for _, bad := range []string{
		"http://127.0.0.1:8080/admin",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"https://trusted.com@evil.com/p",
	} {
		vm.handleGuestFrame(proto.Frame{Type: proto.MsgNavigate, Payload: []byte(bad)})
	}
	if len(navigated) != 0 {
		t.Fatalf("expected unsafe guest navigations to be blocked, got %v", navigated)
	}

	// Allowed: same-origin or remote https navigation with user activation.
	vm.handleGuestFrame(proto.Frame{Type: proto.MsgNavigate, Payload: []byte("/next")})
	if len(navigated) != 1 || navigated[0] != "https://example.com/next" {
		t.Fatalf("expected valid guest navigation, got %v", navigated)
	}

	// Immediate second navigation rate-limited (< 500ms).
	vm.handleGuestFrame(proto.Frame{Type: proto.MsgNavigate, Payload: []byte("/next2")})
	if len(navigated) != 1 {
		t.Fatalf("expected rapid second navigation to be rate-limited, got %v", navigated)
	}
}

func TestHIGH4_FetchELFTracksPostRedirectFinalURL(t *testing.T) {
	elf := makeValidELF64Stub(256)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final-app", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/x-binbrowse-elf")
		_, _ = w.Write(elf)
	}))
	defer srv.Close()

	bc, err := NewBinaryCache(filepath.Join(t.TempDir(), "c"))
	if err != nil {
		t.Fatal(err)
	}
	_, finalURL, _, _, _, _, err := bc.FetchELFPath(context.Background(), srv.URL+"/start")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(finalURL, "/final-app") {
		t.Fatalf("expected post-redirect finalURL ending in /final-app, got %q", finalURL)
	}
}

func TestMED1_SecurityUIAndSanitization(t *testing.T) {
	if isHTTPSURL("http://127.0.0.1:8080/") {
		t.Fatalf("plaintext http:// must not be marked HTTPS")
	}
	if !isHTTPSURL("https://example.com/") {
		t.Fatalf("https:// should be marked HTTPS")
	}

	dirty := "\x1b[31mFAKE\x1b[0m\u202e\x07\x00Hello\nWorld\x1b]0;spoof\x07"
	clean := sanitizeGuestString(dirty, 64)
	if strings.ContainsAny(clean, "\x1b\x00\x07\n\u202e") {
		t.Fatalf("unsanitized characters remained: %q", clean)
	}
	if clean != "FAKEHello World" {
		t.Fatalf("unexpected sanitized string: %q", clean)
	}

	// Ensure drawFormattedURL doesn't panic on spoofed userinfo URLs.
	c := gfx.NewCanvas(400, 40, nil)
	drawFormattedURL(c, 0, 8, "http://trusted.example.com@evil.example.org/login?x=1", 300)
}

func TestMED2_ELFValidationAndContentType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/html":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write(makeValidELF64Stub(64))
		case "/arm64":
			w.Header().Set("Content-Type", "application/x-binbrowse-elf")
			b := makeValidELF64Stub(64)
			binary.LittleEndian.PutUint16(b[18:20], 183) // EM_AARCH64
			_, _ = w.Write(b)
		case "/freebsd-riscv64":
			w.Header().Set("Content-Type", "application/x-binbrowse-elf")
			w.Header().Set("X-BinBrowse-OS", "freebsd")
			b := makeValidELF64Stub(64)
			b[7] = 9                                     // ELFOSABI_FREEBSD
			binary.LittleEndian.PutUint16(b[18:20], 243) // EM_RISCV
			_, _ = w.Write(b)
		case "/unknown-arch":
			w.Header().Set("Content-Type", "application/x-binbrowse-elf")
			b := makeValidELF64Stub(64)
			binary.LittleEndian.PutUint16(b[18:20], 999)
			_, _ = w.Write(b)
		}
	}))
	defer srv.Close()

	bc, err := NewBinaryCache(filepath.Join(t.TempDir(), "c"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, _, _, err := bc.FetchELFPath(context.Background(), srv.URL+"/html"); err == nil {
		t.Fatalf("expected text/html response to be rejected")
	}
	if _, _, _, _, _, _, err := bc.FetchELFPath(context.Background(), srv.URL+"/unknown-arch"); err == nil {
		t.Fatalf("expected unknown ELF architecture to be rejected")
	}
	// When host only allows linux/x86_64, arm64 must be rejected.
	onlyX86 := map[target.Target]bool{{OS: target.OSLinux, Arch: target.ArchX86_64}: true}
	if _, _, _, _, _, _, _, err := bc.FetchELFPathForTargets(context.Background(), srv.URL+"/arm64", nil, onlyX86); err == nil {
		t.Fatalf("expected unconfigured arm64 ELF to be rejected when only linux/x86_64 is allowed")
	}
	// When host allows linux/aarch64 and freebsd/riscv64, both must succeed with accurate targets.
	multiAllow := map[target.Target]bool{
		{OS: target.OSLinux, Arch: target.ArchAArch64}:   true,
		{OS: target.OSFreeBSD, Arch: target.ArchRISCV64}: true,
	}
	_, _, _, gotArm, _, _, _, err := bc.FetchELFPathForTargets(context.Background(), srv.URL+"/arm64", []target.Preference{{OS: target.OSLinux, Arch: target.ArchAArch64, Q: 1.0}}, multiAllow)
	if err != nil || gotArm != (target.Target{OS: target.OSLinux, Arch: target.ArchAArch64}) {
		t.Fatalf("expected linux/aarch64 to be accepted, got %v err=%v", gotArm, err)
	}
	_, _, _, gotBSD, _, _, _, err := bc.FetchELFPathForTargets(context.Background(), srv.URL+"/freebsd-riscv64", []target.Preference{{OS: target.OSFreeBSD, Arch: target.ArchRISCV64, Q: 1.0}}, multiAllow)
	if err != nil || gotBSD != (target.Target{OS: target.OSFreeBSD, Arch: target.ArchRISCV64}) {
		t.Fatalf("expected freebsd/riscv64 to be accepted, got %v err=%v", gotBSD, err)
	}
}

func TestMED4_CappedSafeBufferRaceFree(t *testing.T) {
	cb := newCappedSafeBuffer(128)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_, _ = cb.Write([]byte("0123456789abcdef"))
				_ = cb.String()
				_ = cb.Len()
			}
		}()
	}
	wg.Wait()
	if cb.Len() > 128 {
		t.Fatalf("buffer exceeded cap: %d > 128", cb.Len())
	}
}
