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

func (b *GotdBlobStore) runWithUserClient(ctx context.Context, fn func(context.Context, *telegram.Client) error) error {
	if b.userClient != nil {
		return b.userClient.Run(ctx, fn)
	}
	apiID, apiHash, err := b.sessionCreds()
	if err != nil {
		return err
	}
	c := b.newClient(apiID, apiHash)
	return c.Run(ctx, func(runCtx context.Context) error { return fn(runCtx, c) })
}

// runWithUploadReader prevents bot->user fallback on non-seekable streams.
// Seekable readers rewind to their initial offset before falling back.
func (b *GotdBlobStore) runWithUploadReader(ctx context.Context, r io.Reader, fn func(context.Context, *telegram.Client) error) error {
	rs, ok := r.(io.ReadSeeker)
	if !ok {
		return b.runWithUserClient(ctx, fn)
	}
	startPos, err := rs.Seek(0, io.SeekCurrent)
	if err != nil {
		return b.runWithUserClient(ctx, fn)
	}
	if b.pool != nil {
		if w, rel, pErr := b.pool.PickWorker(); pErr == nil {
			defer rel()
			if w.IsBot && w.Client != nil {
				bErr := w.Client.Run(ctx, fn)
				if bErr == nil {
					return nil
				}
				if b.pool.limiter != nil {
					b.pool.limiter.ReportFloodWait(w.ID, bErr)
				}
				if _, sErr := rs.Seek(startPos, io.SeekStart); sErr != nil {
					return sErr
				}
			}
		}
	}
	return b.runWithUserClient(ctx, fn)
}
