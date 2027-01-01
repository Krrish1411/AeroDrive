package tg

import (
	"container/list"
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/gotd/td/tg"
)

type tgWorkerIDKey struct{}

// WithWorkerScope tags ctx with the MTProto session owner ("user" or bot worker ID).
func WithWorkerScope(ctx context.Context, workerID string) context.Context {
	if workerID == "" {
		workerID = "user"
	}
	return context.WithValue(ctx, tgWorkerIDKey{}, workerID)
}

func workerScopeFromCtx(ctx context.Context) string {
	if ctx != nil {
		if id, ok := ctx.Value(tgWorkerIDKey{}).(string); ok && id != "" {
			return id
		}
	}
	return "user"
}

func channelHashCacheKey(workerID string, channelID int64) string {
	if workerID == "" {
		workerID = "user"
	}
	return fmt.Sprintf("%s:%d", workerID, channelID)
}

func docCacheKey(workerID string, chatID int64, msgID int) string {
	if workerID == "" {
		workerID = "user"
	}
	return fmt.Sprintf("%s:%d:%d", workerID, chatID, msgID)
}

const maxDocCacheEntries = 2048

type docCacheEntry struct {
	key       string
	doc       *tg.Document
	expiresAt time.Time
}

type boundedDocCache struct {
	mu      sync.Mutex
	max     int
	ll      *list.List
	entries map[string]*list.Element
}

func newBoundedDocCache(maxEntries int) *boundedDocCache {
	if maxEntries <= 0 {
		maxEntries = maxDocCacheEntries
	}
	return &boundedDocCache{
		max:     maxEntries,
		ll:      list.New(),
		entries: make(map[string]*list.Element),
	}
}

func (c *boundedDocCache) Get(key string) (*tg.Document, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	ent := el.Value.(*docCacheEntry)
	if ent.doc == nil || !time.Now().Before(ent.expiresAt) {
		c.ll.Remove(el)
		delete(c.entries, key)
		return nil, false
	}
	c.ll.MoveToFront(el)
	return ent.doc, true
}

func (c *boundedDocCache) Set(key string, doc *tg.Document, ttl time.Duration) {
	if doc == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	exp := time.Now().Add(ttl)
	if el, ok := c.entries[key]; ok {
		ent := el.Value.(*docCacheEntry)
		ent.doc = doc
		ent.expiresAt = exp
		c.ll.MoveToFront(el)
		return
	}
	el := c.ll.PushFront(&docCacheEntry{key: key, doc: doc, expiresAt: exp})
	c.entries[key] = el
	for c.ll.Len() > c.max {
		back := c.ll.Back()
		if back == nil {
			break
		}
		ent := back.Value.(*docCacheEntry)
		c.ll.Remove(back)
		delete(c.entries, ent.key)
	}
}

func (c *boundedDocCache) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[key]; ok {
		c.ll.Remove(el)
		delete(c.entries, key)
	}
}

func (c *boundedDocCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ll.Init()
	clear(c.entries)
}
