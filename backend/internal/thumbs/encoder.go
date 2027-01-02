package thumbs

import (
	"bytes"
	"encoding/binary"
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
	MaxThumbEdge         = 640
	MaxClientThumbBytes  = 140 * 1024 // 140 KB cap for client-supplied WebP
	MaxThumbSourceBytes  = 32 * 1024 * 1024
	MaxThumbSourceEdge   = 16384
	MaxThumbSourcePixels = 64_000_000
	TargetJPEGQuality    = 88
)

var (
	ErrInvalidThumbWebP = errors.New("ERR_INVALID_THUMB_WEBP")
	ErrThumbTooLarge    = errors.New("ERR_THUMB_TOO_LARGE")
)

// ValidateClientWebP checks WebP (RIFF....WEBP + valid chunk FourCC & size) or JPEG (FF D8 FF) magic bytes and the 140 KB size cap.
func ValidateClientWebP(data []byte) error {
	if len(data) == 0 || len(data) > MaxClientThumbBytes {
		return fmt.Errorf("thumbs.validateWebP: size %d: %w", len(data), ErrThumbTooLarge)
	}
	isWebP := false
	if len(data) >= 20 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		riffSize := uint64(binary.LittleEndian.Uint32(data[4:8]))
		fourCC := string(data[12:16])
		if riffSize >= 12 && riffSize+8 <= uint64(len(data)) && (fourCC == "VP8 " || fourCC == "VP8L" || fourCC == "VP8X") {
			isWebP = true
		}
	}
	isJPEG := len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF
	if !isWebP && !isJPEG {
		return fmt.Errorf("thumbs.validateWebP: bad header: %w", ErrInvalidThumbWebP)
	}
	return nil
}

// EstimateImageDecodeBytes inspects image header dimensions without decoding pixels
// and returns the estimated RGBA decode buffer size in bytes.
func EstimateImageDecodeBytes(raw []byte) (int64, image.Config, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return 0, image.Config{}, fmt.Errorf("thumbs.estimate: decode config: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, cfg, fmt.Errorf("thumbs.estimate: empty image dimensions: %w", ErrThumbTooLarge)
	}
	return int64(cfg.Width) * int64(cfg.Height) * 4, cfg, nil
}

// GenerateThumbnailRAM decodes JPEG/PNG/WebP purely in RAM, applies EXIF orientation,
// resizes max edge to MaxThumbEdge, and encodes compact JPEG bytes with zero temp files.
func GenerateThumbnailRAM(r io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxThumbSourceBytes+1))
	if err != nil {
		return nil, fmt.Errorf("thumbs.generate: read: %w", err)
	}
	defer func() { clear(raw) }()
	return GenerateThumbnailFromBytes(raw, MaxThumbSourcePixels)
}

// GenerateThumbnailFromBytes decodes directly from raw without re-buffering via io.ReadAll.
func GenerateThumbnailFromBytes(raw []byte, maxPixels int64) ([]byte, error) {
	if len(raw) > MaxThumbSourceBytes {
		return nil, fmt.Errorf("thumbs.generate: source exceeds 32 MB limit: %w", ErrThumbTooLarge)
	}
	if maxPixels <= 0 {
		maxPixels = MaxThumbSourcePixels
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("thumbs.generate: decode config: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxThumbSourceEdge || cfg.Height > MaxThumbSourceEdge || int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, fmt.Errorf("thumbs.generate: image dimensions %dx%d exceed safety cap: %w", cfg.Width, cfg.Height, ErrThumbTooLarge)
	}
	orient := readJPEGExifOrientation(raw)
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("thumbs.generate: decode: %w", err)
	}

	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("thumbs.generate: empty image dimensions")
	}

	// Downscale BEFORE EXIF rotation so 64 MP rotated photos never allocate a second full-res RGBA buffer.
	dstW, dstH := fitWithinMaxEdge(w, h, MaxThumbEdge)
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	defer clear(dst.Pix)
	draw.BiLinear.Scale(dst, dst.Bounds(), src, bounds, draw.Over, nil)
	src = nil

	var finalImg image.Image = dst
	if orient > 1 {
		finalImg = applyExifOrientation(dst, orient)
		if rot, ok := finalImg.(*image.RGBA); ok && rot != dst {
			defer clear(rot.Pix)
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, finalImg, &jpeg.Options{Quality: TargetJPEGQuality}); err != nil {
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
