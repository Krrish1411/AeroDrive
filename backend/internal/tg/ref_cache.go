package tg

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	gotdtg "github.com/gotd/td/tg"
	"golang.org/x/sync/singleflight"
)

// DefaultRefCacheTTL is the lifetime of a cached session-scoped file reference.
const (
	DefaultRefCacheTTL     = 20 * time.Minute
	defaultRefCacheMaxSize = 4096
)

type refKey struct {
	workerID  string
	messageID int
}

type cachedRef struct {
	location  gotdtg.InputDocumentFileLocation
	expiresAt time.Time
}

// RefResolver resolves a session-scoped InputDocumentFileLocation from (channelID, messageID).
type RefResolver interface {
	ResolveDocumentLocation(ctx context.Context, workerID string, channelID int64, messageID int) (gotdtg.InputDocumentFileLocation, error)
}

// ChunkFetcher fetches a byte slice from Telegram using a resolved InputDocumentFileLocation.
type ChunkFetcher interface {
	FetchChunk(ctx context.Context, workerID string, loc gotdtg.InputDocumentFileLocation, offset int64, limit int) ([]byte, error)
}

// WorkerRefCache maintains strictly per-worker MTProto file references in RAM with singleflight coalescing.
// access_hash and file_reference are NEVER persisted in SQLite or shared across workers.
type WorkerRefCache struct {
	mu         sync.RWMutex
	entries    map[refKey]cachedRef
	group      singleflight.Group
	ttl        time.Duration
	maxEntries int
	resolver   RefResolver
}

// NewWorkerRefCache creates a WorkerRefCache with the given TTL (default 20m).
func NewWorkerRefCache(ttl time.Duration, resolver RefResolver) *WorkerRefCache {
	if ttl <= 0 {
		ttl = DefaultRefCacheTTL
	}
	return &WorkerRefCache{
		entries:    make(map[refKey]cachedRef),
		ttl:        ttl,
		maxEntries: defaultRefCacheMaxSize,
		resolver:   resolver,
	}
}

// GetLocation returns a cached session-scoped InputDocumentFileLocation, coalescing concurrent misses via singleflight.
func (c *WorkerRefCache) GetLocation(ctx context.Context, workerID string, channelID int64, messageID int) (gotdtg.InputDocumentFileLocation, error) {
	key := refKey{workerID: workerID, messageID: messageID}
	now := time.Now()

	c.mu.RLock()
	entry, ok := c.entries[key]
	c.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		return cloneLocation(entry.location), nil
	}

	if c.resolver == nil {
		return gotdtg.InputDocumentFileLocation{}, fmt.Errorf("tg.refCache.get: resolver not configured")
	}

	sfKey := fmt.Sprintf("%s:%d", workerID, messageID)
	val, err, _ := c.group.Do(sfKey, func() (any, error) {
		loc, err := c.resolver.ResolveDocumentLocation(ctx, workerID, channelID, messageID)
		if err != nil {
			return nil, fmt.Errorf("tg.refCache.resolve %s msg=%d: %w", workerID, messageID, err)
		}
		c.mu.Lock()
		nowInsert := time.Now()
		if len(c.entries) >= c.maxEntries {
			for k, e := range c.entries {
				if !nowInsert.Before(e.expiresAt) {
					delete(c.entries, k)
				}
			}
			if len(c.entries) >= c.maxEntries {
				var oldestKey refKey
				var oldestExp time.Time
				first := true
				for k, e := range c.entries {
					if first || e.expiresAt.Before(oldestExp) {
						oldestKey = k
						oldestExp = e.expiresAt
						first = false
					}
				}
				if !first {
					delete(c.entries, oldestKey)
				}
			}
		}
		c.entries[key] = cachedRef{
			location:  cloneLocation(loc),
			expiresAt: nowInsert.Add(c.ttl),
		}
		c.mu.Unlock()
		return cloneLocation(loc), nil
	})
	if err != nil {
		return gotdtg.InputDocumentFileLocation{}, err
	}
	return cloneLocation(val.(gotdtg.InputDocumentFileLocation)), nil
}

// Invalidate removes the cached reference for (workerID, messageID).
func (c *WorkerRefCache) Invalidate(workerID string, messageID int) {
	c.mu.Lock()
	delete(c.entries, refKey{workerID: workerID, messageID: messageID})
	c.mu.Unlock()
}

// FetchChunkWithRetry fetches a chunk and automatically recovers ONCE on FILE_REFERENCE_EXPIRED / INVALID.
func (c *WorkerRefCache) FetchChunkWithRetry(
	ctx context.Context,
	fetcher ChunkFetcher,
	workerID string,
	channelID int64,
	messageID int,
	offset int64,
	limit int,
) ([]byte, error) {
	loc, err := c.GetLocation(ctx, workerID, channelID, messageID)
	if err != nil {
		return nil, err
	}

	data, err := fetcher.FetchChunk(ctx, workerID, loc, offset, limit)
	if err == nil {
		return data, nil
	}
	if !isFileReferenceError(err) {
		return nil, fmt.Errorf("tg.refCache.fetch: %w", err)
	}

	// Self-heal once: invalidate stale reference, re-resolve for this exact worker, retry.
	c.Invalidate(workerID, messageID)
	refreshed, rErr := c.GetLocation(ctx, workerID, channelID, messageID)
	if rErr != nil {
		return nil, fmt.Errorf("tg.refCache.refresh: %w", rErr)
	}
	data, err = fetcher.FetchChunk(ctx, workerID, refreshed, offset, limit)
	if err != nil {
		return nil, fmt.Errorf("tg.refCache.fetchRetry: %w", err)
	}
	return data, nil
}

func isFileReferenceError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToUpper(err.Error())
	return strings.Contains(msg, "FILE_REFERENCE_EXPIRED") ||
		strings.Contains(msg, "FILE_REFERENCE_INVALID")
}

func cloneLocation(loc gotdtg.InputDocumentFileLocation) gotdtg.InputDocumentFileLocation {
	if len(loc.FileReference) > 0 {
		ref := make([]byte, len(loc.FileReference))
		copy(ref, loc.FileReference)
		loc.FileReference = ref
	}
	return loc
}
