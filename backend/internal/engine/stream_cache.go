package engine

import (
	"container/list"
	"context"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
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
	done    chan struct{}
	data    []byte
	err     error
	waiters int
	cancel  context.CancelFunc
}

// StreamChunkCache is a bounded LRU RAM cache for 512 KB-aligned stream chunks
// with singleflight request coalescing, bounded async read-ahead, and Vault zeroization.
type StreamChunkCache struct {
	maxBytes    int64
	mu          sync.Mutex
	curBytes    int64
	vaultGen    uint64
	ll              *list.List
	entries         map[chunkKey]*list.Element
	inflight        map[chunkKey]*chunkFlight
	prefetchCancels map[string]map[int64]context.CancelFunc
	prefetchSem     chan struct{}
}

// NewStreamChunkCache constructs a bounded StreamChunkCache.
func NewStreamChunkCache(maxBytes int64) *StreamChunkCache {
	if maxBytes <= 0 {
		maxBytes = DefaultStreamCacheBytes
	}
	return &StreamChunkCache{
		maxBytes:        maxBytes,
		ll:              list.New(),
		entries:         make(map[chunkKey]*list.Element),
		inflight:        make(map[chunkKey]*chunkFlight),
		prefetchCancels: make(map[string]map[int64]context.CancelFunc),
		prefetchSem:     make(chan struct{}, maxPrefetchConcurrency),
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
		startGen := c.vaultGen
		fl.waiters++
		c.mu.Unlock()
		return c.waitOnFlight(ctx, fl, isVault, startGen)
	}
	fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	fl := &chunkFlight{done: make(chan struct{}), waiters: 1, cancel: cancel}
	c.inflight[key] = fl
	startGen := c.vaultGen
	c.mu.Unlock()

	go func() {
		defer cancel()
		data, err := fetchFn(fetchCtx)
		staleVault := false
		if err == nil && len(data) > 0 {
			if !c.putIfGen(key, data, isVault, startGen) {
				clear(data)
				data = nil
				staleVault = true
			}
		}
		c.mu.Lock()
		fl.data = data
		if staleVault {
			err = crypto.ErrVaultLocked
		}
		fl.err = err
		delete(c.inflight, key)
		close(fl.done)
		if isVault && fl.waiters == 0 && len(fl.data) > 0 {
			clear(fl.data)
			fl.data = nil
		}
		c.mu.Unlock()
	}()

	return c.waitOnFlight(ctx, fl, isVault, startGen)
}

func (c *StreamChunkCache) waitOnFlight(ctx context.Context, fl *chunkFlight, isVault bool, startGen uint64) ([]byte, error) {
	select {
	case <-fl.done:
		var cp []byte
		stale := isVault && c.vaultGenSnapshot() != startGen
		fErr := fl.err
		if !stale && fErr == nil && len(fl.data) > 0 {
			cp = make([]byte, len(fl.data))
			copy(cp, fl.data)
		}
		c.mu.Lock()
		fl.waiters--
		if isVault && fl.waiters == 0 && len(fl.data) > 0 {
			clear(fl.data)
			fl.data = nil
		}
		c.mu.Unlock()
		if stale {
			return nil, crypto.ErrVaultLocked
		}
		if fErr != nil {
			return nil, fErr
		}
		return cp, nil
	case <-ctx.Done():
		c.mu.Lock()
		fl.waiters--
		cancelNow := fl.cancel
		if fl.waiters > 0 {
			cancelNow = nil
		}
		if isVault && fl.waiters == 0 {
			select {
			case <-fl.done:
				if len(fl.data) > 0 {
					clear(fl.data)
					fl.data = nil
				}
			default:
			}
		}
		c.mu.Unlock()
		if cancelNow != nil {
			cancelNow()
		}
		return nil, ctx.Err()
	}
}

func (c *StreamChunkCache) vaultGenSnapshot() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.vaultGen
}

// PrefetchAsync warms the next 512 KB block in the background (bounded to 2 concurrent workers).
// Calls onSkip (if non-nil) whenever fetchFn will not be invoked so callers can zero secrets.
func (c *StreamChunkCache) PrefetchAsync(
	parentCtx context.Context,
	blobID string,
	nextAlignedOffset int64,
	isVault bool,
	fetchFn func(context.Context) ([]byte, error),
	onDone ...func(),
) bool {
	cleanup := func() {
		for _, fn := range onDone {
			if fn != nil {
				fn()
			}
		}
	}
	key := chunkKey{blobID: blobID, alignedOffset: nextAlignedOffset}
	c.mu.Lock()
	_, cached := c.entries[key]
	_, busy := c.inflight[key]
	c.mu.Unlock()
	if cached || busy {
		cleanup()
		return false
	}
	select {
	case c.prefetchSem <- struct{}{}:
		bgCtx, cancel := context.WithTimeout(parentCtx, streamFetchTimeout)
		c.registerPrefetchCancel(blobID, nextAlignedOffset, cancel)
		go func() {
			defer func() {
				c.removePrefetchCancel(blobID, nextAlignedOffset)
				cancel()
				cleanup()
				<-c.prefetchSem
			}()
			_, _ = c.GetOrFetch(bgCtx, blobID, nextAlignedOffset, isVault, fetchFn)
		}()
		return true
	default:
		// Semaphore full; skip speculative prefetch to avoid starving active seeks.
		cleanup()
		return false
	}
}

func (c *StreamChunkCache) put(key chunkKey, data []byte, isVault bool) {
	c.mu.Lock()
	gen := c.vaultGen
	c.mu.Unlock()
	c.putIfGen(key, data, isVault, gen)
}

func (c *StreamChunkCache) putIfGen(key chunkKey, data []byte, isVault bool, startGen uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if isVault && c.vaultGen != startGen {
		return false
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	sz := int64(len(cp))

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
	return true
}
