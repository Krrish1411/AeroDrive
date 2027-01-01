package main

import (
	"context"
	"io"
	"os"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

const pcSyncPartSize = engine.DefaultZipVolumeMaxBytes

type pcSyncProgressReader struct {
	r        io.Reader
	mu       sync.Mutex
	done     int64
	lastEmit time.Time
	onTick   func(done int64)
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
// Files exceeding pcSyncPartSize are split into bounded sections to avoid Telegram single-file limits.
func uploadPCSyncFileWithProgress(
	ctx context.Context,
	blobStore *tg.GotdBlobStore,
	f *os.File,
	fileName, mimeType string,
	size int64,
	onTick func(done int64),
) (blobID string, chatID, topicID, msgID int64, err error) {
	upCtx := tg.WithUploadMeta(ctx, fileName, mimeType)
	if size <= pcSyncPartSize {
		pr := &pcSyncProgressReader{r: f, onTick: onTick}
		return blobStore.CommitVolume(upCtx, "individual", pr)
	}
	var offset int64
	for offset < size {
		ln := min(pcSyncPartSize, size-offset)
		sr := io.NewSectionReader(f, offset, ln)
		base := offset
		pr := &pcSyncProgressReader{r: sr, onTick: func(d int64) {
			if onTick != nil {
				onTick(base + d)
			}
		}}
		blobID, chatID, topicID, msgID, err = blobStore.CommitVolume(upCtx, "individual", pr)
		if err != nil {
			return "", 0, 0, 0, err
		}
		offset += ln
	}
	return blobID, chatID, topicID, msgID, nil
}
