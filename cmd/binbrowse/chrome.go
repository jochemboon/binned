package main

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"binbrowse/pkg/gfx"
)

const (
	TabStripH    = 38
	NavBarH      = 46
	BookmarksH   = 28
	ChromeHeight = TabStripH + NavBarH + BookmarksH // 112px Firefox Proton Dark chrome
	DevToolsH    = 212                              // Bottom F12 DevTools drawer height
)

// Firefox Proton Dark palette
var (
	ffTabStripBg   = gfx.Hex(0x1C1B22)
	ffActiveTabBg  = gfx.Hex(0x42414D)
	ffActiveTabHi  = gfx.Hex(0x52525E)
	ffTabHoverBg   = gfx.Hex(0x2E2D38)
	ffToolbarBg    = gfx.Hex(0x2B2A33)
	ffToolbarSep   = gfx.Hex(0x14131A)
	ffHairline     = gfx.Hex(0x3A3944)
	ffUrlBg        = gfx.Hex(0x1C1B22)
	ffUrlBorder    = gfx.Hex(0x4A4A57)
	ffUrlFocusRing = gfx.Hex(0x00DDFF)
	ffHoverBg      = gfx.Hex(0x3E3D49)
	ffTextPrimary  = gfx.Hex(0xFBFBFE)
	ffTextMuted    = gfx.Hex(0xB1B1BE)
	ffTextDim      = gfx.Hex(0x737380)
	ffAccentCyan   = gfx.Hex(0x00DDFF)
	ffAccentBlue   = gfx.Hex(0x0060DF)
	ffAccentOrange = gfx.Hex(0xFF7139)
	ffAccentPink   = gfx.Hex(0xFF4F5E)
	ffAccentGreen  = gfx.Hex(0x3FE1B0)
	ffDevBg        = gfx.Hex(0x18181F)
	ffDevHeaderBg  = gfx.Hex(0x23222B)
)

type TabView struct {
	ID          uint64
	Title       string
	URL         string
	Active      bool
	Loading     bool
	LoadStarted time.Time
	Accent      gfx.Color
}

type TabHitbox struct {
	TabRect   gfx.Rect
	CloseRect gfx.Rect
}

type ChromeUI struct {
	W int

	TabBoxes    []TabHitbox
	BtnNewTab   gfx.Rect
	BtnBack     gfx.Rect
	BtnFwd      gfx.Rect
	BtnReload   gfx.Rect
	URLBox      gfx.Rect
	BtnDevTools gfx.Rect
	BtnFullscr  gfx.Rect
	BmHome      gfx.Rect
	BmTodo      gfx.Rect
	Bm3D        gfx.Rect
	BmClassic   gfx.Rect
	BmDoom      gfx.Rect
	BmQuake3    gfx.Rect
	BmVoidworks gfx.Rect
	BmPaint     gfx.Rect
	BmLife      gfx.Rect

	HoverX, HoverY int

	URLInput     string
	URLFocused   bool
	CanBack      bool
	CanFwd       bool
	Loading      bool
	LoadStarted  time.Time
	StatusMsg    string
	ErrMsg       string
	DevToolsOpen bool

	// Tab drag-and-drop visual feedback
	DraggingTabID uint64
	DropInsertIdx int    // >= 0 renders a glowing vertical insertion marker between tabs
	DragHint      string // optional pill hint ("Release to detach into new window", etc.)

	// Host pointer-lock HUD notice (HIGH-5)
	PointerLockNotice string
}

func NewChromeUI(w int, initialURL string) *ChromeUI {
	ui := &ChromeUI{
		W:             w,
		URLInput:      initialURL,
		HoverX:        -1,
		HoverY:        -1,
		DropInsertIdx: -1,
	}
	ui.Layout(w, 1)
	return ui
}

func (ui *ChromeUI) Layout(w int, tabCount int) {
	ui.W = w
	if tabCount < 1 {
		tabCount = 1
	}

	// Row 1: Dynamic Firefox Proton multi-tab strip
	availTabW := max(120, w-56)
	gap := 4
	tabW := min(230, max(92, (availTabW-gap*(tabCount-1))/tabCount))
	ui.TabBoxes = ui.TabBoxes[:0]
	x := 8
	for i := 0; i < tabCount; i++ {
		tr := gfx.Rect{X: x, Y: 5, W: tabW, H: 30}
		cr := gfx.Rect{X: x + tabW - 24, Y: 10, W: 20, H: 20}
		ui.TabBoxes = append(ui.TabBoxes, TabHitbox{TabRect: tr, CloseRect: cr})
		x += tabW + gap
	}
	ui.BtnNewTab = gfx.Rect{X: min(x+2, w-36), Y: 6, W: 28, H: 28}

	// Row 2: Navigation bar
	ny := TabStripH + 7
	ui.BtnBack = gfx.Rect{X: 10, Y: ny, W: 32, H: 32}
	ui.BtnFwd = gfx.Rect{X: 46, Y: ny, W: 32, H: 32}
	ui.BtnReload = gfx.Rect{X: 82, Y: ny, W: 32, H: 32}

	rightPad := 10
	ui.BtnFullscr = gfx.Rect{X: w - rightPad - 32, Y: ny, W: 32, H: 32}
	ui.BtnDevTools = gfx.Rect{X: ui.BtnFullscr.X - 38, Y: ny, W: 32, H: 32}

	urlX := 124
	urlW := max(180, ui.BtnDevTools.X-urlX-12)
	ui.URLBox = gfx.Rect{X: urlX, Y: ny, W: urlW, H: 32}

	// Row 3: Bookmarks bar
	by := TabStripH + NavBarH + 3
	ui.BmHome = gfx.Rect{X: 10, Y: by, W: 66, H: 22}
	ui.BmTodo = gfx.Rect{X: 82, Y: by, W: 68, H: 22}
	ui.Bm3D = gfx.Rect{X: 156, Y: by, W: 92, H: 22}
	ui.BmClassic = gfx.Rect{X: 254, Y: by, W: 98, H: 22}
	ui.BmDoom = gfx.Rect{X: 358, Y: by, W: 70, H: 22}
	ui.BmQuake3 = gfx.Rect{X: 434, Y: by, W: 78, H: 22}
	ui.BmVoidworks = gfx.Rect{X: 518, Y: by, W: 92, H: 22}
	ui.BmPaint = gfx.Rect{X: 616, Y: by, W: 94, H: 22}
	ui.BmLife = gfx.Rect{X: 716, Y: by, W: 106, H: 22}
}

func (ui *ChromeUI) RenderChrome(c *gfx.Canvas, tabs []TabView, activeStats VMStats) {
	// --- Row 1: Firefox Proton Multi-Tab Strip ---
	c.FillRect(0, 0, c.W, TabStripH, ffTabStripBg)

	for i, tv := range tabs {
		if i >= len(ui.TabBoxes) {
			break
		}
		box := ui.TabBoxes[i]
		t := box.TabRect
		tabHover := t.Contains(ui.HoverX, ui.HoverY)
		closeHover := box.CloseRect.Contains(ui.HoverX, ui.HoverY)

		if tv.ID == ui.DraggingTabID && ui.DraggingTabID != 0 {
			c.FillRoundedRectAA(float64(t.X), float64(t.Y)-1, float64(t.W), float64(t.H), 7, gfx.Hex(0x4E4D5E))
			c.StrokeRoundedRectAA(float64(t.X), float64(t.Y)-1, float64(t.W), float64(t.H), 7, 1.6, ffAccentCyan)
		} else if tv.Active {
			c.FillRoundedRectAA(float64(t.X), float64(t.Y), float64(t.W), float64(t.H), 7, ffActiveTabBg)
			c.StrokeRoundedRectAA(float64(t.X), float64(t.Y), float64(t.W), float64(t.H), 7, 1, ffActiveTabHi)
		} else if tabHover {
			c.FillRoundedRectAA(float64(t.X), float64(t.Y), float64(t.W), float64(t.H), 7, ffTabHoverBg)
		} else if i > 0 && !tabs[i-1].Active {
			// Subtle vertical tab separator between inactive tabs
			c.FillRect(t.X-2, t.Y+7, 1, t.H-14, ffHairline)
		}

		iconCX, iconCY := float64(t.X+15), float64(t.Y+t.H/2)
		if tv.Loading {
			phase := int(time.Since(tv.LoadStarted).Milliseconds()/60) % 10
			off := float64(phase - 5)
			if off < 0 {
				off = -off
			}
			c.FillCircleAA(iconCX-3+off, iconCY, 3.8, ffAccentCyan)
		} else {
			dot := tv.Accent
			if dot.A == 0 {
				dot = ffAccentOrange
			}
			c.FillCircleAA(iconCX, iconCY, 5.2, dot)
		}

		title := sanitizeGuestString(tv.Title, maxTitleBytes)
		if title == "" {
			title = sanitizeGuestString(tv.URL, maxTitleBytes)
		}
		if idx := strings.Index(title, " — "); idx > 0 {
			title = title[:idx]
		}
		title = gfx.TruncateSans(title, 12.2, tv.Active, t.W-52)
		fg := ffTextMuted
		if tv.Active || tabHover {
			fg = ffTextPrimary
		}
		c.DrawSans(t.X+27, t.Y+7, title, 12.2, tv.Active, fg)

		// Close button "×"
		if tv.Active || tabHover {
			if closeHover {
				c.FillRoundedRectAA(float64(box.CloseRect.X), float64(box.CloseRect.Y), float64(box.CloseRect.W), float64(box.CloseRect.H), 4, gfx.RGBA(255, 255, 255, 32))
			}
			cx := float64(box.CloseRect.X + box.CloseRect.W/2)
			cy := float64(box.CloseRect.Y + box.CloseRect.H/2)
			c.DrawLineAA(cx-3.0, cy-3.0, cx+3.0, cy+3.0, 1.3, ffTextMuted)
			c.DrawLineAA(cx-3.0, cy+3.0, cx+3.0, cy-3.0, 1.3, ffTextMuted)
		}
	}

	// New Tab "+" button
	nt := ui.BtnNewTab
	if nt.Contains(ui.HoverX, ui.HoverY) {
		c.FillRoundedRectAA(float64(nt.X), float64(nt.Y), float64(nt.W), float64(nt.H), 6, ffHoverBg)
	}
	px, py := float64(nt.X+nt.W/2), float64(nt.Y+nt.H/2)
	c.DrawLineAA(px-4.5, py, px+4.5, py, 1.5, ffTextPrimary)
	c.DrawLineAA(px, py-4.5, px, py+4.5, 1.5, ffTextPrimary)

	// Cross-window drop insertion indicator bar
	if ui.DropInsertIdx >= 0 && len(ui.TabBoxes) > 0 {
		var ix int
		if ui.DropInsertIdx >= len(ui.TabBoxes) {
			last := ui.TabBoxes[len(ui.TabBoxes)-1].TabRect
			ix = last.X + last.W + 2
		} else {
			ix = ui.TabBoxes[ui.DropInsertIdx].TabRect.X - 2
		}
		c.FillRoundedRectAA(float64(ix-1), 4, 3, 30, 1.5, ffAccentCyan)
	}

	// Optional drag hint or pointer-lock notice pill on right side of tab strip
	pillText := ui.DragHint
	pillBg := gfx.Hex(0x0B3A4D)
	pillFg := ffAccentCyan
	if ui.PointerLockNotice != "" {
		pillText = ui.PointerLockNotice
		pillBg = gfx.Hex(0x451A1F)
		pillFg = ffAccentOrange
	}
	if pillText != "" {
		hw, _ := gfx.MeasureSans(pillText, 11.5, true)
		pw := hw + 20
		hx := c.W - pw - 10
		if hx > nt.X+nt.W+8 {
			c.FillRoundedRectAA(float64(hx), 7, float64(pw), 24, 12, pillBg)
			c.StrokeRoundedRectAA(float64(hx), 7, float64(pw), 24, 12, 1, pillFg)
			c.DrawSansCentered(gfx.Rect{X: hx, Y: 7, W: pw, H: 24}, pillText, 11.5, true, pillFg)
		}
	}

	// --- Row 2: Navigation Bar & Firefox Megabar ---
	c.FillRect(0, TabStripH, c.W, NavBarH, ffToolbarBg)

	ui.drawIconBtn(c, ui.BtnBack, ui.CanBack, drawLeftArrow)
	ui.drawIconBtn(c, ui.BtnFwd, ui.CanFwd, drawRightArrow)
	ui.drawIconBtn(c, ui.BtnReload, true, func(c *gfx.Canvas, cx, cy float64, col gfx.Color) {
		if ui.Loading {
			drawCross(c, cx, cy, col)
		} else {
			drawReloadIcon(c, cx, cy, col)
		}
	})

	u := ui.URLBox
	c.FillRoundedRectAA(float64(u.X), float64(u.Y), float64(u.W), float64(u.H), 7, ffUrlBg)
	if ui.URLFocused {
		c.StrokeRoundedRectAA(float64(u.X), float64(u.Y), float64(u.W), float64(u.H), 7, 1.8, ffUrlFocusRing)
	} else {
		c.StrokeRoundedRectAA(float64(u.X), float64(u.Y), float64(u.W), float64(u.H), 7, 1, ffUrlBorder)
	}

	drawShieldIcon(c, float64(u.X+16), float64(u.Y+16), ffAccentCyan)
	c.FillRect(u.X+30, u.Y+8, 1, u.H-16, ffHairline)
	// Show green padlock ONLY for verified https:// origins; warn clearly on plaintext http:// (MED-1).
	if isHTTPSURL(ui.URLInput) {
		drawLockIcon(c, float64(u.X+42), float64(u.Y+16), ffAccentGreen)
	} else {
		drawInsecureLockIcon(c, float64(u.X+42), float64(u.Y+16), ffAccentOrange)
	}

	txtX := u.X + 58
	txtY := u.Y + 8
	maxW := max(80, u.W-72)
	if ui.URLFocused {
		disp := gfx.TruncateSans(ui.URLInput, 13, false, maxW-8)
		adv := c.DrawSans(txtX, txtY, disp, 13, false, ffTextPrimary)
		c.FillRect(txtX+adv+1, u.Y+8, 1, 16, ffAccentCyan)
	} else {
		drawFormattedURL(c, txtX, txtY, ui.URLInput, maxW)
	}

	ui.drawToggleIconBtn(c, ui.BtnDevTools, ui.DevToolsOpen, drawCodeIcon)
	ui.drawIconBtn(c, ui.BtnFullscr, true, drawFullscreenIcon)

	// --- Row 3: Bookmarks Bar ---
	bmTop := TabStripH + NavBarH
	c.FillRect(0, bmTop, c.W, BookmarksH, ffToolbarBg)
	c.FillRect(0, ChromeHeight-1, c.W, 1, ffToolbarSep)

	curURL := activeStats.URL
	if curURL == "" {
		curURL = ui.URLInput
	}
	ui.drawBookmark(c, ui.BmHome, ffAccentOrange, "Home", strings.HasSuffix(curURL, "/") || strings.HasSuffix(curURL, "/home"))
	ui.drawBookmark(c, ui.BmTodo, gfx.Hex(0x6366F1), "Notes", strings.HasSuffix(curURL, "/todo"))
	ui.drawBookmark(c, ui.Bm3D, gfx.Hex(0xA855F7), "3D Engine", strings.HasSuffix(curURL, "/3d"))
	ui.drawBookmark(c, ui.BmClassic, gfx.Hex(0x6CD440), "Classic 0.30", strings.HasSuffix(curURL, "/classic"))
	ui.drawBookmark(c, ui.BmDoom, gfx.Hex(0xEF4444), "DOOM", strings.HasSuffix(curURL, "/doom"))
	ui.drawBookmark(c, ui.BmQuake3, gfx.Hex(0xF97316), "Quake 3", strings.HasSuffix(curURL, "/quake3") || strings.HasSuffix(curURL, "/q3"))
	ui.drawBookmark(c, ui.BmVoidworks, ffAccentCyan, "Voidworks", strings.HasSuffix(curURL, "/voidworks") || strings.HasSuffix(curURL, "/spacerpg"))
	ui.drawBookmark(c, ui.BmPaint, ffAccentPink, "Pixel Paint", strings.HasSuffix(curURL, "/paint"))
	ui.drawBookmark(c, ui.BmLife, ffAccentGreen, "Game of Life", strings.HasSuffix(curURL, "/life"))

	if ui.Loading {
		barW := max(120, c.W/4)
		phase := int(time.Since(ui.LoadStarted).Milliseconds()/5) % (c.W + barW)
		bx := phase - barW
		c.FillRect(0, ChromeHeight-2, c.W, 2, ffTabStripBg)
		c.FillRect(bx, ChromeHeight-2, barW, 2, ffAccentCyan)
	}
}

func (ui *ChromeUI) drawIconBtn(c *gfx.Canvas, r gfx.Rect, enabled bool, draw func(*gfx.Canvas, float64, float64, gfx.Color)) {
	if enabled && r.Contains(ui.HoverX, ui.HoverY) {
		c.FillRoundedRectAA(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), 6, ffHoverBg)
	}
	col := ffTextPrimary
	if !enabled {
		col = ffTextDim
	}
	draw(c, float64(r.X+r.W/2), float64(r.Y+r.H/2), col)
}

func (ui *ChromeUI) drawToggleIconBtn(c *gfx.Canvas, r gfx.Rect, active bool, draw func(*gfx.Canvas, float64, float64, gfx.Color)) {
	hover := r.Contains(ui.HoverX, ui.HoverY)
	if active {
		c.FillRoundedRectAA(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), 6, ffAccentBlue)
	} else if hover {
		c.FillRoundedRectAA(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), 6, ffHoverBg)
	}
	col := ffTextPrimary
	if !active && !hover {
		col = ffTextMuted
	}
	draw(c, float64(r.X+r.W/2), float64(r.Y+r.H/2), col)
}

func (ui *ChromeUI) drawBookmark(c *gfx.Canvas, r gfx.Rect, dotCol gfx.Color, label string, active bool) {
	hover := r.Contains(ui.HoverX, ui.HoverY)
	if hover {
		c.FillRoundedRectAA(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), 5, ffHoverBg)
	} else if active {
		c.FillRoundedRectAA(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), 5, gfx.Hex(0x353440))
	}
	c.FillCircleAA(float64(r.X+11), float64(r.Y+r.H/2), 3.8, dotCol)
	fg := ffTextMuted
	if active || hover {
		fg = ffTextPrimary
	}
	c.DrawSans(r.X+21, r.Y+3, label, 12, active, fg)
}

func isHTTPSURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && strings.EqualFold(u.Scheme, "https") && u.Host != ""
}

// drawFormattedURL parses the full URL BEFORE truncation, strips embedded userinfo to prevent
// http://trusted@evil/ spoofing, highlights the canonical host, and truncates safely (MED-1).
func drawFormattedURL(c *gfx.Canvas, x, y int, raw string, maxW int) {
	cleanRaw := sanitizeGuestString(raw, 2048)
	u, err := url.Parse(cleanRaw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		disp := gfx.TruncateSans(cleanRaw, 13, false, maxW)
		c.DrawSans(x, y, disp, 13, false, ffTextPrimary)
		return
	}
	scheme := strings.ToLower(u.Scheme) + "://"
	host := u.Host
	// Never display embedded credentials (u.User) as part of the highlighted origin.
	rest := u.EscapedPath()
	if u.RawQuery != "" {
		rest += "?" + u.RawQuery
	}
	if u.Fragment != "" {
		rest += "#" + u.Fragment
	}

	schemeCol := ffTextDim
	if strings.EqualFold(u.Scheme, "http") {
		schemeCol = ffAccentOrange
	}

	// Reserve space for scheme + canonical host first; truncate path/query if needed.
	schemeW, _ := gfx.MeasureSans(scheme, 13, false)
	hostW, _ := gfx.MeasureSans(host, 13, false)
	if schemeW+hostW >= maxW {
		dispHost := gfx.TruncateSans(scheme+host, 13, false, maxW)
		c.DrawSans(x, y, dispHost, 13, false, ffTextPrimary)
		return
	}
	adv1 := c.DrawSans(x, y, scheme, 13, false, schemeCol)
	adv2 := c.DrawSans(x+adv1, y, host, 13, false, ffTextPrimary)
	remW := maxW - adv1 - adv2
	if rest != "" && remW > 12 {
		dispRest := gfx.TruncateSans(rest, 13, false, remW)
		c.DrawSans(x+adv1+adv2, y, dispRest, 13, false, ffTextMuted)
	}
}

// RenderDevTools draws the F12 Firefox-style MicroVM inspector & console drawer.
func RenderDevTools(c *gfx.Canvas, st VMStats, hostFPS float64, gpuName string, tabCount int, loading bool, loadStarted time.Time, statusMsg, errMsg string, logs []string) {
	c.FillRect(0, 0, c.W, c.H, ffDevBg)
	c.FillRect(0, 0, c.W, 1, ffHairline)

	hdrH := 30
	c.FillRect(0, 1, c.W, hdrH-1, ffDevHeaderBg)
	c.FillRect(0, hdrH, c.W, 1, ffHairline)

	c.FillRect(12, hdrH-2, 126, 2, ffAccentCyan)
	c.DrawSans(16, 7, "MicroVM Inspector", 12.5, true, ffTextPrimary)
	c.DrawSans(164, 7, "Guest Console", 12.5, false, ffTextMuted)

	hint := fmt.Sprintf("%.1f FPS  |  Tabs: %d  |  F12: Close  |  F11: Fullscreen", hostFPS, tabCount)
	hw, _ := gfx.MeasureSans(hint, 12, true)
	c.DrawSans(max(300, c.W-hw-14), 7, hint, 12, true, ffAccentGreen)

	splitX := min(560, c.W/2)
	c.FillRect(splitX, hdrH+1, 1, c.H-hdrH-1, ffHairline)

	shaShort := "--------"
	if len(st.SHA256) >= 16 {
		shaShort = st.SHA256[:16] + "..."
	}
	cacheTag := "MISS"
	if st.CacheHit {
		cacheTag = "HIT (cached initramfs)"
	}
	stateText := "Running"
	if errMsg != "" {
		stateText = "ERROR: " + errMsg
	} else if loading {
		stateText = fmt.Sprintf("Loading (%.1fs): %s", time.Since(loadStarted).Seconds(), statusMsg)
	}
	gpuLine := gpuName
	if st.GPUActive {
		gpuLine = fmt.Sprintf("%s (%d meshes, %d tris)", gpuName, st.GPUMeshes, st.GPUTriangles)
	}

	targetStr := st.GuestOS
	if st.GuestArch != "" {
		if targetStr != "" {
			targetStr += "/" + st.GuestArch
		} else {
			targetStr = st.GuestArch
		}
	}
	if targetStr == "" {
		targetStr = "linux/x86_64"
	}

	rows := [][2]string{
		{"State", stateText},
		{"Framerate", fmt.Sprintf("Browser %.1f FPS  |  Guest VM %.1f FPS  (Frames: %d)", hostFPS, st.GuestFPS, st.FrameSeq)},
		{"GPU Backend", gpuLine},
		{"Hypervisor", fmt.Sprintf("QEMU %s [%s]  |  PID %d  |  %s", st.Accel, targetStr, st.GuestPID, st.GuestKernel)},
		{"Timings", fmt.Sprintf("Fetch %dms  |  Pack %dms  |  Boot %dms  |  Paint %dms", st.FetchMs, st.PackMs, st.BootMs, st.FirstPaintMs)},
		{"ELF Binary", fmt.Sprintf("%d KB (%s)  |  Cache: %s  |  SHA: %s", st.BinaryBytes/1024, targetStr, cacheTag, shaShort)},
		{"Display / IPC", fmt.Sprintf("OpenGL 3.3 + ivshmem BAR2 (64M, 3x)  |  Fetches: %d", st.FetchCount)},
		{"Isolation", fmt.Sprintf("0 NICs (-nic none)  |  %dM RAM/tab  |  %d Active MicroVM(s)", vmRAMMB, tabCount)},
	}

	maxValW := max(120, splitX-124)
	for i, row := range rows {
		ry := hdrH + 8 + i*19
		if ry+14 >= c.H {
			break
		}
		c.DrawSans(14, ry, row[0], 12, false, ffTextMuted)
		val := gfx.TruncateSans(row[1], 12, i == 1 || i == 2, maxValW)
		valCol := ffTextPrimary
		if i == 0 && errMsg != "" {
			valCol = ffAccentPink
		} else if i == 0 && loading {
			valCol = ffAccentCyan
		} else if i == 1 {
			valCol = ffAccentGreen
		} else if i == 2 && st.GPUActive {
			valCol = ffAccentCyan
		}
		c.DrawSans(108, ry, val, 12, i == 1 || i == 2, valCol)
	}

	rx := splitX + 14
	maxLogW := max(140, c.W-rx-14)
	maxLines := max(1, (c.H-hdrH-14)/18)
	start := 0
	if len(logs) > maxLines {
		start = len(logs) - maxLines
	}
	for i, line := range logs[start:] {
		ly := hdrH + 8 + i*18
		disp := gfx.TruncateSans(line, 11.5, false, maxLogW)
		col := gfx.Hex(0xCFCFD8)
		if strings.Contains(line, "ERR") || strings.Contains(line, "error") {
			col = ffAccentPink
		} else if strings.Contains(line, "fetch") || strings.Contains(line, "Fetch") {
			col = ffAccentGreen
		} else if strings.Contains(line, "nav") || strings.Contains(line, "Nav") || strings.Contains(line, "tab") {
			col = ffAccentCyan
		}
		c.DrawSans(rx, ly, disp, 11.5, false, col)
	}
}

func RenderPlaceholderViewport(c *gfx.Canvas, title, subtitle, errMsg string, loadStarted time.Time) {
	c.FillGradientV(0, 0, c.W, c.H, ffTabStripBg, ffToolbarSep)
	boxW := min(560, max(320, c.W-80))
	boxH := 146
	bx := (c.W - boxW) / 2
	by := max(20, (c.H-boxH)/2)

	if errMsg != "" {
		c.FillRoundedRectAA(float64(bx), float64(by), float64(boxW), float64(boxH), 10, gfx.Hex(0x2B151B))
		c.StrokeRoundedRectAA(float64(bx), float64(by), float64(boxW), float64(boxH), 10, 1.5, ffAccentPink)
		c.DrawSans(bx+26, by+22, "Unable to Load Page", 19, true, ffTextPrimary)
		c.DrawSans(bx+26, by+56, gfx.TruncateSans(errMsg, 13.5, false, boxW-52), 13.5, false, gfx.Hex(0xFECACA))
		c.DrawSans(bx+26, by+94, "Press F12 for MicroVM diagnostics or click Reload.", 12.5, false, ffTextMuted)
		return
	}

	c.FillRoundedRectAA(float64(bx), float64(by), float64(boxW), float64(boxH), 10, ffToolbarBg)
	c.StrokeRoundedRectAA(float64(bx), float64(by), float64(boxW), float64(boxH), 10, 1, ffHairline)
	c.DrawSans(bx+26, by+22, title, 19, true, ffTextPrimary)
	c.DrawSans(bx+26, by+56, gfx.TruncateSans(subtitle, 13.5, false, boxW-52), 13.5, false, ffTextMuted)

	trackX, trackY, trackW, trackH := bx+26, by+98, boxW-52, 6
	c.FillRoundedRectAA(float64(trackX), float64(trackY), float64(trackW), float64(trackH), 3, ffTabStripBg)
	segW := trackW / 3
	pos := int(time.Since(loadStarted).Milliseconds()/4) % (trackW + segW)
	sx := max(trackX, trackX+pos-segW)
	ex := min(trackX+trackW, trackX+pos)
	if ex > sx {
		c.FillRoundedRectAA(float64(sx), float64(trackY), float64(ex-sx), float64(trackH), 3, ffAccentCyan)
	}
}

func tabAccentForURL(raw string) gfx.Color {
	switch {
	case strings.HasSuffix(raw, "/todo"):
		return gfx.Hex(0x6366F1)
	case strings.HasSuffix(raw, "/3d"):
		return gfx.Hex(0xA855F7)
	case strings.HasSuffix(raw, "/classic"):
		return gfx.Hex(0x6CD440)
	case strings.HasSuffix(raw, "/doom"):
		return gfx.Hex(0xEF4444)
	case strings.HasSuffix(raw, "/quake3"), strings.HasSuffix(raw, "/q3"):
		return gfx.Hex(0xF97316)
	case strings.HasSuffix(raw, "/voidworks"), strings.HasSuffix(raw, "/spacerpg"):
		return ffAccentCyan
	case strings.HasSuffix(raw, "/paint"):
		return ffAccentPink
	case strings.HasSuffix(raw, "/life"):
		return ffAccentGreen
	default:
		return ffAccentOrange
	}
}

// --- Smooth anti-aliased toolbar icons ---

func drawLeftArrow(c *gfx.Canvas, cx, cy float64, col gfx.Color) {
	c.DrawLineAA(cx-5.5, cy, cx+5.5, cy, 1.6, col)
	c.DrawLineAA(cx-5.5, cy, cx-0.5, cy-5, 1.6, col)
	c.DrawLineAA(cx-5.5, cy, cx-0.5, cy+5, 1.6, col)
}

func drawRightArrow(c *gfx.Canvas, cx, cy float64, col gfx.Color) {
	c.DrawLineAA(cx-5.5, cy, cx+5.5, cy, 1.6, col)
	c.DrawLineAA(cx+5.5, cy, cx+0.5, cy-5, 1.6, col)
	c.DrawLineAA(cx+5.5, cy, cx+0.5, cy+5, 1.6, col)
}

func drawCross(c *gfx.Canvas, cx, cy float64, col gfx.Color) {
	c.DrawLineAA(cx-4.5, cy-4.5, cx+4.5, cy+4.5, 1.6, col)
	c.DrawLineAA(cx-4.5, cy+4.5, cx+4.5, cy-4.5, 1.6, col)
}

func drawReloadIcon(c *gfx.Canvas, cx, cy float64, col gfx.Color) {
	c.StrokeCircleAA(cx, cy, 5.5, 1.5, col)
	c.FillRect(int(cx+2), int(cy-6), 5, 5, ffToolbarBg)
	c.DrawLineAA(cx+1.5, cy-5.5, cx+5.5, cy-5.5, 1.5, col)
	c.DrawLineAA(cx+5.5, cy-5.5, cx+5.5, cy-1.8, 1.5, col)
}

func drawShieldIcon(c *gfx.Canvas, cx, cy float64, col gfx.Color) {
	c.DrawLineAA(cx-4.5, cy-5, cx+4.5, cy-5, 1.4, col)
	c.DrawLineAA(cx-4.5, cy-5, cx-4.5, cy+0.5, 1.4, col)
	c.DrawLineAA(cx+4.5, cy-5, cx+4.5, cy+0.5, 1.4, col)
	c.DrawLineAA(cx-4.5, cy+0.5, cx, cy+5.8, 1.4, col)
	c.DrawLineAA(cx+4.5, cy+0.5, cx, cy+5.8, 1.4, col)
}

func drawLockIcon(c *gfx.Canvas, cx, cy float64, col gfx.Color) {
	c.StrokeCircleAA(cx, cy-2.8, 2.8, 1.3, col)
	c.FillRoundedRectAA(cx-4.5, cy-1.5, 9, 7.2, 1.8, col)
}

func drawInsecureLockIcon(c *gfx.Canvas, cx, cy float64, col gfx.Color) {
	c.StrokeCircleAA(cx, cy-2.8, 2.8, 1.3, col)
	c.FillRoundedRectAA(cx-4.5, cy-1.5, 9, 7.2, 1.8, col)
	// Red/pink diagonal slash indicating unencrypted HTTP transport.
	c.DrawLineAA(cx-5.5, cy-5.5, cx+5.5, cy+5.8, 1.6, ffAccentPink)
}

func drawCodeIcon(c *gfx.Canvas, cx, cy float64, col gfx.Color) {
	c.DrawLineAA(cx-6.2, cy, cx-3, cy-4, 1.5, col)
	c.DrawLineAA(cx-6.2, cy, cx-3, cy+4, 1.5, col)
	c.DrawLineAA(cx+6.2, cy, cx+3, cy-4, 1.5, col)
	c.DrawLineAA(cx+6.2, cy, cx+3, cy+4, 1.5, col)
	c.DrawLineAA(cx-1.2, cy+4.5, cx+1.2, cy-4.5, 1.4, col)
}

func drawFullscreenIcon(c *gfx.Canvas, cx, cy float64, col gfx.Color) {
	c.DrawLineAA(cx-5.5, cy-4.5, cx-2, cy-4.5, 1.5, col)
	c.DrawLineAA(cx-5.5, cy-4.5, cx-5.5, cy-1.5, 1.5, col)
	c.DrawLineAA(cx+5.5, cy-4.5, cx+2, cy-4.5, 1.5, col)
	c.DrawLineAA(cx+5.5, cy-4.5, cx+5.5, cy-1.5, 1.5, col)
	c.DrawLineAA(cx-5.5, cy+4.5, cx-2, cy+4.5, 1.5, col)
	c.DrawLineAA(cx-5.5, cy+4.5, cx-5.5, cy+1.5, 1.5, col)
	c.DrawLineAA(cx+5.5, cy+4.5, cx+2, cy+4.5, 1.5, col)
	c.DrawLineAA(cx+5.5, cy+4.5, cx+5.5, cy+1.5, 1.5, col)
}
