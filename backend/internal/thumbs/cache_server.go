package thumbs

import (
	"container/list"
	"os"
	"path/filepath"
	"sync"
)

const (
	DefaultDiskCacheBytes int64 = 150 * 1024 * 1024 // 150 MB Normal disk LRU
	DefaultVaultRAMBytes  int64 = 16 * 1024 * 1024  // 16 MB Vault RAM-only LRU
)

type ramCacheEntry struct {
	key  string
	data []byte
}

// ThumbCache caches Normal thumbnails on disk (LRU <= 150 MB) and Vault thumbnails
// strictly in RAM (LRU <= 16 MB), wiped cleanly on Vault lock.
type ThumbCache struct {
	mu           sync.Mutex
	diskDir      string
	maxDiskBytes int64
	diskOrder    *list.List
	diskIndex    map[string]*list.Element
	diskUsed     int64

	maxVaultRAMBytes int64
	vaultOrder       *list.List
	vaultIndex       map[string]*list.Element
	vaultUsed        int64
}

type diskEntry struct {
	nodeID string
	size   int64
}

// NewThumbCache creates a ThumbCache with Normal disk dir and bounded LRU limits.
func NewThumbCache(diskDir string, maxDiskBytes, maxVaultRAMBytes int64) *ThumbCache {
	if maxDiskBytes <= 0 {
		maxDiskBytes = DefaultDiskCacheBytes
	}
	if maxVaultRAMBytes <= 0 {
		maxVaultRAMBytes = DefaultVaultRAMBytes
	}
	_ = os.MkdirAll(diskDir, 0o700)
	return &ThumbCache{
		diskDir:          diskDir,
		maxDiskBytes:     maxDiskBytes,
		diskOrder:        list.New(),
		diskIndex:        make(map[string]*list.Element),
		maxVaultRAMBytes: maxVaultRAMBytes,
		vaultOrder:       list.New(),
		vaultIndex:       make(map[string]*list.Element),
	}
}

// Get retrieves a cached thumbnail for drive ("normal" or "vault").
func (c *ThumbCache) Get(drive, nodeID string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if drive == "vault" {
		el, ok := c.vaultIndex[nodeID]
		if !ok {
			return nil, false
		}
		c.vaultOrder.MoveToFront(el)
		src := el.Value.(*ramCacheEntry).data
		out := make([]byte, len(src))
		copy(out, src)
		return out, true
	}

	if el, ok := c.diskIndex[nodeID]; ok {
		c.diskOrder.MoveToFront(el)
	}
	data, err := os.ReadFile(filepath.Join(c.diskDir, safeFileName(nodeID)))
	if err != nil {
		return nil, false
	}
	return data, true
}

// Put stores a thumbnail in Normal disk LRU or Vault RAM-only LRU.
func (c *ThumbCache) Put(drive, nodeID string, data []byte) {
	if len(data) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if drive == "vault" {
		c.putVaultRAMLocked(nodeID, data)
		return
	}
	c.putDiskLocked(nodeID, data)
}

// WipeVaultCache zeroes and frees every Vault thumbnail held in RAM.
func (c *ThumbCache) WipeVaultCache() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for el := c.vaultOrder.Front(); el != nil; el = el.Next() {
		clear(el.Value.(*ramCacheEntry).data)
	}
	c.vaultOrder.Init()
	c.vaultIndex = make(map[string]*list.Element)
	c.vaultUsed = 0
}

func (c *ThumbCache) putVaultRAMLocked(nodeID string, data []byte) {
	if el, ok := c.vaultIndex[nodeID]; ok {
		old := el.Value.(*ramCacheEntry)
		c.vaultUsed -= int64(len(old.data))
		clear(old.data)
		c.vaultOrder.Remove(el)
		delete(c.vaultIndex, nodeID)
	}
	copied := make([]byte, len(data))
	copy(copied, data)
	el := c.vaultOrder.PushFront(&ramCacheEntry{key: nodeID, data: copied})
	c.vaultIndex[nodeID] = el
	c.vaultUsed += int64(len(copied))

	for c.vaultUsed > c.maxVaultRAMBytes && c.vaultOrder.Len() > 0 {
		tail := c.vaultOrder.Back()
		ent := tail.Value.(*ramCacheEntry)
		c.vaultUsed -= int64(len(ent.data))
		clear(ent.data)
		c.vaultOrder.Remove(tail)
		delete(c.vaultIndex, ent.key)
	}
}

func (c *ThumbCache) putDiskLocked(nodeID string, data []byte) {
	path := filepath.Join(c.diskDir, safeFileName(nodeID))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return
	}
	if el, ok := c.diskIndex[nodeID]; ok {
		c.diskUsed -= el.Value.(*diskEntry).size
		c.diskOrder.Remove(el)
	}
	el := c.diskOrder.PushFront(&diskEntry{nodeID: nodeID, size: int64(len(data))})
	c.diskIndex[nodeID] = el
	c.diskUsed += int64(len(data))

	for c.diskUsed > c.maxDiskBytes && c.diskOrder.Len() > 0 {
		tail := c.diskOrder.Back()
		ent := tail.Value.(*diskEntry)
		c.diskUsed -= ent.size
		_ = os.Remove(filepath.Join(c.diskDir, safeFileName(ent.nodeID)))
		c.diskOrder.Remove(tail)
		delete(c.diskIndex, ent.nodeID)
	}
}

func safeFileName(nodeID string) string {
	return filepath.Base(nodeID) + ".thumb"
}
