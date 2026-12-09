package main

import (
	"fmt"
	"math"
	"time"

	"binbrowse/pkg/gfx"
	"binbrowse/pkg/guest"
	"binbrowse/pkg/proto"
)

type Vec3 struct {
	X, Y, Z float64
}

func (a Vec3) Sub(b Vec3) Vec3 { return Vec3{a.X - b.X, a.Y - b.Y, a.Z - b.Z} }
func (a Vec3) Add(b Vec3) Vec3 { return Vec3{a.X + b.X, a.Y + b.Y, a.Z + b.Z} }
func (a Vec3) Mul(s float64) Vec3 {
	return Vec3{a.X * s, a.Y * s, a.Z * s}
}
func (a Vec3) Cross(b Vec3) Vec3 {
	return Vec3{
		a.Y*b.Z - a.Z*b.Y,
		a.Z*b.X - a.X*b.Z,
		a.X*b.Y - a.Y*b.X,
	}
}
func (a Vec3) Norm() Vec3 {
	l := math.Sqrt(a.X*a.X + a.Y*a.Y + a.Z*a.Z)
	if l == 0 {
		return Vec3{0, 1, 0}
	}
	return Vec3{a.X / l, a.Y / l, a.Z / l}
}

type meshInfo struct {
	id    uint32
	name  string
	label string
	tris  int
}

type GPU3DApp struct {
	rt *guest.Runtime

	meshes    []meshInfo
	meshIdx   int
	wireframe bool
	autoSpin  bool
	floorGrid bool

	rotX, rotY, rotZ float64
	velX, velY       float64
	camDist          float64
	dragging         bool
	lastX, lastY     int
	startTime        time.Time
	lastTick         time.Time

	// HUD rects
	hudBar    gfx.Rect
	btnKnot   gfx.Rect
	btnTorus  gfx.Rect
	btnSphere gfx.Rect
	btnCube   gfx.Rect
	btnWire   gfx.Rect
	btnSpin   gfx.Rect
}

func (e *GPU3DApp) Init(rt *guest.Runtime) {
	e.rt = rt
	e.startTime = time.Now()
	e.lastTick = e.startTime
	e.autoSpin = true
	e.floorGrid = true
	e.rotX = 0.35
	e.rotY = 0.55
	e.camDist = 4.6

	// Build high-poly 3D meshes once and upload straight into Host GPU VRAM!
	vKnot := buildTorusKnot(1.15, 0.32, 128, 18)
	vTorus := buildSmoothTorus(1.22, 0.46, 64, 24)
	vSphere := buildGeodesicSphere(1.48, 3)
	vCube := buildCube(1.22)

	rt.GPUUploadMesh(0, vKnot)
	rt.GPUUploadMesh(1, vTorus)
	rt.GPUUploadMesh(2, vSphere)
	rt.GPUUploadMesh(3, vCube)

	e.meshes = []meshInfo{
		{id: 0, name: "Torus Knot", label: "KNOT", tris: len(vKnot) / 3},
		{id: 1, name: "Iridescent Torus", label: "TORUS", tris: len(vTorus) / 3},
		{id: 2, name: "Geodesic Crystal", label: "SPHERE", tris: len(vSphere) / 3},
		{id: 3, name: "Studio Cube", label: "CUBE", tris: len(vCube) / 3},
	}

	e.layout(rt.Width, rt.Height)
	rt.SetTitle("3D Engine — Hardware GPU")
	rt.Log("Uploaded 4 GPU meshes (%d total tris) to host VRAM",
		(len(vKnot)+len(vTorus)+len(vSphere)+len(vCube))/3)

	// Submit initial hardware 3D scene immediately.
	e.submitScene()
}

func (e *GPU3DApp) OnResize(w, h int) {
	e.layout(w, h)
}

func (e *GPU3DApp) layout(w, h int) {
	hudW := min(608, max(440, w-24))
	hx := (w - hudW) / 2
	hy := h - 56
	e.hudBar = gfx.Rect{X: hx, Y: hy, W: hudW, H: 42}

	e.btnKnot = gfx.Rect{X: hx + 10, Y: hy + 7, W: 70, H: 28}
	e.btnTorus = gfx.Rect{X: hx + 86, Y: hy + 7, W: 76, H: 28}
	e.btnSphere = gfx.Rect{X: hx + 168, Y: hy + 7, W: 82, H: 28}
	e.btnCube = gfx.Rect{X: hx + 256, Y: hy + 7, W: 68, H: 28}
	e.btnWire = gfx.Rect{X: hx + 340, Y: hy + 7, W: 98, H: 28}
	e.btnSpin = gfx.Rect{X: hx + 444, Y: hy + 7, W: 96, H: 28}
}

func (e *GPU3DApp) submitScene() {
	var flags uint32 = proto.GPUFlagOverlay2D
	if e.wireframe {
		flags |= proto.GPUFlagWireframe
	}
	if e.floorGrid {
		flags |= proto.GPUFlagFloorGrid
	}
	e.rt.GPUSubmitScene(proto.GPUSceneMsg{
		MeshID:  e.meshes[e.meshIdx].id,
		Flags:   flags,
		RotX:    float32(e.rotX),
		RotY:    float32(e.rotY),
		RotZ:    float32(e.rotZ),
		CamDist: float32(e.camDist),
		FOVDeg:  46.0,
		TimeSec: float32(time.Since(e.startTime).Seconds()),
		ClearR:  0.045,
		ClearG:  0.055,
		ClearB:  0.095,
	})
}

func (e *GPU3DApp) OnMouseMove(x, y int, buttons uint8) {
	if !e.dragging || (buttons&proto.MouseLeft) == 0 {
		e.dragging = false
		return
	}
	dx := x - e.lastX
	dy := y - e.lastY
	e.lastX, e.lastY = x, y
	e.rotY += float64(dx) * 0.01
	e.rotX += float64(dy) * 0.01
	e.velY = float64(dx) * 0.0025
	e.velX = float64(dy) * 0.0025
	e.submitScene()
}

func (e *GPU3DApp) OnMouseButton(x, y int, button uint8, down bool) {
	if button != proto.MouseLeft {
		return
	}
	if !down {
		e.dragging = false
		return
	}
	if e.hudBar.Contains(x, y) {
		hudChanged := true
		switch {
		case e.btnKnot.Contains(x, y):
			e.meshIdx = 0
		case e.btnTorus.Contains(x, y):
			e.meshIdx = 1
		case e.btnSphere.Contains(x, y):
			e.meshIdx = 2
		case e.btnCube.Contains(x, y):
			e.meshIdx = 3
		case e.btnWire.Contains(x, y):
			e.wireframe = !e.wireframe
		case e.btnSpin.Contains(x, y):
			e.autoSpin = !e.autoSpin
		default:
			hudChanged = false
		}
		if hudChanged {
			e.rt.RequestRedraw() // only redraw 2D HUD when HUD state changes!
			e.submitScene()
		}
		return
	}
	e.dragging = true
	e.lastX, e.lastY = x, y
}

func (e *GPU3DApp) OnKey(_ uint32, r rune, down bool, _ uint8) {
	if !down {
		return
	}
	changed := true
	switch r {
	case 'w', 'W':
		e.wireframe = !e.wireframe
	case ' ':
		e.autoSpin = !e.autoSpin
	case 'g', 'G':
		e.floorGrid = !e.floorGrid
	case '1':
		e.meshIdx = 0
	case '2':
		e.meshIdx = 1
	case '3':
		e.meshIdx = 2
	case '4':
		e.meshIdx = 3
	case '+', '=':
		e.camDist = math.Max(2.4, e.camDist-0.35)
		changed = false
	case '-', '_':
		e.camDist = math.Min(9.0, e.camDist+0.35)
		changed = false
	default:
		return
	}
	if changed {
		e.rt.RequestRedraw()
	}
	e.submitScene()
}

// OnTick runs at 120 Hz, sending ONLY a tiny 52-byte GPU draw command (zero software rasterization!).
func (e *GPU3DApp) OnTick(now time.Time) {
	dt := now.Sub(e.lastTick).Seconds()
	if dt <= 0 || dt > 0.1 {
		dt = 1.0 / 120.0
	}
	e.lastTick = now

	if !e.dragging {
		if e.autoSpin {
			e.rotY += 0.65 * dt
			e.rotX += 0.22 * dt
		} else {
			e.rotY += e.velY * 60 * dt
			e.rotX += e.velX * 60 * dt
			damp := math.Pow(0.92, dt*60)
			e.velX *= damp
			e.velY *= damp
		}
	}
	e.submitScene()
}

// Render draws ONLY the transparent 2D HUD overlay into ivshmem (alpha-blended over hardware OpenGL 3D).
func (e *GPU3DApp) Render(c *gfx.Canvas) {
	// Clear to fully transparent (R=0, G=0, B=0, A=0) so the host's hardware 3D viewport shows through!
	clear(c.Pix)

	m := e.meshes[e.meshIdx]
	// Top-left crisp glass title overlay
	c.DrawSans(24, 18, "Hardware 3D Engine", 22, true, gfx.Hex(0xF8FAFC))
	sub := fmt.Sprintf("%s  •  %d triangles  •  OpenGL 3.3 GLSL on Host GPU  •  Drag to orbit", m.name, m.tris)
	c.DrawSans(24, 48, sub, 13, false, gfx.Hex(0x94A3B8))

	// Floating glass bottom HUD pill
	h := e.hudBar
	c.FillRoundedRectAA(float64(h.X), float64(h.Y), float64(h.W), float64(h.H), 11, gfx.RGBA(22, 26, 42, 224))
	c.StrokeRoundedRectAA(float64(h.X), float64(h.Y), float64(h.W), float64(h.H), 11, 1.1, gfx.RGBA(148, 163, 184, 70))

	e.drawBtn(c, e.btnKnot, "Knot", e.meshIdx == 0, gfx.Hex(0x7C3AED))
	e.drawBtn(c, e.btnTorus, "Torus", e.meshIdx == 1, gfx.Hex(0x0284C7))
	e.drawBtn(c, e.btnSphere, "Sphere", e.meshIdx == 2, gfx.Hex(0x10B981))
	e.drawBtn(c, e.btnCube, "Cube", e.meshIdx == 3, gfx.Hex(0xEC4899))
	e.drawBtn(c, e.btnWire, "Wireframe", e.wireframe, gfx.Hex(0x0F766E))
	e.drawBtn(c, e.btnSpin, "Auto-Spin", e.autoSpin, gfx.Hex(0x2563EB))

	if h.W >= 580 {
		c.DrawSans(h.X+548, h.Y+14, "W / Spc", 11.5, false, gfx.Hex(0x94A3B8))
	}
}

func (e *GPU3DApp) drawBtn(c *gfx.Canvas, r gfx.Rect, label string, active bool, accent gfx.Color) {
	bg := gfx.RGBA(42, 48, 72, 230)
	fg := gfx.Hex(0xCBD5E1)
	if active {
		bg = accent
		fg = gfx.Hex(0xFFFFFF)
	}
	c.FillRoundedRectAA(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), 7, bg)
	c.DrawSansCentered(r, label, 12.5, active, fg)
}

// --- High-Poly Procedural 3D Mesh Builders (interleaved Pos + Normal + Color) ---

func makeVert(p, n Vec3, r, g, b float32) proto.GPUVertex {
	return proto.GPUVertex{
		PX: float32(p.X), PY: float32(p.Y), PZ: float32(p.Z),
		NX: float32(n.X), NY: float32(n.Y), NZ: float32(n.Z),
		R: r, G: g, B: b,
	}
}

func buildTorusKnot(scale, tubeR float64, segU, segV int) []proto.GPUVertex {
	// (2, 3) Trefoil torus knot with Frenet frame tube + smooth vertex normals
	knotPos := func(t float64) Vec3 {
		r := math.Cos(3*t) + 2.0
		return Vec3{
			X: r * math.Cos(2*t) * 0.48 * scale,
			Y: -math.Sin(3*t) * 0.55 * scale,
			Z: r * math.Sin(2*t) * 0.48 * scale,
		}
	}
	ring := make([][]Vec3, segU)
	norms := make([][]Vec3, segU)
	cols := make([][3]float32, segU)

	for i := 0; i < segU; i++ {
		t := float64(i) * 2 * math.Pi / float64(segU)
		p := knotPos(t)
		pNext := knotPos(t + 0.002)
		tan := pNext.Sub(p).Norm()
		up := Vec3{0, 1, 0}
		if math.Abs(tan.Y) > 0.95 {
			up = Vec3{1, 0, 0}
		}
		bin := tan.Cross(up).Norm()
		nor := bin.Cross(tan).Norm()

		ring[i] = make([]Vec3, segV)
		norms[i] = make([]Vec3, segV)
		// Vibrant iridescent violet -> cyan -> magenta -> coral sweep
		cols[i] = [3]float32{
			float32(0.55 + 0.42*math.Sin(t*2.0)),
			float32(0.45 + 0.45*math.Sin(t*2.0+2.1)),
			float32(0.75 + 0.24*math.Cos(t*2.0+0.6)),
		}
		for j := 0; j < segV; j++ {
			a := float64(j) * 2 * math.Pi / float64(segV)
			dir := nor.Mul(math.Cos(a)).Add(bin.Mul(math.Sin(a))).Norm()
			norms[i][j] = dir
			ring[i][j] = p.Add(dir.Mul(tubeR))
		}
	}

	out := make([]proto.GPUVertex, 0, segU*segV*6)
	for i := 0; i < segU; i++ {
		ni := (i + 1) % segU
		c0, c1 := cols[i], cols[ni]
		for j := 0; j < segV; j++ {
			nj := (j + 1) % segV
			v00 := makeVert(ring[i][j], norms[i][j], c0[0], c0[1], c0[2])
			v10 := makeVert(ring[ni][j], norms[ni][j], c1[0], c1[1], c1[2])
			v11 := makeVert(ring[ni][nj], norms[ni][nj], c1[0], c1[1], c1[2])
			v01 := makeVert(ring[i][nj], norms[i][nj], c0[0], c0[1], c0[2])
			out = append(out, v00, v10, v11, v00, v11, v01)
		}
	}
	return out
}

func buildSmoothTorus(R, r float64, segMajor, segMinor int) []proto.GPUVertex {
	pos := make([][]Vec3, segMajor)
	nrm := make([][]Vec3, segMajor)
	cols := make([][3]float32, segMajor)
	for i := 0; i < segMajor; i++ {
		u := float64(i) * 2 * math.Pi / float64(segMajor)
		cu, su := math.Cos(u), math.Sin(u)
		center := Vec3{R * cu, 0, R * su}
		pos[i] = make([]Vec3, segMinor)
		nrm[i] = make([]Vec3, segMinor)
		cols[i] = [3]float32{
			float32(0.45 + 0.45*math.Sin(u)),
			float32(0.45 + 0.45*math.Sin(u+2.1)),
			float32(0.78 + 0.20*math.Cos(u)),
		}
		for j := 0; j < segMinor; j++ {
			v := float64(j) * 2 * math.Pi / float64(segMinor)
			cv, sv := math.Cos(v), math.Sin(v)
			p := Vec3{(R + r*cv) * cu, r * sv, (R + r*cv) * su}
			pos[i][j] = p
			nrm[i][j] = p.Sub(center).Norm()
		}
	}
	out := make([]proto.GPUVertex, 0, segMajor*segMinor*6)
	for i := 0; i < segMajor; i++ {
		ni := (i + 1) % segMajor
		c0, c1 := cols[i], cols[ni]
		for j := 0; j < segMinor; j++ {
			nj := (j + 1) % segMinor
			v00 := makeVert(pos[i][j], nrm[i][j], c0[0], c0[1], c0[2])
			v10 := makeVert(pos[ni][j], nrm[ni][j], c1[0], c1[1], c1[2])
			v11 := makeVert(pos[ni][nj], nrm[ni][nj], c1[0], c1[1], c1[2])
			v01 := makeVert(pos[i][nj], nrm[i][nj], c0[0], c0[1], c0[2])
			out = append(out, v00, v10, v11, v00, v11, v01)
		}
	}
	return out
}

func buildGeodesicSphere(radius float64, subdiv int) []proto.GPUVertex {
	phi := (1 + math.Sqrt(5)) / 2
	verts := []Vec3{
		{-1, phi, 0}, {1, phi, 0}, {-1, -phi, 0}, {1, -phi, 0},
		{0, -1, phi}, {0, 1, phi}, {0, -1, -phi}, {0, 1, -phi},
		{phi, 0, -1}, {phi, 0, 1}, {-phi, 0, -1}, {-phi, 0, 1},
	}
	for i := range verts {
		verts[i] = verts[i].Norm().Mul(radius)
	}
	faces := [][3]int{
		{0, 11, 5}, {0, 5, 1}, {0, 1, 7}, {0, 7, 10}, {0, 10, 11},
		{1, 5, 9}, {5, 11, 4}, {11, 10, 2}, {10, 7, 6}, {7, 1, 8},
		{3, 9, 4}, {3, 4, 2}, {3, 2, 6}, {3, 6, 8}, {3, 8, 9},
		{4, 9, 5}, {2, 4, 11}, {6, 2, 10}, {8, 6, 7}, {9, 8, 1},
	}
	for s := 0; s < subdiv; s++ {
		midCache := map[[2]int]int{}
		mid := func(i, j int) int {
			if i > j {
				i, j = j, i
			}
			key := [2]int{i, j}
			if idx, ok := midCache[key]; ok {
				return idx
			}
			m := verts[i].Add(verts[j]).Mul(0.5).Norm().Mul(radius)
			idx := len(verts)
			verts = append(verts, m)
			midCache[key] = idx
			return idx
		}
		var next [][3]int
		for _, f := range faces {
			a, b, c := mid(f[0], f[1]), mid(f[1], f[2]), mid(f[2], f[0])
			next = append(next, [3]int{f[0], a, c}, [3]int{f[1], b, a}, [3]int{f[2], c, b}, [3]int{a, b, c})
		}
		faces = next
	}
	out := make([]proto.GPUVertex, 0, len(faces)*3)
	for _, f := range faces {
		a, b, c := verts[f[0]], verts[f[1]], verts[f[2]]
		// Crisp faceted crystal normal
		n := b.Sub(a).Cross(c.Sub(a)).Norm()
		center := a.Add(b).Add(c).Mul(1.0 / 3.0).Norm()
		r := float32(0.25 + 0.60*(center.X*0.5+0.5))
		g := float32(0.55 + 0.40*(center.Y*0.5+0.5))
		bl := float32(0.75 + 0.25*(center.Z*0.5+0.5))
		out = append(out, makeVert(a, n, r, g, bl), makeVert(b, n, r, g, bl), makeVert(c, n, r, g, bl))
	}
	return out
}

func buildCube(s float64) []proto.GPUVertex {
	type face struct {
		pts [4]Vec3
		n   Vec3
		col [3]float32
	}
	faces := []face{
		{[4]Vec3{{-s, -s, s}, {s, -s, s}, {s, s, s}, {-s, s, s}}, Vec3{0, 0, 1}, [3]float32{0.93, 0.28, 0.60}},
		{[4]Vec3{{s, -s, -s}, {-s, -s, -s}, {-s, s, -s}, {s, s, -s}}, Vec3{0, 0, -1}, [3]float32{0.22, 0.74, 0.97}},
		{[4]Vec3{{-s, s, s}, {s, s, s}, {s, s, -s}, {-s, s, -s}}, Vec3{0, 1, 0}, [3]float32{0.13, 0.77, 0.37}},
		{[4]Vec3{{-s, -s, -s}, {s, -s, -s}, {s, -s, s}, {-s, -s, s}}, Vec3{0, -1, 0}, [3]float32{0.96, 0.62, 0.04}},
		{[4]Vec3{{s, -s, s}, {s, -s, -s}, {s, s, -s}, {s, s, s}}, Vec3{1, 0, 0}, [3]float32{0.94, 0.27, 0.27}},
		{[4]Vec3{{-s, -s, -s}, {-s, -s, s}, {-s, s, s}, {-s, s, -s}}, Vec3{-1, 0, 0}, [3]float32{0.55, 0.36, 0.96}},
	}
	out := make([]proto.GPUVertex, 0, 36)
	for _, f := range faces {
		v0 := makeVert(f.pts[0], f.n, f.col[0], f.col[1], f.col[2])
		v1 := makeVert(f.pts[1], f.n, f.col[0], f.col[1], f.col[2])
		v2 := makeVert(f.pts[2], f.n, f.col[0], f.col[1], f.col[2])
		v3 := makeVert(f.pts[3], f.n, f.col[0], f.col[1], f.col[2])
		out = append(out, v0, v1, v2, v0, v2, v3)
	}
	return out
}

func main() {
	guest.Run(&GPU3DApp{}, 8*time.Millisecond) // 120 Hz GPU command stream!
}
