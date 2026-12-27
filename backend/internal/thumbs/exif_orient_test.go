package thumbs

import (
	"image"
	"image/color"
	"testing"
)

func TestApplyExifOrientation6(t *testing.T) {
	// 4x2 landscape source rotated 90 deg CW (EXIF 6) must become 2x4 upright.
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	src.Set(0, 0, color.RGBA{255, 0, 0, 255})
	out := applyExifOrientation(src, 6)
	if out.Bounds().Dx() != 2 || out.Bounds().Dy() != 4 {
		t.Fatalf("expected 2x4 after EXIF orientation 6, got %dx%d", out.Bounds().Dx(), out.Bounds().Dy())
	}
}

func TestReadJPEGExifOrientationMinimal(t *testing.T) {
	// Minimal JPEG SOI + APP1 Exif header (little-endian TIFF) with Orientation=6.
	exif := []byte{
		0xFF, 0xD8, // SOI
		0xFF, 0xE1, 0x00, 0x22, // APP1 length 34 (2 + 6 + 8 + 2 + 12 + 4)
		'E', 'x', 'i', 'f', 0x00, 0x00,
		'I', 'I', 0x2A, 0x00, 0x08, 0x00, 0x00, 0x00, // TIFF LE header, IFD0 @ 8
		0x01, 0x00, // 1 entry
		0x12, 0x01, 0x03, 0x00, 0x01, 0x00, 0x00, 0x00, 0x06, 0x00, 0x00, 0x00, // Orientation = 6
		0x00, 0x00, 0x00, 0x00,
		0xFF, 0xD9, // EOI
	}
	if got := readJPEGExifOrientation(exif); got != 6 {
		t.Fatalf("readJPEGExifOrientation = %d, want 6", got)
	}
}
