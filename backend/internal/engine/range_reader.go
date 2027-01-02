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
	vaultHeaderMu       sync.Mutex
	vaultHeaderCache    = make(map[string]crypto.ADVCHeader)
	vaultHeaderLRUOrder []string
)

// ClearVaultHeaderCache zeroes and evicts all cached ADVC headers in volatile RAM.
func ClearVaultHeaderCache() {
	vaultHeaderMu.Lock()
	for k, h := range vaultHeaderCache {
		clear(h.FileSalt[:])
		clear(h.NoncePrefix[:])
		delete(vaultHeaderCache, k)
	}
	vaultHeaderLRUOrder = nil
	vaultHeaderMu.Unlock()
}

func touchVaultHeaderLRULocked(key string) {
	for i, k := range vaultHeaderLRUOrder {
		if k == key {
			vaultHeaderLRUOrder = append(vaultHeaderLRUOrder[:i], vaultHeaderLRUOrder[i+1:]...)
			break
		}
	}
	vaultHeaderLRUOrder = append(vaultHeaderLRUOrder, key)
}

func cacheADVCHeader(blobID string, hdr crypto.ADVCHeader) {
	vaultHeaderMu.Lock()
	for len(vaultHeaderCache) >= maxVaultHeaderCacheEntries && len(vaultHeaderLRUOrder) > 0 {
		evict := vaultHeaderLRUOrder[0]
		vaultHeaderLRUOrder = vaultHeaderLRUOrder[1:]
		if old, ok := vaultHeaderCache[evict]; ok {
			clear(old.FileSalt[:])
			clear(old.NoncePrefix[:])
			delete(vaultHeaderCache, evict)
		}
	}
	vaultHeaderCache[blobID] = hdr
	touchVaultHeaderLRULocked(blobID)
	vaultHeaderMu.Unlock()
}

func getOrFetchADVCHeader(ctx context.Context, blobID string, fetcher BlobRangeFetcher) (crypto.ADVCHeader, error) {
	vaultHeaderMu.Lock()
	if h, ok := vaultHeaderCache[blobID]; ok {
		touchVaultHeaderLRULocked(blobID)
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
	cacheADVCHeader(blobID, hdr)
	return hdr, nil
}

func readEncryptedRange(ctx context.Context, blobID string, fetcher BlobRangeFetcher, masterKey []byte, off, ln, plainTotalSize int64) ([]byte, error) {
	clampCipher := func(cOff, cLen int64) int64 {
		if plainTotalSize <= 0 {
			return cLen
		}
		maxCipher := crypto.EncryptedSize(plainTotalSize)
		if cOff >= maxCipher {
			return 0
		}
		if cOff+cLen > maxCipher {
			return maxCipher - cOff
		}
		return cLen
	}
	vaultHeaderMu.Lock()
	hdr, cached := vaultHeaderCache[blobID]
	vaultHeaderMu.Unlock()
	if cached {
		return crypto.DecryptRangeWithHeader(ctx, func(cCtx context.Context, cOff, cLen int64) ([]byte, error) {
			cl := clampCipher(cOff, cLen)
			if cl <= 0 {
				return []byte{}, nil
			}
			return fetcher.FetchBlobRange(cCtx, blobID, cOff, cl)
		}, masterKey, hdr, off, ln)
	}
	if off == 0 && ln > 0 {
		endBlock := (ln - 1) / int64(crypto.ADVCPlainBlockSize)
		totalCipher := clampCipher(0, int64(crypto.ADVCHeaderSize)+(endBlock+1)*int64(crypto.ADVCCipherBlockSz))
		raw, err := fetcher.FetchBlobRange(ctx, blobID, 0, totalCipher)
		if err != nil {
			return nil, fmt.Errorf("engine.rangeReader: fetch ADVC initial range: %w", err)
		}
		defer clear(raw)
		hdr, err = crypto.ParseADVCHeader(raw)
		if err != nil {
			return nil, err
		}
		cacheADVCHeader(blobID, hdr)
		return crypto.DecryptRangeWithHeader(ctx, func(_ context.Context, cOff, cLen int64) ([]byte, error) {
			if cOff < 0 || cOff >= int64(len(raw)) {
				return []byte{}, nil
			}
			end := min(int64(len(raw)), cOff+cLen)
			out := make([]byte, end-cOff)
			copy(out, raw[cOff:end])
			return out, nil
		}, masterKey, hdr, 0, ln)
	}
	hdr, err := getOrFetchADVCHeader(ctx, blobID, fetcher)
	if err != nil {
		return nil, err
	}
	return crypto.DecryptRangeWithHeader(ctx, func(cCtx context.Context, cOff, cLen int64) ([]byte, error) {
		cl := clampCipher(cOff, cLen)
		if cl <= 0 {
			return []byte{}, nil
		}
		return fetcher.FetchBlobRange(cCtx, blobID, cOff, cl)
	}, masterKey, hdr, off, ln)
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
	if length > node.SizeBytes-start {
		length = node.SizeBytes - start
	}

	blobID := *node.BlobID
	isEncrypted := len(masterKey) == crypto.VaultKeySize

	rawFetch := func(ctx context.Context, off, ln int64) ([]byte, error) {
		if isEncrypted {
			var plainTotal int64
			if node.NodeType != "zip_entry" {
				plainTotal = node.SizeBytes
			}
			return readEncryptedRange(ctx, blobID, fetcher, masterKey, off, ln, plainTotal)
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

	// DEFLATE zip_entry: stream compressed chunks for entries > 2 MB to avoid buffering in RAM.
	const deflateStreamThreshold = int64(2 << 20)
	var srcReader io.Reader
	if node.ZipCompSize > deflateStreamThreshold {
		srcReader = &chunkedRangeReader{
			ctx:       ctx,
			fetch:     rawFetch,
			offset:    node.ZipOffset,
			remaining: node.ZipCompSize,
			chunkSize: 512 * 1024,
		}
	} else {
		compData, err := rawFetch(ctx, node.ZipOffset, node.ZipCompSize)
		if err != nil {
			return nil, fmt.Errorf("engine.rangeReader: fetch deflate slice: %w", err)
		}
		defer clear(compData)
		srcReader = bytes.NewReader(compData)
	}

	fr := flate.NewReader(srcReader)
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

type chunkedRangeReader struct {
	ctx       context.Context
	fetch     func(ctx context.Context, off, ln int64) ([]byte, error)
	offset    int64
	remaining int64
	chunkSize int64
	buf       []byte
	pos       int
}

func (r *chunkedRangeReader) Read(p []byte) (int, error) {
	if r.pos < len(r.buf) {
		n := copy(p, r.buf[r.pos:])
		r.pos += n
		if r.pos >= len(r.buf) {
			clear(r.buf)
			r.buf = nil
			r.pos = 0
		}
		return n, nil
	}
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	ln := min(r.remaining, r.chunkSize)
	chunk, err := r.fetch(r.ctx, r.offset, ln)
	if err != nil {
		return 0, err
	}
	if len(chunk) == 0 {
		return 0, io.EOF
	}
	r.offset += int64(len(chunk))
	r.remaining -= int64(len(chunk))
	n := copy(p, chunk)
	if n < len(chunk) {
		r.buf = chunk
		r.pos = n
	} else {
		clear(chunk)
	}
	return n, nil
}
