package target

import (
	"fmt"
	"runtime"
	"strings"
)

// Arch identifies a supported 64-bit little-endian CPU architecture for Binned MicroVM guests and hosts.
type Arch string

const (
	ArchX86_64      Arch = "x86_64"
	ArchAArch64     Arch = "aarch64"
	ArchRISCV64     Arch = "riscv64"
	ArchPPC64LE     Arch = "ppc64le"
	ArchLoongArch64 Arch = "loongarch64"
)

// OS identifies a guest operating system or runtime ABI for served ELF binaries.
type OS string

const (
	OSLinux     OS = "linux"
	OSFreeBSD   OS = "freebsd"
	OSNetBSD    OS = "netbsd"
	OSOpenBSD   OS = "openbsd"
	OSUnikernel OS = "unikernel"
)

// Target is an (OS, Arch) tuple describing an executable ELF platform.
type Target struct {
	OS   OS
	Arch Arch
}

// String formats Target as "<os>/<arch>".
func (t Target) String() string {
	return string(t.OS) + "/" + string(t.Arch)
}

// IsValid reports whether both OS and Arch are recognized canonical values.
func (t Target) IsValid() bool {
	return t.OS.IsValid() && t.Arch.IsValid()
}

// AllArches returns all supported guest CPU architectures in canonical order.
func AllArches() []Arch {
	return []Arch{
		ArchX86_64,
		ArchAArch64,
		ArchRISCV64,
		ArchPPC64LE,
		ArchLoongArch64,
	}
}

// AllOSes returns all supported guest operating systems in canonical order.
func AllOSes() []OS {
	return []OS{
		OSLinux,
		OSFreeBSD,
		OSNetBSD,
		OSOpenBSD,
		OSUnikernel,
	}
}

// ParseArch normalizes common architecture aliases (e.g. amd64 -> x86_64, arm64 -> aarch64).
func ParseArch(raw string) (Arch, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "x86_64", "amd64", "x64", "x86-64":
		return ArchX86_64, true
	case "aarch64", "arm64", "arm64e":
		return ArchAArch64, true
	case "riscv64":
		return ArchRISCV64, true
	case "ppc64le", "powerpc64le":
		return ArchPPC64LE, true
	case "loongarch64", "loong64":
		return ArchLoongArch64, true
	default:
		return "", false
	}
}

// IsValid reports whether a is a known canonical architecture.
func (a Arch) IsValid() bool {
	_, ok := ParseArch(string(a))
	return ok && a == mustCanonicalArch(a)
}

func mustCanonicalArch(a Arch) Arch {
	c, _ := ParseArch(string(a))
	return c
}

// GoArch returns the Go GOARCH identifier corresponding to a.
func (a Arch) GoArch() string {
	switch a {
	case ArchX86_64:
		return "amd64"
	case ArchAArch64:
		return "arm64"
	case ArchRISCV64:
		return "riscv64"
	case ArchPPC64LE:
		return "ppc64le"
	case ArchLoongArch64:
		return "loong64"
	default:
		return string(a)
	}
}

// ELFMachine returns the ELF e_machine value for a.
func (a Arch) ELFMachine() uint16 {
	switch a {
	case ArchX86_64:
		return 62 // EM_X86_64
	case ArchAArch64:
		return 183 // EM_AARCH64
	case ArchRISCV64:
		return 243 // EM_RISCV
	case ArchPPC64LE:
		return 21 // EM_PPC64
	case ArchLoongArch64:
		return 258 // EM_LOONGARCH
	default:
		return 0
	}
}

// ArchFromELFMachine maps an ELF64 little-endian e_machine field to a canonical Arch.
func ArchFromELFMachine(machine uint16) (Arch, bool) {
	switch machine {
	case 62:
		return ArchX86_64, true
	case 183:
		return ArchAArch64, true
	case 243:
		return ArchRISCV64, true
	case 21:
		return ArchPPC64LE, true
	case 258:
		return ArchLoongArch64, true
	default:
		return "", false
	}
}

// QEMUBinary returns the QEMU system emulator binary name for a.
func (a Arch) QEMUBinary() string {
	switch a {
	case ArchX86_64:
		return "qemu-system-x86_64"
	case ArchAArch64:
		return "qemu-system-aarch64"
	case ArchRISCV64:
		return "qemu-system-riscv64"
	case ArchPPC64LE:
		return "qemu-system-ppc64"
	case ArchLoongArch64:
		return "qemu-system-loongarch64"
	default:
		return ""
	}
}

// RustMuslTarget returns the Rust musl target triple for Linux static ELFs.
func (a Arch) RustMuslTarget() string {
	switch a {
	case ArchX86_64:
		return "x86_64-unknown-linux-musl"
	case ArchAArch64:
		return "aarch64-unknown-linux-musl"
	case ArchRISCV64:
		return "riscv64gc-unknown-linux-musl"
	case ArchPPC64LE:
		return "powerpc64le-unknown-linux-musl"
	case ArchLoongArch64:
		return "loongarch64-unknown-linux-musl"
	default:
		return ""
	}
}

// HostArch returns the canonical Arch of the current browser/server host CPU.
func HostArch() Arch {
	if a, ok := ParseArch(runtime.GOARCH); ok {
		return a
	}
	return Arch(runtime.GOARCH)
}

// ParseOS normalizes guest OS names and aliases.
func ParseOS(raw string) (OS, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "linux":
		return OSLinux, true
	case "freebsd":
		return OSFreeBSD, true
	case "netbsd":
		return OSNetBSD, true
	case "openbsd":
		return OSOpenBSD, true
	case "unikernel", "none", "baremetal", "bare-metal", "standalone":
		return OSUnikernel, true
	default:
		return "", false
	}
}

// IsValid reports whether o is a known canonical guest OS.
func (o OS) IsValid() bool {
	c, ok := ParseOS(string(o))
	return ok && o == c
}

// GoOS returns the Go GOOS value for o (or "" for unikernel).
func (o OS) GoOS() string {
	switch o {
	case OSLinux, OSFreeBSD, OSNetBSD, OSOpenBSD:
		return string(o)
	default:
		return ""
	}
}

// ParseTarget parses "<os>/<arch>", "<os>-<arch>", or "<arch>" (defaulting OS to linux).
func ParseTarget(raw string) (Target, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Target{}, fmt.Errorf("empty target")
	}
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		o, okO := ParseOS(s[:idx])
		a, okA := ParseArch(s[idx+1:])
		if !okO || !okA {
			return Target{}, fmt.Errorf("invalid target %q", raw)
		}
		return Target{OS: o, Arch: a}, nil
	}
	if a, ok := ParseArch(s); ok {
		return Target{OS: OSLinux, Arch: a}, nil
	}
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		o, okO := ParseOS(s[:idx])
		a, okA := ParseArch(s[idx+1:])
		if okO && okA {
			return Target{OS: o, Arch: a}, nil
		}
	}
	return Target{}, fmt.Errorf("invalid target %q", raw)
}
