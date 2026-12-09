package main

import (
	"fmt"
	"math/rand"
	"time"

	"binbrowse/pkg/gfx"
	"binbrowse/pkg/guest"
	"binbrowse/pkg/proto"
)

const (
	lifeToolbarH = 54
	cellSize     = 10
)

type LifeApp struct {
	rt *guest.Runtime

	cols, rows int
	grid       []uint8
	next       []uint8
	running    bool
	gen        uint64
	pop        int
	painting   bool

	btnHome   gfx.Rect
	btnToggle gfx.Rect
	btnRand   gfx.Rect
	btnGlider gfx.Rect
	btnClear  gfx.Rect
}

func (a *LifeApp) Init(rt *guest.Runtime) {
	a.rt = rt
	a.cols = rt.Width / cellSize
	a.rows = (rt.Height - lifeToolbarH) / cellSize
	a.grid = make([]uint8, a.cols*a.rows)
	a.next = make([]uint8, a.cols*a.rows)
	a.running = true

	a.btnHome = gfx.Rect{X: 12, Y: 10, W: 92, H: 34}
	a.btnToggle = gfx.Rect{X: 118, Y: 10, W: 96, H: 34}
	a.btnRand = gfx.Rect{X: 224, Y: 10, W: 106, H: 34}
	a.btnGlider = gfx.Rect{X: 340, Y: 10, W: 118, H: 34}
	a.btnClear = gfx.Rect{X: 468, Y: 10, W: 80, H: 34}

	a.seedGliderGun()
	rt.SetTitle("Binned Game of Life — Native MicroVM Simulation")
	rt.Log("LifeApp initialized (%dx%d cells)", a.cols, a.rows)
}

func (a *LifeApp) OnResize(w, h int) {
	newCols := max(10, w/cellSize)
	newRows := max(10, (h-lifeToolbarH)/cellSize)
	newGrid := make([]uint8, newCols*newRows)
	newNext := make([]uint8, newCols*newRows)
	copyW := min(a.cols, newCols)
	copyH := min(a.rows, newRows)
	pop := 0
	for y := 0; y < copyH; y++ {
		for x := 0; x < copyW; x++ {
			v := a.grid[y*a.cols+x]
			newGrid[y*newCols+x] = v
			if v > 0 {
				pop++
			}
		}
	}
	a.cols = newCols
	a.rows = newRows
	a.grid = newGrid
	a.next = newNext
	a.pop = pop
}

func (a *LifeApp) randomize() {
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	a.pop = 0
	for i := range a.grid {
		if rng.Intn(4) == 0 {
			a.grid[i] = 1
			a.pop++
		} else {
			a.grid[i] = 0
		}
	}
	a.gen = 0
}

func (a *LifeApp) clearGrid() {
	clear(a.grid)
	a.gen = 0
	a.pop = 0
}

func (a *LifeApp) seedGliderGun() {
	a.clearGrid()
	// Gosper glider gun coordinates
	pts := [][2]int{
		{1, 5}, {1, 6}, {2, 5}, {2, 6},
		{11, 5}, {11, 6}, {11, 7}, {12, 4}, {12, 8}, {13, 3}, {13, 9}, {14, 3}, {14, 9},
		{15, 6}, {16, 4}, {16, 8}, {17, 5}, {17, 6}, {17, 7}, {18, 6},
		{21, 3}, {21, 4}, {21, 5}, {22, 3}, {22, 4}, {22, 5}, {23, 2}, {23, 6},
		{25, 1}, {25, 2}, {25, 6}, {25, 7},
		{35, 3}, {35, 4}, {36, 3}, {36, 4},
	}
	ox, oy := 8, 6
	for _, p := range pts {
		a.setCell(ox+p[0], oy+p[1], 1)
	}
}

func (a *LifeApp) setCell(cx, cy int, val uint8) {
	if cx < 0 || cy < 0 || cx >= a.cols || cy >= a.rows {
		return
	}
	idx := cy*a.cols + cx
	if a.grid[idx] == 0 && val > 0 {
		a.pop++
	} else if a.grid[idx] > 0 && val == 0 {
		a.pop--
	}
	a.grid[idx] = val
}

func (a *LifeApp) step() {
	pop := 0
	for y := 0; y < a.rows; y++ {
		ym := (y + a.rows - 1) % a.rows
		yp := (y + 1) % a.rows
		for x := 0; x < a.cols; x++ {
			xm := (x + a.cols - 1) % a.cols
			xp := (x + 1) % a.cols
			n := a.alive(xm, ym) + a.alive(x, ym) + a.alive(xp, ym) +
				a.alive(xm, y) + a.alive(xp, y) +
				a.alive(xm, yp) + a.alive(x, yp) + a.alive(xp, yp)
			cur := a.grid[y*a.cols+x]
			var v uint8
			if cur > 0 {
				if n == 2 || n == 3 {
					v = min(cur+1, 255)
				}
			} else if n == 3 {
				v = 1
			}
			a.next[y*a.cols+x] = v
			if v > 0 {
				pop++
			}
		}
	}
	a.grid, a.next = a.next, a.grid
	a.pop = pop
	a.gen++
}

func (a *LifeApp) alive(x, y int) int {
	if a.grid[y*a.cols+x] > 0 {
		return 1
	}
	return 0
}

func (a *LifeApp) OnMouseMove(x, y int, buttons uint8) {
	if !a.painting || (buttons&proto.MouseLeft) == 0 || y < lifeToolbarH {
		return
	}
	a.setCell(x/cellSize, (y-lifeToolbarH)/cellSize, 1)
	a.rt.RequestRedraw()
}

func (a *LifeApp) OnMouseButton(x, y int, button uint8, down bool) {
	if button != proto.MouseLeft {
		return
	}
	if !down {
		a.painting = false
		return
	}
	if y < lifeToolbarH {
		switch {
		case a.btnHome.Contains(x, y):
			a.rt.Navigate("/")
		case a.btnToggle.Contains(x, y):
			a.running = !a.running
			a.rt.RequestRedraw()
		case a.btnRand.Contains(x, y):
			a.randomize()
			a.rt.RequestRedraw()
		case a.btnGlider.Contains(x, y):
			a.seedGliderGun()
			a.rt.RequestRedraw()
		case a.btnClear.Contains(x, y):
			a.clearGrid()
			a.rt.RequestRedraw()
		}
		return
	}
	a.painting = true
	a.setCell(x/cellSize, (y-lifeToolbarH)/cellSize, 1)
	a.rt.RequestRedraw()
}

func (a *LifeApp) OnKey(_ uint32, r rune, down bool, _ uint8) {
	if !down {
		return
	}
	if r == ' ' {
		a.running = !a.running
		a.rt.RequestRedraw()
	}
}

func (a *LifeApp) OnTick(_ time.Time) {
	if a.running {
		a.step()
		a.rt.RequestRedraw()
	}
}

func (a *LifeApp) Render(c *gfx.Canvas) {
	// Toolbar
	c.FillRect(0, 0, c.W, lifeToolbarH, gfx.Hex(0x1E293B))
	c.FillRect(0, lifeToolbarH-1, c.W, 1, gfx.Hex(0x334155))

	c.FillRoundedRect(a.btnHome.X, a.btnHome.Y, a.btnHome.W, a.btnHome.H, 6, gfx.Hex(0x334155))
	c.DrawTextCentered(a.btnHome, "<- HOME", 1, gfx.Hex(0xF8FAFC))

	toggleLabel := "PAUSE"
	toggleCol := gfx.Hex(0xD97706)
	if !a.running {
		toggleLabel = "PLAY"
		toggleCol = gfx.Hex(0x16A34A)
	}
	c.FillRoundedRect(a.btnToggle.X, a.btnToggle.Y, a.btnToggle.W, a.btnToggle.H, 6, toggleCol)
	c.DrawTextCentered(a.btnToggle, toggleLabel, 1, gfx.Hex(0xF8FAFC))

	c.FillRoundedRect(a.btnRand.X, a.btnRand.Y, a.btnRand.W, a.btnRand.H, 6, gfx.Hex(0x2563EB))
	c.DrawTextCentered(a.btnRand, "RANDOMIZE", 1, gfx.Hex(0xF8FAFC))

	c.FillRoundedRect(a.btnGlider.X, a.btnGlider.Y, a.btnGlider.W, a.btnGlider.H, 6, gfx.Hex(0x7C3AED))
	c.DrawTextCentered(a.btnGlider, "GLIDER GUN", 1, gfx.Hex(0xF8FAFC))

	c.FillRoundedRect(a.btnClear.X, a.btnClear.Y, a.btnClear.W, a.btnClear.H, 6, gfx.Hex(0x991B1B))
	c.DrawTextCentered(a.btnClear, "CLEAR", 1, gfx.Hex(0xFEE2E2))

	c.DrawText(572, 23, fmt.Sprintf("GEN: %-6d  POP: %-5d  (CLICK/DRAG TO SPAWN)", a.gen, a.pop), 1, gfx.Hex(0x94A3B8))

	// Grid background
	c.FillRect(0, lifeToolbarH, c.W, c.H-lifeToolbarH, gfx.Hex(0x070B14))

	// Render live cells colored by age
	for y := 0; y < a.rows; y++ {
		py := lifeToolbarH + y*cellSize
		for x := 0; x < a.cols; x++ {
			age := a.grid[y*a.cols+x]
			if age == 0 {
				continue
			}
			var col gfx.Color
			switch {
			case age < 3:
				col = gfx.Hex(0x4ADE80) // bright emerald newborn
			case age < 12:
				col = gfx.Hex(0x22C55E) // vibrant green
			case age < 40:
				col = gfx.Hex(0x06B6D4) // mature cyan
			default:
				col = gfx.Hex(0x3B82F6) // ancient blue
			}
			c.FillRect(x*cellSize+1, py+1, cellSize-2, cellSize-2, col)
		}
	}
}

func main() {
	guest.Run(&LifeApp{}, 80*time.Millisecond)
}
