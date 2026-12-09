package proto

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestReadFrameEnforcesPerTypePayloadCaps(t *testing.T) {
	var buf bytes.Buffer
	var hdr [5]byte
	hdr[0] = MsgSetTitle
	binary.LittleEndian.PutUint32(hdr[1:5], 1024*1024) // 1 MiB title should be rejected immediately
	buf.Write(hdr[:])

	if _, err := ReadFrame(&buf); err == nil {
		t.Fatalf("expected oversized MsgSetTitle to be rejected by ReadFrame")
	}
}

func TestDecodeGPUUploadMeshPreventsOverflow(t *testing.T) {
	var hdr [8]byte
	binary.LittleEndian.PutUint32(hdr[0:4], 1)
	binary.LittleEndian.PutUint32(hdr[4:8], 0x20000000) // would overflow 32-bit int * 36
	if _, _, _, err := DecodeGPUUploadMesh(hdr[:]); err == nil {
		t.Fatalf("expected excessive vertCount to be rejected")
	}
}
