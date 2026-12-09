//go:build windows

package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func checkPrivateDirOwnership(fi os.FileInfo, dir string) error {
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("security: refusing symlink directory %s", dir)
	}
	if !fi.IsDir() {
		return fmt.Errorf("security: %s is not a directory", dir)
	}
	return nil
}

func checkPrivateFileOwnership(fi os.FileInfo) bool {
	return fi.Mode()&os.ModeSymlink == 0 && fi.Mode().IsRegular()
}

func fileInode(_ os.FileInfo) (uint64, bool) {
	return 0, false
}

func privateRuntimeBaseDir() string {
	return ""
}

func preferredSHMDir() string {
	return ""
}

func hostMmapSHM(f *os.File, size int) ([]byte, error) {
	if size <= 0 {
		return nil, fmt.Errorf("invalid shm size %d", size)
	}
	hi := uint32(uint64(size) >> 32)
	lo := uint32(uint64(size) & 0xffffffff)
	hMap, err := windows.CreateFileMapping(windows.Handle(f.Fd()), nil, windows.PAGE_READWRITE, hi, lo, nil)
	if err != nil {
		return nil, fmt.Errorf("CreateFileMapping: %w", err)
	}
	defer windows.CloseHandle(hMap)

	addr, err := windows.MapViewOfFile(hMap, windows.FILE_MAP_READ|windows.FILE_MAP_WRITE, 0, 0, uintptr(size))
	if err != nil {
		return nil, fmt.Errorf("MapViewOfFile: %w", err)
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(addr)), size), nil
}

func hostMunmapSHM(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	return windows.UnmapViewOfFile(uintptr(unsafe.Pointer(&b[0])))
}

func listenControlEndpoint(_ string) (ln net.Listener, chardevArg string, cleanupPath string, err error) {
	ln, err = net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", "", err
	}
	tcpAddr := ln.Addr().(*net.TCPAddr)
	return ln, fmt.Sprintf("socket,id=ctl,host=127.0.0.1,port=%d,server=off", tcpAddr.Port), "", nil
}

func allocateQMPEndpoint(_ string) (qmpArg, dialNet, dialAddr, cleanupPath string, err error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", "", "", err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	return fmt.Sprintf("tcp:%s,server=on,wait=off", addr), "tcp", addr, "", nil
}

func qemuSandboxArgs() []string {
	return nil
}

func qemuRNGObjectArgs() []string {
	return []string{"-object", "rng-builtin,id=rng0"}
}

func setChildPdeathsig(_ *exec.Cmd) {}

func punchSHMHole(_ *os.File, _, _ int64) {}

func detectNativeAccel() (accelFlag, accelLabel string, ok bool) {
	dll := windows.NewLazySystemDLL("WinHvPlatform.dll")
	if err := dll.Load(); err != nil {
		return "", "", false
	}
	proc := dll.NewProc("WHvGetCapability")
	if err := proc.Find(); err != nil {
		return "", "", false
	}
	var present uint32
	var written uint32
	// WHvCapabilityCodeHypervisorPresent = 0x00000000
	hr, _, _ := proc.Call(
		0,
		uintptr(unsafe.Pointer(&present)),
		unsafe.Sizeof(present),
		uintptr(unsafe.Pointer(&written)),
	)
	if hr == 0 && present != 0 {
		return "whpx", "WHPX", true
	}
	return "", "", false
}

func extraQEMUSearchDirs() []string {
	var dirs []string
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		dirs = append(dirs, filepath.Join(pf, "qemu"))
	}
	if pf86 := os.Getenv("ProgramFiles(x86)"); pf86 != "" {
		dirs = append(dirs, filepath.Join(pf86, "qemu"))
	}
	dirs = append(dirs, `C:\Program Files\qemu`, `C:\msys64\ucrt64\bin`, `C:\msys64\mingw64\bin`)
	return dirs
}
