package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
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
	decodeBudgetMu   sync.Mutex
	decodeInFlight   int64
	decodeBudgetWake = make(chan struct{})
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
	if need > limit {
		return nil, fmt.Errorf("thumbs.budget: need %d > limit %d: %w", need, limit, thumbs.ErrThumbTooLarge)
	}
	for {
		decodeBudgetMu.Lock()
		if decodeInFlight+need <= limit {
			decodeInFlight += need
			decodeBudgetMu.Unlock()
			return func() {
				decodeBudgetMu.Lock()
				decodeInFlight -= need
				if decodeInFlight < 0 {
					decodeInFlight = 0
				}
				close(decodeBudgetWake)
				decodeBudgetWake = make(chan struct{})
				decodeBudgetMu.Unlock()
			}, nil
		}
		wake := decodeBudgetWake
		decodeBudgetMu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-wake:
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
	if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "image/webp"
	}
	if len(data) >= 6 && (string(data[0:6]) == "GIF87a" || string(data[0:6]) == "GIF89a") {
		return "image/gif"
	}
	return "application/octet-stream"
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
	return fetchNormalPackCachedAttempt(ctx, fetcher, blobID, minEnd, true, maxCacheBytes...)
}

func fetchNormalPackCachedAttempt(ctx context.Context, fetcher engine.BlobRangeFetcher, blobID string, minEnd int64, allowRetry bool, maxCacheBytes ...int64) (data []byte, err error) {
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
			if existing.err == nil && int64(len(existing.data)) < minEnd {
				if !allowRetry {
					return nil, errors.New("thumb pack shorter than requested range")
				}
				return fetchNormalPackCachedAttempt(ctx, fetcher, blobID, minEnd, false, limitBytes)
			}
			return existing.data, existing.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	call := &thumbCall{done: make(chan struct{})}
	packFlights[blobID] = call
	packCacheMu.Unlock()

	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("thumb pack fetch panic: %v", rec)
			data = nil
		}
		call.data = data
		call.err = err
		packCacheMu.Lock()
		delete(packFlights, blobID)
		packCacheMu.Unlock()
		close(call.done)
	}()

	readLen := max(maxThumbPackRead, minEnd)
	if readLen > maxAllowedPackRead {
		readLen = maxAllowedPackRead
	}
	// Detach from leader's cancellation so waiters aren't aborted when the first caller scrolls away.
	fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), thumbFetchTimeout)
	data, err = fetcher.FetchBlobRange(fetchCtx, blobID, 0, readLen)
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
	if !allowRetry && err == nil && int64(len(data)) < minEnd {
		return nil, errors.New("thumb pack shorter than requested range")
	}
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
