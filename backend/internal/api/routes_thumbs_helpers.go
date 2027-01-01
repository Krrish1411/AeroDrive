package api

import (
	"context"
	"net/http"
	"os/exec"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
)

type thumbCall struct {
	done    chan struct{}
	data    []byte
	err     error
	waiters int
}

type cachedPack struct {
	data      []byte
	expiresAt time.Time
	lastUsed  time.Time
}

const (
	packCacheTTL       = 45 * time.Second
	maxPackCacheLen    = 4
	maxThumbPackRead   = int64(1024 * 1024)
	maxAllowedPackRead = int64(16 << 20)
	thumbFetchTimeout  = 18 * time.Second
	thumbQueueTimeout  = 25 * time.Second
	thumbNegTTL        = 2 * time.Minute
)

func maxThumbFallbackSourceSize() int64 {
	return 25 * 1024 * 1024
}

var (
	thumbFlightMu    sync.Mutex
	thumbFlights     = make(map[string]*thumbCall)
	thumbNegCache    = make(map[string]time.Time)
	thumbFetchSem    = make(chan struct{}, 2)
	mediaFallbackSem = make(chan struct{}, 1)
	packCacheMu      sync.Mutex
	packCache     = make(map[string]cachedPack)
	packFlights   = make(map[string]*thumbCall)
)

func sniffThumbMIME(data []byte) string {
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xD8 {
		return "image/jpeg"
	}
	if len(data) >= 4 && data[0] == 0x89 && data[1] == 0x50 && data[2] == 0x4E && data[3] == 0x47 {
		return "image/png"
	}
	return "image/webp"
}

func writeThumbResponse(w http.ResponseWriter, drive string, data []byte) {
	w.Header().Set("Content-Type", sniffThumbMIME(data))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if drive == "vault" {
		w.Header().Set("Cache-Control", "no-store, private")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=86400")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func fetchNormalPackCached(ctx context.Context, fetcher engine.BlobRangeFetcher, blobID string, minEnd int64) ([]byte, error) {
	if minEnd > maxAllowedPackRead {
		return nil, context.Canceled
	}
	now := time.Now()
	packCacheMu.Lock()
	if cp, ok := packCache[blobID]; ok && now.Before(cp.expiresAt) && int64(len(cp.data)) >= minEnd {
		cp.lastUsed = now
		packCache[blobID] = cp
		packCacheMu.Unlock()
		return cp.data, nil
	}
	if existing, busy := packFlights[blobID]; busy {
		packCacheMu.Unlock()
		select {
		case <-existing.done:
			return existing.data, existing.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	call := &thumbCall{done: make(chan struct{})}
	packFlights[blobID] = call
	packCacheMu.Unlock()

	readLen := max(maxThumbPackRead, minEnd)
	if readLen > maxAllowedPackRead {
		readLen = maxAllowedPackRead
	}
	data, err := fetcher.FetchBlobRange(ctx, blobID, 0, readLen)
	if err == nil && len(data) > 0 {
		packCacheMu.Lock()
		if len(packCache) >= maxPackCacheLen {
			var oldestKey string
			var oldestTime time.Time
			for k, v := range packCache {
				if oldestKey == "" || v.lastUsed.Before(oldestTime) {
					oldestKey = k
					oldestTime = v.lastUsed
				}
			}
			if oldestKey != "" {
				delete(packCache, oldestKey)
			}
		}
		ts := time.Now()
		packCache[blobID] = cachedPack{data: data, expiresAt: ts.Add(packCacheTTL), lastUsed: ts}
		packCacheMu.Unlock()
	}

	call.data = data
	call.err = err
	close(call.done)
	packCacheMu.Lock()
	delete(packFlights, blobID)
	packCacheMu.Unlock()
	return data, err
}

// InvalidatePackCache removes a pruned or replaced normal thumbnail pack from the in-RAM cache.
func InvalidatePackCache(blobID string) {
	if blobID == "" {
		return
	}
	packCacheMu.Lock()
	delete(packCache, blobID)
	packCacheMu.Unlock()
}

func purgeIdlePackCache() {
	packCacheMu.Lock()
	clear(packCache)
	packCacheMu.Unlock()
}

var (
	ffmpegLookOnce  sync.Once
	ffmpegAvailable bool
	pdfLookOnce     sync.Once
	pdfAvailable    bool
)

func hasFFmpegBinary() bool {
	ffmpegLookOnce.Do(func() {
		_, err := exec.LookPath("ffmpeg")
		ffmpegAvailable = err == nil
	})
	return ffmpegAvailable
}

func hasPdftoppmBinary() bool {
	pdfLookOnce.Do(func() {
		_, err := exec.LookPath("pdftoppm")
		pdfAvailable = err == nil
	})
	return pdfAvailable
}

func ClearThumbNegCache() {
	thumbFlightMu.Lock()
	clear(thumbNegCache)
	thumbFlightMu.Unlock()
}

func normalThumbContentKey(drive, blake3Hash, blobID string) string {
	if drive != "normal" {
		return ""
	}
	if blake3Hash != "" {
		return "h_" + blake3Hash
	}
	if blobID != "" {
		return "b_" + blobID
	}
	return ""
}

func isValidImageMagic(b []byte) bool {
	if len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF {
		return true
	}
	if len(b) >= 4 && b[0] == 0x89 && b[1] == 0x50 && b[2] == 0x4E && b[3] == 0x47 {
		return true
	}
	if len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		return true
	}
	if len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a") {
		return true
	}
	return false
}
