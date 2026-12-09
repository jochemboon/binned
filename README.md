# Binned (BinBrowse) — MicroVM Binary Browser

A native web browser where websites are **statically linked Linux `x86_64` ELF binaries** delivered over HTTP and executed inside **isolated, ephemeral QEMU/KVM MicroVMs**—with zero HTML, CSS, or JavaScript.

Pages can be written in any language that compiles to a static Linux ELF (Go, C, Rust, etc.) and range from 2D productivity apps to hardware-accelerated 3D engines like **DOOM**, **Quake III Arena (ioquake3)**, and **Voidworks**.

---

## Architecture Overview

```text
Origin HTTP Server (cmd/binserve)
  GET /          -> home.elf      (Content-Type: application/x-binbrowse-elf)
  GET /todo      -> todo.elf
  GET /doom      -> doom.elf
  GET /quake3    -> quake3.elf
  GET /voidworks -> voidworks.elf
  GET /api/*     -> JSON API      (reachable only via host capability broker)
        │
        ▼ HTTP/1.1 + SHA-256 ETag + streamed gzip (< 16 MiB)
Browser Host (cmd/binbrowse — Go + SDL2 + OpenGL 3.3 Core Compositor)
  • Validates ELF header/size (≤ 128 MiB) & stores in 0700 SHA-256 LRU cache (~/.cache/binned)
  • Restores a fresh Copy-on-Write MicroVM from a verified Zygote snapshot (~55 ms)
    (falls back to cold in-memory newc CPIO initramfs boot if needed)
  • Hotplugs an exclusive 64 MiB ivshmem-plain PCI device (/dev/shm) per VM
  • Brokers input, navigation, GPU rendering, and same-origin HTTP over virtio-serial
        │
        ├─ ivshmem-plain PCI BAR2 (64 MiB zero-copy shared memory)
        │    • 3 × 15 MiB triple-buffered RGBA32 2D framebuffers (up to 2560×1440)
        │    • 2 ×  8 MiB ping-pong OpenGL command stream ring buffers
        └─ virtio-serial /dev/vport0p1 (length-prefixed binary RPC)
             • Host -> Guest: Hello, MouseMove/Button/Wheel, Key, Resize, FetchResp, ExecChunk, Shutdown
             • Guest -> Host: Ready, Present, SetTitle, Navigate, FetchReq, GPUUploadMesh, GPUScene, GLSubmit, MouseLock, Log
        ▼
Sandboxed MicroVM Guest (QEMU/KVM — -nic none, -nodefaults, seccomp sandbox)
  • Zygote PID 1 loads the fetched ELF into an anonymous memfd, drops to uid/gid 65534,
    strips capabilities + enables PR_SET_NO_NEW_PRIVS, and execve()s the page in-place
  • Zero virtual NICs, zero host disks, zero shell, zero root filesystem
  • Navigating kills the current MicroVM and restores a brand-new isolated MicroVM
  • API calls go through Fetch() IPC -> host enforces same-origin & proxies HTTP
```

---

## How the Technology Works

### 1. Copy-on-Write Snapshot & Zygote MicroVM Boot
Cold-booting a full Linux kernel on every link click would be too slow for browsing. Binned solves this with a tiny (~72 KB) static musl C **Zygote** loader (`pkg/zygote/src/zygote.c`) paired with QEMU's `x-ignore-shared` snapshots (`cmd/binbrowse/snapshot.go`):

1. **Template Snapshot (once per kernel/zygote version):** A template MicroVM boots Linux with `zygote.elf` as `/init`, mounts `/proc`, `/sys`, `/dev`, and `/tmp`, brings up `lo` (`127.0.0.1`), opens `/dev/vport0p1`, sends `MsgZygoteReady`, and blocks. The host saves a sparse `384 MiB` RAM image + `~350 KB` `vmstate` file along with a SHA-256 manifest.
2. **Per-Page CoW Restore (~55 ms):** On every tab open or navigation, `SnapshotManager` verifies the snapshot hashes and launches a fresh QEMU process backed by the snapshot RAM with `share=off` (`MAP_PRIVATE` Copy-on-Write). Kernel memory pages are shared read-only across VMs while all writes remain strictly private.
3. **ELF Injection & In-Place `execve`:** The host hotplugs a brand-new `64 MiB` `ivshmem-plain` PCI device into the restored VM, copies the fetched ELF into shared memory, and sends `MsgExecChunk`. Zygote triggers a PCI rescan if needed, copies the ELF into an anonymous `memfd`, drops privileges, closes its control/SHM descriptors, and executes the untrusted page binary in-place as PID 1 via `execve`.
4. **Cold-Boot Fallback:** If snapshot boot is unavailable, `pkg/cpio` packs the fetched ELF directly as `/init` into an uncompressed `newc` CPIO initramfs in memory and cold-boots the MicroVM.

### 2. Zero-Copy Shared Memory (`ivshmem-plain`) & 2D/3D Rendering
Instead of copying pixels over a socket or virtual GPU framebuffer device, each MicroVM shares a `64 MiB` `ivshmem-plain` PCI BAR2 region (`pkg/proto/proto.go`) with the host's native SDL2 + OpenGL 3.3 Core compositor (`cmd/binbrowse/gl_compositor.c`, `cmd/binbrowse/ui_sdl.go`):

| Region | Offset | Size | Purpose |
| :--- | :--- | :--- | :--- |
| Control Header | `0` | `4 KiB` | Magic (`BINBROW1`), atomic host-busy 2D slot index (`SHMHostBusyOff`), atomic GL stream consumed sequence (`SHMGLConsumedSeqOff`) |
| 2D Framebuffers | `4 KiB` – `45 MiB` | `3 × 15 MiB` | Triple-buffered RGBA32 slots (up to `2560×1440`) for tear-free zero-copy 2D software rendering; also used as the transfer buffer during Zygote ELF boot |
| GL Command Ring | `48 MiB` – `64 MiB` | `2 × 8 MiB` | Ping-pong OpenGL command buffers for full 3D engine replay on the host GPU |

Pages can render using any of three host-composited paths:
- **2D Zero-Copy Canvas (`MsgPresent`):** The guest renders RGBA32 pixels into the next free `ivshmem` slot and signals `MsgPresent`. The host uploads the active slot to an OpenGL texture while marking `SHMHostBusyOff` so the guest never overwrites a slot being read.
- **Retained 3D Mesh / Scene RPC (`MsgGPUUploadMesh`, `MsgGPUScene`):** Apps upload vertex meshes once into host GPU VRAM and send compact camera/scene state each frame, optionally alpha-compositing a 2D HUD from `ivshmem` on top (used by `3d` and `classic`).
- **OpenGL 3.3 Command Stream (`MsgGLSubmit`):** Full 3D engines serialize GL resource uploads and draw calls into the `2 × 8 MiB` `ivshmem` ping-pong buffers; the host compositor replays them natively on the host GPU (used by `quake3` and `voidworks`). Resource-mutating packets are flagged `GLSubmitResource` so they are never dropped under backpressure.

### 3. Virtio-Serial Capability IPC
All control messages travel over a framed binary protocol (`1-byte type + 4-byte little-endian length + payload`) across `/dev/vport0p1` backed by a private Unix socket on the host (`pkg/proto/proto.go`):
- **Input & Windowing:** Keyboard, mouse motion/buttons/wheel, pointer lock (`MsgMouseLock` for FPS games), viewport resize, and window title updates.
- **Navigation:** Calling `Navigate(url)` asks the host to tear down the current MicroVM and boot a fresh one for the target URL.
- **Capability-Brokered HTTP (`Fetch`):** Because guests have no virtual NIC (`-nic none`), web API calls are sent as `MsgFetchReq` over virtio-serial. The host enforces same-origin rules, bounds concurrency and response size (`512 KiB`), proxies the HTTP request, and returns `MsgFetchResp`.

### 4. Defense-in-Depth Security Model
Implemented across `cmd/binbrowse/security.go`, `cmd/binbrowse/snapshot.go`, and `pkg/zygote/src/zygote.c`:
- **Hardware VM Isolation:** Each page runs in its own QEMU MicroVM (`-accel kvm`, falling back to TCG with a capped 32 MiB translation buffer) with `-nic none`, `-nodefaults`, `-no-reboot`, and legacy PC peripherals disabled (`usb=off`, `sata=off`, `smbus=off`, `i8042=off`, etc.).
- **Host QEMU Seccomp Sandbox:** QEMU runs with `-sandbox on,obsolete=deny,elevateprivileges=deny,spawn=deny,resourcecontrol=deny`.
- **In-Guest Privilege Drop:** Before `execve` of the fetched ELF, Zygote `chown`s only `/dev/vport0p1` and the `ivshmem` `resource2` sysfs node to `65534:65534` (`nobody`), drops to `uid/gid 65534`, strips all Linux capabilities except `CAP_SYS_RAWIO` (required by the kernel's `pci_mmap_resource` for BAR2 `mmap`), and enables `PR_SET_NO_NEW_PRIVS`.
- **Integrity & Resource Bounds:** Fetched ELFs are validated and capped at `128 MiB`; the content-addressed disk cache (`~/.cache/binned`) enforces `0700` ownership and a `512 MiB` LRU quota; VM snapshots are verified by SHA-256 before `migrate-incoming`; Unix sockets and `O_EXCL` `ivshmem` files use cryptographic random names and `0600`/`0700` permissions; every IPC frame type has a strict maximum payload size.

---

## How Page Binaries Are Created

`make apps` (`Makefile`) compiles all pages into `dist/apps/*.elf` using three language-specific static pipelines:

1. **Go Pages (`home`, `todo`, `3d`, `classic`, `doom`, `paint`, `life`)**
   - Built with `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w"` for zero-dependency static ELFs.
   - Implement `guest.App` (`pkg/guest/runtime.go`) and draw with the pure-Go 2D renderer (`pkg/gfx`, including embedded OpenSans TTF and 8×8 bitmap fonts) or the 3D GPU RPC helpers.
   - External assets are embedded into the binary via `//go:embed` (e.g., `doom1.wad` in `apps/doom/main.go`).

2. **C Page (`quake3.elf`)**
   - Built by `apps/quake3/build.sh` using a static `musl-gcc` toolchain (`-static -s`).
   - Compiles `ioquake3` (engine, botlib, internal zlib/jpeg, GL1 renderer) with custom Binned platform/input/GL shims (`apps/quake3/binned_*.c`), renaming `main` via `-Dmain=ioq3_main` so `binned_main.c` initializes the MicroVM first.
   - Packages compiled QVM game modules (`cgame.qvm`, `qagame.qvm`, `ui.qvm`) and `autoexec.cfg` into `pak1_binq3.pk3`, then embeds both `pak0.pk3` and `pak1_binq3.pk3` directly into `.rodata` via `.incbin` (`apps/quake3/assets_embed.S`), extracting them into `/tmp` on boot.

3. **Rust Page (`voidworks.elf`)**
   - Built by `apps/voidworks/build.sh` with Cargo targeting `x86_64-unknown-linux-musl` and `RUSTFLAGS="-C target-feature=+crt-static"` (using `musl-gcc` for C dependencies).
   - Compiled with `--features binned`, which enables a custom `miniquad` Binned graphics/windowing backend streaming OpenGL commands over `ivshmem` and bundles the game server in-process over guest loopback.

The origin server (`cmd/binserve/main.go`) maps routes to `dist/apps/*.elf`, caches only lightweight metadata (SHA-256, size, mtime), and streams binaries over HTTP with `Content-Type: application/x-binbrowse-elf`, strong `ETag` caching, and on-the-fly gzip compression for binaries under `16 MiB`.

---

## Included Page Apps

| Route | Binary | Language | Rendering Path | Description |
| :--- | :--- | :--- | :--- | :--- |
| `/`, `/home` | `home.elf` | Go | 2D `ivshmem` | Launcher home page with app cards & `/api/time` capability fetch demo |
| `/todo` | `todo.elf` | Go | 2D `ivshmem` | Notes, checklists, and cards UI |
| `/paint` | `paint.elf` | Go | 2D `ivshmem` | Interactive zero-copy drawing canvas |
| `/life` | `life.elf` | Go | 2D `ivshmem` | Conway's Game of Life simulation |
| `/3d` | `3d.elf` | Go | 3D Mesh RPC | Hardware-accelerated 3D engine demo |
| `/classic` | `classic.elf` | Go | 3D Mesh RPC + 2D HUD | Voxel sandbox inspired by Classic 0.30 |
| `/doom` | `doom.elf` | Go (`gore`) | 2D `ivshmem` | Native DOOM (1993) with embedded shareware `doom1.wad` |
| `/quake3`, `/q3` | `quake3.elf` | C (`ioquake3`) | OpenGL 3.3 Stream | Quake III Arena Demo with hardware OpenGL stream replay |
| `/voidworks`, `/spacerpg` | `voidworks.elf` | Rust (`miniquad`) | OpenGL 3.3 Stream | SpaceRPG client & in-VM server over OpenGL stream replay |

---

## Quick Start

### Prerequisites
- Linux `x86_64` with `qemu-system-x86_64` (KVM via `/dev/kvm` strongly recommended; falls back to TCG)
- Readable host Linux kernel image (auto-detected from `/boot/vmlinuz*`, or pass `--kernel /path/to/bzImage`)
- Go 1.26+, SDL2 development libraries (`libsdl2-dev` / `SDL2-devel`), OpenGL headers, and a C compiler for cgo
- *Optional (only for rebuilding `zygote.elf`, `quake3.elf`, or `voidworks.elf`):* `third_party/toolchain/musl`, `third_party/ioq3`, `third_party/q3demo/pak0.pk3`, and `third_party/voidworks` (excluded from git via `.gitignore`; a prebuilt `pkg/zygote/zygote.elf` is checked in).

### Build & Run

```bash
# Build static ELF page apps, binserve, and the SDL2/OpenGL browser host (dist/binned)
make all

# Launch binserve + open the native SDL2 browser window
./run.sh

# Run automated headless end-to-end MicroVM verification (saves PNGs to dist/shots)
make test

# Run Go unit tests & benchmarks
go test ./...
```

---

## Project Layout

- `pkg/proto/` — `ivshmem` memory layout, length-prefixed virtio-serial framing, and IPC message codecs
- `pkg/cpio/` — Pure-Go uncompressed `newc` CPIO initramfs builder (cold-boot & Zygote initrd)
- `pkg/zygote/` — Static musl C Zygote PID 1 loader (`src/zygote.c`) and embedded `zygote.elf`
- `pkg/guest/` — Go MicroVM guest runtime (`App` interface, PCI BAR2 `mmap`, virtio-serial event loop)
- `pkg/gfx/` — Pure-Go RGBA32 2D canvas, anti-aliased vector shapes, bitmap font, and embedded TTF renderer
- `cmd/binserve/` — Origin HTTP server delivering ELF apps (`application/x-binbrowse-elf`) and `/api/time`
- `cmd/binbrowse/` — Browser host: QEMU/KVM VM lifecycle (`vm.go`), CoW snapshot manager (`snapshot.go`), security controls (`security.go`), browser chrome (`chrome.go`), SDL2 UI (`ui_sdl.go`), and OpenGL 3.3 compositor (`gl_compositor.c`)
- `apps/` — Compiled ELF web apps (`home`, `todo`, `paint`, `life`, `3d`, `classic`, `doom`, `quake3`, `voidworks`)
