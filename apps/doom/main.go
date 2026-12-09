package main

import (
	"embed"
	"image"
	"io"
	"os"
	"sync"
	"time"
	"unsafe"

	"github.com/AndreRenaud/gore"

	"binbrowse/pkg/gfx"
	"binbrowse/pkg/guest"
	"binbrowse/pkg/proto"
)

//go:embed doom1.wad
var wadFS embed.FS

const (
	doomW      = 320
	doomH      = 200
	doomPixels = doomW * doomH
	footerH    = 32
)

type slotState struct {
	ptr    *byte
	w, h   int
	hudGen uint64
}

type DoomApp struct {
	rt *guest.Runtime

	fbMu     sync.Mutex
	fb32     [doomPixels]uint32
	hasFrame bool

	evCh      chan gore.DoomEvent
	mouseMu   sync.Mutex
	mouseLock bool
	mouseX    float64
	mouseAccX float64
	lmbFiring bool
	rmbUsing  bool
	heldKeys  map[uint8]bool

	// Per-slot layout / static chrome cache (avoids redrawing letterbox & footer at 35 Hz)
	slots  [3]slotState
	hudGen uint64
	lutW   int
	xLUT   []int
}

func (a *DoomApp) Init(rt *guest.Runtime) {
	a.rt = rt
	a.evCh = make(chan gore.DoomEvent, 256)
	a.heldKeys = make(map[uint8]bool)
	a.mouseX = 0.5
	a.hudGen = 1

	// Ensure DOOM config & savegame dir live cleanly in tmpfs inside the MicroVM.
	_ = os.MkdirAll("/tmp/doom", 0o755)
	_ = os.Chdir("/tmp/doom")

	gore.SetVirtualFileSystem(wadFS)
	gore.EnableQuitting(false)

	rt.SetTitle("DOOM (1993) — MicroVM Native ELF")
	rt.Log("Booting DOOM Shareware v1.9 (320x200 software renderer, embedded IWAD)")

	go func() {
		defer func() {
			if r := recover(); r != nil {
				rt.Log("DOOM recovered panic: %v", r)
			}
		}()
		gore.Run(a, []string{"-iwad", "doom1.wad"})
		// If the player quits DOOM cleanly, return to Binned Home.
		rt.Navigate("/")
	}()
}

// --- gore.DoomFrontend implementation ---

func (a *DoomApp) DrawFrame(img *image.RGBA) {
	if img == nil || len(img.Pix) < doomPixels*4 {
		return
	}
	a.fbMu.Lock()
	dst := unsafe.Slice((*byte)(unsafe.Pointer(&a.fb32[0])), doomPixels*4)
	copy(dst, img.Pix[:doomPixels*4])
	a.hasFrame = true
	a.fbMu.Unlock()

	a.rt.RequestRedraw()
}

func (a *DoomApp) SetTitle(title string) {
	if title != "" {
		a.rt.SetTitle(title + " — MicroVM")
	}
}

func (a *DoomApp) GetEvent(ev *gore.DoomEvent) bool {
	select {
	case e := <-a.evCh:
		*ev = e
		return true
	default:
	}

	// Emit at most one coalesced horizontal turn mouse event per poll, with buttons always false
	// (gore drops Ev_mouse when |delta| < 5, so buttons are driven exclusively via KEY_FIRE1/KEY_USE1).
	a.mouseMu.Lock()
	dx := a.mouseAccX
	if dx != 0 {
		a.mouseX += dx
		a.mouseAccX = 0
		xPos := a.mouseX
		a.mouseMu.Unlock()
		var me gore.DoomEvent
		me.Type = gore.Ev_mouse
		me.Mouse.XPos = xPos
		me.Mouse.YPos = 0.5
		*ev = me
		return true
	}
	a.mouseMu.Unlock()
	return false
}

func (a *DoomApp) CacheSound(_ string, _ []byte)   {}
func (a *DoomApp) PlaySound(_ string, _, _, _ int) {}
func (a *DoomApp) PlayMusic(_ io.Reader)           {}

func (a *DoomApp) pushKeyEvent(down bool, dk uint8) {
	if dk == 0 {
		return
	}
	if down {
		if a.heldKeys[dk] {
			return // ignore key-repeat spam while held
		}
		a.heldKeys[dk] = true
		ev := gore.DoomEvent{Type: gore.Ev_keydown, Key: dk}
		select {
		case a.evCh <- ev:
		default:
		}
		return
	}
	delete(a.heldKeys, dk)
	ev := gore.DoomEvent{Type: gore.Ev_keyup, Key: dk}
	// Never drop a key-up event; evict oldest queued item if full so inputs cannot get stuck.
	select {
	case a.evCh <- ev:
	default:
		select {
		case <-a.evCh:
		default:
		}
		select {
		case a.evCh <- ev:
		default:
		}
	}
}

func (a *DoomApp) releaseAllInputs() {
	a.lmbFiring = false
	a.rmbUsing = false
	a.mouseMu.Lock()
	a.mouseAccX = 0
	a.mouseMu.Unlock()
	for dk := range a.heldKeys {
		a.pushKeyEvent(false, dk)
	}
}

// --- guest.App implementation ---

func (a *DoomApp) OnResize(_, _ int) {
	a.hudGen++
	a.rt.RequestRedraw()
}

func (a *DoomApp) OnMouseMove(x, _ int, _ uint8) {
	if !a.mouseLock || x == 0 {
		return
	}
	a.mouseMu.Lock()
	a.mouseAccX += float64(x) * 0.00022
	a.mouseMu.Unlock()
}

func (a *DoomApp) OnMouseButton(_, _ int, button uint8, down bool) {
	if !a.mouseLock {
		if down && button == proto.MouseLeft {
			a.mouseLock = true
			a.hudGen++
			a.rt.SetMouseLock(true)
			a.rt.RequestRedraw()
		}
		return
	}

	switch button {
	case proto.MouseLeft:
		if down {
			a.lmbFiring = true
			a.pushKeyEvent(true, gore.KEY_FIRE1)
		} else if a.lmbFiring {
			a.lmbFiring = false
			a.pushKeyEvent(false, gore.KEY_FIRE1)
		}
	case proto.MouseRight:
		if down {
			a.rmbUsing = true
			a.pushKeyEvent(true, gore.KEY_USE1)
		} else if a.rmbUsing {
			a.rmbUsing = false
			a.pushKeyEvent(false, gore.KEY_USE1)
		}
	}
}

func (a *DoomApp) OnKey(keycode uint32, _ rune, down bool, _ uint8) {
	if keycode == 0 {
		return // ignore SDL_TEXTINPUT; DOOM uses keydown/keyup scancodes
	}
	if down && keycode == 27 && a.mouseLock {
		a.mouseLock = false
		a.releaseAllInputs()
		a.hudGen++
		a.rt.RequestRedraw()
	}

	dk := mapSDLKeyToDoom(keycode)
	if dk == 0 {
		return
	}
	a.pushKeyEvent(down, dk)
}

func (a *DoomApp) OnTick(_ time.Time) {
	// Frames are paced by DOOM's authentic 35 Hz tic loop via DrawFrame -> RequestRedraw().
}

func mapSDLKeyToDoom(sym uint32) uint8 {
	switch sym {
	// Arrow keys + modern WASD
	case 1073741906, 'w', 'W': // Up / W
		return gore.KEY_UPARROW1
	case 1073741905, 's', 'S': // Down / S
		return gore.KEY_DOWNARROW1
	case 1073741904: // Left
		return gore.KEY_LEFTARROW1
	case 1073741903: // Right
		return gore.KEY_RIGHTARROW1
	case 'a', 'A': // Strafe left
		return gore.KEY_STRAFE_L1
	case 'd', 'D': // Strafe right
		return gore.KEY_STRAFE_R1

	// Actions: Space/E = Use/Open, Ctrl/F = Fire, Shift = Run, Alt = Strafe mod
	case ' ', 'e', 'E':
		return gore.KEY_USE1
	case 1073742048, 1073742052, 'f', 'F': // LCtrl / RCtrl / F
		return gore.KEY_FIRE1
	case 1073742049, 1073742053: // LShift / RShift
		return gore.KEY_RSHIFT
	case 1073742050, 1073742054: // LAlt / RAlt
		return gore.KEY_RALT

	// Menu / Automap / System
	case 13, 1073741912: // Return / KP_Enter
		return gore.KEY_ENTER
	case 27: // Escape
		return gore.KEY_ESCAPE
	case 9: // Tab (automap)
		return gore.KEY_TAB
	case 8: // Backspace
		return gore.KEY_BACKSPACE1
	case 1073741896: // Pause
		return gore.KEY_PAUSE1
	}

	// Function keys F1..F10 (SDLK_F1 = 1073741882)
	if sym >= 1073741882 && sym <= 1073741891 {
		return uint8(gore.KEY_F1 + (sym - 1073741882))
	}

	// Printable ASCII (1..7 weapons, Y/N prompts, +/- screen size, etc.)
	if sym >= 32 && sym < 127 {
		if sym >= 'A' && sym <= 'Z' {
			sym += 32
		}
		return uint8(sym)
	}
	return 0
}

func (a *DoomApp) slotStateFor(c *gfx.Canvas) *slotState {
	if len(c.Pix) == 0 {
		return &a.slots[0]
	}
	ptr := &c.Pix[0]
	for i := range a.slots {
		if a.slots[i].ptr == ptr {
			return &a.slots[i]
		}
	}
	for i := range a.slots {
		if a.slots[i].ptr == nil {
			a.slots[i].ptr = ptr
			return &a.slots[i]
		}
	}
	a.slots[0] = slotState{ptr: ptr}
	return &a.slots[0]
}

func (a *DoomApp) drawFooter(c *gfx.Canvas) {
	fy := c.H - footerH
	c.FillRect(0, fy, c.W, footerH, gfx.Hex(0x14151C))
	c.FillRect(0, fy, c.W, 1, gfx.Hex(0x2D2F3D))

	var hint string
	if a.mouseLock {
		hint = "Mouse Locked (Esc: Menu & Unlock)  •  WASD/Arrows: Move  •  LMB/Ctrl: Fire  •  RMB/Space/E: Use  •  Shift: Run  •  1-7: Weapons  •  Tab: Map"
	} else {
		hint = "Click game to lock mouse (or play keyboard-only)  •  Enter: Start  •  WASD/Arrows: Move  •  Ctrl/F: Fire  •  Space/E: Use  •  Shift: Run  •  1-7: Weapons"
	}
	c.DrawSansCentered(gfx.Rect{X: 8, Y: fy + 2, W: c.W - 16, H: footerH - 4}, gfx.TruncateSans(hint, 12, false, c.W-24), 12, false, gfx.Hex(0xB8BCC8))
}

func (a *DoomApp) Render(c *gfx.Canvas) {
	slot := a.slotStateFor(c)
	if slot.w != c.W || slot.h != c.H {
		c.Clear(gfx.Hex(0x0B0C10))
		a.drawFooter(c)
		slot.w = c.W
		slot.h = c.H
		slot.hudGen = a.hudGen
	} else if slot.hudGen != a.hudGen {
		a.drawFooter(c)
		slot.hudGen = a.hudGen
	}

	// Largest centered 4:3 CRT aspect viewport above the controls footer.
	availW := c.W
	availH := max(doomH, c.H-footerH)
	dw := (availH * 4) / 3
	dh := availH
	if dw > availW {
		dw = availW
		dh = (availW * 3) / 4
	}
	dw &^= 1
	dh &^= 1
	if dw < doomW {
		dw = min(c.W, doomW)
	}
	if dh < doomH {
		dh = min(availH, doomH)
	}
	dx := (c.W - dw) / 2
	dy := (availH - dh) / 2

	if a.lutW != dw {
		a.xLUT = make([]int, dw)
		for x := 0; x < dw; x++ {
			a.xLUT[x] = (x * doomW) / dw
		}
		a.lutW = dw
	}

	a.fbMu.Lock()
	if !a.hasFrame {
		a.fbMu.Unlock()
		c.DrawSansCentered(gfx.Rect{X: dx, Y: dy, W: dw, H: dh}, "Loading DOOM (1993)...", 18, true, gfx.Hex(0xEF4444))
		return
	}

	// Fast nearest-neighbor 4:3 CRT blit with row duplication (~69% rows are pure memmove!).
	lut := a.xLUT
	prevSY := -1
	var prevRowBytes []byte
	for y := 0; y < dh; y++ {
		sy := (y * doomH) / dh
		dstOff := (dy+y)*c.Stride + dx*4
		rowBytes := c.Pix[dstOff : dstOff+dw*4]
		if sy == prevSY {
			copy(rowBytes, prevRowBytes)
			continue
		}
		srcRow := a.fb32[sy*doomW : (sy+1)*doomW]
		dst32 := unsafe.Slice((*uint32)(unsafe.Pointer(&rowBytes[0])), dw)
		for x := 0; x < dw; x++ {
			dst32[x] = srcRow[lut[x]]
		}
		prevSY = sy
		prevRowBytes = rowBytes
	}
	a.fbMu.Unlock()
}

func main() {
	// 14ms poll (~71 Hz) picks up DOOM's 35 Hz frames with minimal latency and zero beat stutter.
	guest.Run(&DoomApp{}, 14*time.Millisecond)
}
