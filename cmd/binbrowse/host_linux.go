//go:build linux

package main

import (
	"os"
	"os/exec"
	"syscall"
)

func setChildPdeathsig(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}

func punchSHMHole(f *os.File, off, length int64) {
	if f == nil || length <= 0 {
		return
	}
	const (
		fallocKeepSize  = 0x01
		fallocPunchHole = 0x02
	)
	_ = syscall.Fallocate(int(f.Fd()), fallocKeepSize|fallocPunchHole, off, length)
}

func detectNativeAccel() (accelFlag, accelLabel string, ok bool) {
	f, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0)
	if err != nil {
		return "", "", false
	}
	_ = f.Close()
	return "kvm", "KVM", true
}

func extraQEMUSearchDirs() []string {
	return nil
}
