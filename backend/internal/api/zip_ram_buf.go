package api

import (
	"fmt"
	"io"
	"math"
)

const ramZipChunkSize = 512 * 1024

// cappedRAMZipBuf stores bytes in fixed-size 512 KB chunks so peak live allocation
// never spikes to 1.5x the configured RAM budget from slice doubling.
type cappedRAMZipBuf struct {
	chunks [][]byte
	length int64
	max    int64
}

func (b *cappedRAMZipBuf) Write(p []byte) (int, error) {
	needed := b.length + int64(len(p))
	if needed > b.max {
		return 0, fmt.Errorf("vault ZIP bundle exceeds RAM budget (%d MB); upload individual files instead", b.max>>20)
	}
	rem := p
	for len(rem) > 0 {
		if len(b.chunks) == 0 || len(b.chunks[len(b.chunks)-1]) == ramZipChunkSize {
			alloc := ramZipChunkSize
			if left := b.max - b.length; left < int64(alloc) {
				alloc = int(left)
			}
			b.chunks = append(b.chunks, make([]byte, 0, alloc))
		}
		last := b.chunks[len(b.chunks)-1]
		space := cap(last) - len(last)
		if space > len(rem) {
			space = len(rem)
		}
		last = append(last, rem[:space]...)
		b.chunks[len(b.chunks)-1] = last
		b.length += int64(space)
		rem = rem[space:]
	}
	return len(p), nil
}

func (b *cappedRAMZipBuf) clearAll() {
	for _, ch := range b.chunks {
		clear(ch[:cap(ch)])
	}
	b.chunks = nil
	b.length = 0
}

type chunkedRAMReader struct {
	buf *cappedRAMZipBuf
	pos int64
}

func (r *chunkedRAMReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fmt.Errorf("negative offset")
	}
	if off >= r.buf.length {
		return 0, io.EOF
	}
	total := 0
	cur := off
	for total < len(p) && cur < r.buf.length {
		idx := int(cur / ramZipChunkSize)
		inChunk := int(cur % ramZipChunkSize)
		if idx >= len(r.buf.chunks) {
			break
		}
		ch := r.buf.chunks[idx]
		if inChunk >= len(ch) {
			break
		}
		n := copy(p[total:], ch[inChunk:])
		total += n
		cur += int64(n)
	}
	if total < len(p) {
		return total, io.EOF
	}
	return total, nil
}

func (r *chunkedRAMReader) Read(p []byte) (int, error) {
	n, err := r.ReadAt(p, r.pos)
	r.pos += int64(n)
	return n, err
}

func (r *chunkedRAMReader) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		if (offset > 0 && r.pos > math.MaxInt64-offset) || (offset < 0 && r.pos < math.MinInt64-offset) {
			return 0, fmt.Errorf("seek offset overflow")
		}
		next = r.pos + offset
	case io.SeekEnd:
		if (offset > 0 && r.buf.length > math.MaxInt64-offset) || (offset < 0 && r.buf.length < math.MinInt64-offset) {
			return 0, fmt.Errorf("seek offset overflow")
		}
		next = r.buf.length + offset
	default:
		return 0, fmt.Errorf("invalid whence")
	}
	if next < 0 {
		return 0, fmt.Errorf("negative position")
	}
	r.pos = next
	return next, nil
}
