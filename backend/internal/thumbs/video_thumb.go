package thumbs

import (
	"context"
	"io"
	"os/exec"
	"time"
)

const maxThumbSubprocessOutput = 8 << 20 // 8 MiB stdout safety cap

// ExtractVideoThumbFFmpeg extracts a single 560px JPEG preview frame using ffmpeg.
// Tries 1s, 0s, and unseeked frame 1 with a dedicated 4s timeout per attempt.
func ExtractVideoThumbFFmpeg(ctx context.Context, inputPath string) ([]byte, error) {
	if inputPath == "" {
		return nil, nil
	}
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, nil
	}

	runAt := func(seek string) []byte {
		tCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		args := []string{"-nostdin", "-loglevel", "error"}
		if seek != "" {
			args = append(args, "-ss", seek)
		}
		args = append(args, "-i", inputPath, "-an", "-sn", "-frames:v", "1", "-vf", "scale=560:-2", "-f", "image2pipe", "-vcodec", "mjpeg", "-q:v", "5", "pipe:1")
		cmd := exec.CommandContext(tCtx, bin, args...)
		stdout, pErr := cmd.StdoutPipe()
		if pErr != nil {
			return nil
		}
		if sErr := cmd.Start(); sErr != nil {
			return nil
		}
		out, rErr := io.ReadAll(io.LimitReader(stdout, maxThumbSubprocessOutput))
		wErr := cmd.Wait()
		if rErr != nil || wErr != nil || len(out) == 0 {
			clear(out)
			return nil
		}
		return out
	}
	for _, seek := range []string{"00:00:01", "00:00:00", ""} {
		if b := runAt(seek); len(b) > 0 {
			return b, nil
		}
	}
	return nil, nil
}
