package engine

import "context"

func (c *StreamChunkCache) registerPrefetchCancel(blobID string, offset int64, cancel context.CancelFunc) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.prefetchCancels[blobID]
	if m == nil {
		m = make(map[int64]context.CancelFunc)
		c.prefetchCancels[blobID] = m
	}
	if prev, ok := m[offset]; ok {
		prev()
	}
	m[offset] = cancel
}

func (c *StreamChunkCache) removePrefetchCancel(blobID string, offset int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.prefetchCancels[blobID]; m != nil {
		delete(m, offset)
		if len(m) == 0 {
			delete(c.prefetchCancels, blobID)
		}
	}
}

// CancelStalePrefetches cancels in-flight prefetches for blobID outside [currentOff, currentOff+2*blockSize].
func (c *StreamChunkCache) CancelStalePrefetches(blobID string, currentOff, blockSize int64) {
	if blobID == "" || blockSize <= 0 {
		return
	}
	var toCancel []context.CancelFunc
	c.mu.Lock()
	if m := c.prefetchCancels[blobID]; len(m) > 0 {
		for off, cancel := range m {
			if off < currentOff || off > currentOff+2*blockSize {
				toCancel = append(toCancel, cancel)
				delete(m, off)
			}
		}
		if len(m) == 0 {
			delete(c.prefetchCancels, blobID)
		}
	}
	c.mu.Unlock()
	for _, fn := range toCancel {
		fn()
	}
}

func (c *StreamChunkCache) drainAllPrefetchCancelsLocked() []context.CancelFunc {
	var toCancel []context.CancelFunc
	for blobID, m := range c.prefetchCancels {
		for _, fn := range m {
			toCancel = append(toCancel, fn)
		}
		delete(c.prefetchCancels, blobID)
	}
	return toCancel
}

// WipeVault zeroes and evicts every Vault chunk held in RAM immediately on Vault lock.
func (c *StreamChunkCache) WipeVault() {
	c.mu.Lock()
	c.vaultGen++
	toCancel := c.drainAllPrefetchCancelsLocked()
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
	c.mu.Unlock()
	for _, fn := range toCancel {
		fn()
	}
}

// ClearAll zeroes Vault chunks and evicts every cached entry in RAM.
func (c *StreamChunkCache) ClearAll() {
	c.mu.Lock()
	c.vaultGen++
	toCancel := c.drainAllPrefetchCancelsLocked()
	for el := c.ll.Front(); el != nil; el = el.Next() {
		ent := el.Value.(*chunkEntry)
		if ent.isVault {
			clear(ent.data)
		}
	}
	c.ll.Init()
	clear(c.entries)
	c.curBytes = 0
	c.mu.Unlock()
	for _, fn := range toCancel {
		fn()
	}
}
