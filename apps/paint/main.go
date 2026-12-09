package main

import (
	"fmt"
	"time"

	"binbrowse/pkg/gfx"
	"binbrowse/pkg/guest"
	"binbrowse/pkg/proto"
)

const toolbarH = 54

type PaintApp struct {
	rt *guest.Runtime

	surface    *gfx.Canvas
	drawing    bool
	lastX      int
	lastY      int
	colorIdx   int
	brushSize  int
	strokes    int
	palette    []gfx.Color
	btnHome    gfx.Rect
	btnClear   gfx.Rect
	sizeRects  [3]gfx.Rect
	swatchRect []gfx.Rect
}

func (a *PaintApp) Init(rt *guest.Runtime) {
	a.rt = rt
	a.palette = []gfx.Color{
		gfx.Hex(0xF8FAFC), // white
		gfx.Hex(0xEF4444), // red
		gfx.Hex(0xF97316), // orange
		gfx.Hex(0xEAB308), // yellow
		gfx.Hex(0x22C55E), // green
		gfx.Hex(0x38BDF8), // cyan
		gfx.Hex(0x818CF8), // indigo
		gfx.Hex(0xEC4899), // pink
		gfx.Hex(0x0F172A), // eraser / dark bg
	}
	a.colorIdx = 5 // cyan
	a.brushSize = 5

	a.surface = gfx.NewCanvas(rt.Width, max(1, rt.Height-toolbarH), nil)
	a.clearSurface()
	a.layoutToolbar(rt.Width)

	rt.SetTitle("Binned Paint — Zero-Copy MicroVM Canvas")
	rt.Log("PaintApp initialized (%dx%d)", rt.Width, rt.Height)
}

func (a *PaintApp) layoutToolbar(w int) {
	a.btnHome = gfx.Rect{X: 12, Y: 10, W: 92, H: 34}
	a.btnClear = gfx.Rect{X: max(540, w-96), Y: 10, W: 84, H: 34}
	a.swatchRect = make([]gfx.Rect, len(a.palette))
	for i := range a.palette {
		a.swatchRect[i] = gfx.Rect{X: 120 + i*36, Y: 11, W: 28, H: 32}
	}
	for i := 0; i < 3; i++ {
		a.sizeRects[i] = gfx.Rect{X: 458 + i*40, Y: 11, W: 32, H: 32}
	}
}

func (a *PaintApp) OnResize(w, h int) {
	a.layoutToolbar(w)
	newH := max(1, h-toolbarH)
	old := a.surface
	next := gfx.NewCanvas(w, newH, nil)
	a.surface = next
	a.clearSurface()
	if old != nil {
		copyW := min(old.W, next.W)
		copyH := min(old.H, next.H)
		for y := 0; y < copyH; y++ {
			copy(next.Pix[y*next.Stride:y*next.Stride+copyW*4], old.Pix[y*old.Stride:y*old.Stride+copyW*4])
		}
	}
}

func (a *PaintApp) clearSurface() {
	a.surface.Clear(gfx.Hex(0x0F172A))
	// Subtle dot grid
	for y := 24; y < a.surface.H; y += 24 {
		for x := 24; x < a.surface.W; x += 24 {
			a.surface.SetPixel(x, y, gfx.Hex(0x1E293B))
		}
	}
	a.surface.DrawText(20, 18, "Draw anywhere! Runs natively inside an isolated MicroVM, writing straight to ivshmem RAM.", 1, gfx.Hex(0x475569))
}

func (a *PaintApp) OnMouseMove(x, y int, buttons uint8) {
	if !a.drawing || (buttons&proto.MouseLeft) == 0 {
		a.drawing = false
		return
	}
	cy := y - toolbarH
	if cy >= 0 {
		a.surface.DrawLine(a.lastX, a.lastY, x, cy, a.brushSize, a.palette[a.colorIdx])
		a.lastX = x
		a.lastY = cy
		a.rt.RequestRedraw()
	}
}

func (a *PaintApp) OnMouseButton(x, y int, button uint8, down bool) {
	if button != proto.MouseLeft {
		return
	}
	if !down {
		a.drawing = false
		return
	}
	if y < toolbarH {
		if a.btnHome.Contains(x, y) {
			a.rt.Navigate("/")
			return
		}
		if a.btnClear.Contains(x, y) {
			a.clearSurface()
			a.strokes = 0
			a.rt.RequestRedraw()
			return
		}
		for i, r := range a.swatchRect {
			if r.Contains(x, y) {
				a.colorIdx = i
				a.rt.RequestRedraw()
				return
			}
		}
		sizes := [3]int{2, 5, 11}
		for i, r := range a.sizeRects {
			if r.Contains(x, y) {
				a.brushSize = sizes[i]
				a.rt.RequestRedraw()
				return
			}
		}
		return
	}

	cy := y - toolbarH
	a.drawing = true
	a.lastX = x
	a.lastY = cy
	a.strokes++
	a.surface.FillCircle(x, cy, a.brushSize, a.palette[a.colorIdx])
	a.rt.RequestRedraw()
}

func (a *PaintApp) OnKey(_ uint32, r rune, down bool, _ uint8) {
	if !down {
		return
	}
	if r == 'c' || r == 'C' {
		a.clearSurface()
		a.strokes = 0
		a.rt.RequestRedraw()
	}
}

func (a *PaintApp) OnTick(_ time.Time) {}

func (a *PaintApp) Render(c *gfx.Canvas) {
	// Toolbar
	c.FillRect(0, 0, c.W, toolbarH, gfx.Hex(0x1E293B))
	c.FillRect(0, toolbarH-1, c.W, 1, gfx.Hex(0x334155))

	// Home link button
	c.FillRoundedRect(a.btnHome.X, a.btnHome.Y, a.btnHome.W, a.btnHome.H, 6, gfx.Hex(0x334155))
	c.DrawTextCentered(a.btnHome, "<- HOME", 1, gfx.Hex(0xF8FAFC))

	// Palette swatches
	for i, r := range a.swatchRect {
		c.FillRoundedRect(r.X, r.Y, r.W, r.H, 5, a.palette[i])
		if i == a.colorIdx {
			c.StrokeRect(r.X-2, r.Y-2, r.W+4, r.H+4, 2, gfx.Hex(0x38BDF8))
		} else {
			c.StrokeRect(r.X, r.Y, r.W, r.H, 1, gfx.Hex(0x475569))
		}
	}

	// Brush sizes
	sizes := [3]int{2, 5, 11}
	labels := [3]string{"S", "M", "L"}
	for i, r := range a.sizeRects {
		bg := gfx.Hex(0x0F172A)
		if a.brushSize == sizes[i] {
			bg = gfx.Hex(0x0284C7)
		}
		c.FillRoundedRect(r.X, r.Y, r.W, r.H, 6, bg)
		c.DrawTextCentered(r, labels[i], 1, gfx.Hex(0xF8FAFC))
	}

	// Stats
	if c.W >= 720 {
		c.DrawText(596, 23, fmt.Sprintf("STROKES: %d", a.strokes), 1, gfx.Hex(0x94A3B8))
	}

	// Clear button
	c.FillRoundedRect(a.btnClear.X, a.btnClear.Y, a.btnClear.W, a.btnClear.H, 6, gfx.Hex(0x991B1B))
	c.DrawTextCentered(a.btnClear, "CLEAR", 1, gfx.Hex(0xFEE2E2))

	// Blit persistent drawing surface directly into ivshmem framebuffer
	dstOff := toolbarH * c.Stride
	copyLen := min(len(c.Pix)-dstOff, len(a.surface.Pix))
	if copyLen > 0 {
		copy(c.Pix[dstOff:dstOff+copyLen], a.surface.Pix[:copyLen])
	}
}

func main() {
	guest.Run(&PaintApp{}, 0)
}
