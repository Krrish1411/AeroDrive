package thumbs

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	MaxThumbEdge        = 640
	MaxClientThumbBytes = 140 * 1024 // 140 KB cap for client-supplied WebP
	TargetJPEGQuality   = 88
)

var (
	ErrInvalidThumbWebP = errors.New("ERR_INVALID_THUMB_WEBP")
	ErrThumbTooLarge    = errors.New("ERR_THUMB_TOO_LARGE")
)

// ValidateClientWebP checks WebP (RIFF....WEBP) or JPEG (FF D8 FF) magic bytes and the 140 KB size cap.
func ValidateClientWebP(data []byte) error {
	if len(data) == 0 || len(data) > MaxClientThumbBytes {
		return fmt.Errorf("thumbs.validateWebP: size %d: %w", len(data), ErrThumbTooLarge)
	}
	isWebP := len(data) >= 12 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP"))
	isJPEG := len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF
	if !isWebP && !isJPEG {
		return fmt.Errorf("thumbs.validateWebP: bad header: %w", ErrInvalidThumbWebP)
	}
	return nil
}

// GenerateThumbnailRAM decodes JPEG/PNG/WebP purely in RAM, applies EXIF orientation,
// resizes max edge to MaxThumbEdge, and encodes compact JPEG bytes with zero temp files.
func GenerateThumbnailRAM(r io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("thumbs.generate: read: %w", err)
	}
	orient := readJPEGExifOrientation(raw)
	src, _, err := image.Decode(bytes.NewReader(raw))
	raw = nil
	if err != nil {
		return nil, fmt.Errorf("thumbs.generate: decode: %w", err)
	}
	if orient > 1 {
		src = applyExifOrientation(src, orient)
	}

	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("thumbs.generate: empty image dimensions")
	}

	dstW, dstH := fitWithinMaxEdge(w, h, MaxThumbEdge)
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	draw.BiLinear.Scale(dst, dst.Bounds(), src, bounds, draw.Over, nil)
	src = nil

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: TargetJPEGQuality}); err != nil {
		return nil, fmt.Errorf("thumbs.generate: encode jpeg: %w", err)
	}
	return buf.Bytes(), nil
}

func fitWithinMaxEdge(w, h, maxEdge int) (int, int) {
	if w <= maxEdge && h <= maxEdge {
		return w, h
	}
	if w >= h {
		nh := (h * maxEdge) / w
		if nh < 1 {
			nh = 1
		}
		return maxEdge, nh
	}
	nw := (w * maxEdge) / h
	if nw < 1 {
		nw = 1
	}
	return nw, maxEdge
}
