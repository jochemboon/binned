package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"binbrowse/pkg/proto"
	"binbrowse/pkg/target"
)

func TestParseKernelOverrides(t *testing.T) {
	m, err := ParseKernelOverrides("linux/arm64=/tmp/Image,freebsd/amd64=/tmp/freebsd.img,riscv64=/tmp/rv64")
	if err != nil {
		t.Fatalf("ParseKernelOverrides: %v", err)
	}
	if m[target.Target{OS: target.OSLinux, Arch: target.ArchAArch64}] != "/tmp/Image" {
		t.Fatalf("missing linux/aarch64 override: %v", m)
	}
	if m[target.Target{OS: target.OSFreeBSD, Arch: target.ArchX86_64}] != "/tmp/freebsd.img" {
		t.Fatalf("missing freebsd/x86_64 override: %v", m)
	}
	if m[target.Target{OS: target.OSLinux, Arch: target.ArchRISCV64}] != "/tmp/rv64" {
		t.Fatalf("missing linux/riscv64 override: %v", m)
	}
	if _, err := ParseKernelOverrides("badentry"); err == nil {
		t.Fatalf("expected invalid --kernels entry to error")
	}
}

func TestBuildQEMUMachineArgsMultiArchAndAccel(t *testing.T) {
	cases := []struct {
		name         string
		env          TargetEnv
		forSnap      bool
		wantContains []string
		wantHotplug  string
	}{
		{
			name: "x86_64-kvm",
			env: TargetEnv{
				Target:     target.Target{OS: target.OSLinux, Arch: target.ArchX86_64},
				AccelFlag:  "kvm",
				AccelLabel: "KVM",
			},
			forSnap:      true,
			wantContains: []string{"-M", "pc,", "-accel", "kvm", "-cpu", "max,migratable=on", "-nic", "none"},
			wantHotplug:  "",
		},
		{
			name: "aarch64-hvf-snap",
			env: TargetEnv{
				Target:     target.Target{OS: target.OSLinux, Arch: target.ArchAArch64},
				AccelFlag:  "hvf",
				AccelLabel: "HVF",
			},
			forSnap:      true,
			wantContains: []string{"virt,highmem=on,gic-version=host", "-accel", "hvf", "-cpu", "host", "pcie-root-port,id=rp0,slot=0"},
			wantHotplug:  "rp0",
		},
		{
			name: "aarch64-tcg-cold",
			env: TargetEnv{
				Target:     target.Target{OS: target.OSLinux, Arch: target.ArchAArch64},
				AccelFlag:  "tcg",
				AccelLabel: "TCG",
			},
			forSnap:      false,
			wantContains: []string{"virt,highmem=on,gic-version=max", "tcg,tb-size=32", "cortex-a72"},
			wantHotplug:  "",
		},
		{
			name: "riscv64-tcg-snap",
			env: TargetEnv{
				Target:     target.Target{OS: target.OSLinux, Arch: target.ArchRISCV64},
				AccelFlag:  "tcg",
				AccelLabel: "TCG",
			},
			forSnap:      true,
			wantContains: []string{"virt", "rv64", "pcie-root-port,id=rp0,slot=0"},
			wantHotplug:  "rp0",
		},
		{
			name: "ppc64le-tcg",
			env: TargetEnv{
				Target:     target.Target{OS: target.OSLinux, Arch: target.ArchPPC64LE},
				AccelFlag:  "tcg",
				AccelLabel: "TCG",
			},
			forSnap:      false,
			wantContains: []string{"pseries", "power9"},
			wantHotplug:  "",
		},
		{
			name: "x86_64-whpx",
			env: TargetEnv{
				Target:     target.Target{OS: target.OSLinux, Arch: target.ArchX86_64},
				AccelFlag:  "whpx",
				AccelLabel: "WHPX",
			},
			forSnap:      false,
			wantContains: []string{"-accel", "whpx", "-cpu", "max"},
			wantHotplug:  "",
		},
	}

	for _, tc := range cases {
		args, hotplug := buildQEMUMachineArgs(&tc.env, "", false, tc.forSnap)
		joined := strings.Join(args, " ")
		if hotplug != tc.wantHotplug {
			t.Errorf("%s: hotplug=%q, want %q", tc.name, hotplug, tc.wantHotplug)
		}
		for _, want := range tc.wantContains {
			if !strings.Contains(joined, want) {
				t.Errorf("%s: args %q missing %q", tc.name, joined, want)
			}
		}
	}
}

func TestDirectInitrdPathPacksAndCachesCPIO(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	bc, err := NewBinaryCache(dir)
	if err != nil {
		t.Fatal(err)
	}
	elf := makeValidELF64Stub(256)
	elfPath := filepath.Join(dir, "sample.elf")
	if err := os.WriteFile(elfPath, elf, 0o600); err != nil {
		t.Fatal(err)
	}
	sha, _, err := hashFileSHA256(elfPath)
	if err != nil {
		t.Fatal(err)
	}
	p1, _, err := bc.DirectInitrdPath(elfPath, sha)
	if err != nil {
		t.Fatalf("DirectInitrdPath: %v", err)
	}
	raw, err := os.ReadFile(p1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(raw), "070701") {
		t.Fatalf("expected newc CPIO magic 070701, got %q", raw[:6])
	}
	p2, _, err := bc.DirectInitrdPath(elfPath, sha)
	if err != nil || p2 != p1 {
		t.Fatalf("expected cached CPIO path %s, got %s err=%v", p1, p2, err)
	}
}

func TestFetchELF406SurfacesAvailableTargets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-BinBrowse-Available", "linux/x86_64, freebsd/aarch64")
		http.Error(w, "not acceptable", http.StatusNotAcceptable)
	}))
	defer srv.Close()

	bc, err := NewBinaryCache(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, _, _, _, _, err = bc.FetchELFPathForTargets(context.Background(), srv.URL+"/", []target.Preference{{OS: target.OSLinux, Arch: target.ArchRISCV64, Q: 1.0}}, nil)
	if err == nil || !strings.Contains(err.Error(), "freebsd/aarch64") {
		t.Fatalf("expected 406 error listing available targets, got: %v", err)
	}
}

func TestDirectCPIOColdBootE2E(t *testing.T) {
	if os.Getenv("BINNED_PERF_E2E") != "1" {
		t.Skip("set BINNED_PERF_E2E=1 to run direct CPIO cold-boot MicroVM E2E test")
	}
	kernelPath, err := DetectKernel("")
	if err != nil {
		t.Fatalf("DetectKernel: %v", err)
	}
	homeELF, err := os.ReadFile(filepath.Join("..", "..", "dist", "apps", "home.elf"))
	if err != nil {
		t.Fatalf("read home.elf: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-binbrowse-elf")
		w.Header().Set("X-BinBrowse-OS", "linux")
		w.Header().Set("X-BinBrowse-Arch", string(target.HostArch()))
		_, _ = w.Write(homeELF)
	}))
	defer srv.Close()

	cache, err := NewBinaryCache(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an architecture with NO embedded Zygote binary (forces DirectInitrdPath cold boot).
	rtCfg := NewSingleTargetRuntime(kernelPath, target.Target{OS: target.OSLinux, Arch: target.HostArch()})
	rtCfg.PreferredTarget().ZygoteELF = nil

	ctx := context.Background()
	vm, err := LaunchTabVMForRuntime(ctx, srv.URL+"/", rtCfg, cache, nil, proto.DefaultWidth, proto.DefaultHeight, VMCallbacks{})
	if err != nil {
		t.Fatalf("LaunchTabVMForRuntime (direct CPIO): %v", err)
	}
	defer vm.Close()

	if err := vm.WaitFirstFrame(ctx, 30*time.Second); err != nil {
		t.Fatalf("WaitFirstFrame (direct CPIO): %v", err)
	}
	st := vm.Stats()
	if st.GuestOS != "linux" || st.GuestArch != string(target.HostArch()) || st.WarmPoolHit {
		t.Fatalf("unexpected direct CPIO stats: os=%s arch=%s warm=%v", st.GuestOS, st.GuestArch, st.WarmPoolHit)
	}
}
