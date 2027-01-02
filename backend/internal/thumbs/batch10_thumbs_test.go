package thumbs

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractPdfThumbPdftoppmRAMPassesDashArg(t *testing.T) {
	binDir := t.TempDir()
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	pngPath := filepath.Join(binDir, "out.png")
	if err := os.WriteFile(pngPath, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write png: %v", err)
	}
	script := "#!/bin/sh\n" +
		"last=''\n" +
		"for a in \"$@\"; do last=\"$a\"; done\n" +
		"if [ \"$last\" != \"-\" ]; then exit 2; fi\n" +
		"cat \"" + pngPath + "\"\n"
	fakeBin := filepath.Join(binDir, "pdftoppm")
	if err := os.WriteFile(fakeBin, []byte(script), 0o700); err != nil {
		t.Fatalf("write fake pdftoppm: %v", err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	got, err := ExtractPdfThumbPdftoppmRAM(context.Background(), []byte("%PDF-1.4\n"))
	if err != nil || len(got) == 0 {
		t.Fatalf("M-H29: expected non-empty thumb when '-' stdin arg passed, got len=%d err=%v", len(got), err)
	}
}

func TestValidateClientWebPFourCCAndSize(t *testing.T) {
	// Shallow 12-byte RIFF....WEBP must be rejected.
	if err := ValidateClientWebP([]byte("RIFF\x00\x00\x00\x00WEBP")); !errors.Is(err, ErrInvalidThumbWebP) {
		t.Fatalf("M-M25: expected ErrInvalidThumbWebP for shallow WebP, got %v", err)
	}
	// Minimal valid VP8 WebP container.
	valid := make([]byte, 24)
	copy(valid[0:4], "RIFF")
	binary.LittleEndian.PutUint32(valid[4:8], uint32(len(valid)-8))
	copy(valid[8:12], "WEBP")
	copy(valid[12:16], "VP8 ")
	if err := ValidateClientWebP(valid); err != nil {
		t.Fatalf("M-M25: expected valid WebP accepted, got %v", err)
	}
}

func TestActivePackGenerationAndMissingFile(t *testing.T) {
	mgr := NewActivePackManager(t.TempDir())
	data1, _, _, entries1, err := mgr.StageAppendBatch("normal", []ActivePackItem{{NodeID: "n1", Thumb: []byte("abc")}})
	if err != nil {
		t.Fatalf("StageAppendBatch: %v", err)
	}
	gen0 := mgr.CurrentGeneration("normal")
	if err := mgr.CommitUploadedWithGen("normal", "1:1", 1, data1, entries1, false, gen0); err != nil {
		t.Fatalf("CommitUploadedWithGen initial: %v", err)
	}
	// Stale generation must fail.
	if err := mgr.CommitUploadedWithGen("normal", "1:2", 2, data1, entries1, false, gen0); !errors.Is(err, ErrPackGenerationMismatch) {
		t.Fatalf("M2-M53: expected ErrPackGenerationMismatch, got %v", err)
	}

	// Missing .atp pack file must return error instead of reporting empty=true.
	if err := os.Remove(mgr.packPath("normal")); err != nil {
		t.Fatalf("remove pack file: %v", err)
	}
	_, _, _, changed, empty, rErr := mgr.RemoveNodes("normal", map[string]bool{"n1": true})
	if rErr == nil || changed || empty {
		t.Fatalf("M3-M53: expected read error (changed=false, empty=false), got changed=%v empty=%v err=%v", changed, empty, rErr)
	}
}

func TestSanitizeKeyCapGetEmptyAndExtractZeroSize(t *testing.T) {
	longKey := strings.Repeat("a", 200)
	got := sanitizeKey(longKey)
	if len(got) != 64 {
		t.Fatalf("M3-M54: expected 64-char SHA-256 hex for long key, got len=%d (%q)", len(got), got)
	}

	cache := NewThumbCache(t.TempDir(), 1024*1024, 1024*1024)
	if data, ok := cache.Get("normal", ""); ok || len(data) != 0 {
		t.Fatalf("M-L30: expected (nil, false) for empty nodeID, got ok=%v len=%d", ok, len(data))
	}

	pack := make([]byte, ATPHeaderSize+4)
	copy(pack[0:8], atpMagic)
	if _, err := ExtractFromPack(pack, ATPHeaderSize, 0); !errors.Is(err, ErrCorruptPack) {
		t.Fatalf("M3-L25: expected ErrCorruptPack for size==0, got %v", err)
	}
}
