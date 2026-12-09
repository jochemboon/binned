package cpio

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
)

// Entry represents a single file or directory in a Linux SVR4 newc initramfs.
type Entry struct {
	Name string
	Mode uint32
	Data []byte
}

// PackInitramfs packages an ELF binary as /init inside an uncompressed newc CPIO
// initramfs archive. Using uncompressed CPIO avoids kernel decompression overhead
// during MicroVM cold boot.
func PackInitramfs(initBinary []byte) ([]byte, error) {
	var buf bytes.Buffer
	buf.Grow(len(initBinary) + 4096)

	entries := []Entry{
		{Name: "dev", Mode: 0o040755},
		{Name: "proc", Mode: 0o040755},
		{Name: "sys", Mode: 0o040755},
		{Name: "tmp", Mode: 0o041777},
		{Name: "init", Mode: 0o100755, Data: initBinary},
	}

	for i, e := range entries {
		if err := writeEntry(&buf, uint32(i+1), e); err != nil {
			return nil, err
		}
	}
	if err := writeEntry(&buf, 0, Entry{Name: "TRAILER!!!"}); err != nil {
		return nil, err
	}
	// Pad final archive to a 512-byte boundary for clean Linux initrd parsing.
	if rem := buf.Len() % 512; rem != 0 {
		buf.Write(make([]byte, 512-rem))
	}
	return buf.Bytes(), nil
}

func writeEntry(w io.Writer, ino uint32, e Entry) error {
	if e.Name == "" || strings.ContainsRune(e.Name, 0) {
		return errors.New("cpio: invalid entry name")
	}
	if e.Name != "TRAILER!!!" && (strings.HasPrefix(e.Name, "/") || strings.Contains(e.Name, "..")) {
		return fmt.Errorf("cpio: unsafe entry path %q", e.Name)
	}
	if uint64(len(e.Data)) > math.MaxUint32 {
		return fmt.Errorf("cpio: entry %q exceeds uint32 size limit", e.Name)
	}
	nameBytes := append([]byte(e.Name), 0)
	if uint64(len(nameBytes)) > math.MaxUint32 {
		return fmt.Errorf("cpio: entry name too long")
	}
	nlink := uint32(1)
	if e.Mode&0o040000 != 0 {
		nlink = 2
	}
	header := fmt.Sprintf(
		"070701%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x",
		ino,
		e.Mode,
		0, // uid
		0, // gid
		nlink,
		0, // mtime
		uint32(len(e.Data)),
		0, // devmajor
		0, // devminor
		0, // rdevmajor
		0, // rdevminor
		uint32(len(nameBytes)),
		0, // check
	)
	if _, err := io.WriteString(w, header); err != nil {
		return err
	}
	if _, err := w.Write(nameBytes); err != nil {
		return err
	}
	if err := pad4(w, len(header)+len(nameBytes)); err != nil {
		return err
	}
	if len(e.Data) > 0 {
		if _, err := w.Write(e.Data); err != nil {
			return err
		}
		if err := pad4(w, len(e.Data)); err != nil {
			return err
		}
	}
	return nil
}

func pad4(w io.Writer, n int) error {
	if rem := n % 4; rem != 0 {
		var zeros [4]byte
		_, err := w.Write(zeros[:4-rem])
		return err
	}
	return nil
}
