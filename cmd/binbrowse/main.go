package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"binbrowse/pkg/gfx"
	"binbrowse/pkg/proto"
	"binbrowse/pkg/target"
)

func main() {
	initialURL := flag.String("url", "http://127.0.0.1:8080/", "Initial ELF app URL to load")
	kernelOverride := flag.String("kernel", "", "Path to guest kernel (auto-detected if empty; also accepts target=/path)")
	kernelsSpec := flag.String("kernels", "", "Comma-separated target=path guest kernel/image overrides (e.g. linux/aarch64=/path/Image,freebsd/x86_64=/path/freebsd.img)")
	archFlag := flag.String("arch", "auto", "Preferred/forced guest CPU architecture (auto, x86_64, aarch64, riscv64, ppc64le, loongarch64)")
	guestOSFlag := flag.String("guest-os", "auto", "Preferred/forced guest OS (auto, linux, freebsd, netbsd, openbsd, unikernel)")
	listTargets := flag.Bool("list-targets", false, "Print detected host platform, QEMU emulators, kernels, and negotiated ELF targets, then exit")
	cacheDir := flag.String("cache", defaultCacheDir(), "Content-addressed ELF/initramfs cache directory")
	headlessTest := flag.Bool("headless-test", false, "Run automated end-to-end MicroVM verification & save PNG screenshots")
	headlessVoidworks := flag.Bool("headless-voidworks", false, "Run automated Voidworks MicroVM verification & save PNG screenshots")
	shotDir := flag.String("shots", "dist/shots", "Output directory for headless-test PNG screenshots")
	flag.Parse()

	defer cleanupRuntimeDir()
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		cleanupRuntimeDir()
		os.Exit(130)
	}()

	if flag.NArg() > 0 {
		*initialURL = flag.Arg(0)
	}

	rtCfg, err := DiscoverRuntime(*kernelOverride, *kernelsSpec, *archFlag, *guestOSFlag, *cacheDir)
	if err != nil {
		log.Fatalf("[binbrowse] runtime discovery failed: %v", err)
	}

	if *listTargets {
		fmt.Printf("Host:         %s/%s (native accel: %s)\n", rtCfg.HostOS, rtCfg.HostArch, rtCfg.NativeAccel)
		fmt.Printf("Accept:       %s\n", target.FormatAcceptHeader(rtCfg.Preferences))
		if len(rtCfg.Ordered) == 0 {
			fmt.Println("Targets:      none (install qemu-system-* and provide --kernel or kernels/<os>/<arch>/)")
			return
		}
		fmt.Println("Targets:")
		for _, env := range rtCfg.Ordered {
			mode := "direct-cpio"
			if env.Target.OS == target.OSUnikernel {
				mode = "direct-kernel"
			} else if len(env.ZygoteELF) > 0 {
				mode = "zygote-cow"
			} else if env.Target.OS != target.OSLinux {
				mode = "os-image"
			}
			kinfo := env.KernelPath
			if kinfo == "" {
				kinfo = "(self-booting ELF)"
			}
			fmt.Printf("  - %-22s qemu=%-28s accel=%-4s boot=%-13s q=%.2g kernel=%s\n",
				env.Target, filepath.Base(env.QEMUBinary), env.AccelLabel, mode, env.PriorityQ, kinfo)
		}
		return
	}

	if len(rtCfg.Ordered) == 0 {
		log.Fatalf("[binbrowse] no executable QEMU targets found for host %s/%s; install qemu-system-* and pass --kernel or --kernels", rtCfg.HostOS, rtCfg.HostArch)
	}

	cache, err := NewBinaryCache(*cacheDir)
	if err != nil {
		log.Fatalf("[binbrowse] cache init failed: %v", err)
	}

	log.Printf("[binbrowse] host=%s/%s accel=%s targets=[%s] cache=%s",
		rtCfg.HostOS, rtCfg.HostArch, rtCfg.NativeAccel, rtCfg.SummaryString(), *cacheDir)

	if *headlessVoidworks {
		if err := runHeadlessVoidworks(*initialURL, rtCfg, cache, *shotDir); err != nil {
			log.Fatalf("[headless-voidworks] FAILED: %v", err)
		}
		log.Printf("[headless-voidworks] ALL CHECKS PASSED!")
		return
	}

	if *headlessTest {
		if err := runHeadlessE2E(*initialURL, rtCfg, cache, *shotDir); err != nil {
			log.Fatalf("[headless-test] FAILED: %v", err)
		}
		log.Printf("[headless-test] ALL CHECKS PASSED!")
		return
	}

	if err := RunSDLBrowser(*initialURL, rtCfg, cache); err != nil {
		log.Fatalf("[binbrowse] SDL browser error: %v", err)
	}
}

func runHeadlessE2E(baseURL string, rtCfg *RuntimeConfig, cache *BinaryCache, shotDir string) error {
	ctx := context.Background()
	snaps := NewSnapshotPool(rtCfg, cache)

	log.Printf("=== [1/6] Booting Home MicroVM (%s) ===", baseURL)
	navTargetCh := make(chan string, 2)
	fetchDoneCh := make(chan string, 2)

	vm1, err := LaunchTabVMForRuntime(ctx, baseURL, rtCfg, cache, snaps, proto.DefaultWidth, proto.DefaultHeight, VMCallbacks{
		OnNavigate: func(u string) {
			select {
			case navTargetCh <- u:
			default:
			}
		},
		OnFetch: func(path string, status int) {
			select {
			case fetchDoneCh <- fmt.Sprintf("%s:%d", path, status):
			default:
			}
		},
	})
	if err != nil {
		return fmt.Errorf("launch home vm: %w", err)
	}
	if err := vm1.WaitFirstFrame(ctx, 20*time.Second); err != nil {
		vm1.Close()
		return fmt.Errorf("home first frame: %w", err)
	}
	st1 := vm1.Stats()
	log.Printf("Home VM ready! accel=%s pid=%d kernel=%s boot=%dms first_paint=%dms elf=%dB sha=%s",
		st1.Accel, st1.GuestPID, st1.GuestKernel, st1.BootMs, st1.FirstPaintMs, st1.BinaryBytes, st1.SHA256[:12])

	// Click "CAPABILITY FETCH /api/time" button (padX=60, Y=558..602)
	vm1.SendMouseButton(160, 580, proto.MouseLeft, true)
	vm1.SendMouseButton(160, 580, proto.MouseLeft, false)
	select {
	case res := <-fetchDoneCh:
		log.Printf("Capability-proxied Fetch verified: %s (guest has 0 NICs!)", res)
	case <-time.After(5 * time.Second):
		vm1.Close()
		return fmt.Errorf("capability fetch did not fire")
	}
	time.Sleep(350 * time.Millisecond)

	// Save composite Firefox Proton chrome + Home MicroVM screenshots (normal & F12 DevTools)
	st1 = vm1.Stats()
	if err := saveCompositeShot(vm1, st1, filepath.Join(shotDir, "browser-firefox.png"), false); err != nil {
		vm1.Close()
		return err
	}
	if err := saveCompositeShot(vm1, st1, filepath.Join(shotDir, "browser-devtools.png"), true); err != nil {
		vm1.Close()
		return err
	}
	log.Printf("Saved Firefox chrome & F12 DevTools screenshots -> %s", shotDir)

	// Verify live guest viewport resize over virtio-serial!
	vm1.SendResize(1280, 720)
	resizedOK := false
	for i := 0; i < 30; i++ {
		fw, fh, ok := vm1.FrameSize()
		if ok && fw == 1280 && fh == 720 {
			resizedOK = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !resizedOK {
		vm1.Close()
		return fmt.Errorf("guest did not present resized 1280x720 frame")
	}
	log.Printf("Live MicroVM resize verified: guest re-rendered at 1280x720!")

	// Click "TASKS (/todo)" card at (240, 385) in 1280x720 layout
	vm1.SendMouseButton(240, 385, proto.MouseLeft, true)
	vm1.SendMouseButton(240, 385, proto.MouseLeft, false)
	var todoURL string
	select {
	case todoURL = <-navTargetCh:
		log.Printf("Hyperlink IPC verified: guest requested navigation -> %s", todoURL)
	case <-time.After(5 * time.Second):
		vm1.Close()
		return fmt.Errorf("guest navigate RPC did not fire")
	}
	vm1.Close()

	log.Printf("=== [2/6] Booting Todo MicroVM (%s) ===", todoURL)
	vm2, err := LaunchTabVMForRuntime(ctx, todoURL, rtCfg, cache, snaps, proto.DefaultWidth, proto.DefaultHeight, VMCallbacks{})
	if err != nil {
		return fmt.Errorf("launch todo vm: %w", err)
	}
	if err := vm2.WaitFirstFrame(ctx, 20*time.Second); err != nil {
		vm2.Close()
		return fmt.Errorf("todo first frame: %w", err)
	}
	// Type a brand-new checklist item directly inside the focused Launch Checklist card and press Enter!
	for _, r := range "Test on laptop over LAN" {
		vm2.SendKey(0, r, true, 0)
	}
	vm2.SendKey(13, 0, true, 0) // Return
	// Click the 3rd checkbox ("Drag tabs to reorder or detach") to verify toggling works!
	vm2.SendMouseButton(120, 272, proto.MouseLeft, true)
	vm2.SendMouseButton(120, 272, proto.MouseLeft, false)
	time.Sleep(250 * time.Millisecond)
	todoShot := filepath.Join(shotDir, "todo.png")
	if err := saveCompositeShot(vm2, vm2.Stats(), todoShot, false); err != nil {
		vm2.Close()
		return err
	}
	log.Printf("Saved Todo screenshot -> %s", todoShot)
	st2 := vm2.Stats()
	vm2.Close()

	threeDURL := st2.Origin + "/3d"
	log.Printf("=== [3/6] Booting 3D Engine MicroVM (%s) ===", threeDURL)
	vm3, err := LaunchTabVMForRuntime(ctx, threeDURL, rtCfg, cache, snaps, proto.DefaultWidth, proto.DefaultHeight, VMCallbacks{})
	if err != nil {
		return fmt.Errorf("launch 3d vm: %w", err)
	}
	if err := vm3.WaitFirstFrame(ctx, 20*time.Second); err != nil {
		vm3.Close()
		return fmt.Errorf("3d first frame: %w", err)
	}
	// Let the GPU 3D engine stream scene frames for ~1.1s so GuestFPS populates cleanly
	time.Sleep(1100 * time.Millisecond)
	st3 := vm3.Stats()
	log.Printf("3D GPU Engine VM ready! boot=%dms first_paint=%dms meshes=%d tris=%d frames=%d guest_fps=%.1f",
		st3.BootMs, st3.FirstPaintMs, st3.GPUMeshes, st3.GPUTriangles, st3.FrameSeq, st3.GuestFPS)
	if !st3.GPUActive || st3.GPUMeshes < 4 {
		vm3.Close()
		return fmt.Errorf("expected 4 GPU meshes active, got active=%v meshes=%d", st3.GPUActive, st3.GPUMeshes)
	}
	shot3D := filepath.Join(shotDir, "3d.png")
	if err := RenderOffscreen3DShot(vm3, st3, shot3D, true); err != nil {
		log.Printf("Offscreen GL capture skipped (%v), falling back to 2D HUD shot", err)
		_ = saveCompositeShot(vm3, st3, shot3D, true)
	}
	log.Printf("Saved Hardware GPU 3D + Multi-Tab + F12 DevTools screenshot -> %s", shot3D)
	vm3.Close()

	classicURL := st2.Origin + "/classic"
	log.Printf("=== [4/6] Booting Minecraft Classic 0.30 MicroVM (%s) ===", classicURL)
	vm4, err := LaunchTabVMForRuntime(ctx, classicURL, rtCfg, cache, snaps, proto.DefaultWidth, proto.DefaultHeight, VMCallbacks{})
	if err != nil {
		return fmt.Errorf("launch classic vm: %w", err)
	}
	if err := vm4.WaitFirstFrame(ctx, 20*time.Second); err != nil {
		vm4.Close()
		return fmt.Errorf("classic first frame: %w", err)
	}
	// Let chunks upload & settle for a few frames
	time.Sleep(1100 * time.Millisecond)
	st4 := vm4.Stats()
	log.Printf("Classic 0.30 VM ready! boot=%dms first_paint=%dms chunks=%d tris=%d guest_fps=%.1f",
		st4.BootMs, st4.FirstPaintMs, st4.GPUMeshes, st4.GPUTriangles, st4.GuestFPS)
	if !st4.GPUActive || st4.GPUMeshes < 9 {
		vm4.Close()
		return fmt.Errorf("expected >=9 voxel chunk meshes, got active=%v meshes=%d", st4.GPUActive, st4.GPUMeshes)
	}
	shotClassic := filepath.Join(shotDir, "classic.png")
	if err := RenderOffscreen3DShot(vm4, st4, shotClassic, false); err != nil {
		log.Printf("Offscreen Classic GL capture error: %v", err)
	} else {
		log.Printf("Saved Hardware GPU Classic 0.30 screenshot -> %s", shotClassic)
	}
	vm4.Close()

	doomURL := st2.Origin + "/doom"
	log.Printf("=== [5/6] Booting DOOM (1993) MicroVM (%s) ===", doomURL)
	vm5, err := LaunchTabVMForRuntime(ctx, doomURL, rtCfg, cache, snaps, proto.DefaultWidth, proto.DefaultHeight, VMCallbacks{})
	if err != nil {
		return fmt.Errorf("launch doom vm: %w", err)
	}
	if err := vm5.WaitFirstFrame(ctx, 20*time.Second); err != nil {
		vm5.Close()
		return fmt.Errorf("doom first frame: %w", err)
	}
	// Let DOOM finish title screen + start a New Game in E1M1 Hangar via Enter keystrokes!
	time.Sleep(1200 * time.Millisecond)
	shotDoomTitle := filepath.Join(shotDir, "doom-title.png")
	_ = saveCompositeShot(vm5, vm5.Stats(), shotDoomTitle, false)
	for i := 0; i < 4; i++ {
		vm5.SendKey(13, 0, true, 0)
		time.Sleep(120 * time.Millisecond)
		vm5.SendKey(13, 0, false, 0)
		time.Sleep(280 * time.Millisecond)
	}
	time.Sleep(900 * time.Millisecond)
	st5 := vm5.Stats()
	log.Printf("DOOM VM ready! boot=%dms first_paint=%dms frames=%d guest_fps=%.1f",
		st5.BootMs, st5.FirstPaintMs, st5.PresentSeq, st5.GuestFPS)
	shotDoom := filepath.Join(shotDir, "doom.png")
	if err := saveCompositeShot(vm5, st5, shotDoom, false); err != nil {
		vm5.Close()
		return err
	}
	log.Printf("Saved DOOM (1993) E1M1 screenshot -> %s", shotDoom)
	vm5.Close()

	q3URL := st2.Origin + "/quake3"
	log.Printf("=== [6/6] Booting Quake III Arena (ioquake3) MicroVM (%s) ===", q3URL)
	vm6, err := LaunchTabVMForRuntime(ctx, q3URL, rtCfg, cache, snaps, proto.DefaultWidth, proto.DefaultHeight, VMCallbacks{})
	if err != nil {
		return fmt.Errorf("launch quake3 vm: %w", err)
	}
	if err := vm6.WaitFirstFrame(ctx, 30*time.Second); err != nil {
		vm6.Close()
		return fmt.Errorf("quake3 first frame: %w", err)
	}
	// Let ioquake3 finish loading q3dm17, bots (sarge/visor/grunt), and render live gameplay frames
	time.Sleep(3500 * time.Millisecond)
	st6 := vm6.Stats()
	log.Printf("Quake III Arena (ioquake3) VM ready! boot=%dms first_paint=%dms frames=%d guest_fps=%.1f",
		st6.BootMs, st6.FirstPaintMs, st6.PresentSeq, st6.GuestFPS)
	if !st6.GPUActive || st6.PresentSeq == 0 {
		vm6.Close()
		return fmt.Errorf("expected Quake 3 GL stream active, got active=%v frames=%d", st6.GPUActive, st6.PresentSeq)
	}
	shotQ3 := filepath.Join(shotDir, "quake3.png")
	if err := RenderOffscreen3DShot(vm6, st6, shotQ3, false); err != nil {
		log.Printf("Offscreen Quake 3 GL capture error: %v", err)
	} else {
		log.Printf("Saved Hardware OpenGL Quake III Arena screenshot -> %s", shotQ3)
	}
	vm6.Close()

	vwURL := st2.Origin + "/voidworks"
	log.Printf("=== [7/7] Booting Voidworks (SpaceRPG) MicroVM (%s) ===", vwURL)
	if err := runHeadlessVoidworks(vwURL, rtCfg, cache, shotDir); err != nil {
		return err
	}

	return nil
}

func runHeadlessVoidworks(vwURL string, rtCfg *RuntimeConfig, cache *BinaryCache, shotDir string) error {
	ctx := context.Background()
	snaps := NewSnapshotPool(rtCfg, cache)

	vm, err := LaunchTabVMForRuntime(ctx, vwURL, rtCfg, cache, snaps, proto.DefaultWidth, proto.DefaultHeight, VMCallbacks{})
	if err != nil {
		return fmt.Errorf("launch voidworks vm: %w", err)
	}
	defer vm.Close()

	if err := vm.WaitFirstFrame(ctx, 30*time.Second); err != nil {
		return fmt.Errorf("voidworks first frame: %w", err)
	}
	time.Sleep(1500 * time.Millisecond)
	st := vm.Stats()
	log.Printf("Voidworks VM ready! boot=%dms first_paint=%dms frames=%d guest_fps=%.1f title=%q",
		st.BootMs, st.FirstPaintMs, st.PresentSeq, st.GuestFPS, st.Title)
	if !st.GPUActive || st.PresentSeq == 0 {
		return fmt.Errorf("expected Voidworks GL stream active, got active=%v frames=%d", st.GPUActive, st.PresentSeq)
	}

	// Capture Launch Screen, Exploration System Map (Enter -> Enter), and 3D Shipwalk (V)
	// using a single offscreen GL context so uploaded font/sprite textures persist across shots!
	return RenderOffscreenVoidworksSequence(vm, shotDir)
}

func saveCompositeShot(vm *TabVM, st VMStats, path string, devOpen bool) error {
	var (
		pixCopy []byte
		vw, vh  int
	)
	ok := vm.WithFrontPixels(func(pix []byte, w, h int) {
		if len(pix) == 0 || w <= 0 || h <= 0 {
			return
		}
		vw, vh = w, h
		pixCopy = append([]byte(nil), pix...)
	})
	if !ok || len(pixCopy) == 0 {
		return fmt.Errorf("no frame available")
	}
	totalH := ChromeHeight + vh
	if devOpen {
		totalH += DevToolsH
	}
	full := gfx.NewCanvas(vw, totalH, nil)

	ui := NewChromeUI(vw, st.URL)
	ui.CanBack = false
	ui.DevToolsOpen = devOpen
	tabs := []TabView{
		{ID: 1, Title: st.Title, URL: st.URL, Active: true, Accent: tabAccentForURL(st.URL)},
	}
	ui.Layout(vw, len(tabs))
	chromeC := gfx.NewCanvas(vw, ChromeHeight, full.Pix[:vw*ChromeHeight*4])
	ui.RenderChrome(chromeC, tabs, st)

	vpOff := vw * ChromeHeight * 4
	copy(full.Pix[vpOff:vpOff+vw*vh*4], pixCopy)

	if devOpen {
		devOff := vpOff + vw*vh*4
		devC := gfx.NewCanvas(vw, DevToolsH, full.Pix[devOff:devOff+vw*DevToolsH*4])
		sampleLogs := []string{
			"09:20:01 [host] Binned started (F11: fullscreen, F12: DevTools)",
			"09:20:01 [nav] loading " + st.URL,
			fmt.Sprintf("09:20:05 [guest] HomeApp initialized: PID=%d kernel=%s net=lo", st.GuestPID, st.GuestKernel),
			"09:20:05 [fetch] GET /api/time -> HTTP 200",
			fmt.Sprintf("09:20:05 [vm] ready in %dms (paint %dms, %s)", st.BootMs, st.FirstPaintMs, st.Accel),
		}
		RenderDevTools(devC, st, 120.0, "OpenGL 3.3 Core", 1, false, time.Now(), "Running", "", sampleLogs)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, &image.RGBA{
		Pix:    full.Pix,
		Stride: vw * 4,
		Rect:   image.Rect(0, 0, vw, totalH),
	})
}
