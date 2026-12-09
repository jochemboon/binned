package target

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

const (
	elfClass64 = 2
	elfDataLSB = 1

	elfTypeExec = 2
	elfTypeDyn  = 3

	elfOSABINone       = 0
	elfOSABINetBSD     = 2
	elfOSABILinux      = 3
	elfOSABIFreeBSD    = 9
	elfOSABIOpenBSD    = 12
	elfOSABIStandalone = 255

	ptNote = 4
)

// ELFInfo describes validated metadata extracted from an ELF64 little-endian binary header.
type ELFInfo struct {
	OS      OS
	Arch    Arch
	Type    uint16
	OSABI   byte
	Machine uint16
}

// Target returns the canonical (OS, Arch) target of the ELF binary.
func (e ELFInfo) Target() Target {
	return Target{OS: e.OS, Arch: e.Arch}
}

// InspectELF64Header validates a 64-byte ELF header and extracts its architecture and OS ABI.
func InspectELF64Header(hdr []byte) (ELFInfo, error) {
	if len(hdr) < 64 {
		return ELFInfo{}, errors.New("truncated ELF64 header")
	}
	if !bytes.Equal(hdr[0:4], []byte{0x7f, 'E', 'L', 'F'}) {
		return ELFInfo{}, errors.New("server response is not a valid ELF binary")
	}
	if hdr[4] != elfClass64 {
		return ELFInfo{}, errors.New("unsupported ELF class (expected 64-bit ELF64)")
	}
	if hdr[5] != elfDataLSB {
		return ELFInfo{}, errors.New("unsupported ELF endianness (expected little-endian)")
	}
	eType := binary.LittleEndian.Uint16(hdr[16:18])
	if eType != elfTypeExec && eType != elfTypeDyn {
		return ELFInfo{}, fmt.Errorf("unsupported ELF type %d (expected executable)", eType)
	}
	eMachine := binary.LittleEndian.Uint16(hdr[18:20])
	arch, ok := ArchFromELFMachine(eMachine)
	if !ok {
		return ELFInfo{}, fmt.Errorf("unsupported ELF architecture %d", eMachine)
	}
	osABI := hdr[7]
	guestOS, ok := osFromELFOSABI(osABI)
	if !ok {
		return ELFInfo{}, fmt.Errorf("unsupported ELF OS/ABI %d", osABI)
	}
	return ELFInfo{
		OS:      guestOS,
		Arch:    arch,
		Type:    eType,
		OSABI:   osABI,
		Machine: eMachine,
	}, nil
}

func osFromELFOSABI(osABI byte) (OS, bool) {
	switch osABI {
	case elfOSABINone, elfOSABILinux:
		return OSLinux, true
	case elfOSABIFreeBSD:
		return OSFreeBSD, true
	case elfOSABINetBSD:
		return OSNetBSD, true
	case elfOSABIOpenBSD:
		return OSOpenBSD, true
	case elfOSABIStandalone:
		return OSUnikernel, true
	default:
		return "", false
	}
}

// ResolveELFTarget reconciles ELF header metadata with an optional declared X-BinBrowse-OS header.
// When EI_OSABI is explicit (non-zero, non-standalone), it must agree with declaredOS.
// When EI_OSABI is 0 (ELFOSABI_NONE), declaredOS may refine linux vs freebsd/netbsd/openbsd/unikernel.
func ResolveELFTarget(info ELFInfo, declaredOS string) (Target, error) {
	if declaredOS == "" {
		return info.Target(), nil
	}
	wantOS, ok := ParseOS(declaredOS)
	if !ok {
		return Target{}, fmt.Errorf("unsupported declared guest OS %q", declaredOS)
	}
	if info.OSABI == elfOSABINone {
		return Target{OS: wantOS, Arch: info.Arch}, nil
	}
	if info.OS != wantOS {
		return Target{}, fmt.Errorf("ELF OS/ABI (%s) conflicts with declared X-BinBrowse-OS (%s)", info.OS, wantOS)
	}
	return Target{OS: wantOS, Arch: info.Arch}, nil
}

// InspectELF64File validates an ELF binary on disk and inspects PT_NOTE entries when EI_OSABI is 0
// to accurately distinguish BSD binaries from Linux binaries.
func InspectELF64File(filePath string) (ELFInfo, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return ELFInfo{}, err
	}
	defer f.Close()

	var hdr [64]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return ELFInfo{}, fmt.Errorf("read ELF header: %w", err)
	}
	info, err := InspectELF64Header(hdr[:])
	if err != nil {
		return ELFInfo{}, err
	}
	if info.OSABI != elfOSABINone {
		return info, nil
	}

	// Best-effort bounded PT_NOTE scan to identify BSD/GNU notes when EI_OSABI is ELFOSABI_NONE.
	ePhoff := binary.LittleEndian.Uint64(hdr[32:40])
	ePhentsize := binary.LittleEndian.Uint16(hdr[54:56])
	ePhnum := binary.LittleEndian.Uint16(hdr[56:58])
	if ePhoff == 0 || ePhentsize < 56 || ePhnum == 0 || ePhnum > 64 {
		return info, nil
	}

	phBuf := make([]byte, int(ePhentsize))
	noteBuf := make([]byte, 4096)
	for i := uint16(0); i < ePhnum; i++ {
		off := int64(ePhoff) + int64(i)*int64(ePhentsize)
		if _, err := f.ReadAt(phBuf, off); err != nil {
			break
		}
		pType := binary.LittleEndian.Uint32(phBuf[0:4])
		if pType != ptNote {
			continue
		}
		pOffset := binary.LittleEndian.Uint64(phBuf[8:16])
		pFilesz := binary.LittleEndian.Uint64(phBuf[32:40])
		if pFilesz == 0 {
			continue
		}
		readLen := int(pFilesz)
		if readLen > len(noteBuf) {
			readLen = len(noteBuf)
		}
		n, err := f.ReadAt(noteBuf[:readLen], int64(pOffset))
		if err != nil && !errors.Is(err, io.EOF) {
			continue
		}
		if detected, ok := detectOSFromNotes(noteBuf[:n]); ok {
			info.OS = detected
			return info, nil
		}
	}
	return info, nil
}

func detectOSFromNotes(notes []byte) (OS, bool) {
	off := 0
	for off+12 <= len(notes) {
		nameSz := binary.LittleEndian.Uint32(notes[off : off+4])
		descSz := binary.LittleEndian.Uint32(notes[off+4 : off+8])
		off += 12
		if nameSz > 256 || descSz > 4096 {
			break
		}
		nameEnd := off + int(nameSz)
		if nameEnd > len(notes) {
			break
		}
		name := string(bytes.TrimRight(notes[off:nameEnd], "\x00"))
		switch name {
		case "FreeBSD":
			return OSFreeBSD, true
		case "NetBSD":
			return OSNetBSD, true
		case "OpenBSD":
			return OSOpenBSD, true
		}
		alignedName := (int(nameSz) + 3) &^ 3
		alignedDesc := (int(descSz) + 3) &^ 3
		next := off + alignedName + alignedDesc
		if next <= off {
			break
		}
		off = next
	}
	return "", false
}
