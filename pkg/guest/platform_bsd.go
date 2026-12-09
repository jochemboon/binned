//go:build freebsd || netbsd || openbsd

package guest

import (
	"errors"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"

	"binbrowse/pkg/proto"
)

func bootstrapGuestPID1() {
	if os.Getpid() == 1 {
		_ = os.MkdirAll("/tmp", 0o1777)
	}
}

func detectGuestKernel() string {
	return runtime.GOOS + "/" + runtime.GOARCH
}

func mapIVShmem() (*os.File, []byte, error) {
	candidates := []string{
		strings.TrimSpace(os.Getenv("BINNED_SHM_PATH")),
		"/dev/ivshmem0",
		"/dev/ivshmem",
	}
	for _, p := range candidates {
		if p == "" {
			continue
		}
		f, err := os.OpenFile(p, os.O_RDWR, 0)
		if err != nil {
			continue
		}
		mem, err := syscall.Mmap(int(f.Fd()), 0, proto.SHMTotalSize, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
		if err != nil {
			_ = f.Close()
			continue
		}
		return f, mem, nil
	}
	return nil, nil, errors.New("ivshmem device not found (set BINNED_SHM_PATH or attach /dev/ivshmem0)")
}

func unmapIVShmem(shm []byte) {
	if len(shm) > 0 {
		_ = syscall.Munmap(shm)
	}
}

func openVirtioSerial() (*os.File, error) {
	candidates := []string{
		strings.TrimSpace(os.Getenv("BINNED_CTL_PATH")),
		"/dev/vtcon/vmbrowser.ctl",
		"/dev/vport0p1",
		"/dev/ttyV0.0",
		"/dev/ttyV0.1",
	}
	for i := 0; i < 100; i++ {
		for _, p := range candidates {
			if p == "" {
				continue
			}
			if f, err := os.OpenFile(p, os.O_RDWR, 0); err == nil {
				return f, nil
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil, errors.New("virtio-serial control device did not appear (set BINNED_CTL_PATH)")
}

func powerOff() {}
