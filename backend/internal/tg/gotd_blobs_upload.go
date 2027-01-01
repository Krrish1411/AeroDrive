package tg

import (
	"bytes"
	"context"
	"io"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
)

const maxSpoolRetryBytes = 8 << 20 // 8 MiB RAM spool for non-seekable FLOOD_WAIT retries

// uploadFromReaderSafe uploads r via MTProto with 4 threads and 512 KB parts.
// If r implements io.ReadSeeker, FLOOD_WAIT retries rewind r to its initial offset.
// Small non-seekable readers (<= 8 MiB) are spooled in RAM so they also get FLOOD_WAIT retry.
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
	buf, err := io.ReadAll(io.LimitReader(r, maxSpoolRetryBytes+1))
	if err != nil {
		clear(buf)
		return nil, err
	}
	if len(buf) <= maxSpoolRetryBytes {
		defer clear(buf)
		return uploadFromReaderSafe(ctx, client, fileName, bytes.NewReader(buf))
	}
	mr := io.MultiReader(bytes.NewReader(buf), r)
	defer clear(buf)
	return uploader.NewUploader(client.API()).
		WithThreads(4).
		WithPartSize(512 * 1024).
		FromReader(ctx, fileName, mr)
}

func (b *GotdBlobStore) runWithUserClient(ctx context.Context, fn func(context.Context, *telegram.Client) error) error {
	scopedCtx := WithWorkerScope(ctx, "user")
	if b.userClient != nil {
		return b.userClient.Run(scopedCtx, fn)
	}
	apiID, apiHash, err := b.sessionCreds()
	if err != nil {
		return err
	}
	c := b.newClient(apiID, apiHash)
	return c.Run(scopedCtx, func(runCtx context.Context) error { return fn(WithWorkerScope(runCtx, "user"), c) })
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
				bErr := w.Client.Run(WithWorkerScope(ctx, w.ID), fn)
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
