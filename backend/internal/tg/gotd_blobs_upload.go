package tg

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
)

func isDeterministicNonBotErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	u := strings.ToUpper(err.Error())
	for _, tok := range []string{
		"FILE_TOO_LARGE",
		"TOPIC_DELETED",
		"TOPIC_CLOSED",
		"MESSAGE_ID_INVALID",
		"MEDIA_EMPTY",
		"DOCUMENT_INVALID",
		"FILE_ID_INVALID",
		"FILE_PARTS_INVALID",
		"INPUT_USER_DEACTIVATED",
	} {
		if strings.Contains(u, tok) {
			return true
		}
	}
	return false
}

func isPermanentBotErr(err error) bool {
	if err == nil {
		return false
	}
	u := strings.ToUpper(err.Error())
	for _, tok := range []string{
		"AUTH_KEY_UNREGISTERED",
		"BOT_METHOD_INVALID",
		"CHAT_ADMIN_REQUIRED",
		"CHANNEL_PRIVATE",
		"TOKEN_INVALID",
		"TOKEN_REVOKED",
		"ACCESS_TOKEN_EXPIRED",
		"USER_DEACTIVATED_BAN",
		"CHAT_WRITE_FORBIDDEN",
		"CHANNEL_INVALID",
	} {
		if strings.Contains(u, tok) {
			return true
		}
	}
	return false
}

const maxSpoolRetryBytes = 8 << 20 // 8 MiB RAM spool for non-seekable FLOOD_WAIT retries

// uploadFromReaderSafe uploads r via MTProto with 4 threads and 512 KB parts.
// If r implements io.ReadSeeker, FLOOD_WAIT retries rewind r to its initial offset.
// Small non-seekable readers (<= 8 MiB) spool in RAM; larger ones spool to a 0600 temp file
// so they also get FLOOD_WAIT retry and BotPool failover.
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
	// Require explicit free space headroom before spooling a large non-seekable upload to /tmp.
	const minSpoolFreeBytes int64 = 128 << 20
	if free, ok := tempDirFreeBytes(os.TempDir()); ok && free < minSpoolFreeBytes {
		mr := io.MultiReader(bytes.NewReader(buf), r)
		defer clear(buf)
		return uploader.NewUploader(client.API()).
			WithThreads(4).
			WithPartSize(512 * 1024).
			FromReader(ctx, fileName, mr)
	}
	tf, fErr := os.CreateTemp("", "ad-upload-retry-*.bin")
	if fErr != nil {
		mr := io.MultiReader(bytes.NewReader(buf), r)
		defer clear(buf)
		return uploader.NewUploader(client.API()).
			WithThreads(4).
			WithPartSize(512 * 1024).
			FromReader(ctx, fileName, mr)
	}
	tmpPath := tf.Name()
	_ = os.Chmod(tmpPath, 0o600)
	defer func() { _ = tf.Close(); _ = os.Remove(tmpPath) }()
	if _, wErr := tf.Write(buf); wErr != nil {
		clear(buf)
		return nil, wErr
	}
	clear(buf)
	if _, wErr := io.Copy(tf, r); wErr != nil {
		return nil, wErr
	}
	if _, sErr := tf.Seek(0, io.SeekStart); sErr != nil {
		return nil, sErr
	}
	return uploadFromReaderSafe(ctx, client, fileName, tf)
}

func (b *GotdBlobStore) runWithClient(ctx context.Context, fn func(context.Context, *telegram.Client) error) error {
	if b.pool != nil {
		tried := make(map[string]bool)
		for attempt := 0; attempt < MaxBotWorkers; attempt++ {
			w, rel, err := b.pool.PickWorker()
			if err != nil || !w.IsBot || w.Client == nil || tried[w.ID] {
				if err == nil {
					rel()
				}
				break
			}
			tried[w.ID] = true
			bErr := func() error {
				defer rel()
				return w.Client.Run(WithWorkerScope(ctx, w.ID), fn)
			}()
			if bErr == nil {
				return nil
			}
			if ctx.Err() != nil || isDeterministicNonBotErr(bErr) {
				return bErr
			}
			if isPermanentBotErr(bErr) {
				b.pool.MarkDegraded(w.ID, true)
				continue
			}
			if b.pool.limiter != nil {
				b.pool.limiter.ReportFloodWait(w.ID, bErr)
			}
			continue
		}
	}
	return b.runWithUserClient(ctx, fn)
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

// runWithUploadReader tries all healthy bot workers before falling back to UserClient.
// Seekable readers rewind to their initial offset between attempts.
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
		tried := make(map[string]bool)
		for attempt := 0; attempt < MaxBotWorkers; attempt++ {
			w, rel, pErr := b.pool.PickWorker()
			if pErr != nil || !w.IsBot || w.Client == nil || tried[w.ID] {
				if pErr == nil {
					rel()
				}
				break
			}
			tried[w.ID] = true
			bErr := func() error {
				defer rel()
				return w.Client.Run(WithWorkerScope(ctx, w.ID), fn)
			}()
			if bErr == nil {
				return nil
			}
			if ctx.Err() != nil || isDeterministicNonBotErr(bErr) {
				return bErr
			}
			if _, sErr := rs.Seek(startPos, io.SeekStart); sErr != nil {
				return sErr
			}
			if isPermanentBotErr(bErr) {
				b.pool.MarkDegraded(w.ID, true)
				continue
			}
			if b.pool.limiter != nil {
				b.pool.limiter.ReportFloodWait(w.ID, bErr)
			}
			continue
		}
	}
	return b.runWithUserClient(ctx, fn)
}
