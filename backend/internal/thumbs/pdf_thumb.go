package thumbs

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// ExtractPdfThumbPdftoppm renders page 1 of a local PDF into a 560px thumbnail using pdftoppm.
// If pdftoppm is unavailable or times out (5s limit), it returns (nil, nil) so uploads never block.
func ExtractPdfThumbPdftoppm(ctx context.Context, inputPath string) ([]byte, error) {
	if inputPath == "" {
		return nil, nil
	}
	bin, err := exec.LookPath("pdftoppm")
	if err != nil {
		return nil, nil
	}
	tmpDir, err := os.MkdirTemp("", "ad-pdfthumb-*")
	if err != nil {
		return nil, nil
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	prefix := filepath.Join(tmpDir, "page")
	tCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(tCtx, bin, "-f", "1", "-l", "1", "-scale-to", "560", "-png", "-singlefile", "--", inputPath, prefix)
	cmd.WaitDelay = 500 * time.Millisecond
	if err := cmd.Run(); err != nil {
		if tCtx.Err() != nil {
			return nil, tCtx.Err()
		}
		return nil, nil
	}
	pngPath := prefix + ".png"
	fi, sErr := os.Stat(pngPath)
	if sErr != nil || fi.Size() <= 0 || fi.Size() > maxThumbSubprocessOutput {
		return nil, nil
	}
	raw, err := os.ReadFile(pngPath)
	if err != nil || len(raw) == 0 {
		return nil, nil
	}
	if enc, gErr := GenerateThumbnailRAM(bytes.NewReader(raw)); gErr == nil && len(enc) > 0 {
		return enc, nil
	}
	return raw, nil
}

// ExtractPdfThumbPdftoppmRAM renders page 1 of a PDF strictly in RAM via stdin/stdout pipes.
// Zero temporary files are created on disk, preserving Zero-Knowledge Vault guarantees.
func ExtractPdfThumbPdftoppmRAM(ctx context.Context, pdfBytes []byte) ([]byte, error) {
	if len(pdfBytes) == 0 {
		return nil, nil
	}
	bin, err := exec.LookPath("pdftoppm")
	if err != nil {
		return nil, nil
	}
	tCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(tCtx, bin, "-f", "1", "-l", "1", "-scale-to", "560", "-png", "-singlefile", "-")
	cmd.WaitDelay = 500 * time.Millisecond
	cmd.Stdin = bytes.NewReader(pdfBytes)
	stdout, pErr := cmd.StdoutPipe()
	if pErr != nil {
		return nil, nil
	}
	if sErr := cmd.Start(); sErr != nil {
		return nil, nil
	}
	raw, rErr := io.ReadAll(io.LimitReader(stdout, maxThumbSubprocessOutput+1))
	if int64(len(raw)) > maxThumbSubprocessOutput {
		clear(raw)
		_ = stdout.Close()
		cancel()
		_ = cmd.Wait()
		return nil, nil
	}
	wErr := cmd.Wait()
	if tCtx.Err() != nil {
		clear(raw)
		return nil, tCtx.Err()
	}
	if rErr != nil || wErr != nil || len(raw) == 0 {
		clear(raw)
		return nil, nil
	}
	defer clear(raw)
	if enc, gErr := GenerateThumbnailRAM(bytes.NewReader(raw)); gErr == nil && len(enc) > 0 {
		return enc, nil
	}
	out := append([]byte(nil), raw...)
	return out, nil
}
