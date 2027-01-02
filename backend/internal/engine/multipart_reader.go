package engine

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"sync"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const (
	maxMultiPartCacheEntries = 64
	maxReadRangeBytes        = 64 << 20
)

type partSpan struct {
	node   vfs.Node
	start  int64
	length int64
}

var (
	multiPartMu       sync.Mutex
	multiPartCache    = make(map[string][]partSpan)
	multiPartLRUOrder []string
)

// ClearMultiPartCache evicts all cached multi-part logical span maps (called on Vault lock & cache reset).
func ClearMultiPartCache() {
	multiPartMu.Lock()
	clear(multiPartCache)
	multiPartLRUOrder = nil
	multiPartMu.Unlock()
}

// InvalidateMultiPartCache evicts a single part group's cached span map.
func InvalidateMultiPartCache(partGroupID string) {
	multiPartMu.Lock()
	delete(multiPartCache, partGroupID)
	for i, k := range multiPartLRUOrder {
		if k == partGroupID {
			multiPartLRUOrder = append(multiPartLRUOrder[:i], multiPartLRUOrder[i+1:]...)
			break
		}
	}
	multiPartMu.Unlock()
}

func touchMultiPartLRULocked(key string) {
	for i, k := range multiPartLRUOrder {
		if k == key {
			multiPartLRUOrder = append(multiPartLRUOrder[:i], multiPartLRUOrder[i+1:]...)
			break
		}
	}
	multiPartLRUOrder = append(multiPartLRUOrder, key)
}

func loadPartSpans(ctx context.Context, db *sql.DB, partGroupID string) ([]partSpan, error) {
	multiPartMu.Lock()
	if cached, ok := multiPartCache[partGroupID]; ok {
		touchMultiPartLRULocked(partGroupID)
		multiPartMu.Unlock()
		return cached, nil
	}
	multiPartMu.Unlock()

	parts, err := vfs.ListNodeParts(ctx, db, partGroupID)
	if err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("engine.readNodeRangeDB: no parts found for group %s", partGroupID)
	}

	spans := make([]partSpan, 0, len(parts))
	var cursor int64
	for _, p := range parts {
		spanLen := p.SizeBytes
		if p.PartIndex == 0 && p.ZipCompSize > 0 {
			spanLen = p.ZipCompSize
		}
		if spanLen <= 0 {
			continue
		}
		spans = append(spans, partSpan{node: p, start: cursor, length: spanLen})
		cursor += spanLen
	}

	multiPartMu.Lock()
	for len(multiPartCache) >= maxMultiPartCacheEntries && len(multiPartLRUOrder) > 0 {
		evict := multiPartLRUOrder[0]
		multiPartLRUOrder = multiPartLRUOrder[1:]
		delete(multiPartCache, evict)
	}
	multiPartCache[partGroupID] = spans
	touchMultiPartLRULocked(partGroupID)
	multiPartMu.Unlock()
	return spans, nil
}

// ReadNodeRangeDB transparently reads and auto-merges byte range [start, start+length)
// across single-part or multi-part (file + hidden file_part) nodes strictly in RAM.
func ReadNodeRangeDB(
	ctx context.Context,
	db *sql.DB,
	node vfs.Node,
	fetcher BlobRangeFetcher,
	masterKey []byte,
	start, length int64,
) ([]byte, error) {
	if db == nil || node.PartGroupID == nil || *node.PartGroupID == "" {
		return ReadNodeRange(ctx, node, fetcher, masterKey, start, length)
	}
	if start < 0 || length < 0 {
		return nil, fmt.Errorf("engine.readNodeRangeDB: negative range start=%d len=%d", start, length)
	}
	if start >= node.SizeBytes || length == 0 {
		return []byte{}, nil
	}
	if length > node.SizeBytes-start {
		length = node.SizeBytes - start
	}

	spans, err := loadPartSpans(ctx, db, *node.PartGroupID)
	if err != nil {
		return nil, err
	}

	if length > maxReadRangeBytes {
		return nil, fmt.Errorf("engine.readNodeRangeDB: requested range %d exceeds max %d bytes", length, maxReadRangeBytes)
	}
	reqEnd := start + length
	isVault := len(masterKey) == crypto.VaultKeySize
	out := make([]byte, 0, length)
	for _, sp := range spans {
		spEnd := sp.start + sp.length
		if spEnd <= start {
			continue
		}
		if sp.start >= reqEnd {
			break
		}
		ovStart := max(start, sp.start)
		ovEnd := min(reqEnd, spEnd)
		localOff := ovStart - sp.start
		take := ovEnd - ovStart

		singlePart := sp.node
		singlePart.NodeType = "file"
		singlePart.SizeBytes = sp.length
		singlePart.PartGroupID = nil

		chunk, rErr := ReadNodeRange(ctx, singlePart, fetcher, masterKey, localOff, take)
		if rErr != nil {
			if isVault {
				clear(out)
			}
			return nil, rErr
		}
		if int64(len(chunk)) != take {
			if isVault {
				clear(chunk)
				clear(out)
			}
			return nil, fmt.Errorf("engine.readNodeRangeDB: short read on part %s (got %d, want %d): %w", sp.node.ID, len(chunk), take, io.ErrUnexpectedEOF)
		}
		out = append(out, chunk...)
		if isVault {
			clear(chunk)
		}
	}
	return out, nil
}
