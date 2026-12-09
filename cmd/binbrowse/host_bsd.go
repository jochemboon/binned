//go:build freebsd || openbsd || netbsd

package main

import (
	"os"
	"os/exec"
	"runtime"
)

func setChildPdeathsig(_ *exec.Cmd) {}

func punchSHMHole(_ *os.File, _, _ int64) {}

func detectNativeAccel() (accelFlag, accelLabel string, ok bool) {
	if runtime.GOOS == "netbsd" {
		if f, err := os.OpenFile("/dev/nvmm", os.O_RDWR, 0); err == nil {
			_ = f.Close()
			return "nvmm", "NVMM", true
		}
	}
	return "", "", false
}

func extraQEMUSearchDirs() []string {
	return []string{"/usr/local/bin", "/usr/pkg/bin"}
}
