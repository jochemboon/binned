//go:build !linux && !freebsd && !netbsd && !openbsd

package guest

import (
	"errors"
	"os"
	"runtime"
)

func bootstrapGuestPID1() {}

func detectGuestKernel() string {
	return runtime.GOOS + "/" + runtime.GOARCH
}

func mapIVShmem() (*os.File, []byte, error) {
	return nil, nil, errors.New("guest ivshmem runtime is not supported on " + runtime.GOOS)
}

func unmapIVShmem(_ []byte) {}

func openVirtioSerial() (*os.File, error) {
	return nil, errors.New("guest virtio-serial runtime is not supported on " + runtime.GOOS)
}

func powerOff() {}
