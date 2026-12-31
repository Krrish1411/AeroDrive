package thumbs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"testing"
)

func makeTinyPNGBombHeader(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], w)
	binary.BigEndian.PutUint32(ihdr[4:8], h)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 2 // color type RGB
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(ihdr)))
	buf.WriteString("IHDR")
	buf.Write(ihdr)
	crc := crc32.ChecksumIEEE(append([]byte("IHDR"), ihdr...))
	_ = binary.Write(&buf, binary.BigEndian, crc)
	return buf.Bytes()
}

func TestGenerateThumbnailRAMRejectsBombDimensions(t *testing.T) {
	bomb := makeTinyPNGBombHeader(20000, 20000)
	_, err := GenerateThumbnailRAM(bytes.NewReader(bomb))
	if !errors.Is(err, ErrThumbTooLarge) {
		t.Fatalf("expected ErrThumbTooLarge for 20000x20000 header, got %v", err)
	}
}

func TestApplyExifOrientationMirroredCases(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 3))
	src.Set(0, 0, color.RGBA{R: 255, A: 255}) // top-left red

	// Case 2: flip horizontal -> (1, 0)
	if c := applyExifOrientation(src, 2).At(1, 0).(color.RGBA); c.R != 255 {
		t.Fatalf("orient 2 failed: expected red at (1,0), got %+v", c)
	}
	// Case 4: flip vertical -> (0, 2)
	if c := applyExifOrientation(src, 4).At(0, 2).(color.RGBA); c.R != 255 {
		t.Fatalf("orient 4 failed: expected red at (0,2), got %+v", c)
	}
	// Case 5: transpose -> (0, 0), dims 3x2
	d5 := applyExifOrientation(src, 5)
	if d5.Bounds().Dx() != 3 || d5.Bounds().Dy() != 2 || d5.At(0, 0).(color.RGBA).R != 255 {
		t.Fatalf("orient 5 failed: bounds=%v px=%+v", d5.Bounds(), d5.At(0, 0))
	}
	// Case 7: transverse -> (2, 1), dims 3x2
	d7 := applyExifOrientation(src, 7)
	if d7.Bounds().Dx() != 3 || d7.Bounds().Dy() != 2 || d7.At(2, 1).(color.RGBA).R != 255 {
		t.Fatalf("orient 7 failed: bounds=%v px=%+v", d7.Bounds(), d7.At(2, 1))
	}
}
