package tg

import (
	"context"
	"io"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
)

// uploadFromReaderSafe uploads r via MTProto with 4 threads and 512 KB parts.
// If r implements io.ReadSeeker, FLOOD_WAIT retries rewind r to its initial offset.
// Non-seekable readers are attempted strictly once to prevent silent corruption/truncation.
func uploadFromReaderSafe(ctx context.Context, client *telegram.Client, fileName string, r io.Reader) (tg.InputFileClass, error) {
	if rs, ok := r.(io.ReadSeeker); ok {
		startPos, err := rs.Seek(0, io.SeekCurrent)
		if err != nil {
			return nil, err
		}
		var inputFile tg.InputFileClass
		attempt := 0
		uErr := withFloodWaitRetry(ctx, func() error {
			if attempt > 0 {
				if _, sErr := rs.Seek(startPos, io.SeekStart); sErr != nil {
					return sErr
				}
			}
			attempt++
			var e error
			inputFile, e = uploader.NewUploader(client.API()).
				WithThreads(4).
				WithPartSize(512 * 1024).
				FromReader(ctx, fileName, r)
			return e
		})
		return inputFile, uErr
	}
	return uploader.NewUploader(client.API()).
		WithThreads(4).
		WithPartSize(512 * 1024).
		FromReader(ctx, fileName, r)
}
