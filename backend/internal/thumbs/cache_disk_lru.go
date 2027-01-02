package thumbs

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
)

// SetMaxDiskBytes updates the Normal-Drive disk LRU cap and immediately evicts oldest entries.
func (c *ThumbCache) SetMaxDiskBytes(maxBytes int64) {
	if maxBytes <= 0 {
		maxBytes = DefaultDiskCacheBytes
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.maxDiskBytes = maxBytes
	c.evictDiskLRULocked()
}

// DiskUsedBytes returns the total bytes currently stored in the Normal-Drive disk thumbnail cache.
func (c *ThumbCache) DiskUsedBytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.diskUsed
}

// ClearDisk removes all cached Normal-Drive thumbnail files from disk and resets the LRU index.
func (c *ThumbCache) ClearDisk() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if entries, err := os.ReadDir(c.diskDir); err == nil {
		for _, ent := range entries {
			if ent.IsDir() {
				continue
			}
			name := ent.Name()
			if strings.HasSuffix(name, ".thumb") || strings.HasSuffix(name, ".tmp") {
				_ = os.Remove(filepath.Join(c.diskDir, name))
			}
		}
	}
	c.diskOrder.Init()
	c.diskIndex = make(map[string]*list.Element)
	freed := c.diskUsed
	c.diskUsed = 0
	return freed
}

// GetByKey retrieves a Normal-Drive thumbnail by content key (e.g., h_<blake3> or b_<blob_id>)
// and touches its mtime + LRU position on hit.
func (c *ThumbCache) GetByKey(key string) ([]byte, string, bool) {
	safeKey := sanitizeKey(key)
	if safeKey == "" {
		return nil, "", false
	}
	path := filepath.Join(c.diskDir, safeKey+".thumb")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			c.mu.Lock()
			if el, ok := c.diskIndex[safeKey]; ok {
				c.diskUsed -= el.Value.(*diskEntry).size
				if c.diskUsed < 0 {
					c.diskUsed = 0
				}
				c.diskOrder.Remove(el)
				delete(c.diskIndex, safeKey)
			}
			c.mu.Unlock()
		}
		return nil, "", false
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now)
	c.mu.Lock()
	if el, ok := c.diskIndex[safeKey]; ok {
		c.diskOrder.MoveToFront(el)
	} else {
		el := c.diskOrder.PushFront(&diskEntry{nodeID: safeKey, size: int64(len(data))})
		c.diskIndex[safeKey] = el
		c.diskUsed += int64(len(data))
		c.evictDiskLRULocked()
	}
	c.mu.Unlock()
	return data, sniffThumbMIME(data), true
}

// PutByKey atomically writes a Normal-Drive thumbnail under a content key and evicts LRU overflow.
func (c *ThumbCache) PutByKey(key string, data []byte, _ string) {
	safeKey := sanitizeKey(key)
	if safeKey == "" || len(data) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.putDiskLocked(safeKey, data)
}

func (c *ThumbCache) putDiskLocked(rawKey string, data []byte) {
	key := sanitizeKey(rawKey)
	if key == "" {
		return
	}
	target := filepath.Join(c.diskDir, key+".thumb")
	if err := config.AtomicWriteFile(target, data, 0o600); err != nil {
		return
	}
	if el, ok := c.diskIndex[key]; ok {
		c.diskUsed -= el.Value.(*diskEntry).size
		c.diskOrder.Remove(el)
	}
	el := c.diskOrder.PushFront(&diskEntry{nodeID: key, size: int64(len(data))})
	c.diskIndex[key] = el
	c.diskUsed += int64(len(data))
	c.evictDiskLRULocked()
}

func (c *ThumbCache) evictDiskLRULocked() {
	for c.diskUsed > c.maxDiskBytes && c.diskOrder.Len() > 0 {
		tail := c.diskOrder.Back()
		ent := tail.Value.(*diskEntry)
		c.diskUsed -= ent.size
		if c.diskUsed < 0 {
			c.diskUsed = 0
		}
		_ = os.Remove(filepath.Join(c.diskDir, ent.nodeID+".thumb"))
		c.diskOrder.Remove(tail)
		delete(c.diskIndex, ent.nodeID)
	}
}

func (c *ThumbCache) hydrateDiskLocked() {
	entries, err := os.ReadDir(c.diskDir)
	if err != nil {
		return
	}
	type diskMeta struct {
		nodeID  string
		size    int64
		modTime time.Time
	}
	var found []diskMeta
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".thumb") {
			continue
		}
		info, err := ent.Info()
		if err != nil {
			continue
		}
		found = append(found, diskMeta{
			nodeID:  strings.TrimSuffix(ent.Name(), ".thumb"),
			size:    info.Size(),
			modTime: info.ModTime(),
		})
	}
	sort.Slice(found, func(i, j int) bool {
		return found[i].modTime.After(found[j].modTime)
	})
	for _, item := range found {
		el := c.diskOrder.PushBack(&diskEntry{nodeID: item.nodeID, size: item.size})
		c.diskIndex[item.nodeID] = el
		c.diskUsed += item.size
	}
	c.evictDiskLRULocked()
}

func safeFileName(nodeID string) string {
	return sanitizeKey(nodeID) + ".thumb"
}

func sanitizeKey(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	replaced := false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		isAlphaNum := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')
		if isAlphaNum || ch == '_' || ch == '-' {
			b.WriteByte(ch)
		} else {
			b.WriteByte('_')
			replaced = true
		}
	}
	if replaced {
		sum := sha256.Sum256([]byte(raw))
		b.WriteByte('_')
		b.WriteString(hex.EncodeToString(sum[:4]))
	}
	out := b.String()
	if len(out) > 120 {
		sum := sha256.Sum256([]byte(raw))
		return hex.EncodeToString(sum[:])
	}
	return out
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

var _ = (*list.List)(nil)
