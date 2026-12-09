package gfx

// Color is an RGBA32 color (R, G, B, A bytes in memory, matching SDL_PIXELFORMAT_ABGR8888 on LE).
type Color struct {
	R, G, B, A uint8
}

func RGB(r, g, b uint8) Color        { return Color{r, g, b, 255} }
func RGBA(r, g, b, a uint8) Color    { return Color{r, g, b, a} }
func Hex(hex uint32) Color           { return Color{uint8(hex >> 16), uint8(hex >> 8), uint8(hex), 255} }

// Rect is an integer rectangle used for layout and hit-testing.
type Rect struct {
	X, Y, W, H int
}

func (r Rect) Contains(x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// Canvas wraps a linear RGBA32 pixel slice (backed by ivshmem or heap memory).
type Canvas struct {
	W, H   int
	Stride int // bytes per row (W * 4)
	Pix    []byte
}

func NewCanvas(w, h int, backing []byte) *Canvas {
	stride := w * 4
	if backing == nil {
		backing = make([]byte, stride*h)
	}
	return &Canvas{W: w, H: h, Stride: stride, Pix: backing[:stride*h]}
}

func (c *Canvas) Clear(col Color) {
	if c.W <= 0 || c.H <= 0 {
		return
	}
	// Fill first row, then copy exponentially.
	row := c.Pix[:c.Stride]
	for x := 0; x < c.W; x++ {
		i := x * 4
		row[i] = col.R
		row[i+1] = col.G
		row[i+2] = col.B
		row[i+3] = col.A
	}
	for y := 1; y < c.H; y++ {
		copy(c.Pix[y*c.Stride:(y+1)*c.Stride], row)
	}
}

func (c *Canvas) SetPixel(x, y int, col Color) {
	if x < 0 || y < 0 || x >= c.W || y >= c.H {
		return
	}
	i := y*c.Stride + x*4
	if col.A == 255 {
		c.Pix[i] = col.R
		c.Pix[i+1] = col.G
		c.Pix[i+2] = col.B
		c.Pix[i+3] = 255
		return
	}
	if col.A == 0 {
		return
	}
	a := uint32(col.A)
	inv := 255 - a
	c.Pix[i] = uint8((uint32(col.R)*a + uint32(c.Pix[i])*inv) / 255)
	c.Pix[i+1] = uint8((uint32(col.G)*a + uint32(c.Pix[i+1])*inv) / 255)
	c.Pix[i+2] = uint8((uint32(col.B)*a + uint32(c.Pix[i+2])*inv) / 255)
	c.Pix[i+3] = 255
}

func (c *Canvas) FillRect(x, y, w, h int, col Color) {
	if w <= 0 || h <= 0 {
		return
	}
	x0 := max(0, x)
	y0 := max(0, y)
	x1 := min(c.W, x+w)
	y1 := min(c.H, y+h)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	if col.A == 255 {
		// Fast opaque fill.
		rowLen := (x1 - x0) * 4
		firstOff := y0*c.Stride + x0*4
		firstRow := c.Pix[firstOff : firstOff+rowLen]
		for i := 0; i < rowLen; i += 4 {
			firstRow[i] = col.R
			firstRow[i+1] = col.G
			firstRow[i+2] = col.B
			firstRow[i+3] = 255
		}
		for py := y0 + 1; py < y1; py++ {
			off := py*c.Stride + x0*4
			copy(c.Pix[off:off+rowLen], firstRow)
		}
		return
	}
	for py := y0; py < y1; py++ {
		for px := x0; px < x1; px++ {
			c.SetPixel(px, py, col)
		}
	}
}

func (c *Canvas) StrokeRect(x, y, w, h, thickness int, col Color) {
	if thickness < 1 {
		thickness = 1
	}
	c.FillRect(x, y, w, thickness, col)
	c.FillRect(x, y+h-thickness, w, thickness, col)
	c.FillRect(x, y, thickness, h, col)
	c.FillRect(x+w-thickness, y, thickness, h, col)
}

func (c *Canvas) FillRoundedRect(x, y, w, h, r int, col Color) {
	if r <= 0 {
		c.FillRect(x, y, w, h, col)
		return
	}
	if r*2 > w {
		r = w / 2
	}
	if r*2 > h {
		r = h / 2
	}
	// Center cross
	c.FillRect(x+r, y, w-2*r, h, col)
	c.FillRect(x, y+r, r, h-2*r, col)
	c.FillRect(x+w-r, y+r, r, h-2*r, col)
	// Four rounded corners
	rr := r * r
	for dy := 0; dy < r; dy++ {
		for dx := 0; dx < r; dx++ {
			ox := r - 1 - dx
			oy := r - 1 - dy
			if ox*ox+oy*oy <= rr {
				c.SetPixel(x+dx, y+dy, col)
				c.SetPixel(x+w-1-dx, y+dy, col)
				c.SetPixel(x+dx, y+h-1-dy, col)
				c.SetPixel(x+w-1-dx, y+h-1-dy, col)
			}
		}
	}
}

func (c *Canvas) FillCircle(cx, cy, r int, col Color) {
	if r <= 0 {
		c.SetPixel(cx, cy, col)
		return
	}
	rr := r * r
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= rr {
				c.SetPixel(cx+dx, cy+dy, col)
			}
		}
	}
}

func (c *Canvas) DrawLine(x0, y0, x1, y1, radius int, col Color) {
	dx := abs(x1 - x0)
	dy := abs(y1 - y0)
	sx := 1
	if x0 > x1 {
		sx = -1
	}
	sy := 1
	if y0 > y1 {
		sy = -1
	}
	err := dx - dy
	for {
		if radius <= 1 {
			c.SetPixel(x0, y0, col)
		} else {
			c.FillCircle(x0, y0, radius, col)
		}
		if x0 == x1 && y0 == y1 {
			break
		}
		e2 := 2 * err
		if e2 > -dy {
			err -= dy
			x0 += sx
		}
		if e2 < dx {
			err += dx
			y0 += sy
		}
	}
}

func (c *Canvas) FillGradientV(x, y, w, h int, top, bottom Color) {
	if h <= 0 || w <= 0 {
		return
	}
	for row := 0; row < h; row++ {
		t := float64(row) / float64(max(1, h-1))
		col := Color{
			R: uint8(float64(top.R)*(1-t) + float64(bottom.R)*t),
			G: uint8(float64(top.G)*(1-t) + float64(bottom.G)*t),
			B: uint8(float64(top.B)*(1-t) + float64(bottom.B)*t),
			A: 255,
		}
		c.FillRect(x, y+row, w, 1, col)
	}
}

func MeasureText(s string, scale int) (int, int) {
	if scale < 1 {
		scale = 1
	}
	return len(s) * 8 * scale, 8 * scale
}

func (c *Canvas) DrawText(x, y int, s string, scale int, col Color) {
	if scale < 1 {
		scale = 1
	}
	cx := x
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\n' {
			cx = x
			y += 10 * scale
			continue
		}
		if ch < 32 || ch > 126 {
			ch = '?'
		}
		glyph := font8x8Basic[ch-32]
		for gy := 0; gy < 8; gy++ {
			bits := glyph[gy]
			if bits == 0 {
				continue
			}
			for gx := 0; gx < 8; gx++ {
				if (bits & (0x80 >> gx)) != 0 {
					if scale == 1 {
						c.SetPixel(cx+gx, y+gy, col)
					} else {
						c.FillRect(cx+gx*scale, y+gy*scale, scale, scale, col)
					}
				}
			}
		}
		cx += 8 * scale
	}
}

func (c *Canvas) DrawTextCentered(r Rect, s string, scale int, col Color) {
	tw, th := MeasureText(s, scale)
	tx := r.X + (r.W-tw)/2
	ty := r.Y + (r.H-th)/2
	c.DrawText(tx, ty, s, scale, col)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
