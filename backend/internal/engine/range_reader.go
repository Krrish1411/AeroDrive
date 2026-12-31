package engine

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const maxVaultHeaderCacheEntries = 64

var (
	vaultHeaderMu    sync.Mutex
	vaultHeaderCache = make(map[string]crypto.ADVCHeader)
)

// ClearVaultHeaderCache zeroes and evicts all cached ADVC headers in volatile RAM.
func ClearVaultHeaderCache() {
	vaultHeaderMu.Lock()
	for k, h := range vaultHeaderCache {
		clear(h.FileSalt[:])
		clear(h.NoncePrefix[:])
		delete(vaultHeaderCache, k)
	}
	vaultHeaderMu.Unlock()
}

func getOrFetchADVCHeader(ctx context.Context, blobID string, fetcher BlobRangeFetcher) (crypto.ADVCHeader, error) {
	vaultHeaderMu.Lock()
	if h, ok := vaultHeaderCache[blobID]; ok {
		vaultHeaderMu.Unlock()
		return h, nil
	}
	vaultHeaderMu.Unlock()

	hdrRaw, err := fetcher.FetchBlobRange(ctx, blobID, 0, crypto.ADVCHeaderSize)
	if err != nil {
		return crypto.ADVCHeader{}, fmt.Errorf("engine.rangeReader: fetch ADVC header: %w", err)
	}
	hdr, err := crypto.ParseADVCHeader(hdrRaw)
	if err != nil {
		return crypto.ADVCHeader{}, err
	}
	vaultHeaderMu.Lock()
	if len(vaultHeaderCache) >= maxVaultHeaderCacheEntries {
		for k, old := range vaultHeaderCache {
			clear(old.FileSalt[:])
			clear(old.NoncePrefix[:])
			delete(vaultHeaderCache, k)
			break
		}
	}
	vaultHeaderCache[blobID] = hdr
	vaultHeaderMu.Unlock()
	return hdr, nil
}

// BlobRangeFetcher reads an arbitrary ciphertext or plaintext byte slice from a stored Telegram blob.
type BlobRangeFetcher interface {
	FetchBlobRange(ctx context.Context, blobID string, offset, length int64) ([]byte, error)
}

// ReadNodeRange reads logical byte range [start, start+length) from any VFS node:
// individual files, STORE/DEFLATE zip_entry nodes, and ADVC v2 encrypted Vault files/volumes.
func ReadNodeRange(
	ctx context.Context,
	node vfs.Node,
	fetcher BlobRangeFetcher,
	masterKey []byte,
	start, length int64,
) ([]byte, error) {
	if node.BlobID == nil || *node.BlobID == "" {
		return nil, fmt.Errorf("engine.rangeReader: node %s has no blob_id", node.ID)
	}
	if start < 0 || length < 0 {
		return nil, fmt.Errorf("engine.rangeReader: negative range start=%d len=%d", start, length)
	}
	if start >= node.SizeBytes || length == 0 {
		return []byte{}, nil
	}
	if start+length > node.SizeBytes {
		length = node.SizeBytes - start
	}

	blobID := *node.BlobID
	isEncrypted := len(masterKey) == crypto.VaultKeySize

	rawFetch := func(ctx context.Context, off, ln int64) ([]byte, error) {
		if isEncrypted {
			hdr, hErr := getOrFetchADVCHeader(ctx, blobID, fetcher)
			if hErr != nil {
				return nil, hErr
			}
			return crypto.DecryptRangeWithHeader(ctx, func(cCtx context.Context, cOff, cLen int64) ([]byte, error) {
				return fetcher.FetchBlobRange(cCtx, blobID, cOff, cLen)
			}, masterKey, hdr, off, ln)
		}
		return fetcher.FetchBlobRange(ctx, blobID, off, ln)
	}

	if node.NodeType != "zip_entry" {
		return rawFetch(ctx, start, length)
	}

	// STORE zip_entry: O(1) direct byte-range seek inside the .zip/.vault volume!
	if uint16(node.ZipCompMethod) == zip.Store {
		return rawFetch(ctx, node.ZipOffset+start, length)
	}

	// DEFLATE zip_entry: fetch compressed entry slice in RAM and inflate requested range.
	compData, err := rawFetch(ctx, node.ZipOffset, node.ZipCompSize)
	if err != nil {
		return nil, fmt.Errorf("engine.rangeReader: fetch deflate slice: %w", err)
	}
	defer clear(compData)

	fr := flate.NewReader(bytes.NewReader(compData))
	defer func() { _ = fr.Close() }()

	if start > 0 {
		if _, err := io.CopyN(io.Discard, fr, start); err != nil && err != io.EOF {
			return nil, fmt.Errorf("engine.rangeReader: skip %d: %w", start, err)
		}
	}
	out := make([]byte, length)
	n, err := io.ReadFull(fr, out)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		clear(out)
		return nil, fmt.Errorf("engine.rangeReader: inflate: %w", err)
	}
	return out[:n], nil
}
