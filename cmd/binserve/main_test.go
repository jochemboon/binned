package main

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeELFStub(machine uint16, osABI byte, marker byte) []byte {
	b := make([]byte, 128)
	copy(b[0:4], []byte{0x7f, 'E', 'L', 'F'})
	b[4] = 2 // ELFCLASS64
	b[5] = 1 // ELFDATA2LSB
	b[6] = 1 // EV_CURRENT
	b[7] = osABI
	binary.LittleEndian.PutUint16(b[16:18], 2) // ET_EXEC
	binary.LittleEndian.PutUint16(b[18:20], machine)
	b[64] = marker
	return b
}

func TestBinserveMultiArchAndOSNegotiation(t *testing.T) {
	dir := t.TempDir()

	writeELF := func(rel string, data []byte) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Legacy flat linux/x86_64
	writeELF("home.elf", makeELFStub(62, 0, 'X'))
	// Structured linux/aarch64
	writeELF("linux/aarch64/home.elf", makeELFStub(183, 0, 'A'))
	// Structured linux/riscv64
	writeELF("linux/riscv64/home.elf", makeELFStub(243, 0, 'R'))
	// Structured freebsd/x86_64
	writeELF("freebsd/x86_64/home.elf", makeELFStub(62, 9, 'F'))
	// Structured unikernel/aarch64 (EI_OSABI=0 refined by directory os)
	writeELF("unikernel/aarch64/home.elf", makeELFStub(183, 0, 'U'))

	store := newAppStore(dir)
	mux := newServerMux(store, map[string]string{"/": "home"})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// 1. Accept prefers linux/aarch64
	req, _ := http.NewRequest("GET", srv.URL+"/", nil)
	req.Header.Set("Accept", "application/x-binbrowse-elf; os=linux; arch=aarch64, application/x-binbrowse-elf; os=linux; arch=x86_64; q=0.7")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if resp.Header.Get("X-BinBrowse-OS") != "linux" || resp.Header.Get("X-BinBrowse-Arch") != "aarch64" {
		t.Fatalf("got %s/%s, want linux/aarch64", resp.Header.Get("X-BinBrowse-OS"), resp.Header.Get("X-BinBrowse-Arch"))
	}
	if !strings.Contains(resp.Header.Get("Vary"), "Accept") {
		t.Fatalf("expected Vary header to include Accept, got %q", resp.Header.Get("Vary"))
	}

	// 2. Request freebsd/x86_64 via Accept
	req2, _ := http.NewRequest("GET", srv.URL+"/", nil)
	req2.Header.Set("Accept", "application/x-binbrowse-elf; os=freebsd; arch=x86_64")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || resp2.Header.Get("X-BinBrowse-Target") != "freebsd/x86_64" {
		t.Fatalf("got status=%d target=%q, want 200 freebsd/x86_64", resp2.StatusCode, resp2.Header.Get("X-BinBrowse-Target"))
	}

	// 3. Request unikernel/aarch64 via query override
	resp3, err := http.Get(srv.URL + "/?os=unikernel&arch=arm64")
	if err != nil {
		t.Fatal(err)
	}
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusOK || resp3.Header.Get("X-BinBrowse-Target") != "unikernel/aarch64" {
		t.Fatalf("got status=%d target=%q, want 200 unikernel/aarch64", resp3.StatusCode, resp3.Header.Get("X-BinBrowse-Target"))
	}

	// 4. Request unavailable ppc64le -> 406 Not Acceptable with X-BinBrowse-Available
	req4, _ := http.NewRequest("GET", srv.URL+"/", nil)
	req4.Header.Set("Accept", "application/x-binbrowse-elf; os=linux; arch=ppc64le")
	resp4, err := http.DefaultClient.Do(req4)
	if err != nil {
		t.Fatal(err)
	}
	resp4.Body.Close()
	if resp4.StatusCode != http.StatusNotAcceptable {
		t.Fatalf("expected 406 for unavailable ppc64le, got %d", resp4.StatusCode)
	}
	if !strings.Contains(resp4.Header.Get("X-BinBrowse-Available"), "linux/aarch64") {
		t.Fatalf("expected X-BinBrowse-Available to list variants, got %q", resp4.Header.Get("X-BinBrowse-Available"))
	}

	// 5. /api/targets lists all discovered variants
	resp5, err := http.Get(srv.URL + "/api/targets")
	if err != nil {
		t.Fatal(err)
	}
	defer resp5.Body.Close()
	var targetsMap map[string][]string
	if err := json.NewDecoder(resp5.Body).Decode(&targetsMap); err != nil {
		t.Fatal(err)
	}
	if len(targetsMap["/"]) != 5 {
		t.Fatalf("expected 5 targets for /, got %v", targetsMap["/"])
	}
}
