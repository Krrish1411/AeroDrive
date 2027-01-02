package api

import (
	"context"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
)

func startOptionalVideoThumbTemp(drive, fileName string, existingThumb []byte, hintTotal int64, src io.Reader) (io.Reader, *cappedTempWriter, string) {
	if drive != "normal" || inferCategory(fileName) != "video" || len(existingThumb) > 0 || hintTotal <= 0 || hintTotal > maxFfmpegThumbSrcBytes {
		return src, nil, ""
	}
	tf, err := os.CreateTemp("", "aerodrive-vthumb-*"+filepath.Ext(fileName))
	if err != nil {
		return src, nil, ""
	}
	tmpPath := tf.Name()
	_ = os.Chmod(tmpPath, 0o600)
	tw := &cappedTempWriter{f: tf, limit: maxFfmpegThumbSrcBytes}
	return io.TeeReader(src, tw), tw, tmpPath
}

func cleanupOptionalVideoThumbTemp(tw *cappedTempWriter, tmpPath string) {
	if tw != nil && tw.f != nil {
		_ = tw.f.Close()
		tw.f = nil
	}
	if tmpPath != "" {
		_ = os.Remove(tmpPath)
	}
}

func finishOptionalVideoThumb(ctx context.Context, tw *cappedTempWriter, tmpPath string, existing []byte) []byte {
	if tw == nil {
		return existing
	}
	if tw.f != nil {
		_ = tw.f.Close()
		tw.f = nil
	}
	if !tw.overflow && tw.written > 0 && len(existing) == 0 && tmpPath != "" {
		if fb, fErr := thumbs.ExtractVideoThumbFFmpeg(ctx, tmpPath); fErr == nil && len(fb) > 0 {
			return fb
		}
	}
	return existing
}

type countingReader struct {
	r          io.Reader
	n          int64
	startAt    time.Time
	lastEmit   time.Time
	lastBytes  int64
	waitPaused func() error
	onTick     func(bytesDone int64, speedBps int64)
}

func (c *countingReader) Read(p []byte) (int, error) {
	if c.waitPaused != nil {
		if err := c.waitPaused(); err != nil {
			return 0, err
		}
	}
	n, err := c.r.Read(p)
	if n > 0 {
		c.n += int64(n)
		now := time.Now()
		if c.startAt.IsZero() {
			c.startAt = now
			c.lastEmit = now
		}
		if c.onTick != nil && now.Sub(c.lastEmit) >= 250*time.Millisecond {
			dt := now.Sub(c.lastEmit).Seconds()
			var bps int64
			if dt > 0 {
				bps = int64(float64(c.n-c.lastBytes) / dt)
			}
			if bps <= 0 {
				if totalDt := now.Sub(c.startAt).Seconds(); totalDt > 0 {
					bps = int64(float64(c.n) / totalDt)
				}
			}
			c.lastEmit = now
			c.lastBytes = c.n
			c.onTick(c.n, bps)
		}
	}
	return n, err
}

func inferMimeType(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".mov":
		return "video/quicktime"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg":
		return "audio/ogg"
	case ".flac":
		return "audio/flac"
	case ".pdf":
		return "application/pdf"
	case ".txt", ".md", ".csv":
		return "text/plain; charset=utf-8"
	case ".zip":
		return "application/zip"
	}
	if detected := mime.TypeByExtension(ext); detected != "" {
		return detected
	}
	return "application/octet-stream"
}

func inferCategory(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".heic":
		return "photo"
	case ".mp4", ".mkv", ".mov", ".webm", ".avi":
		return "video"
	case ".pdf", ".doc", ".docx", ".txt", ".md", ".csv":
		return "doc"
	case ".zip", ".7z", ".rar", ".tar", ".gz":
		return "archive"
	case ".mp3", ".flac", ".aac", ".wav", ".ogg":
		return "audio"
	default:
		return "other"
	}
}
