package pcsync

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"sync"
	"time"
)

const maxFFmpegThumbStdoutBytes = 8 << 20

// FFmpegThumbProbe lazily checks for a system ffmpeg binary once at startup.
// Never bundles ffmpeg binaries and extracts single video frames strictly via stdout pipe.
type FFmpegThumbProbe struct {
	once sync.Once
	path string
}

// NewFFmpegThumbProbe creates a lazy system ffmpeg probe.
func NewFFmpegThumbProbe() *FFmpegThumbProbe {
	return &FFmpegThumbProbe{}
}

// Available reports whether a system ffmpeg binary was found on PATH.
func (p *FFmpegThumbProbe) Available() bool {
	p.once.Do(func() {
		found, err := exec.LookPath("ffmpeg")
		if err == nil {
			p.path = found
		}
	})
	return p.path != ""
}

// ExtractVideoThumbWebP extracts a 320px WebP frame at 00:00:02 directly to RAM via stdout pipe.
// Returns (nil, nil) gracefully when ffmpeg is unavailable.
func (p *FFmpegThumbProbe) ExtractVideoThumbWebP(ctx context.Context, filePath string) ([]byte, error) {
	if !p.Available() {
		return nil, nil
	}

	tCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(
		tCtx,
		p.path,
		"-v", "error",
		"-ss", "2",
		"-i", filePath,
		"-vframes", "1",
		"-vf", "scale=320:-1",
		"-f", "image2pipe",
		"-vcodec", "libwebp",
		"pipe:1",
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil
	}
	if err := cmd.Start(); err != nil {
		return nil, nil
	}
	data, rErr := io.ReadAll(io.LimitReader(stdout, maxFFmpegThumbStdoutBytes))
	wErr := cmd.Wait()
	if rErr != nil || wErr != nil || len(data) == 0 {
		clear(data)
		return nil, nil
	}
	_ = bytes.Buffer{}
	return data, nil
}
