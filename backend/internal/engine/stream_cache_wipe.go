package engine

// WipeVault zeroes and evicts every Vault chunk held in RAM immediately on Vault lock.
func (c *StreamChunkCache) WipeVault() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.vaultGen++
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
	c.vaultGen++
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
