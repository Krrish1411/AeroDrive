package engine

import (
	"container/list"
	"context"
	"sync"
	"time"
)

const (
	// DefaultStreamCacheBytes caps the in-RAM video/media stream chunk cache at 16 MB.
	DefaultStreamCacheBytes = int64(16 * 1024 * 1024)
	streamFetchTimeout      = 15 * time.Second
	maxPrefetchConcurrency  = 2
)

type chunkKey struct {
	blobID        string
	alignedOffset int64
}

type chunkEntry struct {
	key     chunkKey
	data    []byte
	isVault bool
}

type chunkFlight struct {
	done chan struct{}
	data []byte
	err  error
}

// StreamChunkCache is a bounded LRU RAM cache for 512 KB-aligned stream chunks
// with singleflight request coalescing, bounded async read-ahead, and Vault zeroization.
type StreamChunkCache struct {
	maxBytes    int64
	mu          sync.Mutex
	curBytes    int64
	ll          *list.List
	entries     map[chunkKey]*list.Element
	inflight    map[chunkKey]*chunkFlight
	prefetchSem chan struct{}
}

// NewStreamChunkCache constructs a bounded StreamChunkCache.
func NewStreamChunkCache(maxBytes int64) *StreamChunkCache {
	if maxBytes <= 0 {
		maxBytes = DefaultStreamCacheBytes
	}
	return &StreamChunkCache{
		maxBytes:    maxBytes,
		ll:          list.New(),
		entries:     make(map[chunkKey]*list.Element),
		inflight:    make(map[chunkKey]*chunkFlight),
		prefetchSem: make(chan struct{}, maxPrefetchConcurrency),
	}
}

// GetOrFetch returns a defensive copy of the cached 512 KB chunk or fetches it once via singleflight.
func (c *StreamChunkCache) GetOrFetch(
	ctx context.Context,
	blobID string,
	alignedOffset int64,
	isVault bool,
	fetchFn func(context.Context) ([]byte, error),
) ([]byte, error) {
	key := chunkKey{blobID: blobID, alignedOffset: alignedOffset}

	c.mu.Lock()
	if el, ok := c.entries[key]; ok {
		c.ll.MoveToFront(el)
		ent := el.Value.(*chunkEntry)
		cp := make([]byte, len(ent.data))
		copy(cp, ent.data)
		c.mu.Unlock()
		return cp, nil
	}
	if fl, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		select {
		case <-fl.done:
			if fl.err != nil {
				return nil, fl.err
			}
			cp := make([]byte, len(fl.data))
			copy(cp, fl.data)
			return cp, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	fl := &chunkFlight{done: make(chan struct{})}
	c.inflight[key] = fl
	c.mu.Unlock()

	fetchCtx, cancel := context.WithTimeout(ctx, streamFetchTimeout)
	data, err := fetchFn(fetchCtx)
	cancel()

	if err == nil && len(data) > 0 {
		c.put(key, data, isVault)
	}

	c.mu.Lock()
	fl.data = data
	fl.err = err
	delete(c.inflight, key)
	close(fl.done)
	c.mu.Unlock()

	if err != nil {
		return nil, err
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	return cp, nil
}

// PrefetchAsync warms the next 512 KB block in the background (bounded to 2 concurrent workers).
func (c *StreamChunkCache) PrefetchAsync(
	parentCtx context.Context,
	blobID string,
	nextAlignedOffset int64,
	isVault bool,
	fetchFn func(context.Context) ([]byte, error),
) {
	key := chunkKey{blobID: blobID, alignedOffset: nextAlignedOffset}
	c.mu.Lock()
	_, cached := c.entries[key]
	_, busy := c.inflight[key]
	c.mu.Unlock()
	if cached || busy {
		return
	}
	select {
	case c.prefetchSem <- struct{}{}:
		go func() {
			defer func() { <-c.prefetchSem }()
			bgCtx, cancel := context.WithTimeout(parentCtx, streamFetchTimeout)
			defer cancel()
			_, _ = c.GetOrFetch(bgCtx, blobID, nextAlignedOffset, isVault, fetchFn)
		}()
	default:
		// Semaphore full; skip speculative prefetch to avoid starving active seeks.
	}
}

func (c *StreamChunkCache) put(key chunkKey, data []byte, isVault bool) {
	cp := make([]byte, len(data))
	copy(cp, data)
	sz := int64(len(cp))

	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.entries[key]; ok {
		old := existing.Value.(*chunkEntry)
		if old.isVault {
			clear(old.data)
		}
		c.curBytes -= int64(len(old.data))
		old.data = cp
		old.isVault = isVault
		c.curBytes += sz
		c.ll.MoveToFront(existing)
	} else {
		el := c.ll.PushFront(&chunkEntry{key: key, data: cp, isVault: isVault})
		c.entries[key] = el
		c.curBytes += sz
	}
	for c.curBytes > c.maxBytes && c.ll.Len() > 0 {
		back := c.ll.Back()
		c.ll.Remove(back)
		ent := back.Value.(*chunkEntry)
		delete(c.entries, ent.key)
		c.curBytes -= int64(len(ent.data))
		if ent.isVault {
			clear(ent.data)
		}
	}
}

// WipeVault zeroes and evicts every Vault chunk held in RAM immediately on Vault lock.
func (c *StreamChunkCache) WipeVault() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for el := c.ll.Front(); el != nil; {
		next := el.Next()
		ent := el.Value.(*chunkEntry)
		if ent.isVault {
			clear(ent.data)
			c.curBytes -= int64(len(ent.data))
			delete(c.entries, ent.key)
			c.ll.Remove(el)
		}
		el = next
	}
}

// ClearAll zeroes Vault chunks and evicts every cached entry in RAM.
func (c *StreamChunkCache) ClearAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for el := c.ll.Front(); el != nil; el = el.Next() {
		ent := el.Value.(*chunkEntry)
		if ent.isVault {
			clear(ent.data)
		}
	}
	c.ll.Init()
	clear(c.entries)
	c.curBytes = 0
}
