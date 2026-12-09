package gfx

import (
	_ "embed"
	"image"
	"image/color"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

//go:embed fonts/OpenSans-Regular.ttf
var openSansRegularTTF []byte

//go:embed fonts/OpenSans-Semibold.ttf
var openSansSemiboldTTF []byte

type faceKey struct {
	sizeTenths int
	bold       bool
}

var (
	fontOnce    sync.Once
	fontRegular *opentype.Font
	fontBold    *opentype.Font
	faceMu      sync.Mutex
	faceCache   = map[faceKey]font.Face{}
)

func initFonts() {
	fontOnce.Do(func() {
		fontRegular, _ = opentype.Parse(openSansRegularTTF)
		fontBold, _ = opentype.Parse(openSansSemiboldTTF)
	})
}

func getFace(sizePx float64, bold bool) font.Face {
	initFonts()
	key := faceKey{sizeTenths: int(sizePx*10 + 0.5), bold: bold}
	faceMu.Lock()
	defer faceMu.Unlock()
	if f, ok := faceCache[key]; ok {
		return f
	}
	otf := fontRegular
	if bold && fontBold != nil {
		otf = fontBold
	}
	if otf == nil {
		return nil
	}
	face, err := opentype.NewFace(otf, &opentype.FaceOptions{
		Size:    sizePx,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil
	}
	faceCache[key] = face
	return face
}

func (c *Canvas) asRGBA() *image.RGBA {
	return &image.RGBA{
		Pix:    c.Pix,
		Stride: c.Stride,
		Rect:   image.Rect(0, 0, c.W, c.H),
	}
}

// MeasureSans returns pixel width and line height for s rendered in Open Sans.
func MeasureSans(s string, sizePx float64, bold bool) (int, int) {
	face := getFace(sizePx, bold)
	if face == nil {
		return len(s) * int(sizePx*0.6), int(sizePx)
	}
	d := font.Drawer{Face: face}
	w := d.MeasureString(s).Ceil()
	m := face.Metrics()
	h := (m.Ascent + m.Descent).Ceil()
	return w, h
}

// TruncateSans truncates s with "..." so its rendered width fits inside maxW pixels.
func TruncateSans(s string, sizePx float64, bold bool, maxW int) string {
	if maxW <= 0 || s == "" {
		return ""
	}
	w, _ := MeasureSans(s, sizePx, bold)
	if w <= maxW {
		return s
	}
	runes := []rune(s)
	ellW, _ := MeasureSans("...", sizePx, bold)
	if maxW <= ellW {
		return "..."
	}
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		mw, _ := MeasureSans(string(runes[:mid]), sizePx, bold)
		if mw+ellW <= maxW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(runes[:lo]) + "..."
}

// DrawSans draws anti-aliased Open Sans text with top-left anchor (x, y).
// Returns the pixel advance width of the rendered string.
func (c *Canvas) DrawSans(x, y int, s string, sizePx float64, bold bool, col Color) int {
	if s == "" {
		return 0
	}
	face := getFace(sizePx, bold)
	if face == nil {
		c.DrawText(x, y, s, 1, col)
		return len(s) * 8
	}
	ascent := face.Metrics().Ascent
	dst := c.asRGBA()
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(color.RGBA{R: col.R, G: col.G, B: col.B, A: col.A}),
		Face: face,
		Dot:  fixed.Point26_6{X: fixed.I(x), Y: fixed.I(y) + ascent},
	}
	startX := d.Dot.X
	d.DrawString(s)
	return (d.Dot.X - startX).Ceil()
}

// DrawSansCentered centers anti-aliased Open Sans text inside r.
func (c *Canvas) DrawSansCentered(r Rect, s string, sizePx float64, bold bool, col Color) {
	face := getFace(sizePx, bold)
	if face == nil {
		c.DrawTextCentered(r, s, 1, col)
		return
	}
	d := font.Drawer{Face: face}
	tw := d.MeasureString(s).Ceil()
	m := face.Metrics()
	ascent := m.Ascent.Ceil()
	capH := int(sizePx * 0.72)
	tx := r.X + (r.W-tw)/2
	// Center visually on cap height rather than full ascent+descent box.
	baselineY := r.Y + (r.H+capH)/2
	topY := baselineY - ascent
	c.DrawSans(tx, topY, s, sizePx, bold, col)
}

// DrawSansWrapped word-wraps text inside maxW up to maxLines and returns total height drawn.
func (c *Canvas) DrawSansWrapped(x, y, maxW int, s string, sizePx float64, bold bool, col Color, lineGap, maxLines int) int {
	if s == "" || maxW <= 0 {
		return 0
	}
	_, lh := MeasureSans("Ag", sizePx, bold)
	stepY := lh + lineGap
	words := strings.Fields(s)
	if len(words) == 0 {
		return 0
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		cand := cur + " " + w
		cw, _ := MeasureSans(cand, sizePx, bold)
		if cw <= maxW {
			cur = cand
		} else {
			lines = append(lines, cur)
			cur = w
		}
	}
	lines = append(lines, cur)
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = TruncateSans(lines[maxLines-1]+"...", sizePx, bold, maxW)
	}
	for i, line := range lines {
		c.DrawSans(x, y+i*stepY, line, sizePx, bold, col)
	}
	return len(lines) * stepY
}
