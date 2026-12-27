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

	runAt := func(seek string) []byte {
		args := []string{"-nostdin", "-loglevel", "error"}
		if seek != "" {
			args = append(args, "-ss", seek)
		}
		args = append(args, "-i", inputPath, "-frames:v", "1", "-vf", "scale=560:-2", "-f", "image2pipe", "-vcodec", "mjpeg", "-q:v", "5", "pipe:1")
		cmd := exec.CommandContext(tCtx, bin, args...)
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err != nil || out.Len() == 0 {
			return nil
		}
		return out.Bytes()
	}
	if b := runAt("00:00:01"); len(b) > 0 {
		return b, nil
	}
	return runAt(""), nil
}
