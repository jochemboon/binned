package zygote

import (
	_ "embed"
	"os"
	"strings"

	"binbrowse/pkg/target"
)

// ELF is the tiny statically linked Linux x86_64 Zygote PID 1 init binary embedded directly
// inside Binned so x86_64 MicroVMs can be CoW-snapshotted and exec any webpage ELF in ~55ms.
//
//go:embed zygote.elf
var ELF []byte

// ForArch returns the Linux Zygote PID 1 ELF for the given architecture if available,
// checking embedded binaries first and then an optional BINNED_ZYGOTE_<ARCH> file override.
// Returning nil signals the host to use direct CPIO initramfs cold-boot for that architecture.
func ForArch(arch target.Arch) []byte {
	envKey := "BINNED_ZYGOTE_" + strings.ToUpper(string(arch))
	if path := strings.TrimSpace(os.Getenv(envKey)); path != "" {
		if b, err := os.ReadFile(path); err == nil && len(b) >= 64 {
			if info, err := target.InspectELF64Header(b[:64]); err == nil && info.OS == target.OSLinux && info.Arch == arch {
				return b
			}
		}
	}
	if arch == target.ArchX86_64 && len(ELF) >= 64 {
		return ELF
	}
	return nil
}
