package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type recordingBlobFetcher struct {
	mu      sync.Mutex
	data    []byte
	lengths []int64
}

func (f *recordingBlobFetcher) FetchBlobRange(_ context.Context, _ string, offset, length int64) ([]byte, error) {
	f.mu.Lock()
	f.lengths = append(f.lengths, length)
	f.mu.Unlock()
	if offset >= int64(len(f.data)) {
		return []byte{}, nil
	}
	end := offset + length
	if end > int64(len(f.data)) {
		end = int64(len(f.data))
	}
	out := make([]byte, end-offset)
	copy(out, f.data[offset:end])
	return out, nil
}

func TestStreamBounded512KBChunksAndFailClosedVault(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	paths, _ := config.ResolvePaths(dir)
	cfg := config.DefaultConfig(paths.DataDir)
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(dir, "normal_vfs.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = normalDB.Close() }()

	vaultDB := vfs.NewVaultDB(filepath.Join(dir, "vault_vfs.vdb"))
	mk := bytes.Repeat([]byte{0x11}, 32)
	if err := vaultDB.Unlock(ctx, mk); err != nil {
		t.Fatalf("vaultDB.Unlock failed: %v", err)
	}
	defer func() { _ = vaultDB.Lock() }()

	// 1.5 MB synthetic normal file
	payload := make([]byte, 3*engine.ChunkSize)
	_, _ = rand.Read(payload)
	now := time.Now().Unix()
	_, err = normalDB.DB().ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, created_at)
VALUES ('B-BIG', 'individual', 1001, 2, 10, ?, 1, ?)`, len(payload), now)
	if err != nil {
		t.Fatalf("insert blob failed: %v", err)
	}
	_, err = normalDB.DB().ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES ('n-big', 'root', 'movie.mp4', 'file', 'video/mp4', 'video', ?, 'B-BIG', 0, ?, ?)`, len(payload), now, now)
	if err != nil {
		t.Fatalf("insert node failed: %v", err)
	}

	fetcher := &recordingBlobFetcher{data: payload}
	token, _ := GenerateLaunchToken()
	srv, err := NewServer(Deps{
		Version: "0.3.0-test", Token: token, Paths: paths, Config: cfg,
		NormalDB: normalDB, VaultDB: vaultDB, BlobFetcher: fetcher, VaultKeyFn: nil,
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	addr, err := srv.Start(0)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer func() {
		shCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
	}()

	// Open-ended Range: bytes=0- must cap each response at maxOpenRangeBytes (1 MB) and fetch in <= 512 KB chunks.
	var got []byte
	for offset := int64(0); offset < int64(len(payload)); {
		req, _ := http.NewRequest(http.MethodGet, "http://"+addr.String()+"/api/v1/stream/normal/n-big", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET stream failed at offset %d: %v", offset, err)
		}
		chunk, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusPartialContent {
			t.Fatalf("expected 206 Partial Content, got %d", resp.StatusCode)
		}
		if int64(len(chunk)) > maxOpenRangeBytes {
			t.Fatalf("open-ended response exceeded maxOpenRangeBytes (%d): got %d", maxOpenRangeBytes, len(chunk))
		}
		if len(chunk) == 0 {
			t.Fatalf("unexpected empty chunk at offset %d", offset)
		}
		got = append(got, chunk...)
		offset += int64(len(chunk))
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("streamed bytes mismatch: got %d bytes, want %d bytes", len(got), len(payload))
	}
	if len(fetcher.lengths) < 2 {
		t.Fatalf("expected >= 2 bounded chunk fetches, got %v", fetcher.lengths)
	}
	for _, ln := range fetcher.lengths {
		if ln > streamBlockSize {
			t.Fatalf("fetch exceeded 512 KB streamBlockSize cap: %d", ln)
		}
	}

	// Vault stream with nil vaultKeyFn MUST fail closed with 423 Locked.
	vReq, _ := http.NewRequest(http.MethodGet, "http://"+addr.String()+"/api/v1/stream/vault/any", nil)
	vReq.Header.Set("Authorization", "Bearer "+token)
	vResp, err := http.DefaultClient.Do(vReq)
	if err != nil {
		t.Fatalf("GET vault stream failed: %v", err)
	}
	_ = vResp.Body.Close()
	if vResp.StatusCode != http.StatusLocked {
		t.Fatalf("expected 423 Locked when vaultKeyFn is nil, got %d", vResp.StatusCode)
	}
}
