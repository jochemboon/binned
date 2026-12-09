//go:build unix

package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

func checkPrivateDirOwnership(fi os.FileInfo, dir string) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("security: unable to inspect ownership of %s", dir)
	}
	if int(st.Uid) != os.Getuid() {
		return fmt.Errorf("security: directory %s owned by uid %d, expected %d", dir, st.Uid, os.Getuid())
	}
	if fi.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("security: chmod 0700 %s: %w", dir, err)
		}
	}
	return nil
}

func checkPrivateFileOwnership(fi os.FileInfo) bool {
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Getuid() {
		return false
	}
	return fi.Mode().Perm()&0o077 == 0
}

func fileInode(fi os.FileInfo) (uint64, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return st.Ino, true
}

func privateRuntimeBaseDir() string {
	if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
		if fi, err := os.Lstat(xdg); err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
			if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) == os.Getuid() {
				return xdg
			}
		}
	}
	return ""
}

func preferredSHMDir() string {
	if runtime.GOOS == "linux" {
		return "/dev/shm"
	}
	return ""
}

func hostMmapSHM(f *os.File, size int) ([]byte, error) {
	return syscall.Mmap(int(f.Fd()), 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
}

func hostMunmapSHM(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	return syscall.Munmap(b)
}

func listenControlEndpoint(prefix string) (ln net.Listener, chardevArg string, cleanupPath string, err error) {
	dir, err := getRuntimeDir()
	if err != nil {
		return nil, "", "", fmt.Errorf("runtime dir: %w", err)
	}
	rnd, err := randomHex(12)
	if err != nil {
		return nil, "", "", err
	}
	sockPath := filepath.Join(dir, fmt.Sprintf("%s-%s.sock", prefix, rnd))
	ln, err = net.Listen("unix", sockPath)
	if err != nil {
		return nil, "", "", err
	}
	if err := os.Chmod(sockPath, 0o600); err != nil {
		_ = ln.Close()
		_ = os.Remove(sockPath)
		return nil, "", "", err
	}
	return ln, fmt.Sprintf("socket,id=ctl,path=%s,server=off", sockPath), sockPath, nil
}

func allocateQMPEndpoint(prefix string) (qmpArg, dialNet, dialAddr, cleanupPath string, err error) {
	dir, err := getRuntimeDir()
	if err != nil {
		return "", "", "", "", fmt.Errorf("runtime dir: %w", err)
	}
	rnd, err := randomHex(12)
	if err != nil {
		return "", "", "", "", err
	}
	sockPath := filepath.Join(dir, fmt.Sprintf("%s-%s.sock", prefix, rnd))
	return fmt.Sprintf("unix:%s,server=on,wait=off", sockPath), "unix", sockPath, sockPath, nil
}

func qemuSandboxArgs() []string {
	if runtime.GOOS == "linux" {
		return []string{"-sandbox", "on,obsolete=deny,elevateprivileges=deny,spawn=deny,resourcecontrol=deny"}
	}
	return nil
}

func qemuRNGObjectArgs() []string {
	return []string{"-object", "rng-random,id=rng0,filename=/dev/urandom"}
}
