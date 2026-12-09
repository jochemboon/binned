//go:build darwin

package main

import (
	"os"
	"os/exec"
	"syscall"
)

func setChildPdeathsig(_ *exec.Cmd) {}

func punchSHMHole(_ *os.File, _, _ int64) {}

func detectNativeAccel() (accelFlag, accelLabel string, ok bool) {
	if v, err := syscall.SysctlUint32("kern.hv_support"); err == nil && v == 1 {
		return "hvf", "HVF", true
	}
	return "", "", false
}

func extraQEMUSearchDirs() []string {
	return []string{"/opt/homebrew/bin", "/usr/local/bin"}
}
