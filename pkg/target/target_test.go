package target

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func makeTestELF64(machine uint16, osABI byte) []byte {
	b := make([]byte, 64)
	copy(b[0:4], []byte{0x7f, 'E', 'L', 'F'})
	b[4] = 2 // ELFCLASS64
	b[5] = 1 // ELFDATA2LSB
	b[6] = 1 // EV_CURRENT
	b[7] = osABI
	binary.LittleEndian.PutUint16(b[16:18], 2) // ET_EXEC
	binary.LittleEndian.PutUint16(b[18:20], machine)
	return b
}

func TestParseArchAndOSAliases(t *testing.T) {
	archCases := map[string]Arch{
		"x86_64":      ArchX86_64,
		"amd64":       ArchX86_64,
		"x64":         ArchX86_64,
		"aarch64":     ArchAArch64,
		"arm64":       ArchAArch64,
		"riscv64":     ArchRISCV64,
		"ppc64le":     ArchPPC64LE,
		"loongarch64": ArchLoongArch64,
		"loong64":     ArchLoongArch64,
	}
	for in, want := range archCases {
		got, ok := ParseArch(in)
		if !ok || got != want {
			t.Errorf("ParseArch(%q) = (%q, %v), want (%q, true)", in, got, ok, want)
		}
	}
	if _, ok := ParseArch("sparc64"); ok {
		t.Errorf("expected unknown arch sparc64 to fail")
	}

	osCases := map[string]OS{
		"linux":      OSLinux,
		"freebsd":    OSFreeBSD,
		"netbsd":     OSNetBSD,
		"openbsd":    OSOpenBSD,
		"unikernel":  OSUnikernel,
		"none":       OSUnikernel,
		"baremetal":  OSUnikernel,
		"standalone": OSUnikernel,
	}
	for in, want := range osCases {
		got, ok := ParseOS(in)
		if !ok || got != want {
			t.Errorf("ParseOS(%q) = (%q, %v), want (%q, true)", in, got, ok, want)
		}
	}
}

func TestInspectELF64HeaderMultiArchAndOS(t *testing.T) {
	cases := []struct {
		name    string
		machine uint16
		osABI   byte
		wantOS  OS
		wantAr  Arch
	}{
		{"linux/x86_64", 62, 0, OSLinux, ArchX86_64},
		{"linux/aarch64", 183, 3, OSLinux, ArchAArch64},
		{"linux/riscv64", 243, 0, OSLinux, ArchRISCV64},
		{"linux/ppc64le", 21, 0, OSLinux, ArchPPC64LE},
		{"linux/loongarch64", 258, 0, OSLinux, ArchLoongArch64},
		{"freebsd/x86_64", 62, 9, OSFreeBSD, ArchX86_64},
		{"freebsd/aarch64", 183, 9, OSFreeBSD, ArchAArch64},
		{"netbsd/aarch64", 183, 2, OSNetBSD, ArchAArch64},
		{"openbsd/riscv64", 243, 12, OSOpenBSD, ArchRISCV64},
		{"unikernel/x86_64", 62, 255, OSUnikernel, ArchX86_64},
	}
	for _, tc := range cases {
		info, err := InspectELF64Header(makeTestELF64(tc.machine, tc.osABI))
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", tc.name, err)
		}
		if info.OS != tc.wantOS || info.Arch != tc.wantAr {
			t.Errorf("%s: got %s/%s, want %s/%s", tc.name, info.OS, info.Arch, tc.wantOS, tc.wantAr)
		}
	}

	// Reject big-endian, 32-bit, unknown machine, unknown OSABI.
	be := makeTestELF64(62, 0)
	be[5] = 2
	if _, err := InspectELF64Header(be); err == nil {
		t.Errorf("expected big-endian ELF to be rejected")
	}
	e32 := makeTestELF64(62, 0)
	e32[4] = 1
	if _, err := InspectELF64Header(e32); err == nil {
		t.Errorf("expected 32-bit ELF to be rejected")
	}
	if _, err := InspectELF64Header(makeTestELF64(999, 0)); err == nil {
		t.Errorf("expected unknown e_machine to be rejected")
	}
	if _, err := InspectELF64Header(makeTestELF64(62, 77)); err == nil {
		t.Errorf("expected unknown EI_OSABI to be rejected")
	}
}

func TestInspectELF64FileDetectsBSDNotes(t *testing.T) {
	// Build a minimal ELF64 with EI_OSABI=0 and a PT_NOTE containing "FreeBSD".
	buf := make([]byte, 64+56+32)
	copy(buf[:64], makeTestELF64(183, 0))
	binary.LittleEndian.PutUint64(buf[32:40], 64) // e_phoff
	binary.LittleEndian.PutUint16(buf[54:56], 56) // e_phentsize
	binary.LittleEndian.PutUint16(buf[56:58], 1)  // e_phnum

	// PT_NOTE header at offset 64
	ph := buf[64 : 64+56]
	binary.LittleEndian.PutUint32(ph[0:4], 4)      // PT_NOTE
	binary.LittleEndian.PutUint64(ph[8:16], 120)   // p_offset
	binary.LittleEndian.PutUint64(ph[32:40], 24)   // p_filesz

	// Note at offset 120: namesz=8 ("FreeBSD\0"), descsz=4, type=1
	note := buf[120:]
	binary.LittleEndian.PutUint32(note[0:4], 8)
	binary.LittleEndian.PutUint32(note[4:8], 4)
	binary.LittleEndian.PutUint32(note[8:12], 1)
	copy(note[12:20], []byte("FreeBSD\x00"))

	p := filepath.Join(t.TempDir(), "app.elf")
	if err := os.WriteFile(p, buf, 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := InspectELF64File(p)
	if err != nil {
		t.Fatalf("InspectELF64File: %v", err)
	}
	if info.OS != OSFreeBSD || info.Arch != ArchAArch64 {
		t.Fatalf("got %s/%s, want freebsd/aarch64", info.OS, info.Arch)
	}
}

func TestResolveELFTarget(t *testing.T) {
	// EI_OSABI=0 can be declared as unikernel
	info, _ := InspectELF64Header(makeTestELF64(62, 0))
	got, err := ResolveELFTarget(info, "unikernel")
	if err != nil || got != (Target{OS: OSUnikernel, Arch: ArchX86_64}) {
		t.Fatalf("expected unikernel/x86_64, got %v err=%v", got, err)
	}

	// Explicit FreeBSD EI_OSABI=9 must reject conflicting declared linux
	bsdInfo, _ := InspectELF64Header(makeTestELF64(62, 9))
	if _, err := ResolveELFTarget(bsdInfo, "linux"); err == nil {
		t.Fatalf("expected conflict between FreeBSD EI_OSABI and declared linux")
	}
}

func TestContentNegotiation(t *testing.T) {
	avail := []Target{
		{OS: OSLinux, Arch: ArchX86_64},
		{OS: OSLinux, Arch: ArchAArch64},
		{OS: OSFreeBSD, Arch: ArchAArch64},
	}

	// 1. Weighted Accept prefers aarch64 over x86_64
	accept := FormatAcceptHeader([]Preference{
		{OS: OSLinux, Arch: ArchAArch64, Q: 1.0},
		{OS: OSLinux, Arch: ArchX86_64, Q: 0.7},
	})
	prefs, explicit := ParsePreferences(accept, "", "")
	if !explicit {
		t.Fatalf("expected explicit=true for %q", accept)
	}
	chosen, ok := SelectBest(prefs, explicit, avail)
	if !ok || chosen != (Target{OS: OSLinux, Arch: ArchAArch64}) {
		t.Fatalf("expected linux/aarch64, got %v (ok=%v)", chosen, ok)
	}

	// 2. Fallback to second preference when first is absent
	prefs2, exp2 := ParsePreferences("application/x-binbrowse-elf; os=linux; arch=riscv64; q=1.0, application/x-binbrowse-elf; os=freebsd; arch=aarch64; q=0.8", "", "")
	chosen2, ok2 := SelectBest(prefs2, exp2, avail)
	if !ok2 || chosen2 != (Target{OS: OSFreeBSD, Arch: ArchAArch64}) {
		t.Fatalf("expected freebsd/aarch64, got %v (ok=%v)", chosen2, ok2)
	}

	// 3. Explicit unavailable target fails (406)
	prefs3, exp3 := ParsePreferences("application/x-binbrowse-elf; os=linux; arch=riscv64", "", "")
	if _, ok3 := SelectBest(prefs3, exp3, avail); ok3 {
		t.Fatalf("expected no match for explicit unavailable riscv64")
	}

	// 4. Plain curl (*/*) gets default linux/x86_64
	prefs4, exp4 := ParsePreferences("*/*", "", "")
	chosen4, ok4 := SelectBest(prefs4, exp4, avail)
	if !ok4 || chosen4 != (Target{OS: OSLinux, Arch: ArchX86_64}) {
		t.Fatalf("expected default linux/x86_64, got %v (ok=%v)", chosen4, ok4)
	}

	// 5. Header-based negotiation via X-BinBrowse-Arch & X-BinBrowse-OS
	prefs5, exp5 := ParsePreferences("", "arm64", "freebsd")
	chosen5, ok5 := SelectBest(prefs5, exp5, avail)
	if !ok5 || chosen5 != (Target{OS: OSFreeBSD, Arch: ArchAArch64}) {
		t.Fatalf("expected freebsd/aarch64 via X-BinBrowse-* headers, got %v (ok=%v)", chosen5, ok5)
	}
}
