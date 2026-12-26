package thumbs

import (
	"bytes"
	"context"
	"os/exec"
	"time"
)

// ExtractVideoThumbFFmpeg extracts a single 560px JPEG/WebP preview frame at 1s using ffmpeg.
// If ffmpeg is unavailable or times out (3s limit), it returns (nil, nil) so uploads never block.
func ExtractVideoThumbFFmpeg(ctx context.Context, inputPath string) ([]byte, error) {
	if inputPath == "" {
		return nil, nil
	}
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, nil
	}
	tCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	cmd := exec.CommandContext(tCtx, bin,
		"-nostdin",
		"-loglevel", "error",
		"-ss", "00:00:01",
		"-i", inputPath,
		"-frames:v", "1",
		"-vf", "scale=560:-2",
		"-f", "image2pipe",
		"-vcodec", "mjpeg",
		"-q:v", "5",
		"pipe:1",
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil || out.Len() == 0 {
		return nil, nil
	}
	return out.Bytes(), nil
}
