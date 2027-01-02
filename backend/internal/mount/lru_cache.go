package mount

import (
	"container/list"
	"strings"
	"sync"
	"time"
)

const (
	DefaultLRUCacheMB = 64
	DefaultIdleTTL    = 60 * time.Second
	DefaultSweepEvery = 30 * time.Second
)

type cacheEntry struct {
	key       string
	data      []byte
	lastTouch time.Time
	sensitive bool
}

// IdleFreeingLRUCache caches active mounted chunks up to maxBytes and automatically
// evicts entries idle longer than idleTTL, returning mount RAM to 0 MB when idle.
type IdleFreeingLRUCache struct {
	mu         sync.Mutex
	maxBytes   int64
	idleTTL    time.Duration
	sweepEvery time.Duration
	usedBytes  int64
	order      *list.List
	index      map[string]*list.Element
	stopCh     chan struct{}
	closed     bool
}

// NewIdleFreeingLRUCache creates a cache with automatic idle eviction (default 64 MB, 60s TTL).
func NewIdleFreeingLRUCache(maxMB int, idleTTL, sweepEvery time.Duration) *IdleFreeingLRUCache {
	if maxMB <= 0 {
		maxMB = DefaultLRUCacheMB
	}
	if idleTTL <= 0 {
		idleTTL = DefaultIdleTTL
	}
	if sweepEvery <= 0 {
		sweepEvery = DefaultSweepEvery
	}
	c := &IdleFreeingLRUCache{
		maxBytes:   int64(maxMB) * 1024 * 1024,
		idleTTL:    idleTTL,
		sweepEvery: sweepEvery,
		order:      list.New(),
		index:      make(map[string]*list.Element),
		stopCh:     make(chan struct{}),
	}
	go c.sweepLoop(c.stopCh, sweepEvery)
	return c
}

// Get returns cached chunk bytes and refreshes lastTouch timestamp.
func (c *IdleFreeingLRUCache) Get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.index[key]
	if !ok {
		return nil, false
	}
	ent := el.Value.(*cacheEntry)
	ent.lastTouch = time.Now()
	c.order.MoveToFront(el)
	out := make([]byte, len(ent.data))
	copy(out, ent.data)
	return out, true
}

// Put inserts or replaces a cached chunk, evicting oldest entries if over maxBytes.
func (c *IdleFreeingLRUCache) Put(key string, data []byte, sensitive bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	if el, ok := c.index[key]; ok {
		old := el.Value.(*cacheEntry)
		c.usedBytes -= int64(len(old.data))
		if old.sensitive {
			clear(old.data)
		}
		c.order.Remove(el)
		delete(c.index, key)
	}
	copied := make([]byte, len(data))
	copy(copied, data)
	el := c.order.PushFront(&cacheEntry{
		key:       key,
		data:      copied,
		lastTouch: time.Now(),
		sensitive: sensitive,
	})
	c.index[key] = el
	c.usedBytes += int64(len(copied))

	for c.usedBytes > c.maxBytes && c.order.Len() > 0 {
		c.evictElementLocked(c.order.Back())
	}
}

// InvalidatePrefix evicts all cached entries whose key starts with prefix.
func (c *IdleFreeingLRUCache) InvalidatePrefix(prefix string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	evicted := 0
	for el := c.order.Back(); el != nil; {
		prev := el.Prev()
		ent := el.Value.(*cacheEntry)
		if strings.HasPrefix(ent.key, prefix) {
			c.evictElementLocked(el)
			evicted++
		}
		el = prev
	}
	return evicted
}

// SetMaxMB dynamically updates the cache byte budget and evicts oldest entries if over the new limit.
func (c *IdleFreeingLRUCache) SetMaxMB(maxMB int) {
	if maxMB <= 0 {
		maxMB = DefaultLRUCacheMB
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.maxBytes = int64(maxMB) * 1024 * 1024
	for c.usedBytes > c.maxBytes && c.order.Len() > 0 {
		c.evictElementLocked(c.order.Back())
	}
}

// UsedBytes returns the exact RAM bytes currently occupied by cached chunks.
func (c *IdleFreeingLRUCache) UsedBytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.usedBytes
}

// EvictIdle immediately removes all entries untouched for at least idleTTL.
func (c *IdleFreeingLRUCache) EvictIdle() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	cutoff := time.Now().Add(-c.idleTTL)
	evicted := 0
	for el := c.order.Back(); el != nil; {
		prev := el.Prev()
		ent := el.Value.(*cacheEntry)
		if !ent.lastTouch.After(cutoff) {
			c.evictElementLocked(el)
			evicted++
		}
		el = prev
	}
	return evicted
}

// Restart re-opens a closed cache and restarts its idle eviction goroutine.
func (c *IdleFreeingLRUCache) Restart() {
	c.mu.Lock()
	if !c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = false
	stopCh := make(chan struct{})
	c.stopCh = stopCh
	interval := c.sweepEvery
	if interval <= 0 {
		interval = c.idleTTL / 2
	}
	if interval <= 0 {
		interval = time.Second
	}
	c.mu.Unlock()
	go c.sweepLoop(stopCh, interval)
}

// Close stops the background sweep goroutine and zeroes/frees all cached entries.
func (c *IdleFreeingLRUCache) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	stopCh := c.stopCh
	c.stopCh = nil
	for c.order.Len() > 0 {
		c.evictElementLocked(c.order.Back())
	}
	c.mu.Unlock()
	if stopCh != nil {
		close(stopCh)
	}
}

func (c *IdleFreeingLRUCache) sweepLoop(stopCh <-chan struct{}, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			c.EvictIdle()
		}
	}
}

func (c *IdleFreeingLRUCache) evictElementLocked(el *list.Element) {
	ent := el.Value.(*cacheEntry)
	c.usedBytes -= int64(len(ent.data))
	if ent.sensitive {
		clear(ent.data)
	}
	c.order.Remove(el)
	delete(c.index, ent.key)
}
