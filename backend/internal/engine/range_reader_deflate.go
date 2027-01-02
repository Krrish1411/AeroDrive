package engine

import (
	"compress/flate"
	"context"
	"fmt"
	"io"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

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

// OpenDeflateStream opens a single sequential streaming flate.ReadCloser positioned at start
// so callers streaming a DEFLATE zip_entry read sequentially without re-decompressing from byte 0.
func OpenDeflateStream(
	ctx context.Context,
	node vfs.Node,
	fetcher BlobRangeFetcher,
	masterKey []byte,
	start int64,
) (io.ReadCloser, error) {
	if node.BlobID == nil || *node.BlobID == "" {
		return nil, fmt.Errorf("engine.openDeflateStream: node %s has no blob_id", node.ID)
	}
	if start < 0 || start > node.SizeBytes {
		return nil, fmt.Errorf("engine.openDeflateStream: invalid start=%d size=%d", start, node.SizeBytes)
	}
	blobID := *node.BlobID
	isEncrypted := len(masterKey) == crypto.VaultKeySize
	rawFetch := func(c context.Context, off, ln int64) ([]byte, error) {
		if isEncrypted {
			return readEncryptedRange(c, blobID, fetcher, masterKey, off, ln, 0)
		}
		return fetcher.FetchBlobRange(c, blobID, off, ln)
	}
	src := &chunkedRangeReader{
		ctx:       ctx,
		fetch:     rawFetch,
		offset:    node.ZipOffset,
		remaining: node.ZipCompSize,
		chunkSize: 512 * 1024,
	}
	fr := flate.NewReader(src)
	if start > 0 {
		if _, err := io.CopyN(io.Discard, fr, start); err != nil && err != io.EOF {
			_ = fr.Close()
			return nil, fmt.Errorf("engine.openDeflateStream: skip %d: %w", start, err)
		}
	}
	return fr, nil
}
