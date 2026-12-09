package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"binbrowse/pkg/target"
	"binbrowse/pkg/zygote"
)

// TargetEnv holds everything needed to boot a MicroVM for a specific (Guest OS, Guest Arch) target.
type TargetEnv struct {
	Target     target.Target
	QEMUBinary string
	KernelPath string // Linux kernel or BSD kernel/image path (empty for unikernel)
	AccelFlag  string // "kvm", "hvf", "whpx", "nvmm", or "tcg"
	AccelLabel string // "KVM", "HVF", "WHPX", "NVMM", or "TCG"
	ZygoteELF  []byte // Linux-only optional Zygote ELF; nil => direct CPIO initramfs cold boot
	PriorityQ  float64
}

// RuntimeConfig captures the host platform and all executable guest (OS, Arch) targets discovered at startup.
type RuntimeConfig struct {
	HostOS      string
	HostArch    target.Arch
	NativeAccel string
	ForcedOS    target.OS
	ForcedArch  target.Arch
	Targets     map[target.Target]*TargetEnv
	Ordered     []*TargetEnv
	Preferences []target.Preference
}

// ParseKernelOverrides parses a comma-separated list of "<target>=<path>" overrides
// (e.g. "linux/aarch64=/path/Image,freebsd/x86_64=/path/freebsd.img,riscv64=/path/Image").
func ParseKernelOverrides(spec string) (map[target.Target]string, error) {
	out := make(map[target.Target]string)
	if strings.TrimSpace(spec) == "" {
		return out, nil
	}
	for _, entry := range strings.Split(spec, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		lhs, rhs, ok := strings.Cut(entry, "=")
		if !ok || strings.TrimSpace(rhs) == "" {
			return nil, fmt.Errorf("invalid --kernels entry %q (expected target=/path/to/kernel)", entry)
		}
		t, err := target.ParseTarget(lhs)
		if err != nil {
			return nil, fmt.Errorf("invalid --kernels target %q: %w", lhs, err)
		}
		out[t] = strings.TrimSpace(rhs)
	}
	return out, nil
}

// DiscoverRuntime probes available QEMU binaries, native hardware acceleration, and guest kernels
// across all supported CPU architectures and guest OSes.
func DiscoverRuntime(kernelOverride, kernelsSpec, archFlag, guestOSFlag, cacheDir string) (*RuntimeConfig, error) {
	hostOS := runtime.GOOS
	hostArch := target.HostArch()
	nativeFlag, nativeLabel, hasNative := detectNativeAccel()
	if !hasNative {
		nativeFlag = "tcg"
		nativeLabel = "TCG"
	}

	var forcedArch target.Arch
	if s := strings.TrimSpace(archFlag); s != "" && !strings.EqualFold(s, "auto") {
		a, ok := target.ParseArch(s)
		if !ok {
			return nil, fmt.Errorf("unsupported --arch %q (supported: x86_64, aarch64, riscv64, ppc64le, loongarch64)", archFlag)
		}
		forcedArch = a
	}
	var forcedOS target.OS
	if s := strings.TrimSpace(guestOSFlag); s != "" && !strings.EqualFold(s, "auto") {
		o, ok := target.ParseOS(s)
		if !ok {
			return nil, fmt.Errorf("unsupported --guest-os %q (supported: linux, freebsd, netbsd, openbsd, unikernel)", guestOSFlag)
		}
		forcedOS = o
	}

	overrides, err := ParseKernelOverrides(kernelsSpec)
	if err != nil {
		return nil, err
	}
	// Legacy --kernel flag applies to Linux on forcedArch (or hostArch) — or accepts target=path syntax.
	if ko := strings.TrimSpace(kernelOverride); ko != "" {
		if lhs, rhs, ok := strings.Cut(ko, "="); ok {
			if t, perr := target.ParseTarget(lhs); perr == nil && rhs != "" {
				overrides[t] = strings.TrimSpace(rhs)
			} else {
				defArch := hostArch
				if forcedArch != "" {
					defArch = forcedArch
				}
				overrides[target.Target{OS: target.OSLinux, Arch: defArch}] = ko
			}
		} else {
			defOS := target.OSLinux
			if forcedOS != "" && forcedOS != target.OSUnikernel {
				defOS = forcedOS
			}
			defArch := hostArch
			if forcedArch != "" {
				defArch = forcedArch
			}
			overrides[target.Target{OS: defOS, Arch: defArch}] = ko
		}
	}

	cfg := &RuntimeConfig{
		HostOS:      hostOS,
		HostArch:    hostArch,
		NativeAccel: nativeLabel,
		ForcedOS:    forcedOS,
		ForcedArch:  forcedArch,
		Targets:     make(map[target.Target]*TargetEnv),
	}

	for _, arch := range target.AllArches() {
		qemuBin := findQEMUBinary(arch)
		if qemuBin == "" {
			continue
		}
		accelFlag, accelLabel := "tcg", "TCG"
		isNativeArch := arch == hostArch && hasNative
		if isNativeArch {
			accelFlag, accelLabel = nativeFlag, nativeLabel
		}

		// 1. Linux guest for this architecture
		linuxTarget := target.Target{OS: target.OSLinux, Arch: arch}
		if kpath, ok := detectKernelForTarget(linuxTarget, overrides[linuxTarget], cacheDir); ok {
			q := 0.70
			if arch == hostArch {
				q = 1.0
			}
			cfg.Targets[linuxTarget] = &TargetEnv{
				Target:     linuxTarget,
				QEMUBinary: qemuBin,
				KernelPath: kpath,
				AccelFlag:  accelFlag,
				AccelLabel: accelLabel,
				ZygoteELF:  zygote.ForArch(arch),
				PriorityQ:  q,
			}
		}

		// 2. BSD guests (FreeBSD, NetBSD, OpenBSD) when a kernel/image is provided or found in kernels dir
		for _, bsdOS := range []target.OS{target.OSFreeBSD, target.OSNetBSD, target.OSOpenBSD} {
			bt := target.Target{OS: bsdOS, Arch: arch}
			if kpath, ok := detectKernelForTarget(bt, overrides[bt], cacheDir); ok {
				q := 0.65
				if arch == hostArch {
					q = 0.85
				}
				cfg.Targets[bt] = &TargetEnv{
					Target:     bt,
					QEMUBinary: qemuBin,
					KernelPath: kpath,
					AccelFlag:  accelFlag,
					AccelLabel: accelLabel,
					PriorityQ:  q,
				}
			}
		}

		// 3. Unikernel / standalone ELF booted directly as QEMU -kernel (no external kernel required!)
		uniTarget := target.Target{OS: target.OSUnikernel, Arch: arch}
		q := 0.45
		if arch == hostArch {
			q = 0.55
		}
		cfg.Targets[uniTarget] = &TargetEnv{
			Target:     uniTarget,
			QEMUBinary: qemuBin,
			AccelFlag:  accelFlag,
			AccelLabel: accelLabel,
			PriorityQ:  q,
		}
	}

	// Build prioritized target list & HTTP negotiation preferences.
	for _, env := range cfg.Targets {
		if forcedArch != "" && env.Target.Arch != forcedArch {
			continue
		}
		if forcedOS != "" && env.Target.OS != forcedOS {
			continue
		}
		cfg.Ordered = append(cfg.Ordered, env)
	}
	sort.Slice(cfg.Ordered, func(i, j int) bool {
		if cfg.Ordered[i].PriorityQ != cfg.Ordered[j].PriorityQ {
			return cfg.Ordered[i].PriorityQ > cfg.Ordered[j].PriorityQ
		}
		return cfg.Ordered[i].Target.String() < cfg.Ordered[j].Target.String()
	})

	for _, env := range cfg.Ordered {
		q := env.PriorityQ
		if forcedOS != "" && forcedArch != "" {
			q = 1.0
		}
		cfg.Preferences = append(cfg.Preferences, target.Preference{
			OS:   env.Target.OS,
			Arch: env.Target.Arch,
			Q:    q,
		})
	}

	return cfg, nil
}

// NewSingleTargetRuntime constructs a RuntimeConfig for one explicit Linux kernel (used by tests & legacy callers).
func NewSingleTargetRuntime(kernelPath string, tgt target.Target) *RuntimeConfig {
	hostArch := target.HostArch()
	accelFlag, accelLabel, hasNative := detectNativeAccel()
	if !hasNative || tgt.Arch != hostArch {
		accelFlag, accelLabel = "tcg", "TCG"
	}
	qemuBin := findQEMUBinary(tgt.Arch)
	if qemuBin == "" {
		qemuBin = tgt.Arch.QEMUBinary()
	}
	env := &TargetEnv{
		Target:     tgt,
		QEMUBinary: qemuBin,
		KernelPath: kernelPath,
		AccelFlag:  accelFlag,
		AccelLabel: accelLabel,
		PriorityQ:  1.0,
	}
	if tgt.OS == target.OSLinux {
		env.ZygoteELF = zygote.ForArch(tgt.Arch)
	}
	return &RuntimeConfig{
		HostOS:      runtime.GOOS,
		HostArch:    hostArch,
		NativeAccel: accelLabel,
		Targets:     map[target.Target]*TargetEnv{tgt: env},
		Ordered:     []*TargetEnv{env},
		Preferences: []target.Preference{{OS: tgt.OS, Arch: tgt.Arch, Q: 1.0}},
	}
}

// PreferredTarget returns the highest-priority executable target, or nil if none exist.
func (rc *RuntimeConfig) PreferredTarget() *TargetEnv {
	if rc == nil || len(rc.Ordered) == 0 {
		return nil
	}
	return rc.Ordered[0]
}

// TargetEnvFor returns the runtime environment for t if executable on this host.
func (rc *RuntimeConfig) TargetEnvFor(t target.Target) (*TargetEnv, bool) {
	if rc == nil {
		return nil, false
	}
	env, ok := rc.Targets[t]
	return env, ok
}

// AllowedTargets returns the set of targets this runtime will accept from servers.
func (rc *RuntimeConfig) AllowedTargets() map[target.Target]bool {
	if rc == nil || len(rc.Ordered) == 0 {
		return nil
	}
	m := make(map[target.Target]bool, len(rc.Ordered))
	for _, env := range rc.Ordered {
		m[env.Target] = true
	}
	return m
}

// SummaryString formats a concise single-line summary of available execution targets.
func (rc *RuntimeConfig) SummaryString() string {
	if rc == nil || len(rc.Ordered) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(rc.Ordered))
	for _, env := range rc.Ordered {
		mode := "cpio"
		if env.Target.OS == target.OSUnikernel {
			mode = "direct-kernel"
		} else if len(env.ZygoteELF) > 0 {
			mode = "zygote-cow"
		} else if env.Target.OS != target.OSLinux {
			mode = "os-image"
		}
		parts = append(parts, fmt.Sprintf("%s(%s/%s)", env.Target, env.AccelLabel, mode))
	}
	return strings.Join(parts, ", ")
}

func findQEMUBinary(arch target.Arch) string {
	name := arch.QEMUBinary()
	if name == "" {
		return ""
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	exeName := name
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	for _, dir := range extraQEMUSearchDirs() {
		cand := filepath.Join(dir, exeName)
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			return cand
		}
	}
	return ""
}

func detectKernelForTarget(t target.Target, explicitPath, cacheDir string) (string, bool) {
	checkReadable := func(p string) (string, bool) {
		if p == "" {
			return "", false
		}
		fi, err := os.Stat(p)
		if err != nil || fi.IsDir() {
			return "", false
		}
		f, err := os.Open(p)
		if err != nil {
			return "", false
		}
		_ = f.Close()
		return p, true
	}

	// 1. Explicit CLI override
	if p, ok := checkReadable(explicitPath); ok {
		return p, true
	}

	// 2. Environment variables: BINNED_KERNEL_<OS>_<ARCH>, and for Linux also BINNED_KERNEL_<ARCH> / BINNED_KERNEL
	osUpper := strings.ToUpper(string(t.OS))
	archUpper := strings.ToUpper(string(t.Arch))
	goArchUpper := strings.ToUpper(t.Arch.GoArch())
	envCandidates := []string{
		fmt.Sprintf("BINNED_KERNEL_%s_%s", osUpper, archUpper),
		fmt.Sprintf("BINNED_KERNEL_%s_%s", osUpper, goArchUpper),
	}
	if t.OS == target.OSLinux {
		envCandidates = append(envCandidates,
			fmt.Sprintf("BINNED_KERNEL_%s", archUpper),
			fmt.Sprintf("BINNED_KERNEL_%s", goArchUpper),
		)
		if t.Arch == target.HostArch() {
			envCandidates = append(envCandidates, "BINNED_KERNEL")
		}
	}
	for _, envKey := range envCandidates {
		if p, ok := checkReadable(strings.TrimSpace(os.Getenv(envKey))); ok {
			return p, true
		}
	}

	// 3. Local & cache kernel directories: kernels/<os>/<arch>/*, dist/kernels/<os>/<arch>/*, <cache>/kernels/<os>/<arch>/*
	searchDirs := []string{
		filepath.Join("kernels", string(t.OS), string(t.Arch)),
		filepath.Join("kernels", string(t.OS), t.Arch.GoArch()),
		filepath.Join("dist", "kernels", string(t.OS), string(t.Arch)),
		filepath.Join("dist", "kernels", string(t.OS), t.Arch.GoArch()),
	}
	if t.OS == target.OSLinux {
		searchDirs = append(searchDirs,
			filepath.Join("kernels", string(t.Arch)),
			filepath.Join("kernels", t.Arch.GoArch()),
			filepath.Join("dist", "kernels", string(t.Arch)),
		)
	}
	if cacheDir != "" {
		searchDirs = append(searchDirs,
			filepath.Join(cacheDir, "kernels", string(t.OS), string(t.Arch)),
			filepath.Join(cacheDir, "kernels", string(t.OS), t.Arch.GoArch()),
		)
		if t.OS == target.OSLinux {
			searchDirs = append(searchDirs, filepath.Join(cacheDir, "kernels", string(t.Arch)))
		}
	}
	if runtime.GOOS != "windows" {
		searchDirs = append(searchDirs, filepath.Join("/usr/share/binned/kernels", string(t.OS), string(t.Arch)))
	}

	var fileNames []string
	switch t.OS {
	case target.OSLinux:
		fileNames = []string{"vmlinuz", "bzImage", "Image", "Image.gz", "vmlinux"}
	default:
		fileNames = []string{"kernel", "vm.img", "disk.img", "disk.qcow2", "image.raw"}
	}
	for _, dir := range searchDirs {
		for _, fn := range fileNames {
			if p, ok := checkReadable(filepath.Join(dir, fn)); ok {
				return p, true
			}
		}
		if entries, err := os.ReadDir(dir); err == nil {
			var cands []string
			for _, e := range entries {
				if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !strings.HasSuffix(e.Name(), ".sha256") {
					cands = append(cands, filepath.Join(dir, e.Name()))
				}
			}
			sort.Sort(sort.Reverse(sort.StringSlice(cands)))
			for _, c := range cands {
				if p, ok := checkReadable(c); ok {
					return p, true
				}
			}
		}
	}

	// 4. On Linux host, auto-detect /boot/vmlinuz* or /boot/Image* for the host's own architecture!
	if runtime.GOOS == "linux" && t.OS == target.OSLinux && t.Arch == target.HostArch() {
		if p, err := detectHostLinuxBootKernel(); err == nil {
			return p, true
		}
	}

	return "", false
}

func detectHostLinuxBootKernel() (string, error) {
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		rel := strings.TrimSpace(string(b))
		for _, prefix := range []string{"/boot/vmlinuz-", "/boot/vmlinux-", "/boot/Image-"} {
			cand := prefix + rel
			if f, err := os.Open(cand); err == nil {
				_ = f.Close()
				return cand, nil
			}
		}
	}
	for _, pat := range []string{"/boot/vmlinuz-*", "/boot/Image-*", "/boot/Image", "/boot/vmlinux-*"} {
		matches, _ := filepath.Glob(pat)
		sort.Sort(sort.Reverse(sort.StringSlice(matches)))
		for _, m := range matches {
			if strings.Contains(m, "rescue") {
				continue
			}
			if f, err := os.Open(m); err == nil {
				_ = f.Close()
				return m, nil
			}
		}
	}
	return "", errors.New("no readable /boot kernel image found")
}

// buildQEMUMachineArgs constructs architecture- and OS-appropriate QEMU machine, CPU, accelerator,
// security sandbox, RNG, and PCI/PCIe topology arguments.
func buildQEMUMachineArgs(env *TargetEnv, ramMemPath string, ramShare bool, forSnapshot bool) (args []string, hotplugBus string) {
	shareStr := "off"
	if ramShare {
		shareStr = "on"
	}

	var machineSpec string
	switch env.Target.Arch {
	case target.ArchX86_64:
		machineSpec = "pc,usb=off,vmport=off,smbus=off,sata=off,hpet=off,i8042=off,graphics=off,fd-bootchk=off"
	case target.ArchAArch64:
		if env.AccelFlag == "kvm" || env.AccelFlag == "hvf" {
			machineSpec = "virt,highmem=on,gic-version=host"
		} else {
			machineSpec = "virt,highmem=on,gic-version=max"
		}
		if forSnapshot {
			hotplugBus = "rp0"
		}
	case target.ArchRISCV64:
		machineSpec = "virt"
		if forSnapshot {
			hotplugBus = "rp0"
		}
	case target.ArchPPC64LE:
		machineSpec = "pseries"
	case target.ArchLoongArch64:
		machineSpec = "virt"
		if forSnapshot {
			hotplugBus = "rp0"
		}
	default:
		machineSpec = "virt"
	}

	if ramMemPath != "" {
		machineSpec += ",memory-backend=ram"
	}

	args = append(args,
		"-M", machineSpec,
		"-m", fmt.Sprintf("%dM", vmRAMMB),
		"-smp", "2",
	)
	args = append(args, qemuSandboxArgs()...)
	args = append(args,
		"-no-user-config",
		"-nographic",
		"-nodefaults",
		"-no-reboot",
		"-nic", "none",
	)

	if ramMemPath != "" {
		args = append(args, "-object", fmt.Sprintf("memory-backend-file,id=ram,mem-path=%s,size=%d,share=%s", ramMemPath, vmRAMBytes, shareStr))
	}

	// Accelerator & CPU model per host accel and guest arch.
	switch env.AccelFlag {
	case "kvm":
		if env.Target.Arch == target.ArchX86_64 {
			args = append(args, "-accel", "kvm", "-cpu", "max,migratable=on")
		} else {
			args = append(args, "-accel", "kvm", "-cpu", "host")
		}
	case "hvf":
		args = append(args, "-accel", "hvf", "-cpu", "host")
	case "whpx":
		args = append(args, "-accel", "whpx", "-cpu", "max")
	case "nvmm":
		args = append(args, "-accel", "nvmm", "-cpu", "max")
	default:
		args = append(args, "-accel", "tcg,tb-size=32")
		switch env.Target.Arch {
		case target.ArchAArch64:
			args = append(args, "-cpu", "cortex-a72")
		case target.ArchRISCV64:
			args = append(args, "-cpu", "rv64")
		case target.ArchPPC64LE:
			args = append(args, "-cpu", "power9")
		case target.ArchLoongArch64:
			args = append(args, "-cpu", "la464")
		}
	}

	// Virtio serial + RNG devices.
	args = append(args, "-device", "virtio-serial-pci")
	args = append(args, qemuRNGObjectArgs()...)
	args = append(args, "-device", "virtio-rng-pci,rng=rng0")

	if hotplugBus != "" {
		args = append(args, "-device", fmt.Sprintf("pcie-root-port,id=%s,slot=0", hotplugBus))
	}

	return args, hotplugBus
}

func linuxKernelCmdline(arch target.Arch) string {
	switch arch {
	case target.ArchX86_64:
		return "quiet loglevel=0 panic=-1 rdinit=/init i8042.nokbd i8042.noaux 8250.nr_uarts=0 no_timer_check tsc=reliable noreplace-smp"
	default:
		return "quiet loglevel=0 panic=-1 rdinit=/init"
	}
}

func isDiskImagePath(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	switch ext {
	case ".img", ".raw", ".qcow2", ".iso":
		return true
	default:
		return false
	}
}
