package api

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type staticThumbBlobFetcher struct {
	data []byte
}

func (f *staticThumbBlobFetcher) FetchBlobRange(_ context.Context, _ string, offset, length int64) ([]byte, error) {
	if offset >= int64(len(f.data)) {
		return []byte{}, nil
	}
	end := min(int64(len(f.data)), offset+length)
	out := make([]byte, end-offset)
	copy(out, f.data[offset:end])
	return out, nil
}

func TestCoalescedVaultThumbFallbackNoRace(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	paths, _ := config.ResolvePaths(dir)
	cfg := config.DefaultConfig(paths.DataDir)
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(dir, "normal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = normalDB.Close() }()
	vaultDB := vfs.NewVaultDB(filepath.Join(dir, "vault.vdb"))
	mk := bytes.Repeat([]byte{0x42}, crypto.VaultKeySize)
	if err := vaultDB.Unlock(ctx, mk); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = vaultDB.Lock() }()

	// Encrypt tiny valid JPEG bytes as a Vault photo.
	jpegBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0xFF, 0xD9}
	encR, err := crypto.NewADVCEncryptReader(bytes.NewReader(jpegBytes), mk)
	if err != nil {
		t.Fatal(err)
	}
	var cipherBuf bytes.Buffer
	_, _ = cipherBuf.ReadFrom(encR)
	vSQL, err := vaultDB.DB()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	if _, err := vSQL.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, is_encrypted, created_at) VALUES ('VB1', 'vault_volume', 1, 2, 3, ?, 1, 1, ?)`, cipherBuf.Len(), now); err != nil {
		t.Fatal(err)
	}
	if _, err := vSQL.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('vn1', 'root', 'pic.jpg', 'file', 'image/jpeg', 'photo', ?, 'VB1', 0, ?, ?)`, len(jpegBytes), now, now); err != nil {
		t.Fatal(err)
	}

	token, _ := GenerateLaunchToken()
	srv, err := NewServer(Deps{
		Version: "test", Token: token, Paths: paths, Config: cfg,
		NormalDB: normalDB, VaultDB: vaultDB, BlobFetcher: &staticThumbBlobFetcher{data: cipherBuf.Bytes()},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		shCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
	}()

	const workers = 6
	var wg sync.WaitGroup
	results := make([][]byte, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/api/v1/thumbs/vault/vn1", nil)
			rec := httptest.NewRecorder()
			srv.serveThumbFallback(rec, req, vSQL, "vault", "vn1", "", sql.NullString{}, mk)
			if rec.Code != http.StatusOK {
				t.Errorf("worker %d expected 200, got %d", idx, rec.Code)
				return
			}
			results[idx] = rec.Body.Bytes()
		}(i)
	}
	wg.Wait()
	for i := 1; i < workers; i++ {
		if !bytes.Equal(results[0], results[i]) || len(results[i]) == 0 {
			t.Fatalf("worker %d got mismatched/empty vault thumb bytes", i)
		}
	}
}
