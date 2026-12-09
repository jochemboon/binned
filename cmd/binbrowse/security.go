package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"binbrowse/pkg/proto"
)

const (
	maxELFBytes          = 128 * 1024 * 1024 // 128 MiB hard ELF limit
	maxDiskCacheBytes    = 512 * 1024 * 1024 // 512 MiB LRU disk cache quota
	maxCapFetchPathBytes = 2048
	maxCapFetchBodyBytes = 512 * 1024
	maxConcurrentFetches = 4
	maxTitleBytes        = 256
	maxLogBytes          = 1024
	maxGPUMeshCount      = 32
	maxGPUMeshTotalBytes = 64 * 1024 * 1024
	maxGLQueuePackets    = 64
	maxGLQueueBytes      = 64 * 1024 * 1024
	maxStderrCapBytes    = 64 * 1024
)

var (
	runtimeDirMu   sync.Mutex
	runtimeDirPath string

	remoteCapClient *http.Client
	localCapClient  *http.Client
	capClientOnce   sync.Once
)

// defaultCacheDir returns a user-private cache directory (~/.cache/binned) rather than world-writable /tmp.
func defaultCacheDir() string {
	if base, err := os.UserCacheDir(); err == nil && base != "" {
		return filepath.Join(base, "binned")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("binned-cache-%d", os.Getuid()))
}

// ensurePrivateDir creates dir with 0700 and verifies it is not a symlink, is owned by the current UID,
// and has no group/world permission bits set.
func ensurePrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("security: refusing symlink directory %s", dir)
	}
	if !fi.IsDir() {
		return fmt.Errorf("security: %s is not a directory", dir)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("security: unable to inspect ownership of %s", dir)
	}
	if int(st.Uid) != os.Getuid() {
		return fmt.Errorf("security: directory %s owned by uid %d, expected %d", dir, st.Uid, os.Getuid())
	}
	if fi.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("security: chmod 0700 %s: %w", dir, err)
		}
	}
	return nil
}

// getRuntimeDir returns a per-process private 0700 directory for Unix control and QMP sockets.
func getRuntimeDir() (string, error) {
	runtimeDirMu.Lock()
	defer runtimeDirMu.Unlock()
	if runtimeDirPath != "" {
		if fi, err := os.Lstat(runtimeDirPath); err == nil && fi.IsDir() && fi.Mode().Perm()&0o077 == 0 {
			return runtimeDirPath, nil
		}
	}
	base := ""
	if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
		if fi, err := os.Lstat(xdg); err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
			if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) == os.Getuid() {
				base = xdg
			}
		}
	}
	dir, err := os.MkdirTemp(base, "binned-run-*")
	if err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	runtimeDirPath = dir
	return dir, nil
}

// cleanupRuntimeDir removes the per-process private runtime directory on shutdown.
func cleanupRuntimeDir() {
	runtimeDirMu.Lock()
	dir := runtimeDirPath
	runtimeDirPath = ""
	runtimeDirMu.Unlock()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// listenPrivateUnix binds a Unix socket with a random name inside the private 0700 runtime directory
// and sets explicit 0600 permissions on the socket inode.
func listenPrivateUnix(prefix string) (net.Listener, string, error) {
	dir, err := getRuntimeDir()
	if err != nil {
		return nil, "", fmt.Errorf("runtime dir: %w", err)
	}
	rnd, err := randomHex(12)
	if err != nil {
		return nil, "", err
	}
	sockPath := filepath.Join(dir, fmt.Sprintf("%s-%s.sock", prefix, rnd))
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, "", err
	}
	if err := os.Chmod(sockPath, 0o600); err != nil {
		_ = ln.Close()
		_ = os.Remove(sockPath)
		return nil, "", err
	}
	return ln, sockPath, nil
}

// allocatePrivateSocketPath returns a fresh random path inside the private 0700 runtime directory
// (used for QEMU QMP sockets where QEMU itself calls bind()).
func allocatePrivateSocketPath(prefix string) (string, error) {
	dir, err := getRuntimeDir()
	if err != nil {
		return "", fmt.Errorf("runtime dir: %w", err)
	}
	rnd, err := randomHex(12)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, fmt.Sprintf("%s-%s.sock", prefix, rnd)), nil
}

// createExclusiveSHM creates an O_EXCL 0600 shared-memory backing file with a cryptographic random name
// in /dev/shm (falling back to the private runtime dir), truncates it, and mmaps it.
func createExclusiveSHM() (*os.File, string, []byte, error) {
	rnd, err := randomHex(16)
	if err != nil {
		return nil, "", nil, err
	}
	shmPath := filepath.Join("/dev/shm", fmt.Sprintf("binned-%s.shm", rnd))
	shmFile, err := os.OpenFile(shmPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		rdir, derr := getRuntimeDir()
		if derr != nil {
			return nil, "", nil, fmt.Errorf("create shm: %w", err)
		}
		shmPath = filepath.Join(rdir, fmt.Sprintf("binned-%s.shm", rnd))
		shmFile, err = os.OpenFile(shmPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if err != nil {
			return nil, "", nil, fmt.Errorf("create shm: %w", err)
		}
	}
	if err := shmFile.Truncate(proto.SHMTotalSize); err != nil {
		shmFile.Close()
		_ = os.Remove(shmPath)
		return nil, "", nil, err
	}
	shm, err := syscall.Mmap(int(shmFile.Fd()), 0, proto.SHMTotalSize, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		shmFile.Close()
		_ = os.Remove(shmPath)
		return nil, "", nil, fmt.Errorf("mmap host shm: %w", err)
	}
	atomic.StoreUint32((*uint32)(unsafe.Pointer(&shm[proto.SHMHostBusyOff])), proto.SHMNoBusySlot)
	atomic.StoreUint64((*uint64)(unsafe.Pointer(&shm[proto.SHMGLConsumedSeqOff])), 0)
	return shmFile, shmPath, shm, nil
}

func isValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func hashFileSHA256(filePath string) (string, int64, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func verifyFileSHA256(filePath, expectedHex string) (int64, error) {
	if !isValidSHA256Hex(expectedHex) {
		return 0, errors.New("invalid expected sha256")
	}
	got, n, err := hashFileSHA256(filePath)
	if err != nil {
		return 0, err
	}
	if got != expectedHex {
		return 0, fmt.Errorf("sha256 mismatch for %s", filepath.Base(filePath))
	}
	return n, nil
}

func atomicWriteFile(dst string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// validateELF64Header verifies the 64-byte ELF header is a little-endian 64-bit x86_64 executable or PIE.
func validateELF64Header(hdr []byte) error {
	if len(hdr) < 64 {
		return errors.New("truncated ELF64 header")
	}
	if !bytes.Equal(hdr[0:4], []byte{0x7f, 'E', 'L', 'F'}) {
		return errors.New("server response is not a valid ELF binary")
	}
	if hdr[4] != 2 { // ELFCLASS64
		return errors.New("unsupported ELF class (expected 64-bit ELF64)")
	}
	if hdr[5] != 1 { // ELFDATA2LSB
		return errors.New("unsupported ELF endianness (expected little-endian)")
	}
	eType := binary.LittleEndian.Uint16(hdr[16:18])
	if eType != 2 && eType != 3 { // ET_EXEC or ET_DYN
		return fmt.Errorf("unsupported ELF type %d (expected executable)", eType)
	}
	eMachine := binary.LittleEndian.Uint16(hdr[18:20])
	if eMachine != 62 { // EM_X86_64
		return fmt.Errorf("unsupported ELF architecture %d (expected x86_64)", eMachine)
	}
	return nil
}

// --- SSRF / Same-Origin / IP Policy (CRIT-1, HIGH-4) ---

var cgnatNet = &net.IPNet{
	IP:   net.IPv4(100, 64, 0, 0),
	Mask: net.CIDRMask(10, 32),
}

// isDisallowedRemoteIP returns true for loopback, link-local, RFC1918 private, multicast,
// unspecified, and CGNAT addresses that remote origins must never reach.
func isDisallowedRemoteIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
		if cgnatNet.Contains(ip) {
			return true
		}
		// 0.0.0.0/8 ("this host")
		if ip[0] == 0 {
			return true
		}
	}
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified()
}

// isHostLocal returns true if host (without port) is localhost or a loopback/private/link-local IP.
func isHostLocal(host string) bool {
	h := strings.TrimSpace(strings.ToLower(host))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || h == "localhost." {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return isDisallowedRemoteIP(ip)
	}
	return false
}

func isOriginLocal(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return isHostLocal(u.Hostname())
}

func newSafeDialer(allowLocal bool) *net.Dialer {
	return &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(network, address string, c syscall.RawConn) error {
			if allowLocal {
				return nil
			}
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return errors.New("blocked dial address")
			}
			ip := net.ParseIP(host)
			if isDisallowedRemoteIP(ip) {
				return errors.New("blocked connection to private/local IP")
			}
			return nil
		},
	}
}

func initCapClients() {
	capClientOnce.Do(func() {
		noRedirect := func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
		remoteCapClient = &http.Client{
			Timeout:       5 * time.Second,
			CheckRedirect: noRedirect,
			Transport: &http.Transport{
				DialContext:         newSafeDialer(false).DialContext,
				MaxIdleConns:        16,
				MaxIdleConnsPerHost: 4,
				IdleConnTimeout:     60 * time.Second,
			},
		}
		localCapClient = &http.Client{
			Timeout:       5 * time.Second,
			CheckRedirect: noRedirect,
			Transport: &http.Transport{
				DialContext:         newSafeDialer(true).DialContext,
				MaxIdleConns:        16,
				MaxIdleConnsPerHost: 4,
				IdleConnTimeout:     60 * time.Second,
			},
		}
	})
}

func getCapabilityHTTPClient(origin string) *http.Client {
	initCapClients()
	if isOriginLocal(origin) {
		return localCapClient
	}
	return remoteCapClient
}

// validateCapabilityFetchPath strictly validates and normalizes a same-origin relative path.
func validateCapabilityFetchPath(rawPath string) (string, error) {
	if rawPath == "" || len(rawPath) > maxCapFetchPathBytes {
		return "", errors.New("invalid path length")
	}
	if !strings.HasPrefix(rawPath, "/") || strings.HasPrefix(rawPath, "//") {
		return "", errors.New("same-origin policy: only relative /paths allowed")
	}
	if strings.ContainsAny(rawPath, "\\\r\n\x00") {
		return "", errors.New("invalid characters in path")
	}
	for i := 0; i < len(rawPath); i++ {
		if rawPath[i] < 0x20 || rawPath[i] == 0x7f {
			return "", errors.New("control characters not allowed in path")
		}
	}
	u, err := url.Parse(rawPath)
	if err != nil {
		return "", errors.New("malformed path")
	}
	if u.Scheme != "" || u.Host != "" || u.Opaque != "" || u.User != nil {
		return "", errors.New("same-origin policy: embedded scheme/host/userinfo forbidden")
	}
	cleaned := path.Clean(u.Path)
	if !strings.HasPrefix(cleaned, "/") {
		cleaned = "/" + cleaned
	}
	if strings.HasSuffix(u.Path, "/") && cleaned != "/" {
		cleaned += "/"
	}
	if u.RawQuery != "" {
		return cleaned + "?" + u.RawQuery, nil
	}
	return cleaned, nil
}

// validateNavigationURL validates a URL for navigation. If fromOrigin is non-empty (guest-initiated),
// it rejects non-http/https schemes, rejects embedded userinfo, and prevents remote origins from
// navigating to local/private IP addresses.
func validateNavigationURL(rawURL, fromOrigin string) (string, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || len(rawURL) > 4096 {
		return "", errors.New("invalid navigation URL")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", errors.New("malformed URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("disallowed URL scheme %q", u.Scheme)
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", errors.New("missing URL host")
	}
	if fromOrigin != "" {
		if u.User != nil {
			return "", errors.New("userinfo not allowed in guest navigation URL")
		}
		if !isOriginLocal(fromOrigin) && isHostLocal(u.Hostname()) {
			return "", errors.New("remote origin cannot navigate to local/private address")
		}
	}
	u.Scheme = scheme
	return u.String(), nil
}

// --- Guest String Sanitization (MED-1) ---

// sanitizeGuestString strips ANSI escape sequences, control characters, and Unicode BiDi override
// characters from untrusted guest strings (titles, logs, window titles) and caps rune length.
func sanitizeGuestString(s string, maxRunes int) string {
	if s == "" || maxRunes <= 0 {
		return ""
	}
	// Zero-allocation fast path for clean printable ASCII without leading/trailing whitespace.
	if len(s) <= maxRunes && s[0] > ' ' && s[len(s)-1] > ' ' {
		clean := true
		for i := 0; i < len(s); i++ {
			c := s[i]
			if c < 0x20 || c >= 0x7f {
				clean = false
				break
			}
		}
		if clean {
			return s
		}
	}
	var b strings.Builder
	if len(s) < maxRunes*4 {
		b.Grow(len(s))
	} else {
		b.Grow(maxRunes)
	}
	n := len(s)
	runesWritten := 0
	for i := 0; i < n && runesWritten < maxRunes; {
		// Strip ANSI CSI (\x1b[...cmd) and OSC (\x1b]...BEL/ST) escape sequences.
		if s[i] == 0x1b {
			i++
			if i < n && s[i] == '[' {
				i++
				for i < n && !(s[i] >= 0x40 && s[i] <= 0x7e) {
					i++
				}
				if i < n {
					i++
				}
				continue
			}
			if i < n && s[i] == ']' {
				i++
				for i < n {
					if s[i] == 0x07 {
						i++
						break
					}
					if s[i] == 0x1b && i+1 < n && s[i+1] == '\\' {
						i += 2
						break
					}
					i++
				}
				continue
			}
			continue
		}
		if s[i] < utf8.RuneSelf {
			c := s[i]
			i++
			if c == '\t' || c == '\n' || c == '\r' {
				b.WriteByte(' ')
				runesWritten++
			} else if c >= 0x20 && c < 0x7f {
				b.WriteByte(c)
				runesWritten++
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r == utf8.RuneError && size == 1 {
			continue
		}
		// Strip C1 controls and Unicode BiDi controls/overrides.
		if (r >= 0x7f && r <= 0x9f) || isBiDiControl(r) || !unicode.IsPrint(r) {
			continue
		}
		b.WriteRune(r)
		runesWritten++
	}
	return strings.TrimSpace(b.String())
}

func isBiDiControl(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || // LRE, RLE, PDF, LRO, RLO
		(r >= 0x2066 && r <= 0x2069) || // LRI, RLI, FSI, PDI
		r == 0x200E || r == 0x200F || // LRM, RLM
		r == 0x061C // ALM
}

// --- Thread-safe Capped Stderr Buffer (MED-4) ---

type cappedSafeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	cap int
}

func newCappedSafeBuffer(limit int) *cappedSafeBuffer {
	return &cappedSafeBuffer{cap: limit}
}

func (c *cappedSafeBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	rem := c.cap - c.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			c.buf.Write(p[:rem])
		} else {
			c.buf.Write(p)
		}
	}
	return len(p), nil
}

func (c *cappedSafeBuffer) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

func (c *cappedSafeBuffer) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Len()
}
