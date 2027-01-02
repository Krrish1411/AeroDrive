package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDownloadFilenameLengthCapAndReservation(t *testing.T) {
	longEmoji := strings.Repeat("🎬", 70) + ".mp4"
	clean := sanitizeDownloadFilename(longEmoji)
	if len(clean) > maxDownloadFilenameBytes {
		t.Fatalf("sanitizeDownloadFilename exceeded cap: %d > %d", len(clean), maxDownloadFilenameBytes)
	}

	dir := t.TempDir()
	p1, tp1, f1, err := reserveDownloadPath(dir, longEmoji)
	if err != nil {
		t.Fatalf("first reserveDownloadPath: %v", err)
	}
	_ = f1.Close()
	if err := os.Rename(tp1, p1); err != nil {
		t.Fatalf("rename first: %v", err)
	}

	p2, tp2, f2, err := reserveDownloadPath(dir, longEmoji)
	if err != nil {
		t.Fatalf("second reserveDownloadPath: %v", err)
	}
	_ = f2.Close()
	_ = os.Remove(tp2)

	if len(filepath.Base(p2)) > maxDownloadFilenameBytes {
		t.Fatalf("reserved duplicate filename exceeded cap: %d > %d", len(filepath.Base(p2)), maxDownloadFilenameBytes)
	}
}
