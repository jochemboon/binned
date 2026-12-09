package main

import (
	"fmt"
	"math"
	"math/rand"
	"time"

	"binbrowse/pkg/gfx"
	"binbrowse/pkg/guest"
	"binbrowse/pkg/proto"
)

const (
	worldChunksX = 3 // 3x3 chunks = 48x48 horizontal world
	worldChunksZ = 3
	chunkSize    = 16
	worldW       = worldChunksX * chunkSize // 48
	worldH       = 28
	worldD       = worldChunksZ * chunkSize // 48
	waterLevel   = 7
	selMeshID    = 30
)

type Block uint8

const (
	BlkAir Block = iota
	BlkGrass
	BlkStone
	BlkDirt
	BlkCobble
	BlkPlanks
	BlkBrick
	BlkWood
	BlkLeaves
	BlkGold
	BlkSand
	BlkWater
	BlkBedrock
)

type blockDef struct {
	name      string
	top       [3]float32
	side      [3]float32
	bottom    [3]float32
	solid     bool
	isWater   bool
	hotbarCol gfx.Color
	hotbarTop gfx.Color
}

var blockDefs = [...]blockDef{
	BlkAir:     {name: "Air"},
	BlkGrass:   {name: "Grass", top: [3]float32{0.42, 0.84, 0.25}, side: [3]float32{0.53, 0.37, 0.24}, bottom: [3]float32{0.50, 0.34, 0.21}, solid: true, hotbarCol: gfx.Hex(0x866043), hotbarTop: gfx.Hex(0x6CD440)},
	BlkStone:   {name: "Stone", top: [3]float32{0.55, 0.56, 0.57}, side: [3]float32{0.52, 0.53, 0.54}, bottom: [3]float32{0.48, 0.49, 0.50}, solid: true, hotbarCol: gfx.Hex(0x888A8C), hotbarTop: gfx.Hex(0x939597)},
	BlkDirt:    {name: "Dirt", top: [3]float32{0.54, 0.37, 0.24}, side: [3]float32{0.52, 0.35, 0.22}, bottom: [3]float32{0.48, 0.32, 0.20}, solid: true, hotbarCol: gfx.Hex(0x866043), hotbarTop: gfx.Hex(0x906748)},
	BlkCobble:  {name: "Cobblestone", top: [3]float32{0.46, 0.47, 0.48}, side: [3]float32{0.43, 0.44, 0.45}, bottom: [3]float32{0.39, 0.40, 0.41}, solid: true, hotbarCol: gfx.Hex(0x6D7073), hotbarTop: gfx.Hex(0x7A7D80)},
	BlkPlanks:  {name: "Wood Planks", top: [3]float32{0.73, 0.57, 0.35}, side: [3]float32{0.69, 0.53, 0.31}, bottom: [3]float32{0.64, 0.48, 0.28}, solid: true, hotbarCol: gfx.Hex(0xB48A52), hotbarTop: gfx.Hex(0xC2995E)},
	BlkBrick:   {name: "Bricks", top: [3]float32{0.67, 0.31, 0.24}, side: [3]float32{0.64, 0.28, 0.21}, bottom: [3]float32{0.58, 0.24, 0.18}, solid: true, hotbarCol: gfx.Hex(0xA64B38), hotbarTop: gfx.Hex(0xB55440)},
	BlkWood:    {name: "Oak Log", top: [3]float32{0.67, 0.54, 0.34}, side: [3]float32{0.40, 0.30, 0.19}, bottom: [3]float32{0.65, 0.52, 0.32}, solid: true, hotbarCol: gfx.Hex(0x664C30), hotbarTop: gfx.Hex(0xAA8856)},
	BlkLeaves:  {name: "Leaves", top: [3]float32{0.25, 0.68, 0.22}, side: [3]float32{0.22, 0.62, 0.20}, bottom: [3]float32{0.18, 0.54, 0.16}, solid: true, hotbarCol: gfx.Hex(0x3AA133), hotbarTop: gfx.Hex(0x46B83E)},
	BlkGold:    {name: "Gold Block", top: [3]float32{0.99, 0.85, 0.22}, side: [3]float32{0.94, 0.77, 0.16}, bottom: [3]float32{0.85, 0.68, 0.12}, solid: true, hotbarCol: gfx.Hex(0xF0C429), hotbarTop: gfx.Hex(0xFFE042)},
	BlkSand:    {name: "Sand", top: [3]float32{0.89, 0.85, 0.63}, side: [3]float32{0.86, 0.81, 0.59}, bottom: [3]float32{0.82, 0.77, 0.55}, solid: true, hotbarCol: gfx.Hex(0xDBD097), hotbarTop: gfx.Hex(0xE6DCA6)},
	BlkWater:   {name: "Water", top: [3]float32{0.18, 0.48, 0.88}, side: [3]float32{0.15, 0.42, 0.82}, bottom: [3]float32{0.12, 0.35, 0.72}, solid: false, isWater: true, hotbarCol: gfx.Hex(0x2E7AE0), hotbarTop: gfx.Hex(0x3B8BF5)},
	BlkBedrock: {name: "Bedrock", top: [3]float32{0.22, 0.22, 0.24}, side: [3]float32{0.20, 0.20, 0.22}, bottom: [3]float32{0.16, 0.16, 0.18}, solid: true},
}

var hotbarBlocks = [9]Block{
	BlkGrass, BlkStone, BlkDirt, BlkCobble, BlkPlanks, BlkBrick, BlkWood, BlkLeaves, BlkGold,
}

type hudSlotState struct {
	ptr       *byte
	w, h      int
	staticGen uint64
	badgeGen  uint64
}

type ClassicApp struct {
	rt *guest.Runtime

	blocks [worldW * worldH * worldD]Block
	seed   int64

	// Reusable scratch buffer for chunk meshing (zero heap churn on block edits)
	chunkVerts []proto.GPUVertex

	// Player state
	px, py, pz float64 // feet position
	vx, vy, vz float64
	yaw, pitch float64 // radians
	onGround   bool
	flyMode    bool
	mouseLock  bool

	// Input keys held
	keys map[uint32]bool

	// Hotbar & raycast target
	selectedSlot int
	hasTarget    bool
	tx, ty, tz   int
	nx, ny, nz   int
	lastTgtKey   int
	rayDirty     bool
	rayX, rayY   float64
	rayZ         float64
	rayYaw       float64
	rayPitch     float64

	// Incremental per-slot HUD tracking (avoids full-screen 3-15 MiB ivshmem clears!)
	hudSlots   [3]hudSlotState
	hudStatic  uint64
	hudBadge   uint64
	hudBX      int
	hudBY      int
	hudBZ      int
	lastScene  time.Time
	startTime  time.Time
	lastTick   time.Time
	hudTick    time.Time
}

func (g *ClassicApp) Init(rt *guest.Runtime) {
	g.rt = rt
	g.keys = make(map[uint32]bool)
	g.chunkVerts = make([]proto.GPUVertex, 0, 8192)
	g.startTime = time.Now()
	g.lastTick = g.startTime
	g.hudTick = g.startTime
	g.seed = 301337
	g.lastTgtKey = -1
	g.rayDirty = true
	g.hudStatic = 1
	g.hudBadge = 1

	g.generateWorld(g.seed)
	g.hudBX = int(math.Floor(g.px))
	g.hudBY = int(math.Floor(g.py))
	g.hudBZ = int(math.Floor(g.pz))
	g.rebuildAllChunks()
	g.updateRaycast()
	g.submitScene()

	rt.SetTitle("Classic 0.30 — MicroVM Voxel Sandbox")
	rt.Log("Classic 0.30 initialized (%dx%dx%d world, 9 GPU chunks)", worldW, worldH, worldD)
}

func (g *ClassicApp) OnResize(_, _ int) {
	g.hudStatic++
	g.hudBadge++
	g.rt.RequestRedraw()
}

func (g *ClassicApp) idx(x, y, z int) int {
	return (y*worldD+z)*worldW + x
}

func (g *ClassicApp) getBlock(x, y, z int) Block {
	if x < 0 || y < 0 || z < 0 || x >= worldW || y >= worldH || z >= worldD {
		return BlkAir
	}
	return g.blocks[g.idx(x, y, z)]
}

func (g *ClassicApp) setBlock(x, y, z int, b Block) {
	if x < 0 || y < 0 || z < 0 || x >= worldW || y >= worldH || z >= worldD {
		return
	}
	g.blocks[g.idx(x, y, z)] = b
}

func (g *ClassicApp) generateWorld(seed int64) {
	rng := rand.New(rand.NewSource(seed))
	clear(g.blocks[:])

	// Value noise heightmap for classic rolling green island hills
	const gridN = 8
	var grid [gridN + 1][gridN + 1]float64
	for gz := 0; gz <= gridN; gz++ {
		for gx := 0; gx <= gridN; gx++ {
			grid[gz][gx] = rng.Float64()
		}
	}
	sampleNoise := func(fx, fz float64) float64 {
		x0 := int(math.Floor(fx)) % gridN
		z0 := int(math.Floor(fz)) % gridN
		if x0 < 0 {
			x0 += gridN
		}
		if z0 < 0 {
			z0 += gridN
		}
		x1 := (x0 + 1) % gridN
		z1 := (z0 + 1) % gridN
		tx := fx - math.Floor(fx)
		tz := fz - math.Floor(fz)
		tx = tx * tx * (3 - 2*tx)
		tz = tz * tz * (3 - 2*tz)
		a := grid[z0][x0]*(1-tx) + grid[z0][x1]*tx
		b := grid[z1][x0]*(1-tx) + grid[z1][x1]*tx
		return a*(1-tz) + b*tz
	}

	heights := make([][]int, worldD)
	for z := 0; z < worldD; z++ {
		heights[z] = make([]int, worldW)
		for x := 0; x < worldW; x++ {
			n1 := sampleNoise(float64(x)*0.09, float64(z)*0.09)
			n2 := sampleNoise(float64(x)*0.22+3.1, float64(z)*0.22+1.7) * 0.35
			// Gentle bowl/island falloff near edges so we get a scenic lagoon
			dx := (float64(x) - float64(worldW)/2) / (float64(worldW) * 0.5)
			dz := (float64(z) - float64(worldD)/2) / (float64(worldD) * 0.5)
			edge := math.Max(0, (dx*dx+dz*dz)-0.45) * 6.5

			h := int(math.Round(6.0 + (n1+n2)*7.5 - edge))
			if h < 3 {
				h = 3
			}
			if h > worldH-8 {
				h = worldH - 8
			}
			heights[z][x] = h

			for y := 0; y < worldH; y++ {
				switch {
				case y == 0:
					g.setBlock(x, y, z, BlkBedrock)
				case y < h-3:
					g.setBlock(x, y, z, BlkStone)
				case y < h:
					if h <= waterLevel+1 {
						g.setBlock(x, y, z, BlkSand)
					} else {
						g.setBlock(x, y, z, BlkDirt)
					}
				case y == h:
					if h <= waterLevel+1 {
						g.setBlock(x, y, z, BlkSand)
					} else {
						g.setBlock(x, y, z, BlkGrass)
					}
				case y <= waterLevel:
					g.setBlock(x, y, z, BlkWater)
				}
			}
		}
	}

	// Build a classic cobblestone & plank landmark cottage on the hill!
	bx, bz := 24, 18
	by := heights[bz][bx]
	if by < waterLevel+2 {
		by = waterLevel + 2
	}
	for dx := -3; dx <= 3; dx++ {
		for dz := -3; dz <= 3; dz++ {
			for fy := 1; fy <= by; fy++ {
				g.setBlock(bx+dx, fy, bz+dz, BlkCobble)
			}
			for cy := by + 1; cy <= by+5; cy++ {
				g.setBlock(bx+dx, cy, bz+dz, BlkAir)
			}
		}
	}
	// Walls + doorway + classic brick chimney + gold corner accents
	for dx := -2; dx <= 2; dx++ {
		for dz := -2; dz <= 2; dz++ {
			edge := dx == -2 || dx == 2 || dz == -2 || dz == 2
			corner := (dx == -2 || dx == 2) && (dz == -2 || dz == 2)
			for wy := 1; wy <= 3; wy++ {
				if edge {
					if dz == 2 && dx == 0 && wy <= 2 {
						continue // front doorway
					}
					if wy == 2 && ((dz == -2 && dx == 0) || (dx == -2 && dz == 0) || (dx == 2 && dz == 0)) {
						continue // windows
					}
					b := BlkPlanks
					if corner {
						b = BlkWood
					}
					g.setBlock(bx+dx, by+wy, bz+dz, b)
				}
			}
			g.setBlock(bx+dx, by+4, bz+dz, BlkBrick)
		}
	}
	// Cute pyramid roof cap + gold beacon on top
	for dx := -1; dx <= 1; dx++ {
		for dz := -1; dz <= 1; dz++ {
			g.setBlock(bx+dx, by+5, bz+dz, BlkBrick)
		}
	}
	g.setBlock(bx, by+6, bz, BlkGold)

	// Plant classic oak trees around the terrain
	for i := 0; i < 24; i++ {
		tx := 4 + rng.Intn(worldW-8)
		tz := 4 + rng.Intn(worldD-8)
		if math.Abs(float64(tx-bx)) < 6 && math.Abs(float64(tz-bz)) < 6 {
			continue
		}
		if math.Abs(float64(tx-24)) < 4 && math.Abs(float64(tz-28)) < 4 {
			continue
		}
		ty := heights[tz][tx]
		if g.getBlock(tx, ty, tz) != BlkGrass || ty > worldH-8 {
			continue
		}
		trunkH := 4 + rng.Intn(2)
		for y := 1; y <= trunkH; y++ {
			g.setBlock(tx, ty+y, tz, BlkWood)
		}
		topY := ty + trunkH
		for ly := -1; ly <= 2; ly++ {
			rad := 2
			if ly == 2 {
				rad = 1
			}
			for lx := -rad; lx <= rad; lx++ {
				for lz := -rad; lz <= rad; lz++ {
					if lx == 0 && lz == 0 && ly <= 0 {
						continue
					}
					if ly == 2 && (lx == -1 || lx == 1) && (lz == -1 || lz == 1) {
						continue
					}
					if g.getBlock(tx+lx, topY+ly, tz+lz) == BlkAir {
						g.setBlock(tx+lx, topY+ly, tz+lz, BlkLeaves)
					}
				}
			}
		}
	}

	// Spawn player facing the landmark cottage & oak trees across the valley!
	sx, sz := 24, 30
	sy := heights[sz][sx] + 1
	if sy < waterLevel+2 {
		sy = waterLevel + 2
	}
	g.px = float64(sx) + 0.5
	g.py = float64(sy)
	g.pz = float64(sz) + 0.5
	g.vx, g.vy, g.vz = 0, 0, 0
	g.yaw = 0.0    // looking toward -Z (towards cottage at z=18)
	g.pitch = -0.1 // slight downward view over the grass & cottage
}

func (g *ClassicApp) rebuildAllChunks() {
	for cz := 0; cz < worldChunksZ; cz++ {
		for cx := 0; cx < worldChunksX; cx++ {
			g.rebuildChunk(cx, cz)
		}
	}
}

func (g *ClassicApp) rebuildChunkForBlock(x, z int) {
	cx := x / chunkSize
	cz := z / chunkSize
	g.rebuildChunk(cx, cz)
	// Also rebuild adjacent chunks if block sits on a chunk boundary (for face culling & AO).
	if x%chunkSize == 0 && cx > 0 {
		g.rebuildChunk(cx-1, cz)
	}
	if x%chunkSize == chunkSize-1 && cx < worldChunksX-1 {
		g.rebuildChunk(cx+1, cz)
	}
	if z%chunkSize == 0 && cz > 0 {
		g.rebuildChunk(cx, cz-1)
	}
	if z%chunkSize == chunkSize-1 && cz < worldChunksZ-1 {
		g.rebuildChunk(cx, cz+1)
	}
}

// blockHash gives each voxel subtle classic per-block color variation so blocks pop crisply.
func blockJitter(x, y, z int) float32 {
	h := uint32(x*374761393 + y*668265263 + z*2147483647)
	h = (h ^ (h >> 13)) * 1274126177
	h ^= h >> 16
	return 0.94 + float32(h&0xFF)/255.0*0.12
}

func (g *ClassicApp) isOpaque(x, y, z int) bool {
	b := g.getBlock(x, y, z)
	return b != BlkAir && !blockDefs[b].isWater
}

// vertexAO computes classic Minecraft corner ambient occlusion [0.58 .. 1.0].
func (g *ClassicApp) vertexAO(side1, side2, corner bool) float32 {
	if side1 && side2 {
		return 0.56
	}
	occ := 0
	if side1 {
		occ++
	}
	if side2 {
		occ++
	}
	if corner {
		occ++
	}
	switch occ {
	case 0:
		return 1.0
	case 1:
		return 0.84
	case 2:
		return 0.69
	default:
		return 0.56
	}
}

func (g *ClassicApp) rebuildChunk(cx, cz int) {
	x0 := cx * chunkSize
	z0 := cz * chunkSize
	verts := g.chunkVerts[:0]

	addQuad := func(p0, p1, p2, p3 [3]float32, n [3]float32, col [3]float32, ao0, ao1, ao2, ao3 float32) {
		mk := func(p [3]float32, ao float32) proto.GPUVertex {
			return proto.GPUVertex{
				PX: p[0], PY: p[1], PZ: p[2],
				NX: n[0], NY: n[1], NZ: n[2],
				R: col[0] * ao, G: col[1] * ao, B: col[2] * ao,
			}
		}
		// Flip diagonal based on AO to eliminate Minecraft AO anisotropy artifacts!
		if ao0+ao2 > ao1+ao3 {
			verts = append(verts, mk(p0, ao0), mk(p1, ao1), mk(p2, ao2), mk(p0, ao0), mk(p2, ao2), mk(p3, ao3))
		} else {
			verts = append(verts, mk(p1, ao1), mk(p2, ao2), mk(p3, ao3), mk(p1, ao1), mk(p3, ao3), mk(p0, ao0))
		}
	}

	for y := 0; y < worldH; y++ {
		for z := z0; z < z0+chunkSize; z++ {
			for x := x0; x < x0+chunkSize; x++ {
				b := g.getBlock(x, y, z)
				if b == BlkAir {
					continue
				}
				def := blockDefs[b]
				jit := blockJitter(x, y, z)
				fx, fy, fz := float32(x), float32(y), float32(z)

				shouldDrawFace := func(nx, ny, nz int) bool {
					nb := g.getBlock(nx, ny, nz)
					if def.isWater {
						return nb == BlkAir && ny > y // draw water top surface cleanly
					}
					return nb == BlkAir || blockDefs[nb].isWater
				}

				topH := float32(1.0)
				if def.isWater {
					topH = 0.85
				}

				// +Y Top
				if shouldDrawFace(x, y+1, z) {
					col := [3]float32{def.top[0] * jit, def.top[1] * jit, def.top[2] * jit}
					ao0 := g.vertexAO(g.isOpaque(x-1, y+1, z), g.isOpaque(x, y+1, z+1), g.isOpaque(x-1, y+1, z+1))
					ao1 := g.vertexAO(g.isOpaque(x+1, y+1, z), g.isOpaque(x, y+1, z+1), g.isOpaque(x+1, y+1, z+1))
					ao2 := g.vertexAO(g.isOpaque(x+1, y+1, z), g.isOpaque(x, y+1, z-1), g.isOpaque(x+1, y+1, z-1))
					ao3 := g.vertexAO(g.isOpaque(x-1, y+1, z), g.isOpaque(x, y+1, z-1), g.isOpaque(x-1, y+1, z-1))
					addQuad(
						[3]float32{fx, fy + topH, fz + 1},
						[3]float32{fx + 1, fy + topH, fz + 1},
						[3]float32{fx + 1, fy + topH, fz},
						[3]float32{fx, fy + topH, fz},
						[3]float32{0, 1, 0}, col, ao0, ao1, ao2, ao3,
					)
				}
				if def.isWater {
					continue
				}

				// -Y Bottom
				if y > 0 && shouldDrawFace(x, y-1, z) {
					col := [3]float32{def.bottom[0] * jit, def.bottom[1] * jit, def.bottom[2] * jit}
					addQuad(
						[3]float32{fx, fy, fz},
						[3]float32{fx + 1, fy, fz},
						[3]float32{fx + 1, fy, fz + 1},
						[3]float32{fx, fy, fz + 1},
						[3]float32{0, -1, 0}, col, 0.9, 0.9, 0.9, 0.9,
					)
				}

				sideCol := [3]float32{def.side[0] * jit, def.side[1] * jit, def.side[2] * jit}
				// +Z Front
				if shouldDrawFace(x, y, z+1) {
					ao0 := g.vertexAO(g.isOpaque(x-1, y, z+1), g.isOpaque(x, y-1, z+1), g.isOpaque(x-1, y-1, z+1))
					ao1 := g.vertexAO(g.isOpaque(x+1, y, z+1), g.isOpaque(x, y-1, z+1), g.isOpaque(x+1, y-1, z+1))
					ao2 := g.vertexAO(g.isOpaque(x+1, y, z+1), g.isOpaque(x, y+1, z+1), g.isOpaque(x+1, y+1, z+1))
					ao3 := g.vertexAO(g.isOpaque(x-1, y, z+1), g.isOpaque(x, y+1, z+1), g.isOpaque(x-1, y+1, z+1))
					addQuad(
						[3]float32{fx, fy, fz + 1},
						[3]float32{fx + 1, fy, fz + 1},
						[3]float32{fx + 1, fy + 1, fz + 1},
						[3]float32{fx, fy + 1, fz + 1},
						[3]float32{0, 0, 1}, sideCol, ao0, ao1, ao2, ao3,
					)
				}
				// -Z Back
				if shouldDrawFace(x, y, z-1) {
					ao0 := g.vertexAO(g.isOpaque(x+1, y, z-1), g.isOpaque(x, y-1, z-1), g.isOpaque(x+1, y-1, z-1))
					ao1 := g.vertexAO(g.isOpaque(x-1, y, z-1), g.isOpaque(x, y-1, z-1), g.isOpaque(x-1, y-1, z-1))
					ao2 := g.vertexAO(g.isOpaque(x-1, y, z-1), g.isOpaque(x, y+1, z-1), g.isOpaque(x-1, y+1, z-1))
					ao3 := g.vertexAO(g.isOpaque(x+1, y, z-1), g.isOpaque(x, y+1, z-1), g.isOpaque(x+1, y+1, z-1))
					addQuad(
						[3]float32{fx + 1, fy, fz},
						[3]float32{fx, fy, fz},
						[3]float32{fx, fy + 1, fz},
						[3]float32{fx + 1, fy + 1, fz},
						[3]float32{0, 0, -1}, sideCol, ao0, ao1, ao2, ao3,
					)
				}
				// +X Right
				if shouldDrawFace(x+1, y, z) {
					ao0 := g.vertexAO(g.isOpaque(x+1, y, z+1), g.isOpaque(x+1, y-1, z), g.isOpaque(x+1, y-1, z+1))
					ao1 := g.vertexAO(g.isOpaque(x+1, y, z-1), g.isOpaque(x+1, y-1, z), g.isOpaque(x+1, y-1, z-1))
					ao2 := g.vertexAO(g.isOpaque(x+1, y, z-1), g.isOpaque(x+1, y+1, z), g.isOpaque(x+1, y+1, z-1))
					ao3 := g.vertexAO(g.isOpaque(x+1, y, z+1), g.isOpaque(x+1, y+1, z), g.isOpaque(x+1, y+1, z+1))
					addQuad(
						[3]float32{fx + 1, fy, fz + 1},
						[3]float32{fx + 1, fy, fz},
						[3]float32{fx + 1, fy + 1, fz},
						[3]float32{fx + 1, fy + 1, fz + 1},
						[3]float32{1, 0, 0}, sideCol, ao0, ao1, ao2, ao3,
					)
				}
				// -X Left
				if shouldDrawFace(x-1, y, z) {
					ao0 := g.vertexAO(g.isOpaque(x-1, y, z-1), g.isOpaque(x-1, y-1, z), g.isOpaque(x-1, y-1, z-1))
					ao1 := g.vertexAO(g.isOpaque(x-1, y, z+1), g.isOpaque(x-1, y-1, z), g.isOpaque(x-1, y-1, z+1))
					ao2 := g.vertexAO(g.isOpaque(x-1, y, z+1), g.isOpaque(x-1, y+1, z), g.isOpaque(x-1, y+1, z+1))
					ao3 := g.vertexAO(g.isOpaque(x-1, y, z-1), g.isOpaque(x-1, y+1, z), g.isOpaque(x-1, y+1, z-1))
					addQuad(
						[3]float32{fx, fy, fz},
						[3]float32{fx, fy, fz + 1},
						[3]float32{fx, fy + 1, fz + 1},
						[3]float32{fx, fy + 1, fz},
						[3]float32{-1, 0, 0}, sideCol, ao0, ao1, ao2, ao3,
					)
				}
			}
		}
	}

	g.chunkVerts = verts
	meshID := uint32(cz*worldChunksX + cx)
	g.rt.GPUUploadMesh(meshID, verts)
}

func (g *ClassicApp) uploadSelectionBox() {
	if !g.hasTarget {
		if g.lastTgtKey != -1 {
			g.lastTgtKey = -1
			g.rt.GPUUploadMesh(selMeshID, nil)
		}
		return
	}
	key := (g.ty*worldD+g.tz)*worldW + g.tx
	if key == g.lastTgtKey {
		return
	}
	g.lastTgtKey = key

	const e = float32(0.006)
	x0, y0, z0 := float32(g.tx)-e, float32(g.ty)-e, float32(g.tz)-e
	x1, y1, z1 := float32(g.tx+1)+e, float32(g.ty+1)+e, float32(g.tz+1)+e
	verts := make([]proto.GPUVertex, 0, 36)
	addFace := func(a, b, c, d [3]float32) {
		mk := func(p [3]float32) proto.GPUVertex { return proto.GPUVertex{PX: p[0], PY: p[1], PZ: p[2], NY: 1} }
		verts = append(verts, mk(a), mk(b), mk(c), mk(a), mk(c), mk(d))
	}
	addFace([3]float32{x0, y0, z1}, [3]float32{x1, y0, z1}, [3]float32{x1, y1, z1}, [3]float32{x0, y1, z1})
	addFace([3]float32{x1, y0, z0}, [3]float32{x0, y0, z0}, [3]float32{x0, y1, z0}, [3]float32{x1, y1, z0})
	addFace([3]float32{x0, y1, z1}, [3]float32{x1, y1, z1}, [3]float32{x1, y1, z0}, [3]float32{x0, y1, z0})
	addFace([3]float32{x0, y0, z0}, [3]float32{x1, y0, z0}, [3]float32{x1, y0, z1}, [3]float32{x0, y0, z1})
	addFace([3]float32{x1, y0, z1}, [3]float32{x1, y0, z0}, [3]float32{x1, y1, z0}, [3]float32{x1, y1, z1})
	addFace([3]float32{x0, y0, z0}, [3]float32{x0, y0, z1}, [3]float32{x0, y1, z1}, [3]float32{x0, y1, z0})
	g.rt.GPUUploadMesh(selMeshID, verts)
}

// updateRaycast performs exact Amanatides & Woo 3D voxel DDA from player eye up to 6.5 blocks.
// Visits only ~12-15 voxels (instead of 160 fixed steps) and skips work when the camera hasn't moved.
func (g *ClassicApp) updateRaycast() {
	if !g.rayDirty && g.px == g.rayX && g.py == g.rayY && g.pz == g.rayZ && g.yaw == g.rayYaw && g.pitch == g.rayPitch {
		return
	}
	g.rayDirty = false
	g.rayX, g.rayY, g.rayZ = g.px, g.py, g.pz
	g.rayYaw, g.rayPitch = g.yaw, g.pitch

	ex, ey, ez := g.px, g.py+1.62, g.pz
	cp, sp := math.Cos(g.pitch), math.Sin(g.pitch)
	cy, sy := math.Cos(g.yaw), math.Sin(g.yaw)
	dx, dy, dz := sy*cp, sp, -cy*cp

	vx := int(math.Floor(ex))
	vy := int(math.Floor(ey))
	vz := int(math.Floor(ez))

	const inf = 1e30
	stepX, stepY, stepZ := 1, 1, 1
	tDeltaX, tDeltaY, tDeltaZ := inf, inf, inf
	tMaxX, tMaxY, tMaxZ := inf, inf, inf

	if dx > 1e-9 {
		tDeltaX = 1.0 / dx
		tMaxX = (float64(vx+1) - ex) * tDeltaX
	} else if dx < -1e-9 {
		stepX = -1
		tDeltaX = -1.0 / dx
		tMaxX = (ex - float64(vx)) * tDeltaX
	}
	if dy > 1e-9 {
		tDeltaY = 1.0 / dy
		tMaxY = (float64(vy+1) - ey) * tDeltaY
	} else if dy < -1e-9 {
		stepY = -1
		tDeltaY = -1.0 / dy
		tMaxY = (ey - float64(vy)) * tDeltaY
	}
	if dz > 1e-9 {
		tDeltaZ = 1.0 / dz
		tMaxZ = (float64(vz+1) - ez) * tDeltaZ
	} else if dz < -1e-9 {
		stepZ = -1
		tDeltaZ = -1.0 / dz
		tMaxZ = (ez - float64(vz)) * tDeltaZ
	}

	const maxDist = 6.5
	g.hasTarget = false
	for i := 0; i < 24; i++ {
		var dist float64
		var nx, ny, nz int
		if tMaxX < tMaxY {
			if tMaxX < tMaxZ {
				dist = tMaxX
				vx += stepX
				tMaxX += tDeltaX
				nx = -stepX
			} else {
				dist = tMaxZ
				vz += stepZ
				tMaxZ += tDeltaZ
				nz = -stepZ
			}
		} else {
			if tMaxY < tMaxZ {
				dist = tMaxY
				vy += stepY
				tMaxY += tDeltaY
				ny = -stepY
			} else {
				dist = tMaxZ
				vz += stepZ
				tMaxZ += tDeltaZ
				nz = -stepZ
			}
		}
		if dist > maxDist {
			break
		}
		b := g.getBlock(vx, vy, vz)
		if b != BlkAir && !blockDefs[b].isWater {
			g.hasTarget = true
			g.tx, g.ty, g.tz = vx, vy, vz
			g.nx, g.ny, g.nz = nx, ny, nz
			break
		}
	}
	g.uploadSelectionBox()
}

func (g *ClassicApp) collides(x, y, z float64) bool {
	const halfW = 0.30
	const height = 1.78
	minX := int(math.Floor(x - halfW))
	maxX := int(math.Floor(x + halfW))
	minY := int(math.Floor(y))
	maxY := int(math.Floor(y + height))
	minZ := int(math.Floor(z - halfW))
	maxZ := int(math.Floor(z + halfW))
	for by := minY; by <= maxY; by++ {
		for bz := minZ; bz <= maxZ; bz++ {
			for bx := minX; bx <= maxX; bx++ {
				if bx < 0 || bz < 0 || bx >= worldW || bz >= worldD {
					return true
				}
				if blockDefs[g.getBlock(bx, by, bz)].solid {
					return true
				}
			}
		}
	}
	return false
}

func (g *ClassicApp) submitScene() {
	g.lastScene = time.Now()
	g.rt.GPUSubmitScene(proto.GPUSceneMsg{
		Flags:   proto.GPUFlagFPSCamera | proto.GPUFlagDrawAllMeshes | proto.GPUFlagClassicFog | proto.GPUFlagOverlay2D,
		RotX:    float32(g.pitch),
		RotY:    float32(g.yaw),
		CamX:    float32(g.px),
		CamY:    float32(g.py + 1.62),
		CamZ:    float32(g.pz),
		FOVDeg:  72.0,
		TimeSec: float32(time.Since(g.startTime).Seconds()),
		ClearR:  0.57,
		ClearG:  0.79,
		ClearB:  1.00,
	})
}

func (g *ClassicApp) OnMouseMove(x, y int, _ uint8) {
	if !g.mouseLock {
		return
	}
	const sens = 0.0024
	g.yaw += float64(x) * sens
	g.pitch -= float64(y) * sens
	if g.pitch > 1.52 {
		g.pitch = 1.52
	}
	if g.pitch < -1.52 {
		g.pitch = -1.52
	}
	// Rate-limit immediate scene submits so uncoalesced high-Hz mice never flood virtio-serial;
	// OnTick always submits any remaining delta within <= 8ms.
	if time.Since(g.lastScene) >= 4*time.Millisecond {
		g.updateRaycast()
		g.submitScene()
	}
}

func (g *ClassicApp) OnMouseButton(x, y int, button uint8, down bool) {
	if !down {
		return
	}
	if !g.mouseLock {
		// Allow clicking a hotbar slot directly while unlocked!
		if slot := g.hitTestHotbar(x, y); slot >= 0 {
			g.selectedSlot = slot
			g.hudStatic++
			g.rt.RequestRedraw()
			return
		}
		if button == proto.MouseLeft {
			g.mouseLock = true
			g.hudStatic++
			g.rt.SetMouseLock(true)
			g.rt.RequestRedraw()
		}
		return
	}

	g.updateRaycast()
	if !g.hasTarget {
		return
	}
	if button == proto.MouseLeft {
		// Break block (never break bedrock)
		if g.getBlock(g.tx, g.ty, g.tz) != BlkBedrock {
			g.setBlock(g.tx, g.ty, g.tz, BlkAir)
			g.rebuildChunkForBlock(g.tx, g.tz)
			g.rayDirty = true
			g.updateRaycast()
			g.submitScene()
		}
	} else if button == proto.MouseRight {
		// Place selected block on adjacent face
		px, py, pz := g.tx+g.nx, g.ty+g.ny, g.tz+g.nz
		if px >= 0 && py >= 1 && pz >= 0 && px < worldW && py < worldH-1 && pz < worldD {
			prev := g.getBlock(px, py, pz)
			if prev == BlkAir || blockDefs[prev].isWater {
				blk := hotbarBlocks[g.selectedSlot]
				g.setBlock(px, py, pz, blk)
				// Don't trap player inside placed block!
				if g.collides(g.px, g.py, g.pz) {
					g.setBlock(px, py, pz, prev)
				} else {
					g.rebuildChunkForBlock(px, pz)
					g.rayDirty = true
					g.updateRaycast()
					g.submitScene()
				}
			}
		}
	}
}

func (g *ClassicApp) OnKey(keycode uint32, r rune, down bool, _ uint8) {
	if keycode != 0 {
		g.keys[keycode] = down
	}
	if !down {
		return
	}
	if keycode == 27 { // Esc released mouse lock
		clear(g.keys)
		if g.mouseLock {
			g.mouseLock = false
			g.hudStatic++
			g.rt.RequestRedraw()
		}
		return
	}
	// Block hotbar 1..9
	if keycode >= '1' && keycode <= '9' {
		slot := int(keycode - '1')
		if slot != g.selectedSlot {
			g.selectedSlot = slot
			g.hudStatic++
			g.rt.RequestRedraw()
		}
		return
	}
	if r >= '1' && r <= '9' {
		slot := int(r - '1')
		if slot != g.selectedSlot {
			g.selectedSlot = slot
			g.hudStatic++
			g.rt.RequestRedraw()
		}
		return
	}
	if keycode == 'f' || keycode == 'F' {
		g.flyMode = !g.flyMode
		g.vy = 0
		g.hudBadge++
		g.rt.RequestRedraw()
	}
	if keycode == 'r' || keycode == 'R' {
		g.seed += 7919
		g.generateWorld(g.seed)
		g.rebuildAllChunks()
		g.rayDirty = true
		g.updateRaycast()
		g.submitScene()
		g.hudBX = int(math.Floor(g.px))
		g.hudBY = int(math.Floor(g.py))
		g.hudBZ = int(math.Floor(g.pz))
		g.hudBadge++
		g.rt.RequestRedraw()
	}
}

func (g *ClassicApp) OnTick(now time.Time) {
	dt := now.Sub(g.lastTick).Seconds()
	if dt < 0 {
		dt = 0
	}
	if dt > 0.05 {
		dt = 0.05
	}
	g.lastTick = now

	// Keyboard look fallback (arrow keys)
	const turnSpeed = 2.0
	if g.keys[1073741904] { // SDLK_LEFT
		g.yaw -= turnSpeed * dt
	}
	if g.keys[1073741903] { // SDLK_RIGHT
		g.yaw += turnSpeed * dt
	}
	if g.keys[1073741906] { // SDLK_UP
		g.pitch = math.Min(1.52, g.pitch+turnSpeed*0.75*dt)
	}
	if g.keys[1073741905] { // SDLK_DOWN
		g.pitch = math.Max(-1.52, g.pitch-turnSpeed*0.75*dt)
	}

	// Horizontal WASD movement
	fwdX, fwdZ := math.Sin(g.yaw), -math.Cos(g.yaw)
	rightX, rightZ := math.Cos(g.yaw), math.Sin(g.yaw)
	var mx, mz float64
	if g.keys['w'] {
		mx += fwdX
		mz += fwdZ
	}
	if g.keys['s'] {
		mx -= fwdX
		mz -= fwdZ
	}
	if g.keys['d'] {
		mx += rightX
		mz += rightZ
	}
	if g.keys['a'] {
		mx -= rightX
		mz -= rightZ
	}
	if ml := math.Hypot(mx, mz); ml > 0 {
		mx /= ml
		mz /= ml
	}

	speed := 5.6
	if g.flyMode {
		speed = 9.5
	}
	stepX := mx * speed * dt
	stepZ := mz * speed * dt

	if !g.collides(g.px+stepX, g.py, g.pz) {
		g.px += stepX
	}
	if !g.collides(g.px, g.py, g.pz+stepZ) {
		g.pz += stepZ
	}

	// Vertical physics (gravity + jump or fly)
	inWater := blockDefs[g.getBlock(int(math.Floor(g.px)), int(math.Floor(g.py+0.4)), int(math.Floor(g.pz)))].isWater
	if g.flyMode {
		var dy float64
		if g.keys[' '] {
			dy += 7.5 * dt
		}
		if g.keys[1073742049] || g.keys['c'] { // LShift or C
			dy -= 7.5 * dt
		}
		if !g.collides(g.px, g.py+dy, g.pz) {
			g.py += dy
		}
	} else {
		if inWater {
			g.vy -= 8.0 * dt
			if g.keys[' '] {
				g.vy = 4.2
			}
			if g.vy < -3.0 {
				g.vy = -3.0
			}
		} else {
			if g.keys[' '] && g.onGround {
				g.vy = 8.4
				g.onGround = false
			}
			g.vy -= 24.0 * dt
			if g.vy < -28.0 {
				g.vy = -28.0
			}
		}
		ny := g.py + g.vy*dt
		if g.collides(g.px, ny, g.pz) {
			if g.vy < 0 {
				g.onGround = true
				g.py = math.Floor(g.py) + 0.001
			}
			g.vy = 0
		} else {
			g.py = ny
			g.onGround = false
		}
	}

	g.updateRaycast()
	g.submitScene()

	// Only repaint the tiny 290x56 coordinate badge when crossing into a new block (max ~3 Hz),
	// avoiding periodic full-screen ivshmem clears while walking or standing still.
	if now.Sub(g.hudTick) >= 350*time.Millisecond {
		bx, by, bz := int(math.Floor(g.px)), int(math.Floor(g.py)), int(math.Floor(g.pz))
		if bx != g.hudBX || by != g.hudBY || bz != g.hudBZ {
			g.hudBX, g.hudBY, g.hudBZ = bx, by, bz
			g.hudTick = now
			g.hudBadge++
			g.rt.RequestRedraw()
		}
	}
}

func clearCanvasRect(c *gfx.Canvas, x, y, w, h int) {
	x0 := max(0, x)
	y0 := max(0, y)
	x1 := min(c.W, x+w)
	y1 := min(c.H, y+h)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	for py := y0; py < y1; py++ {
		off := py*c.Stride + x0*4
		clear(c.Pix[off : off+(x1-x0)*4])
	}
}

func (g *ClassicApp) slotStateFor(c *gfx.Canvas) *hudSlotState {
	if len(c.Pix) == 0 {
		return &g.hudSlots[0]
	}
	ptr := &c.Pix[0]
	for i := range g.hudSlots {
		if g.hudSlots[i].ptr == ptr {
			return &g.hudSlots[i]
		}
	}
	for i := range g.hudSlots {
		if g.hudSlots[i].ptr == nil {
			g.hudSlots[i].ptr = ptr
			return &g.hudSlots[i]
		}
	}
	g.hudSlots[0] = hudSlotState{ptr: ptr}
	return &g.hudSlots[0]
}

func (g *ClassicApp) drawBadge(c *gfx.Canvas) {
	mode := "Walk"
	if g.flyMode {
		mode = "Fly"
	}
	c.FillRoundedRectAA(14, 14, 290, 56, 8, gfx.RGBA(12, 16, 26, 165))
	c.DrawSans(24, 20, "Classic 0.30  (MicroVM + GPU)", 14.5, true, gfx.Hex(0xFFFFFF))
	info := fmt.Sprintf("XYZ: %d, %d, %d  •  %s", g.hudBX, g.hudBY, g.hudBZ, mode)
	c.DrawSans(24, 42, info, 12, false, gfx.Hex(0xCBD5E1))
}

func (g *ClassicApp) drawCrosshair(c *gfx.Canvas) {
	cx, cy := c.W/2, c.H/2
	c.FillRect(cx-10, cy-1, 21, 3, gfx.RGBA(0, 0, 0, 150))
	c.FillRect(cx-1, cy-10, 3, 21, gfx.RGBA(0, 0, 0, 150))
	c.FillRect(cx-9, cy, 19, 1, gfx.Hex(0xFFFFFF))
	c.FillRect(cx, cy-9, 1, 19, gfx.Hex(0xFFFFFF))
}

func (g *ClassicApp) drawHintAndHotbar(c *gfx.Canvas) {
	// Unlocked cursor control hint banner
	if !g.mouseLock {
		msg := "Click world to lock mouse (Esc releases)  •  WASD Move  •  Space Jump  •  LMB Break  •  RMB Place  •  1-9 Blocks  •  F Fly  •  R Regen"
		tw, _ := gfx.MeasureSans(msg, 12, true)
		bw := min(c.W-32, tw+28)
		bx := (c.W - bw) / 2
		by := c.H - 120
		c.FillRoundedRectAA(float64(bx), float64(by), float64(bw), 30, 8, gfx.RGBA(15, 23, 42, 205))
		c.StrokeRoundedRectAA(float64(bx), float64(by), float64(bw), 30, 8, 1, gfx.RGBA(255, 255, 255, 50))
		c.DrawSansCentered(gfx.Rect{X: bx, Y: by, W: bw, H: 30}, gfx.TruncateSans(msg, 12, true, bw-16), 12, true, gfx.Hex(0xF8FAFC))
	}

	// Bottom 9-slot Classic 0.30 hotbar
	const slotSz = 44
	const gap = 4
	totalW := 9*slotSz + 8*gap
	hx := (c.W - totalW) / 2
	hy := c.H - slotSz - 16

	// Selected block name label above hotbar
	selName := blockDefs[hotbarBlocks[g.selectedSlot]].name
	c.DrawSansCentered(gfx.Rect{X: hx, Y: hy - 24, W: totalW, H: 20}, selName, 13.5, true, gfx.Hex(0xFFFFFF))

	c.FillRoundedRectAA(float64(hx-6), float64(hy-6), float64(totalW+12), float64(slotSz+12), 8, gfx.RGBA(18, 20, 26, 205))
	c.StrokeRoundedRectAA(float64(hx-6), float64(hy-6), float64(totalW+12), float64(slotSz+12), 8, 1.2, gfx.RGBA(255, 255, 255, 45))

	for i, blk := range hotbarBlocks {
		sx := hx + i*(slotSz+gap)
		sy := hy
		slotBg := gfx.RGBA(42, 46, 56, 200)
		if i == g.selectedSlot {
			slotBg = gfx.RGBA(75, 82, 100, 230)
		}
		c.FillRoundedRectAA(float64(sx), float64(sy), slotSz, slotSz, 5, slotBg)
		if i == g.selectedSlot {
			c.StrokeRoundedRectAA(float64(sx-1), float64(sy-1), slotSz+2, slotSz+2, 5, 2.2, gfx.Hex(0xFFFFFF))
		}

		// Crisp miniature 2.5D block icon inside each hotbar slot
		def := blockDefs[blk]
		c.FillRoundedRectAA(float64(sx+10), float64(sy+12), 24, 22, 3, def.hotbarCol)
		c.FillRoundedRectAA(float64(sx+10), float64(sy+10), 24, 9, 2.5, def.hotbarTop)
		c.DrawSans(sx+4, sy+2, fmt.Sprintf("%d", i+1), 10, true, gfx.RGBA(226, 232, 240, 200))
	}
}

func (g *ClassicApp) hitTestHotbar(x, y int) int {
	const slotSz = 44
	const gap = 4
	totalW := 9*slotSz + 8*gap
	hx := (g.rt.Width - totalW) / 2
	hy := g.rt.Height - slotSz - 16
	for i := 0; i < 9; i++ {
		r := gfx.Rect{X: hx + i*(slotSz+gap), Y: hy, W: slotSz, H: slotSz}
		if r.Contains(x, y) {
			return i
		}
	}
	return -1
}

// Render draws the transparent Classic 0.30 HUD overlay into ivshmem (alpha-blended over GPU 3D).
// Uses per-slot dirty-region updates so HUD changes never zero the full 3-15 MiB ivshmem slot.
func (g *ClassicApp) Render(c *gfx.Canvas) {
	slot := g.slotStateFor(c)
	if slot.w != c.W || slot.h != c.H {
		clear(c.Pix)
		g.drawBadge(c)
		g.drawCrosshair(c)
		g.drawHintAndHotbar(c)
		slot.w = c.W
		slot.h = c.H
		slot.staticGen = g.hudStatic
		slot.badgeGen = g.hudBadge
		return
	}

	if slot.badgeGen != g.hudBadge {
		clearCanvasRect(c, 12, 12, 296, 62)
		g.drawBadge(c)
		slot.badgeGen = g.hudBadge
	}
	if slot.staticGen != g.hudStatic {
		// Clear only the hint banner band + bottom hotbar region.
		clearCanvasRect(c, 0, c.H-126, c.W, 126)
		g.drawHintAndHotbar(c)
		slot.staticGen = g.hudStatic
	}
}

func main() {
	guest.Run(&ClassicApp{}, 8*time.Millisecond)
}
