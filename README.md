# BinBrowse — MicroVM Binary Browser Prototype

A minimal working browser where websites are **compiled Linux x86_64 ELF binaries** delivered over HTTP and executed as **PID 1 inside an isolated, ephemeral QEMU MicroVM**—with zero HTML, CSS, or JavaScript.

## Architecture

```
Origin HTTP Server (binserve)
  GET /       -> home.elf   (Content-Type: application/x-binbrowse-elf)
  GET /paint  -> paint.elf
  GET /life   -> life.elf
  GET /api/*  -> JSON API (reachable only via host capability broker)
        │
        ▼ HTTP/1.1 + SHA-256 ETag cache
Browser Host (binbrowse — Go + SDL2 native Wayland/X11 window)
  • Verifies ELF magic + SHA-256 content-addressed cache
  • Packs fetched ELF in-memory as /init inside an uncompressed newc CPIO initramfs
  • Launches isolated QEMU MicroVM (-nic none, -nodefaults, -m 128M, -smp 2)
    - Uses KVM (-accel kvm -cpu host) when /dev/kvm is present, falls back to TCG
  • Maps 16 MiB double-buffered RGBA32 ivshmem-plain region (/dev/shm)
  • Brokers capability IPC over virtio-serial UNIX socket:
      Host -> Guest: Hello, MouseMove, MouseButton, Key, FetchResp, Shutdown
      Guest -> Host: Ready, Present (zero-copy swap), SetTitle, Navigate, FetchReq, Log
        │
        ├─ ivshmem-plain PCI BAR2 (zero-copy double-buffered 960x600 RGBA32)
        └─ virtio-serial /dev/vport0p1 (framed binary RPC)
        ▼
Sandboxed MicroVM Guest
  • PID 1 is the downloaded static Linux ELF binary itself (built with pkg/guest)
  • Zero virtual NICs, zero host disks, zero shell, zero libc
  • Hyperlinks call rt.Navigate("/paint") -> host kills VM #1 and boots fresh VM #2
  • API calls use rt.Fetch("/api/time")   -> host enforces same-origin & proxies HTTP
```

## Quick Start

```bash
# Build everything (static ELF apps + origin server + SDL2 browser host)
make all

# Launch the interactive browser (auto-starts binserve + opens native SDL2 window)
chmod +x run.sh
./run.sh

# Or run the automated headless end-to-end test (boots all 3 apps + saves PNG screenshots)
make test
```

## Project Layout

- `pkg/proto/proto.go` — Shared-memory layout & length-prefixed binary IPC protocol
- `pkg/cpio/cpio.go` — Pure-Go `newc` initramfs packer
- `pkg/gfx/` — Zero-dependency RGBA32 2D renderer + embedded 8x8 bitmap font
- `pkg/guest/runtime.go` — Guest PID-1 bootstrap, `ivshmem` PCI BAR2 `mmap`, `virtio-serial` RPC
- `cmd/binserve/main.go` — Origin HTTP server serving compiled ELF apps + `/api/time`
- `cmd/binbrowse/` — MicroVM manager (`vm.go`), browser chrome (`chrome.go`), SDL2 UI (`ui_sdl.go`), CLI & E2E runner (`main.go`)
- `apps/home`, `apps/paint`, `apps/life` — Three sample compiled ELF web apps

## Production Evolution Path

To take this from prototype to production-grade latency and graphics:
1. **Sub-10ms tab boot:** Replace cold QEMU boot with **Firecracker / Cloud Hypervisor + pre-booted VM memory snapshots** (boot kernel once, inject fetched ELF via `virtio-blk` / `memfd` into a warm snapshot).
2. **3D GPU acceleration:** Swap software `ivshmem` blitting for **VirtIO-GPU + Venus (Vulkan)** or **Rutabaga** command streams for full hardware-accelerated 3D/shaders inside the MicroVM.
3. **Deduplicated delivery:** Serve ELF apps with content-addressed base layers (e.g., shared runtime/UI toolkit layers mounted via read-only `EROFS` + HTTP range demand paging) so per-site downloads shrink to kilobytes.
4. **Accessibility & SEO:** Add an optional host-side semantics tree RPC (similar to AccessKit) and lightweight HTTP metadata headers for link previews/crawlers.
