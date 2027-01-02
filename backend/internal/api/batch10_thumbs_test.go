package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type chunkedEmptyFetcher struct {
	first []byte
	calls atomic.Int32
}

func (f *chunkedEmptyFetcher) FetchBlobRange(_ context.Context, _ string, off, _ int64) ([]byte, error) {
	n := f.calls.Add(1)
	if n == 1 && off == 0 {
		out := make([]byte, len(f.first))
		copy(out, f.first)
		return out, nil
	}
	return nil, nil
}

func makePNGHeader(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A})
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], 13)
	buf.Write(lenBuf[:])
	var ihdr bytes.Buffer
	ihdr.WriteString("IHDR")
	var dim [4]byte
	binary.BigEndian.PutUint32(dim[:], w)
	ihdr.Write(dim[:])
	binary.BigEndian.PutUint32(dim[:], h)
	ihdr.Write(dim[:])
	ihdr.Write([]byte{8, 6, 0, 0, 0}) // 8-bit RGBA
	buf.Write(ihdr.Bytes())
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], crc32.ChecksumIEEE(ihdr.Bytes()))
	buf.Write(crcBuf[:])
	return buf.Bytes()
}

func TestFallbackEmptyChunkReturnsUnexpectedEOF(t *testing.T) {
	srv, ndb, _, _ := newBatch08TestServer(t)
	sqlDB := ndb.DB()
	jpegHead := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0x11}, engine.ChunkSize-4)...)
	srv.blobFetcher = &chunkedEmptyFetcher{first: jpegHead}
	totalSize := int64(engine.ChunkSize + 1024)
	now := time.Now().Unix()
	if _, err := sqlDB.Exec(`INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, created_at)
		VALUES ('blob-mh05', 'individual', 1, 1, 1, ?, 'h-mh05', 1, ?)`, totalSize, now); err != nil {
		t.Fatalf("insert blob: %v", err)
	}
	if _, err := sqlDB.Exec(`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, created_at, updated_at)
		VALUES ('n-mh05', ?, 'photo.jpg', 'file', 'image/jpeg', 'photo', ?, 'blob-mh05', ?, ?)`, vfs.NormalRootID, totalSize, now, now); err != nil {
		t.Fatalf("insert node: %v", err)
	}
	node, err := vfs.GetNode(context.Background(), sqlDB, "n-mh05")
	if err != nil {
		t.Fatalf("GetNode: %v", err)
	}
	tb, _, callErr, _ := srv.generateThumbFallbackBytes(context.Background(), sqlDB, node, "normal", false, false, false, nil)
	if !errors.Is(callErr, io.ErrUnexpectedEOF) {
		t.Fatalf("M-H05: expected io.ErrUnexpectedEOF on (nil,nil) chunk, got callErr=%v len=%d", callErr, len(tb))
	}
	if len(tb) != 0 {
		t.Fatalf("M-H05: expected empty thumbBytes on truncated fetch, got %d", len(tb))
	}
}

func TestFallbackRejectsDecompressionBombPassthrough(t *testing.T) {
	srv, ndb, _, _ := newBatch08TestServer(t)
	sqlDB := ndb.DB()
	bomb := makePNGHeader(20000, 20000)
	srv.blobFetcher = &packTestFetcher{data: bomb}
	now := time.Now().Unix()
	if _, err := sqlDB.Exec(`INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, created_at)
		VALUES ('blob-bomb', 'individual', 1, 1, 1, ?, 'h-bomb', 1, ?)`, len(bomb), now); err != nil {
		t.Fatalf("insert blob: %v", err)
	}
	if _, err := sqlDB.Exec(`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, created_at, updated_at)
		VALUES ('n-bomb', ?, 'bomb.png', 'file', 'image/png', 'photo', ?, 'blob-bomb', ?, ?)`, vfs.NormalRootID, len(bomb), now, now); err != nil {
		t.Fatalf("insert node: %v", err)
	}
	node, err := vfs.GetNode(context.Background(), sqlDB, "n-bomb")
	if err != nil {
		t.Fatalf("GetNode: %v", err)
	}
	tb, _, callErr, genErr := srv.generateThumbFallbackBytes(context.Background(), sqlDB, node, "normal", false, false, false, nil)
	if len(tb) != 0 || callErr != nil || !errors.Is(genErr, thumbs.ErrThumbTooLarge) {
		t.Fatalf("M2-H29: expected bomb rejected without passthrough, got len=%d callErr=%v genErr=%v", len(tb), callErr, genErr)
	}
}

type shortOrPanicFetcher struct {
	panicFirst atomic.Bool
	calls      atomic.Int32
}

func (s *shortOrPanicFetcher) FetchBlobRange(_ context.Context, _ string, _, _ int64) ([]byte, error) {
	if s.panicFirst.CompareAndSwap(true, false) {
		panic("boom")
	}
	s.calls.Add(1)
	time.Sleep(15 * time.Millisecond)
	return []byte("short"), nil
}

func TestFetchNormalPackCachedBoundedRetryAndPanicSafe(t *testing.T) {
	purgeAllPackCache()
	f := &shortOrPanicFetcher{}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, errs[0] = fetchNormalPackCached(context.Background(), f, "pack-short", 100)
	}()
	go func() {
		defer wg.Done()
		time.Sleep(3 * time.Millisecond)
		_, errs[1] = fetchNormalPackCached(context.Background(), f, "pack-short", 1024)
	}()
	wg.Wait()
	if errs[1] == nil {
		t.Fatal("M2-H32: expected waiter error when retry also returns short pack")
	}
	if f.calls.Load() > 2 {
		t.Fatalf("M2-H32: expected at most 2 fetch calls (1 retry), got %d", f.calls.Load())
	}

	// Panic safety: subsequent caller must not hang.
	f.panicFirst.Store(true)
	_, pErr := fetchNormalPackCached(context.Background(), f, "pack-panic", 5)
	if pErr == nil {
		t.Fatal("M2-H32: expected error on fetcher panic")
	}
	got, err := fetchNormalPackCached(context.Background(), f, "pack-panic", 5)
	if err != nil || string(got) != "short" {
		t.Fatalf("M2-H32: expected recovery after panic, got %q err=%v", string(got), err)
	}
	purgeAllPackCache()
}

func TestSniffThumbMIMEAndDecodeBudgetCap(t *testing.T) {
	if got := sniffThumbMIME([]byte("GIF89a...")); got != "image/gif" {
		t.Fatalf("M-M25: GIF got %q", got)
	}
	if got := sniffThumbMIME([]byte("RIFF\x10\x00\x00\x00WEBP")); got != "image/webp" {
		t.Fatalf("M-M25: WEBP got %q", got)
	}
	if got := sniffThumbMIME([]byte("unknown-bytes")); got != "application/octet-stream" {
		t.Fatalf("M-M25: unknown got %q", got)
	}

	srv, _, _, _ := newBatch08TestServer(t)
	srv.cfgMu.Lock()
	srv.cfg.RAMCapMB = 64
	srv.cfgMu.Unlock()
	if _, err := srv.acquireThumbDecodeBudget(context.Background(), 64<<20); !errors.Is(err, thumbs.ErrThumbTooLarge) {
		t.Fatalf("M2-M54: expected ErrThumbTooLarge when need > half RAM cap, got %v", err)
	}
}
