package gfx

import "math"

// blendPixel alpha-blends col scaled by coverage [0..1] onto pixel (x, y).
func (c *Canvas) blendPixel(x, y int, col Color, cov float64) {
	if cov <= 0 || x < 0 || y < 0 || x >= c.W || y >= c.H {
		return
	}
	if cov > 1 {
		cov = 1
	}
	a := uint32(float64(col.A)*cov + 0.5)
	if a == 0 {
		return
	}
	i := y*c.Stride + x*4
	if a >= 255 {
		c.Pix[i] = col.R
		c.Pix[i+1] = col.G
		c.Pix[i+2] = col.B
		c.Pix[i+3] = 255
		return
	}
	inv := 255 - a
	c.Pix[i] = uint8((uint32(col.R)*a + uint32(c.Pix[i])*inv) / 255)
	c.Pix[i+1] = uint8((uint32(col.G)*a + uint32(c.Pix[i+1])*inv) / 255)
	c.Pix[i+2] = uint8((uint32(col.B)*a + uint32(c.Pix[i+2])*inv) / 255)
	c.Pix[i+3] = 255
}

// sdRoundedBox returns the signed distance from (px, py) to a rounded box centered at (cx, cy)
// with half-extents (bx, by) and corner radius r. Negative = inside, positive = outside.
func sdRoundedBox(px, py, cx, cy, bx, by, r float64) float64 {
	qx := math.Abs(px-cx) - bx + r
	qy := math.Abs(py-cy) - by + r
	ox := math.Max(qx, 0)
	oy := math.Max(qy, 0)
	return math.Sqrt(ox*ox+oy*oy) + math.Min(math.Max(qx, qy), 0) - r
}

// FillRoundedRectAA draws a smooth anti-aliased rounded rectangle using SDF coverage on borders
// and fast flat row fills for the interior.
func (c *Canvas) FillRoundedRectAA(x, y, w, h, r float64, col Color) {
	if w <= 0 || h <= 0 {
		return
	}
	maxR := math.Min(w, h) * 0.5
	if r > maxR {
		r = maxR
	}
	if r < 0 {
		r = 0
	}

	cx := x + w*0.5
	cy := y + h*0.5
	bx := w * 0.5
	by := h * 0.5

	// Fast opaque interior block (avoids SDF per pixel in the middle of big cards).
	ri := int(math.Ceil(r)) + 1
	ix0 := int(math.Ceil(x)) + ri
	iy0 := int(math.Ceil(y)) + ri
	ix1 := int(math.Floor(x+w)) - ri
	iy1 := int(math.Floor(y+h)) - ri
	hasInterior := ix1 > ix0 && iy1 > iy0
	if hasInterior {
		c.FillRect(ix0, iy0, ix1-ix0, iy1-iy0, col)
	}

	minX := max(0, int(math.Floor(x))-1)
	maxX := min(c.W-1, int(math.Ceil(x+w))+1)
	minY := max(0, int(math.Floor(y))-1)
	maxY := min(c.H-1, int(math.Ceil(y+h))+1)

	for py := minY; py <= maxY; py++ {
		fpy := float64(py) + 0.5
		inYBand := hasInterior && py >= iy0 && py < iy1
		for px := minX; px <= maxX; px++ {
			if inYBand && px >= ix0 && px < ix1 {
				px = ix1 - 1
				continue
			}
			d := sdRoundedBox(float64(px)+0.5, fpy, cx, cy, bx, by, r)
			if d < 0.5 {
				cov := 0.5 - d
				c.blendPixel(px, py, col, cov)
			}
		}
	}
}

// StrokeRoundedRectAA draws a crisp anti-aliased rounded rectangle outline (e.g. 1px Material border).
func (c *Canvas) StrokeRoundedRectAA(x, y, w, h, r, thickness float64, col Color) {
	if w <= 0 || h <= 0 || thickness <= 0 {
		return
	}
	maxR := math.Min(w, h) * 0.5
	if r > maxR {
		r = maxR
	}
	// Inset stroke slightly so outer edge aligns crisply with FillRoundedRectAA(x,y,w,h,r).
	halfT := thickness * 0.5
	cx := x + w*0.5
	cy := y + h*0.5
	bx := w*0.5 - halfT
	by := h*0.5 - halfT
	ir := math.Max(0, r-halfT)

	pad := int(math.Ceil(thickness)) + 2
	minX := max(0, int(math.Floor(x))-pad)
	maxX := min(c.W-1, int(math.Ceil(x+w))+pad)
	minY := max(0, int(math.Floor(y))-pad)
	maxY := min(c.H-1, int(math.Ceil(y+h))+pad)

	// Skip completely interior hollow region for speed.
	ri := int(math.Ceil(r+thickness)) + 2
	hx0 := int(math.Ceil(x)) + ri
	hy0 := int(math.Ceil(y)) + ri
	hx1 := int(math.Floor(x+w)) - ri
	hy1 := int(math.Floor(y+h)) - ri
	hasHole := hx1 > hx0 && hy1 > hy0

	for py := minY; py <= maxY; py++ {
		fpy := float64(py) + 0.5
		inYHole := hasHole && py >= hy0 && py < hy1
		for px := minX; px <= maxX; px++ {
			if inYHole && px >= hx0 && px < hx1 {
				px = hx1 - 1
				continue
			}
			d := math.Abs(sdRoundedBox(float64(px)+0.5, fpy, cx, cy, bx, by, ir)) - halfT
			if d < 0.5 {
				c.blendPixel(px, py, col, 0.5-d)
			}
		}
	}
}

// DrawSoftShadow renders a smooth Material-style elevation shadow beneath a rounded rectangle.
func (c *Canvas) DrawSoftShadow(x, y, w, h, r, spread, offsetY float64, maxAlpha uint8) {
	if w <= 0 || h <= 0 || spread <= 0 || maxAlpha == 0 {
		return
	}
	cx := x + w*0.5
	cy := y + offsetY + h*0.5
	bx := w * 0.5
	by := h * 0.5
	pad := int(math.Ceil(spread)) + 2

	minX := max(0, int(math.Floor(x))-pad)
	maxX := min(c.W-1, int(math.Ceil(x+w))+pad)
	minY := max(0, int(math.Floor(y+offsetY))-pad)
	maxY := min(c.H-1, int(math.Ceil(y+offsetY+h))+pad)

	// Skip interior covered by the card itself.
	ri := int(math.Ceil(r)) + 1
	ix0 := int(math.Ceil(x)) + ri
	iy0 := int(math.Ceil(y)) + ri
	ix1 := int(math.Floor(x+w)) - ri
	iy1 := int(math.Floor(y+h)) - ri
	hasInterior := ix1 > ix0 && iy1 > iy0

	shadowCol := Color{0, 0, 0, maxAlpha}
	for py := minY; py <= maxY; py++ {
		fpy := float64(py) + 0.5
		inY := hasInterior && py >= iy0 && py < iy1
		for px := minX; px <= maxX; px++ {
			if inY && px >= ix0 && px < ix1 {
				px = ix1 - 1
				continue
			}
			d := sdRoundedBox(float64(px)+0.5, fpy, cx, cy, bx, by, r)
			if d < spread {
				t := 1.0 - math.Max(0, d)/spread
				// Smooth quadratic Gaussian-like falloff.
				c.blendPixel(px, py, shadowCol, t*t)
			}
		}
	}
}

// FillCircleAA draws a smooth anti-aliased filled circle.
func (c *Canvas) FillCircleAA(cx, cy, r float64, col Color) {
	if r <= 0 {
		return
	}
	minX := max(0, int(math.Floor(cx-r))-1)
	maxX := min(c.W-1, int(math.Ceil(cx+r))+1)
	minY := max(0, int(math.Floor(cy-r))-1)
	maxY := min(c.H-1, int(math.Ceil(cy+r))+1)
	for py := minY; py <= maxY; py++ {
		dy := float64(py) + 0.5 - cy
		for px := minX; px <= maxX; px++ {
			dx := float64(px) + 0.5 - cx
			d := math.Sqrt(dx*dx+dy*dy) - r
			if d < 0.5 {
				c.blendPixel(px, py, col, 0.5-d)
			}
		}
	}
}

// StrokeCircleAA draws a crisp anti-aliased circular outline.
func (c *Canvas) StrokeCircleAA(cx, cy, r, thickness float64, col Color) {
	if r <= 0 || thickness <= 0 {
		return
	}
	halfT := thickness * 0.5
	pad := r + halfT + 1.5
	minX := max(0, int(math.Floor(cx-pad)))
	maxX := min(c.W-1, int(math.Ceil(cx+pad)))
	minY := max(0, int(math.Floor(cy-pad)))
	maxY := min(c.H-1, int(math.Ceil(cy+pad)))
	for py := minY; py <= maxY; py++ {
		dy := float64(py) + 0.5 - cy
		for px := minX; px <= maxX; px++ {
			dx := float64(px) + 0.5 - cx
			d := math.Abs(math.Sqrt(dx*dx+dy*dy)-r) - halfT
			if d < 0.5 {
				c.blendPixel(px, py, col, 0.5-d)
			}
		}
	}
}

// DrawLineAA draws a smooth anti-aliased rounded-cap line segment of width thickness.
func (c *Canvas) DrawLineAA(x0, y0, x1, y1, thickness float64, col Color) {
	if thickness <= 0 {
		return
	}
	halfT := thickness * 0.5
	pad := halfT + 1.5
	minX := max(0, int(math.Floor(math.Min(x0, x1)-pad)))
	maxX := min(c.W-1, int(math.Ceil(math.Max(x0, x1)+pad)))
	minY := max(0, int(math.Floor(math.Min(y0, y1)-pad)))
	maxY := min(c.H-1, int(math.Ceil(math.Max(y0, y1)+pad)))

	vx := x1 - x0
	vy := y1 - y0
	vlen2 := vx*vx + vy*vy

	for py := minY; py <= maxY; py++ {
		fpy := float64(py) + 0.5
		for px := minX; px <= maxX; px++ {
			fpx := float64(px) + 0.5
			var dist float64
			if vlen2 < 1e-6 {
				dist = math.Hypot(fpx-x0, fpy-y0)
			} else {
				t := ((fpx-x0)*vx + (fpy-y0)*vy) / vlen2
				if t < 0 {
					t = 0
				} else if t > 1 {
					t = 1
				}
				dist = math.Hypot(fpx-(x0+t*vx), fpy-(y0+t*vy))
			}
			d := dist - halfT
			if d < 0.5 {
				c.blendPixel(px, py, col, 0.5-d)
			}
		}
	}
}
