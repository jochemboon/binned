package proto

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

const (
	// Shared-memory framebuffer geometry (64 MiB power-of-2 ivshmem-plain PCI BAR, triple-buffered).
	SHMTotalSize   = 64 * 1024 * 1024
	SHMSlotCount   = 3
	SHMSlot0Off    = 4096
	SHMSlotSize    = 15 * 1024 * 1024 // 15 MiB per buffer (up to 2560x1440 RGBA32)
	SHMSlot1Off    = SHMSlot0Off + SHMSlotSize
	SHMSlot2Off    = SHMSlot1Off + SHMSlotSize
	SHMHostBusyOff      = 32               // uint32 atomic slot index currently being read by host
	SHMNoBusySlot       = uint32(0xFFFFFFFF)
	SHMGLConsumedSeqOff = 40               // uint64 atomic last GL stream seq copied out of ivshmem by host
	SHMGLSlotCount      = 2
	SHMGLSlotSize       = 8 * 1024 * 1024  // 8 MiB per ping-pong GL command buffer slot
	SHMGLSlot0Off       = 48 * 1024 * 1024 // 48 MiB .. 56 MiB (disjoint from 2D framebuffers)
	SHMGLSlot1Off       = 56 * 1024 * 1024 // 56 MiB .. 64 MiB
	SHMExecOffset       = 4096             // offset in ivshmem used by Zygote ELF streaming before app exec
	SHMExecMaxChunk     = SHMTotalSize - SHMExecOffset
	DefaultWidth   = 1120
	DefaultHeight  = 680
	MinWidth       = 480
	MinHeight      = 300
	MaxWidth       = 2560
	MaxHeight      = 1440
	MaxFrameBytes  = 8 * 1024 * 1024 // max IPC control / GPU mesh upload message size (8 MiB)
	MaxGPUVertices = (MaxFrameBytes - 8) / 36
)

var SHMMagic = [8]byte{'B', 'I', 'N', 'B', 'R', 'O', 'W', '1'}

// Message types over the virtio-serial control channel.
const (
	// Host -> Guest
	MsgHello       uint8 = 1
	MsgMouseMove   uint8 = 2
	MsgMouseButton uint8 = 3
	MsgKey         uint8 = 4
	MsgResize      uint8 = 5
	MsgFetchResp   uint8 = 6
	MsgShutdown    uint8 = 7
	MsgExecChunk   uint8 = 8
	MsgMouseWheel  uint8 = 9

	// Guest -> Host
	MsgReady         uint8 = 101
	MsgPresent       uint8 = 102
	MsgSetTitle      uint8 = 103
	MsgNavigate      uint8 = 104
	MsgFetchReq      uint8 = 105
	MsgLog           uint8 = 106
	MsgGPUUploadMesh uint8 = 107
	MsgGPUScene      uint8 = 108
	MsgMouseLock     uint8 = 109
	MsgGLSubmit      uint8 = 110
	MsgZygoteReady   uint8 = 111
	MsgExecAck       uint8 = 112
)

// GL stream submission flags.
const (
	GLSubmitResource uint32 = 1 << 0 // contains texture/resource mutations (never drop)
	GLSubmitFrame    uint32 = 1 << 1 // contains a complete rendered frame
)

// GPU scene flags.
const (
	GPUFlagWireframe     uint32 = 1 << 0
	GPUFlagFloorGrid     uint32 = 1 << 1
	GPUFlagOverlay2D     uint32 = 1 << 2 // alpha-composite ivshmem 2D HUD on top of 3D scene
	GPUFlagFPSCamera     uint32 = 1 << 3 // eye at (CamX,CamY,CamZ), pitch=RotX, yaw=RotY
	GPUFlagDrawAllMeshes uint32 = 1 << 4 // render all uploaded VRAM mesh slots
	GPUFlagClassicFog    uint32 = 1 << 5 // voxel sunlight shading + Classic 0.30 sky fog
)

// Mouse button bitmask / IDs.
const (
	MouseLeft   uint8 = 1
	MouseMiddle uint8 = 2
	MouseRight  uint8 = 4
)

// Frame is a length-prefixed control packet over virtio-serial.
type Frame struct {
	Type    uint8
	Payload []byte
}

func WriteFrame(w io.Writer, msgType uint8, payload []byte) error {
	if len(payload) > MaxFrameBytes {
		return fmt.Errorf("frame payload too large: %d", len(payload))
	}
	// Coalesce header + small payloads into a single write syscall to halve virtio-serial traps.
	if len(payload) <= 512 {
		var buf [5 + 512]byte
		buf[0] = msgType
		binary.LittleEndian.PutUint32(buf[1:5], uint32(len(payload)))
		copy(buf[5:], payload)
		return writeAll(w, buf[:5+len(payload)])
	}
	var hdr [5]byte
	hdr[0] = msgType
	binary.LittleEndian.PutUint32(hdr[1:5], uint32(len(payload)))
	if err := writeAll(w, hdr[:]); err != nil {
		return err
	}
	return writeAll(w, payload)
}

// MaxPayloadForType returns the strict per-message-type maximum payload size in bytes.
func MaxPayloadForType(msgType uint8) uint32 {
	switch msgType {
	case MsgHello:
		return 8 + 4096
	case MsgMouseMove, MsgMouseButton, MsgMouseWheel, MsgKey, MsgResize, MsgShutdown, MsgMouseLock:
		return 64
	case MsgExecChunk, MsgExecAck, MsgPresent, MsgGLSubmit:
		return 64
	case MsgGPUScene:
		return 128
	case MsgReady, MsgZygoteReady:
		return 256
	case MsgSetTitle:
		return 512
	case MsgNavigate, MsgFetchReq, MsgLog:
		return 4096
	case MsgFetchResp:
		return 6 + 512*1024 + 1024
	case MsgGPUUploadMesh:
		return MaxFrameBytes
	default:
		return 4096
	}
}

func ReadFrame(r io.Reader) (Frame, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Frame{}, err
	}
	msgType := hdr[0]
	n := binary.LittleEndian.Uint32(hdr[1:5])
	maxLen := MaxPayloadForType(msgType)
	if n > maxLen {
		return Frame{}, fmt.Errorf("incoming frame type %d too large: %d > %d", msgType, n, maxLen)
	}
	var payload []byte
	if n > 0 {
		payload = make([]byte, n)
		if _, err := io.ReadFull(r, payload); err != nil {
			return Frame{}, err
		}
	}
	return Frame{Type: msgType, Payload: payload}, nil
}

func writeAll(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}

// SHMSlotOffset returns the byte offset of framebuffer slot 0, 1, or 2 in ivshmem.
func SHMSlotOffset(bufIdx uint32) (int, error) {
	switch bufIdx {
	case 0:
		return SHMSlot0Off, nil
	case 1:
		return SHMSlot1Off, nil
	case 2:
		return SHMSlot2Off, nil
	default:
		return 0, fmt.Errorf("invalid framebuffer slot %d", bufIdx)
	}
}

// --- Payload encoders / decoders ---

type HelloMsg struct {
	Width  uint32
	Height uint32
	URL    string
}

func EncodeHello(m HelloMsg) []byte {
	u := []byte(m.URL)
	b := make([]byte, 8+len(u))
	binary.LittleEndian.PutUint32(b[0:4], m.Width)
	binary.LittleEndian.PutUint32(b[4:8], m.Height)
	copy(b[8:], u)
	return b
}

func DecodeHello(b []byte) (HelloMsg, error) {
	if len(b) < 8 {
		return HelloMsg{}, errors.New("short hello")
	}
	return HelloMsg{
		Width:  binary.LittleEndian.Uint32(b[0:4]),
		Height: binary.LittleEndian.Uint32(b[4:8]),
		URL:    string(b[8:]),
	}, nil
}

type MouseMoveMsg struct {
	X       int32
	Y       int32
	Buttons uint8
}

func EncodeMouseMove(m MouseMoveMsg) []byte {
	b := make([]byte, 9)
	binary.LittleEndian.PutUint32(b[0:4], uint32(m.X))
	binary.LittleEndian.PutUint32(b[4:8], uint32(m.Y))
	b[8] = m.Buttons
	return b
}

func DecodeMouseMove(b []byte) (MouseMoveMsg, error) {
	if len(b) < 9 {
		return MouseMoveMsg{}, errors.New("short mouse move")
	}
	return MouseMoveMsg{
		X:       int32(binary.LittleEndian.Uint32(b[0:4])),
		Y:       int32(binary.LittleEndian.Uint32(b[4:8])),
		Buttons: b[8],
	}, nil
}

type MouseButtonMsg struct {
	X      int32
	Y      int32
	Button uint8
	Down   bool
}

type MouseWheelMsg struct {
	DX int32
	DY int32
}

func EncodeMouseWheel(m MouseWheelMsg) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint32(b[0:4], uint32(m.DX))
	binary.LittleEndian.PutUint32(b[4:8], uint32(m.DY))
	return b
}

func DecodeMouseWheel(b []byte) (MouseWheelMsg, error) {
	if len(b) < 8 {
		return MouseWheelMsg{}, errors.New("short mouse wheel")
	}
	return MouseWheelMsg{
		DX: int32(binary.LittleEndian.Uint32(b[0:4])),
		DY: int32(binary.LittleEndian.Uint32(b[4:8])),
	}, nil
}

func EncodeMouseButton(m MouseButtonMsg) []byte {
	b := make([]byte, 10)
	binary.LittleEndian.PutUint32(b[0:4], uint32(m.X))
	binary.LittleEndian.PutUint32(b[4:8], uint32(m.Y))
	b[8] = m.Button
	if m.Down {
		b[9] = 1
	}
	return b
}

func DecodeMouseButton(b []byte) (MouseButtonMsg, error) {
	if len(b) < 10 {
		return MouseButtonMsg{}, errors.New("short mouse button")
	}
	return MouseButtonMsg{
		X:      int32(binary.LittleEndian.Uint32(b[0:4])),
		Y:      int32(binary.LittleEndian.Uint32(b[4:8])),
		Button: b[8],
		Down:   b[9] != 0,
	}, nil
}

type KeyMsg struct {
	Keycode uint32
	Rune    rune
	Down    bool
	Mods    uint8
}

func EncodeKey(m KeyMsg) []byte {
	b := make([]byte, 10)
	binary.LittleEndian.PutUint32(b[0:4], m.Keycode)
	binary.LittleEndian.PutUint32(b[4:8], uint32(m.Rune))
	if m.Down {
		b[8] = 1
	}
	b[9] = m.Mods
	return b
}

func DecodeKey(b []byte) (KeyMsg, error) {
	if len(b) < 10 {
		return KeyMsg{}, errors.New("short key")
	}
	return KeyMsg{
		Keycode: binary.LittleEndian.Uint32(b[0:4]),
		Rune:    rune(binary.LittleEndian.Uint32(b[4:8])),
		Down:    b[8] != 0,
		Mods:    b[9],
	}, nil
}

type ResizeMsg struct {
	Width  uint32
	Height uint32
}

func EncodeResize(m ResizeMsg) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint32(b[0:4], m.Width)
	binary.LittleEndian.PutUint32(b[4:8], m.Height)
	return b
}

func DecodeResize(b []byte) (ResizeMsg, error) {
	if len(b) < 8 {
		return ResizeMsg{}, errors.New("short resize")
	}
	return ResizeMsg{
		Width:  binary.LittleEndian.Uint32(b[0:4]),
		Height: binary.LittleEndian.Uint32(b[4:8]),
	}, nil
}

type PresentMsg struct {
	BufIdx uint32
	Width  uint32
	Height uint32
	Seq    uint64
}

func EncodePresent(m PresentMsg) []byte {
	b := make([]byte, 20)
	binary.LittleEndian.PutUint32(b[0:4], m.BufIdx)
	binary.LittleEndian.PutUint32(b[4:8], m.Width)
	binary.LittleEndian.PutUint32(b[8:12], m.Height)
	binary.LittleEndian.PutUint64(b[12:20], m.Seq)
	return b
}

func DecodePresent(b []byte) (PresentMsg, error) {
	if len(b) < 20 {
		return PresentMsg{}, errors.New("short present")
	}
	return PresentMsg{
		BufIdx: binary.LittleEndian.Uint32(b[0:4]),
		Width:  binary.LittleEndian.Uint32(b[4:8]),
		Height: binary.LittleEndian.Uint32(b[8:12]),
		Seq:    binary.LittleEndian.Uint64(b[12:20]),
	}, nil
}

type ReadyMsg struct {
	PID    uint32
	Kernel string
}

func EncodeReady(m ReadyMsg) []byte {
	k := []byte(m.Kernel)
	b := make([]byte, 4+len(k))
	binary.LittleEndian.PutUint32(b[0:4], m.PID)
	copy(b[4:], k)
	return b
}

func DecodeReady(b []byte) (ReadyMsg, error) {
	if len(b) < 4 {
		return ReadyMsg{}, errors.New("short ready")
	}
	return ReadyMsg{
		PID:    binary.LittleEndian.Uint32(b[0:4]),
		Kernel: string(b[4:]),
	}, nil
}

type FetchReqMsg struct {
	ReqID uint32
	Path  string
}

func EncodeFetchReq(m FetchReqMsg) []byte {
	p := []byte(m.Path)
	b := make([]byte, 4+len(p))
	binary.LittleEndian.PutUint32(b[0:4], m.ReqID)
	copy(b[4:], p)
	return b
}

func DecodeFetchReq(b []byte) (FetchReqMsg, error) {
	if len(b) < 4 {
		return FetchReqMsg{}, errors.New("short fetch req")
	}
	return FetchReqMsg{
		ReqID: binary.LittleEndian.Uint32(b[0:4]),
		Path:  string(b[4:]),
	}, nil
}

type FetchRespMsg struct {
	ReqID  uint32
	Status uint16
	Body   []byte
}

func EncodeFetchResp(m FetchRespMsg) []byte {
	b := make([]byte, 6+len(m.Body))
	binary.LittleEndian.PutUint32(b[0:4], m.ReqID)
	binary.LittleEndian.PutUint16(b[4:6], m.Status)
	copy(b[6:], m.Body)
	return b
}

func DecodeFetchResp(b []byte) (FetchRespMsg, error) {
	if len(b) < 6 {
		return FetchRespMsg{}, errors.New("short fetch resp")
	}
	body := make([]byte, len(b)-6)
	copy(body, b[6:])
	return FetchRespMsg{
		ReqID:  binary.LittleEndian.Uint32(b[0:4]),
		Status: binary.LittleEndian.Uint16(b[4:6]),
		Body:   body,
	}, nil
}

// GPUVertex is an interleaved vertex (9 float32 = 36 bytes): pos(3), normal(3), rgb(3).
type GPUVertex struct {
	PX, PY, PZ float32
	NX, NY, NZ float32
	R, G, B    float32
}

type GPUUploadMeshMsg struct {
	MeshID   uint32
	Vertices []GPUVertex
}

func EncodeGPUUploadMesh(m GPUUploadMeshMsg) []byte {
	b := make([]byte, 8+len(m.Vertices)*36)
	binary.LittleEndian.PutUint32(b[0:4], m.MeshID)
	binary.LittleEndian.PutUint32(b[4:8], uint32(len(m.Vertices)))
	off := 8
	for _, v := range m.Vertices {
		putF32(b[off:], v.PX)
		putF32(b[off+4:], v.PY)
		putF32(b[off+8:], v.PZ)
		putF32(b[off+12:], v.NX)
		putF32(b[off+16:], v.NY)
		putF32(b[off+20:], v.NZ)
		putF32(b[off+24:], v.R)
		putF32(b[off+28:], v.G)
		putF32(b[off+32:], v.B)
		off += 36
	}
	return b
}

func DecodeGPUUploadMesh(b []byte) (meshID uint32, vertCount uint32, rawFloats []byte, err error) {
	if len(b) < 8 {
		return 0, 0, nil, errors.New("short gpu upload mesh")
	}
	meshID = binary.LittleEndian.Uint32(b[0:4])
	vertCount = binary.LittleEndian.Uint32(b[4:8])
	if vertCount > MaxGPUVertices {
		return 0, 0, nil, fmt.Errorf("gpu mesh vertex count too large: %d", vertCount)
	}
	need := uint64(8) + uint64(vertCount)*36
	if uint64(len(b)) < need {
		return 0, 0, nil, errors.New("truncated gpu mesh data")
	}
	return meshID, vertCount, b[8:need], nil
}

// GPUSceneMsg is a compact per-frame 3D hardware render command sent by the MicroVM.
type GPUSceneMsg struct {
	MeshID  uint32
	Flags   uint32
	RotX    float32
	RotY    float32
	RotZ    float32
	CamDist float32
	FOVDeg  float32
	TimeSec float32
	ClearR  float32
	ClearG  float32
	ClearB  float32
	Seq     uint64
	CamX    float32
	CamY    float32
	CamZ    float32
}

func EncodeGPUSceneInto(b []byte, m GPUSceneMsg) {
	binary.LittleEndian.PutUint32(b[0:4], m.MeshID)
	binary.LittleEndian.PutUint32(b[4:8], m.Flags)
	putF32(b[8:12], m.RotX)
	putF32(b[12:16], m.RotY)
	putF32(b[16:20], m.RotZ)
	putF32(b[20:24], m.CamDist)
	putF32(b[24:28], m.FOVDeg)
	putF32(b[28:32], m.TimeSec)
	putF32(b[32:36], m.ClearR)
	putF32(b[36:40], m.ClearG)
	putF32(b[40:44], m.ClearB)
	binary.LittleEndian.PutUint64(b[44:52], m.Seq)
	putF32(b[52:56], m.CamX)
	putF32(b[56:60], m.CamY)
	putF32(b[60:64], m.CamZ)
}

func EncodeGPUScene(m GPUSceneMsg) []byte {
	b := make([]byte, 64)
	EncodeGPUSceneInto(b, m)
	return b
}

func DecodeGPUScene(b []byte) (GPUSceneMsg, error) {
	if len(b) < 52 {
		return GPUSceneMsg{}, errors.New("short gpu scene")
	}
	m := GPUSceneMsg{
		MeshID:  binary.LittleEndian.Uint32(b[0:4]),
		Flags:   binary.LittleEndian.Uint32(b[4:8]),
		RotX:    getF32(b[8:12]),
		RotY:    getF32(b[12:16]),
		RotZ:    getF32(b[16:20]),
		CamDist: getF32(b[20:24]),
		FOVDeg:  getF32(b[24:28]),
		TimeSec: getF32(b[28:32]),
		ClearR:  getF32(b[32:36]),
		ClearG:  getF32(b[36:40]),
		ClearB:  getF32(b[40:44]),
		Seq:     binary.LittleEndian.Uint64(b[44:52]),
	}
	if len(b) >= 64 {
		m.CamX = getF32(b[52:56])
		m.CamY = getF32(b[56:60])
		m.CamZ = getF32(b[60:64])
	}
	return m, nil
}

// SHMGLSlotOffset returns the byte offset of GL command-buffer slot 0 or 1 in ivshmem.
func SHMGLSlotOffset(slot uint32) (int, error) {
	switch slot {
	case 0:
		return SHMGLSlot0Off, nil
	case 1:
		return SHMGLSlot1Off, nil
	default:
		return 0, fmt.Errorf("invalid GL slot %d", slot)
	}
}

// GLSubmitMsg notifies the host that a GL command stream buffer in ivshmem is ready.
type GLSubmitMsg struct {
	Slot    uint32
	ByteLen uint32
	Flags   uint32
	Width   uint32
	Height  uint32
	Seq     uint64
}

func EncodeGLSubmit(m GLSubmitMsg) []byte {
	b := make([]byte, 28)
	binary.LittleEndian.PutUint32(b[0:4], m.Slot)
	binary.LittleEndian.PutUint32(b[4:8], m.ByteLen)
	binary.LittleEndian.PutUint32(b[8:12], m.Flags)
	binary.LittleEndian.PutUint32(b[12:16], m.Width)
	binary.LittleEndian.PutUint32(b[16:20], m.Height)
	binary.LittleEndian.PutUint64(b[20:28], m.Seq)
	return b
}

func DecodeGLSubmit(b []byte) (GLSubmitMsg, error) {
	if len(b) < 28 {
		return GLSubmitMsg{}, errors.New("short gl submit")
	}
	return GLSubmitMsg{
		Slot:    binary.LittleEndian.Uint32(b[0:4]),
		ByteLen: binary.LittleEndian.Uint32(b[4:8]),
		Flags:   binary.LittleEndian.Uint32(b[8:12]),
		Width:   binary.LittleEndian.Uint32(b[12:16]),
		Height:  binary.LittleEndian.Uint32(b[16:20]),
		Seq:     binary.LittleEndian.Uint64(b[20:28]),
	}, nil
}

// ExecChunkMsg instructs a warm Zygote MicroVM to copy an ELF chunk from ivshmem into its memfd.
type ExecChunkMsg struct {
	ShmOffset uint32
	ChunkLen  uint32
	TotalLen  uint32
	Done      bool
}

func EncodeExecChunk(m ExecChunkMsg) []byte {
	b := make([]byte, 13)
	binary.LittleEndian.PutUint32(b[0:4], m.ShmOffset)
	binary.LittleEndian.PutUint32(b[4:8], m.ChunkLen)
	binary.LittleEndian.PutUint32(b[8:12], m.TotalLen)
	if m.Done {
		b[12] = 1
	}
	return b
}

func putF32(b []byte, v float32) {
	binary.LittleEndian.PutUint32(b, math.Float32bits(v))
}

func getF32(b []byte) float32 {
	return math.Float32frombits(binary.LittleEndian.Uint32(b))
}
