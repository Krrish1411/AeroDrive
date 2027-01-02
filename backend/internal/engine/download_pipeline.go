package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
)

const progressFlushCheckpoint = 4 * 1024 * 1024 // 4 MB

// DownloadJob describes a direct-to-destination resumable download (zero .part temp copies).
type DownloadJob struct {
	ID           string
	DestPath     string
	TotalBytes   int64
	FlushedBytes int64
	Sensitive    bool
}

// ChunkDownloadFunc fetches up to length bytes starting at offset.
type ChunkDownloadFunc func(ctx context.Context, offset int64, length int) ([]byte, error)

// RunResumableDownload fetches chunks n..n+window in parallel through ReorderRing,
// writing sequentially straight to job.DestPath and tracking exact flushed_bytes for resume.
func RunResumableDownload(
	ctx context.Context,
	pool *RAMBudgetPool,
	window int,
	job DownloadJob,
	fetchChunk ChunkDownloadFunc,
	onFlushCheckpoint func(flushedBytes int64),
) (int64, error) {
	if window < 1 {
		window = 12
	}
	if job.FlushedBytes >= job.TotalBytes && job.TotalBytes > 0 {
		return job.FlushedBytes, nil
	}

	f, err := os.OpenFile(job.DestPath, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return job.FlushedBytes, fmt.Errorf("engine.download.open: %w", err)
	}
	defer func() { _ = f.Close() }()

	if job.FlushedBytes > 0 {
		if _, err := f.Seek(job.FlushedBytes, io.SeekStart); err != nil {
			return job.FlushedBytes, fmt.Errorf("engine.download.seek: %w", err)
		}
	}

	startOffset := job.FlushedBytes
	remaining := job.TotalBytes - startOffset
	totalChunks := (remaining + ChunkSize - 1) / ChunkSize
	ringWindow := window
	if capSlots := pool.Capacity(); capSlots > 0 && ringWindow > capSlots {
		ringWindow = capSlots
	}
	if ringWindow < 1 {
		ringWindow = 1
	}
	ring := NewReorderRing(pool, 0, ringWindow)

	dlCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		lastCheckpoint = job.FlushedBytes
		cpMu           sync.Mutex
		drainErr       error
		drainDone      = make(chan struct{})
	)

	go func() {
		defer close(drainDone)
		drainErr = ring.Drain(dlCtx, f, func(deltaFlushed int64) {
			total := startOffset + deltaFlushed
			cpMu.Lock()
			shouldEmit := total-lastCheckpoint >= progressFlushCheckpoint || total >= job.TotalBytes
			if shouldEmit {
				lastCheckpoint = total
			}
			cpMu.Unlock()
			if shouldEmit && onFlushCheckpoint != nil {
				onFlushCheckpoint(total)
			}
		})
	}()

	seqCh := make(chan int64, window)
	var (
		wg       sync.WaitGroup
		fetchErr error
		errOnce  sync.Once
	)

	workerCount := window
	if int64(workerCount) > totalChunks {
		workerCount = int(totalChunks)
	}
	if workerCount < 1 {
		workerCount = 1
	}

	for w := 0; w < workerCount; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for seq := range seqCh {
				if dlCtx.Err() != nil {
					return
				}
				off := startOffset + seq*ChunkSize
				wantLen := ChunkSize
				if off+int64(wantLen) > job.TotalBytes {
					wantLen = int(job.TotalBytes - off)
				}

				if err := ring.Reserve(dlCtx, seq); err != nil {
					if dlCtx.Err() == nil {
						errOnce.Do(func() { fetchErr = err; cancel() })
					}
					return
				}

				buf, err := pool.Acquire(dlCtx)
				if err != nil {
					errOnce.Do(func() { fetchErr = err; ring.Abort(err); cancel() })
					return
				}
				buf.Sensitive = job.Sensitive

				data, err := fetchChunk(dlCtx, off, wantLen)
				if err != nil {
					pool.Release(buf)
					errOnce.Do(func() { fetchErr = err; ring.Abort(err); cancel() })
					return
				}
				if len(data) != wantLen {
					if job.Sensitive {
						clear(data)
					}
					pool.Release(buf)
					shortErr := fmt.Errorf("engine.download: short read at offset %d (got %d, want %d): %w", off, len(data), wantLen, io.ErrUnexpectedEOF)
					errOnce.Do(func() { fetchErr = shortErr; ring.Abort(shortErr); cancel() })
					return
				}
				buf.N = copy(buf.Data[:wantLen], data)
				if job.Sensitive {
					clear(data)
				}

				if err := ring.Push(dlCtx, seq, buf); err != nil {
					errOnce.Do(func() { fetchErr = err; cancel() })
					return
				}
			}
		}()
	}

dispatch:
	for seq := int64(0); seq < totalChunks; seq++ {
		select {
		case <-dlCtx.Done():
			break dispatch
		case seqCh <- seq:
		}
	}
	close(seqCh)
	wg.Wait()
	ring.Close()
	<-drainDone

	finalFlushed := startOffset + ring.Flushed()
	if drainErr != nil {
		return finalFlushed, drainErr
	}
	if fetchErr != nil {
		return finalFlushed, fetchErr
	}
	return finalFlushed, nil
}
