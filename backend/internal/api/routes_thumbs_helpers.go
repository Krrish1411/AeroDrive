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
	packCacheTTL         = 45 * time.Second
	maxPackCacheLen      = 4
	maxPackCacheDesktop  = int64(24 << 20)
	maxPackCacheLowRAM   = int64(8 << 20)
	maxThumbNegEntries   = 2000
	maxThumbPackRead     = int64(1024 * 1024)
	maxAllowedPackRead   = int64(16 << 20)
	thumbFetchTimeout    = 18 * time.Second
	thumbQueueTimeout    = 25 * time.Second
	thumbNegTTL          = 2 * time.Minute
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
	packCacheMu    sync.Mutex
	packCache      = make(map[string]cachedPack)
	packCacheBytes int64
	packFlights    = make(map[string]*thumbCall)
	decodeBudgetMu sync.Mutex
	decodeInFlight int64
)

func (s *Server) packCacheLimitBytes() int64 {
	s.cfgMu.RLock()
	low := s.cfg.RAMCapMB > 0 && s.cfg.RAMCapMB <= 128
	s.cfgMu.RUnlock()
	if low {
		return maxPackCacheLowRAM
	}
	return maxPackCacheDesktop
}

func (s *Server) acquireThumbDecodeBudget(ctx context.Context, need int64) (func(), error) {
	s.cfgMu.RLock()
	capMB := s.cfg.RAMCapMB
	s.cfgMu.RUnlock()
	limit := int64(capMB) << 20
	if limit <= 0 {
		limit = 64 << 20
	}
	// Reserve half of configured RAM cap for decode buffers so multiple large decodes never OOM.
	limit /= 2
	for {
		decodeBudgetMu.Lock()
		if decodeInFlight == 0 || decodeInFlight+need <= limit {
			decodeInFlight += need
			decodeBudgetMu.Unlock()
			return func() {
				decodeBudgetMu.Lock()
				decodeInFlight -= need
				if decodeInFlight < 0 {
					decodeInFlight = 0
				}
				decodeBudgetMu.Unlock()
			}, nil
		}
		decodeBudgetMu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
	}
}

func recordThumbNeg(key string, ttl time.Duration) {
	now := time.Now()
	thumbFlightMu.Lock()
	defer thumbFlightMu.Unlock()
	if len(thumbNegCache) >= maxThumbNegEntries {
		for k, exp := range thumbNegCache {
			if !now.Before(exp) {
				delete(thumbNegCache, k)
			}
		}
		for len(thumbNegCache) >= maxThumbNegEntries {
			var oldestKey string
			var oldestExp time.Time
			for k, exp := range thumbNegCache {
				if oldestKey == "" || exp.Before(oldestExp) {
					oldestKey, oldestExp = k, exp
				}
			}
			if oldestKey == "" {
				break
			}
			delete(thumbNegCache, oldestKey)
		}
	}
	thumbNegCache[key] = now.Add(ttl)
}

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

func fetchNormalPackCached(ctx context.Context, fetcher engine.BlobRangeFetcher, blobID string, minEnd int64, maxCacheBytes ...int64) ([]byte, error) {
	if minEnd > maxAllowedPackRead {
		return nil, context.Canceled
	}
	limitBytes := maxPackCacheDesktop
	if len(maxCacheBytes) > 0 && maxCacheBytes[0] > 0 {
		limitBytes = maxCacheBytes[0]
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
	// Detach from leader's cancellation so waiters aren't aborted when the first caller scrolls away.
	fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), thumbFetchTimeout)
	data, err := fetcher.FetchBlobRange(fetchCtx, blobID, 0, readLen)
	cancel()
	if err == nil && len(data) > 0 && int64(len(data)) <= limitBytes {
		packCacheMu.Lock()
		for len(packCache) >= maxPackCacheLen || packCacheBytes+int64(len(data)) > limitBytes {
			var oldestKey string
			var oldestTime time.Time
			for k, v := range packCache {
				if oldestKey == "" || v.lastUsed.Before(oldestTime) {
					oldestKey = k
					oldestTime = v.lastUsed
				}
			}
			if oldestKey == "" {
				break
			}
			packCacheBytes -= int64(len(packCache[oldestKey].data))
			delete(packCache, oldestKey)
		}
		if prev, exists := packCache[blobID]; exists {
			packCacheBytes -= int64(len(prev.data))
		}
		ts := time.Now()
		packCache[blobID] = cachedPack{data: data, expiresAt: ts.Add(packCacheTTL), lastUsed: ts}
		packCacheBytes += int64(len(data))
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
	if prev, ok := packCache[blobID]; ok {
		packCacheBytes -= int64(len(prev.data))
		delete(packCache, blobID)
	}
	packCacheMu.Unlock()
}

func purgeAllPackCache() {
	packCacheMu.Lock()
	clear(packCache)
	packCacheBytes = 0
	packCacheMu.Unlock()
}

func purgeIdlePackCache() {
	purgeAllPackCache()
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
	if len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF { return true }
	if len(b) >= 4 && b[0] == 0x89 && b[1] == 0x50 && b[2] == 0x4E && b[3] == 0x47 { return true }
	if len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" { return true }
	return len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a")
}
