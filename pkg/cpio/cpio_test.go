package cpio

import (
	"bytes"
	"testing"
)

func TestWriteEntryRejectsUnsafePaths(t *testing.T) {
	var buf bytes.Buffer
	for _, bad := range []string{"", "../etc/passwd", "/abs/path", "bad\x00name"} {
		if err := writeEntry(&buf, 1, Entry{Name: bad, Mode: 0o100644}); err == nil {
			t.Errorf("expected unsafe cpio entry name %q to be rejected", bad)
		}
	}
}
