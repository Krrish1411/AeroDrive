package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type fakeThumbBlobFetcher struct {
	data map[string][]byte
}

func (f fakeThumbBlobFetcher) FetchBlobRange(_ context.Context, blobID string, offset, length int64) ([]byte, error) {
	b := f.data[blobID]
	if offset >= int64(len(b)) {
		return nil, io.EOF
	}
	end := min(offset+length, int64(len(b)))
	out := make([]byte, end-offset)
	copy(out, b[offset:end])
	return out, nil
}

func TestThumbRouteOfflineCachedMissAndVaultLocked(t *testing.T) {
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
	cache := thumbs.NewThumbCache(filepath.Join(dir, "thumb_cache"), 1024*1024, 1024*1024)
	cache.Put("normal", "cached-1", []byte("RIFF\x00\x00\x00\x00WEBP_OK"))

	token, _ := GenerateLaunchToken()
	srv, err := NewServer(Deps{
		Version: "0.4.1-test", Token: token, Paths: paths, Config: cfg,
		NormalDB: normalDB, VaultDB: vaultDB, ThumbCache: cache, VaultKeyFn: nil,
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	srv.SetNetworkOffline(true)

	addr, err := srv.Start(0)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer func() {
		shCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
	}()

	// 1. Cached thumbnail serves 200 OK even while offline.
	req, _ := http.NewRequest(http.MethodGet, "http://"+addr.String()+"/api/v1/thumbs/normal/cached-1?token="+token, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET cached thumb failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/webp" {
		t.Fatalf("expected 200 image/webp for cached thumb offline, got %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	// 2. Uncached thumbnail returns 404 immediately while offline.
	mReq, _ := http.NewRequest(http.MethodGet, "http://"+addr.String()+"/api/v1/thumbs/normal/missing-1?token="+token, nil)
	mResp, err := http.DefaultClient.Do(mReq)
	if err != nil {
		t.Fatalf("GET missing thumb failed: %v", err)
	}
	_ = mResp.Body.Close()
	if mResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for uncached thumb offline, got %d", mResp.StatusCode)
	}

	// 3. Vault thumbnail fails closed with 423 Locked when vaultKeyFn is nil.
	vReq, _ := http.NewRequest(http.MethodGet, "http://"+addr.String()+"/api/v1/thumbs/vault/secret-1?token="+token, nil)
	vResp, err := http.DefaultClient.Do(vReq)
	if err != nil {
		t.Fatalf("GET vault thumb failed: %v", err)
	}
	_ = vResp.Body.Close()
	if vResp.StatusCode != http.StatusLocked {
		t.Fatalf("expected 423 Locked for vault thumb, got %d", vResp.StatusCode)
	}
}

func TestZipEntryThumbsDoNotCollide(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	paths, _ := config.ResolvePaths(dir)
	cfg := config.DefaultConfig(paths.DataDir)
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(dir, "normal_vfs.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = normalDB.Close() }()

	now := time.Now().Unix()
	if _, err := normalDB.DB().ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, is_encrypted, created_at)
VALUES ('zip-blob-1', 'zip_volume', 100, 0, 1, 2048, 'shared-zip-hash', 2, 0, ?),
       ('tp-blob-1', 'thumb_pack', 100, 0, 2, 64, 'tp-hash-1', 1, 0, ?),
       ('tp-blob-2', 'thumb_pack', 100, 0, 3, 64, 'tp-hash-2', 1, 0, ?)`, now, now, now); err != nil {
		t.Fatalf("insert blobs: %v", err)
	}
	if _, err := normalDB.DB().ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, category, mime_type, size_bytes, blob_id, thumb_blob_id, thumb_offset, thumb_size, is_trashed, created_at, updated_at)
VALUES ('ze-1', 'root', 'a.jpg', 'zip_entry', 'photo', 'image/jpeg', 100, 'zip-blob-1', 'tp-blob-1', 0, 16, 1, ?, ?),
       ('ze-2', 'root', 'b.jpg', 'zip_entry', 'photo', 'image/jpeg', 100, 'zip-blob-1', 'tp-blob-2', 0, 16, 1, ?, ?)`, now, now, now, now); err != nil {
		t.Fatalf("insert zip_entry nodes: %v", err)
	}

	thumbA := []byte("RIFF\x00\x00\x00\x00WEBP_AAA")
	thumbB := []byte("RIFF\x00\x00\x00\x00WEBP_BBB")
	fetcher := fakeThumbBlobFetcher{data: map[string][]byte{"tp-blob-1": thumbA, "tp-blob-2": thumbB}}
	cache := thumbs.NewThumbCache(filepath.Join(dir, "thumb_cache"), 1024*1024, 1024*1024)
	token, _ := GenerateLaunchToken()
	srv, err := NewServer(Deps{
		Version: "0.9.0-rc20", Token: token, Paths: paths, Config: cfg,
		NormalDB: normalDB, VaultDB: vfs.NewVaultDB(filepath.Join(dir, "vault_vfs.vdb")),
		ThumbCache: cache, BlobFetcher: fetcher,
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

	getThumb := func(id string) []byte {
		req, _ := http.NewRequest(http.MethodGet, "http://"+addr.String()+"/api/v1/thumbs/normal/"+id+"?token="+token, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET thumb %s failed: %v", id, err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d", id, resp.StatusCode)
		}
		b, _ := io.ReadAll(resp.Body)
		return b
	}

	gotA := getThumb("ze-1")
	gotB := getThumb("ze-2")
	if !bytes.Equal(gotA, thumbA) || !bytes.Equal(gotB, thumbB) || bytes.Equal(gotA, gotB) {
		t.Fatalf("zip_entry thumbs collided: gotA=%q gotB=%q", gotA, gotB)
	}
}
