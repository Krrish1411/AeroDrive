package thumbs

import (
	"bytes"
	"context"
	"os/exec"
	"time"
)

// ExtractVideoThumbFFmpeg extracts a single 560px JPEG preview frame using ffmpeg.
// Tries 1s, 0s, and unseeked frame 1 so rotated/HEVC Snapchat MP4s still succeed (6s limit).
func ExtractVideoThumbFFmpeg(ctx context.Context, inputPath string) ([]byte, error) {
	if inputPath == "" {
		return nil, nil
	}
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, nil
	}
	tCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	runAt := func(seek string) []byte {
		args := []string{"-nostdin", "-loglevel", "error"}
		if seek != "" {
			args = append(args, "-ss", seek)
		}
		args = append(args, "-i", inputPath, "-an", "-sn", "-frames:v", "1", "-vf", "scale=560:-2", "-f", "image2pipe", "-vcodec", "mjpeg", "-q:v", "5", "pipe:1")
		cmd := exec.CommandContext(tCtx, bin, args...)
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err != nil || out.Len() == 0 {
			return nil
		}
		return out.Bytes()
	}
	for _, seek := range []string{"00:00:01", "00:00:00", ""} {
		if b := runAt(seek); len(b) > 0 {
			return b, nil
		}
	}
	return nil, nil
}
