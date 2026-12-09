//go:build linux

package guest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"binbrowse/pkg/proto"
)

func bootstrapGuestPID1() {
	if os.Getpid() == 1 {
		_ = os.MkdirAll("/proc", 0o755)
		_ = os.MkdirAll("/sys", 0o755)
		_ = os.MkdirAll("/dev", 0o755)
		_ = os.MkdirAll("/tmp", 0o1777)
		_ = syscall.Mount("proc", "/proc", "proc", 0, "")
		_ = syscall.Mount("sysfs", "/sys", "sysfs", 0, "")
		_ = syscall.Mount("devtmpfs", "/dev", "devtmpfs", 0, "")
	}
}

func detectGuestKernel() string {
	if rel, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		if s := strings.TrimSpace(string(rel)); s != "" {
			return s
		}
	}
	return "linux"
}

func mapIVShmem() (*os.File, []byte, error) {
	if override := strings.TrimSpace(os.Getenv("BINNED_SHM_PATH")); override != "" {
		return openAndMmapSHM(override)
	}
	devs, err := filepath.Glob("/sys/bus/pci/devices/*")
	if err != nil {
		return nil, nil, err
	}
	for _, d := range devs {
		v, _ := os.ReadFile(filepath.Join(d, "vendor"))
		dev, _ := os.ReadFile(filepath.Join(d, "device"))
		if strings.TrimSpace(string(v)) == "0x1af4" && strings.TrimSpace(string(dev)) == "0x1110" {
			_ = os.WriteFile(filepath.Join(d, "enable"), []byte("1"), 0o644)
			return openAndMmapSHM(filepath.Join(d, "resource2"))
		}
	}
	return nil, nil, errors.New("ivshmem PCI device (0x1af4:0x1110) not found")
}

func openAndMmapSHM(path string) (*os.File, []byte, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, nil, err
	}
	mem, err := syscall.Mmap(int(f.Fd()), 0, proto.SHMTotalSize, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, mem, nil
}

func unmapIVShmem(shm []byte) {
	if len(shm) > 0 {
		_ = syscall.Munmap(shm)
	}
}

func openVirtioSerial() (*os.File, error) {
	if override := strings.TrimSpace(os.Getenv("BINNED_CTL_PATH")); override != "" {
		return os.OpenFile(override, os.O_RDWR, 0)
	}
	// Wait briefly for devtmpfs to expose /dev/vport0p1.
	for i := 0; i < 100; i++ {
		if f, err := os.OpenFile("/dev/vport0p1", os.O_RDWR, 0); err == nil {
			return f, nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil, errors.New("/dev/vport0p1 did not appear")
}

func powerOff() {
	if os.Getpid() == 1 {
		_ = syscall.Reboot(syscall.LINUX_REBOOT_CMD_POWER_OFF)
	}
}
