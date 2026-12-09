package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"binbrowse/pkg/gfx"
	"binbrowse/pkg/guest"
	"binbrowse/pkg/proto"
)

type HomeApp struct {
	rt *guest.Runtime

	mx, my     int
	bootTime   time.Time
	frames     uint64
	netIfaces  string
	memTotalKB string

	fetchStatus string
	fetchBody   string
	fetchBusy   bool

	cardTelemetry gfx.Rect
	btnTodo       gfx.Rect
	btn3D         gfx.Rect
	btnClassic    gfx.Rect
	btnDoom       gfx.Rect
	btnPaint      gfx.Rect
	btnLife       gfx.Rect
	btnFetch      gfx.Rect
	padX          int
	contentW      int
}

func (a *HomeApp) Init(rt *guest.Runtime) {
	a.rt = rt
	a.bootTime = time.Now()
	a.netIfaces = readNetIfaces()
	a.memTotalKB = readMemTotal()
	a.fetchStatus = "Click button to test host-proxied Fetch (VM has NO NIC!)"
	a.layout(rt.Width, rt.Height)

	rt.SetTitle("Binned Home — Native ELF MicroVM")
	rt.Log("HomeApp initialized: PID=%d kernel=%s net=%s", rt.PID, rt.Kernel, a.netIfaces)
}

func (a *HomeApp) OnResize(w, h int) {
	a.layout(w, h)
}

func (a *HomeApp) layout(w, h int) {
	a.contentW = min(w-64, 1000)
	if a.contentW < 420 {
		a.contentW = max(300, w-24)
	}
	a.padX = (w - a.contentW) / 2
	if a.padX < 12 {
		a.padX = 12
	}

	a.cardTelemetry = gfx.Rect{X: a.padX, Y: 132, W: a.contentW, H: 174}
	gap := 16
	cardW := (a.contentW - gap*2) / 3
	rightW := a.contentW - cardW*2 - gap*2
	a.btnTodo = gfx.Rect{X: a.padX, Y: 342, W: cardW, H: 92}
	a.btn3D = gfx.Rect{X: a.padX + cardW + gap, Y: 342, W: cardW, H: 92}
	a.btnClassic = gfx.Rect{X: a.padX + (cardW+gap)*2, Y: 342, W: rightW, H: 92}
	a.btnDoom = gfx.Rect{X: a.padX, Y: 448, W: cardW, H: 92}
	a.btnPaint = gfx.Rect{X: a.padX + cardW + gap, Y: 448, W: cardW, H: 92}
	a.btnLife = gfx.Rect{X: a.padX + (cardW+gap)*2, Y: 448, W: rightW, H: 92}
	a.btnFetch = gfx.Rect{X: a.padX, Y: 558, W: min(280, a.contentW), H: 44}
}

func (a *HomeApp) OnMouseMove(x, y int, _ uint8) {
	prevHover := a.hoverID(a.mx, a.my)
	a.mx, a.my = x, y
	if a.hoverID(x, y) != prevHover {
		a.rt.RequestRedraw()
	}
}

func (a *HomeApp) OnMouseButton(x, y int, button uint8, down bool) {
	if !down || button != proto.MouseLeft {
		return
	}
	switch {
	case a.btnTodo.Contains(x, y):
		a.rt.Log("Navigating to /todo")
		a.rt.Navigate("/todo")
	case a.btn3D.Contains(x, y):
		a.rt.Log("Navigating to /3d")
		a.rt.Navigate("/3d")
	case a.btnClassic.Contains(x, y):
		a.rt.Log("Navigating to /classic")
		a.rt.Navigate("/classic")
	case a.btnDoom.Contains(x, y):
		a.rt.Log("Navigating to /doom")
		a.rt.Navigate("/doom")
	case a.btnPaint.Contains(x, y):
		a.rt.Log("Navigating to /quake3")
		a.rt.Navigate("/quake3")
	case a.btnLife.Contains(x, y):
		a.rt.Log("Navigating to /voidworks")
		a.rt.Navigate("/voidworks")
	case a.btnFetch.Contains(x, y) && !a.fetchBusy:
		a.fetchBusy = true
		a.fetchStatus = "Fetching /api/time via virtio-serial capability broker..."
		a.rt.RequestRedraw()
		go func() {
			t0 := time.Now()
			res := a.rt.Fetch("/api/time")
			dt := time.Since(t0).Round(time.Millisecond)
			if res.Err != nil {
				a.fetchStatus = fmt.Sprintf("Fetch error (%v): %v", dt, res.Err)
				a.fetchBody = ""
			} else {
				a.fetchStatus = fmt.Sprintf("HTTP %d via host IPC in %v", res.Status, dt)
				a.fetchBody = strings.TrimSpace(string(res.Body))
			}
			a.fetchBusy = false
			a.rt.RequestRedraw()
		}()
	}
}

func (a *HomeApp) OnKey(_ uint32, _ rune, _ bool, _ uint8) {}

func (a *HomeApp) OnTick(_ time.Time) {
	a.rt.RequestRedraw()
}

func (a *HomeApp) hoverID(x, y int) int {
	switch {
	case a.btnTodo.Contains(x, y):
		return 1
	case a.btn3D.Contains(x, y):
		return 2
	case a.btnClassic.Contains(x, y):
		return 6
	case a.btnDoom.Contains(x, y):
		return 7
	case a.btnPaint.Contains(x, y):
		return 3
	case a.btnLife.Contains(x, y):
		return 4
	case a.btnFetch.Contains(x, y):
		return 5
	default:
		return 0
	}
}

func (a *HomeApp) Render(c *gfx.Canvas) {
	a.frames++
	px := a.padX

	// Background gradient (matches Firefox Dark New Tab aesthetic)
	c.FillGradientV(0, 0, c.W, c.H, gfx.Hex(0x1C1B22), gfx.Hex(0x14131A))

	// Hero Header
	c.DrawText(px, 32, "BINNED", 3, gfx.Hex(0xFBFBFE))
	c.FillRoundedRect(px+168, 32, 196, 26, 6, gfx.Hex(0x0060DF))
	c.DrawTextCentered(gfx.Rect{X: px + 168, Y: 32, W: 196, H: 26}, "MICROVM NATIVE ELF", 1, gfx.Hex(0xFBFBFE))

	c.DrawText(px, 70, "Zero HTML. Zero CSS. Zero JavaScript.", 2, gfx.Hex(0xCFCFD8))
	c.DrawText(px, 96, fmt.Sprintf("Compiled %s/%s ELF running as PID %d inside an isolated MicroVM,", runtime.GOOS, runtime.GOARCH, a.rt.PID), 1, gfx.Hex(0x8F8F9D))
	c.DrawText(px, 112, "writing straight into host-shared ivshmem RAM over PCI BAR2 (resize window freely!).", 1, gfx.Hex(0x8F8F9D))

	// Telemetry Card
	card := a.cardTelemetry
	c.FillRoundedRect(card.X, card.Y, card.W, card.H, 10, gfx.Hex(0x2B2A33))
	c.StrokeRect(card.X, card.Y, card.W, card.H, 1, gfx.Hex(0x42414D))

	c.DrawText(card.X+20, card.Y+16, "LIVE SANDBOX TELEMETRY (READ FROM INSIDE THE GUEST KERNEL)", 1, gfx.Hex(0x00DDFF))
	c.FillRect(card.X+20, card.Y+34, card.W-40, 1, gfx.Hex(0x3A3944))

	uptime := time.Since(a.bootTime).Round(time.Second)
	rows := [][2]string{
		{"Guest PID & Arch:", fmt.Sprintf("PID %d  |  %s/%s  |  %d vCPUs", a.rt.PID, runtime.GOOS, runtime.GOARCH, runtime.NumCPU())},
		{"Guest Kernel:", a.rt.Kernel},
		{"VM Memory Cap:", a.memTotalKB},
		{"Network Interfaces:", a.netIfaces + "  (ZERO virtual NICs attached)"},
		{"Display Transport:", fmt.Sprintf("ivshmem-plain PCI BAR2 (%dx%d RGBA32, double-buffered)", c.W, c.H)},
		{"Control & IPC:", fmt.Sprintf("virtio-serial (/dev/vport0p1)  |  Uptime: %v  |  Frames: %d", uptime, a.frames)},
	}
	maxValChars := max(20, (card.W-220)/8)
	for i, row := range rows {
		ry := card.Y + 48 + i*21
		c.DrawText(card.X+20, ry, row[0], 1, gfx.Hex(0x9E9EAC))
		val := row[1]
		if len(val) > maxValChars {
			val = val[:maxValChars-3] + "..."
		}
		c.DrawText(card.X+200, ry, val, 1, gfx.Hex(0xFBFBFE))
	}

	// Section header
	c.DrawText(px, 322, "CLICK AN APP BELOW TO HOT-SWAP TO A FRESH ISOLATED BINARY MICROVM:", 1, gfx.Hex(0x9E9EAC))

	// 3x2 App Launch Cards
	a.drawAppCard(c, a.btnTodo, a.btnTodo.Contains(a.mx, a.my),
		gfx.Hex(0x6366F1), "NOTES (/todo)",
		"Open Sans cards & checklists",
		"Boot todo.elf ->")

	a.drawAppCard(c, a.btn3D, a.btn3D.Contains(a.mx, a.my),
		gfx.Hex(0xA855F7), "3D ENGINE (/3d)",
		"120Hz OpenGL 3.3 from MicroVM",
		"Boot 3d.elf ->")

	a.drawAppCard(c, a.btnClassic, a.btnClassic.Contains(a.mx, a.my),
		gfx.Hex(0x6CD440), "CLASSIC 0.30",
		"Voxel sandbox + GPU chunks",
		"Boot classic.elf ->")

	a.drawAppCard(c, a.btnDoom, a.btnDoom.Contains(a.mx, a.my),
		gfx.Hex(0xEF4444), "DOOM (/doom)",
		"1993 Shareware v1.9 in MicroVM",
		"Boot doom.elf ->")

	a.drawAppCard(c, a.btnPaint, a.btnPaint.Contains(a.mx, a.my),
		gfx.Hex(0xF97316), "QUAKE 3 (/quake3)",
		"Real ioquake3 + 1999 pak0.pk3",
		"Boot quake3.elf ->")

	a.drawAppCard(c, a.btnLife, a.btnLife.Contains(a.mx, a.my),
		gfx.Hex(0x00DDFF), "VOIDWORKS",
		"SpaceRPG Rust + local server",
		"Boot voidworks.elf ->")

	// Capability Fetch Button + Output
	fetchHover := a.btnFetch.Contains(a.mx, a.my)
	btnBg := gfx.Hex(0x0060DF)
	if fetchHover {
		btnBg = gfx.Hex(0x0250BB)
	}
	if a.fetchBusy {
		btnBg = gfx.Hex(0x52525E)
	}
	c.FillRoundedRect(a.btnFetch.X, a.btnFetch.Y, a.btnFetch.W, a.btnFetch.H, 8, btnBg)
	c.DrawTextCentered(a.btnFetch, "CAPABILITY FETCH /api/time", 1, gfx.Hex(0xFBFBFE))

	// Fetch readout
	tx := a.btnFetch.X + a.btnFetch.W + 18
	availChars := max(20, (px+a.contentW-tx)/8)
	statusLine := a.fetchStatus
	if len(statusLine) > availChars {
		statusLine = statusLine[:availChars-3] + "..."
	}
	c.DrawText(tx, a.btnFetch.Y+8, statusLine, 1, gfx.Hex(0x00DDFF))
	if a.fetchBody != "" {
		body := a.fetchBody
		if len(body) > availChars {
			body = body[:availChars-3] + "..."
		}
		c.DrawText(tx, a.btnFetch.Y+28, body, 1, gfx.Hex(0xCFCFD8))
	}
}

func (a *HomeApp) drawAppCard(c *gfx.Canvas, r gfx.Rect, hover bool, accent gfx.Color, title, sub, cta string) {
	bg := gfx.Hex(0x2B2A33)
	border := gfx.Hex(0x42414D)
	if hover {
		bg = gfx.Hex(0x353440)
		border = accent
	}
	c.FillRoundedRect(r.X, r.Y, r.W, r.H, 10, bg)
	c.StrokeRect(r.X, r.Y, r.W, r.H, 2, border)
	c.FillRect(r.X, r.Y, 6, r.H, accent)

	scale := 2
	if len(title)*16 > r.W-36 {
		scale = 1
	}
	c.DrawText(r.X+22, r.Y+14, title, scale, gfx.Hex(0xFBFBFE))
	c.DrawText(r.X+22, r.Y+42, sub, 1, gfx.Hex(0xCFCFD8))
	c.DrawText(r.X+22, r.Y+66, cta, 1, accent)
}

func readNetIfaces() string {
	b, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return "none"
	}
	var names []string
	lines := strings.Split(string(b), "\n")
	for _, line := range lines[2:] {
		if idx := strings.IndexByte(line, ':'); idx > 0 {
			names = append(names, strings.TrimSpace(line[:idx]))
		}
	}
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

func readMemTotal() string {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return "unknown"
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "MemTotal:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "MemTotal:"))
		}
	}
	return "unknown"
}

func main() {
	guest.Run(&HomeApp{}, time.Second)
}
