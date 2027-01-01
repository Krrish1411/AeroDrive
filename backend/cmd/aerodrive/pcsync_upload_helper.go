package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

const pcSyncPartSize = engine.DefaultZipVolumeMaxBytes

// ErrFileExceedsSingleVolumeLimit prevents PC-Sync from uploading orphaned partial chunks
// for files larger than a single Telegram volume until multipart DB commit is wired.
var ErrFileExceedsSingleVolumeLimit = errors.New("ERR_FILE_EXCEEDS_SINGLE_VOLUME_LIMIT")

type pcSyncProgressReader struct {
	r        io.ReadSeeker
	mu       sync.Mutex
	done     int64
	lastEmit time.Time
	onTick   func(done int64)
}

func (p *pcSyncProgressReader) Seek(offset int64, whence int) (int64, error) {
	pos, err := p.r.Seek(offset, whence)
	if err == nil {
		p.mu.Lock()
		p.done = pos
		p.mu.Unlock()
	}
	return pos, err
}

func (p *pcSyncProgressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.mu.Lock()
		p.done += int64(n)
		now := time.Now()
		if p.onTick != nil && now.Sub(p.lastEmit) >= 250*time.Millisecond {
			p.lastEmit = now
			done := p.done
			p.mu.Unlock()
			p.onTick(done)
		} else {
			p.mu.Unlock()
		}
	}
	return n, err
}

// uploadPCSyncFileWithProgress uploads f via blobStore with 250ms throttled progress events.
// Files exceeding pcSyncPartSize fail closed before uploading so no partial chunks are orphaned.
func uploadPCSyncFileWithProgress(
	ctx context.Context,
	blobStore *tg.GotdBlobStore,
	f *os.File,
	fileName, mimeType string,
	size int64,
	onTick func(done int64),
) (blobID string, chatID, topicID, msgID int64, err error) {
	if size > pcSyncPartSize {
		return "", 0, 0, 0, fmt.Errorf("%w: %s (%d bytes > %d max single volume)", ErrFileExceedsSingleVolumeLimit, fileName, size, pcSyncPartSize)
	}
	upCtx := tg.WithUploadMeta(ctx, fileName, mimeType)
	pr := &pcSyncProgressReader{r: f, onTick: onTick}
	return blobStore.CommitVolume(upCtx, "individual", pr)
}
