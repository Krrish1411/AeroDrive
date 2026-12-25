package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/mount"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestWave3CopyPreservesMetadataAndRejectsFolder(t *testing.T) {
	baseURL, token, srv, cleanup := setupTestServer(t)
	defer cleanup()
	ctx := context.Background()
	db := srv.normalDB.DB()

	folder, err := vfs.CreateFolder(ctx, db, "fld-copy-1", "root", "SubFolder")
	if err != nil {
		t.Fatalf("CreateFolder failed: %v", err)
	}
	// Copying a folder into itself must return 400 INVALID_COPY_TARGET
	body, _ := json.Marshal(map[string]any{
		"drive":            "normal",
		"node_ids":         []string{folder.ID},
		"target_parent_id": folder.ID,
	})
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/nodes/copy", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("copy folder req failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for folder copy, got %d", resp.StatusCode)
	}

	// Copying a file inside a ZIP must preserve zip_offset, zip_comp_size, color
	_, err = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, zip_offset, zip_comp_size, zip_comp_method, color, is_trashed, created_at, updated_at)
VALUES ('file-zip-1', 'root', 'doc.txt', 'file', 'text/plain', 'doc', 120, 4096, 98, 8, '#06b6d4', 0, 1000, 1000)`)
	if err != nil {
		t.Fatalf("insert file failed: %v", err)
	}
	body2, _ := json.Marshal(map[string]any{
		"drive":            "normal",
		"node_ids":         []string{"file-zip-1"},
		"target_parent_id": folder.ID,
	})
	req2, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/nodes/copy", bytes.NewReader(body2))
	req2.Header.Set("Authorization", "Bearer "+token)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("copy file req failed: %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for file copy, got %d", resp2.StatusCode)
	}
	items, _, err := vfs.ListNodes(ctx, db, vfs.ListOptions{ParentID: folder.ID, Limit: 10})
	if err != nil || len(items) != 1 {
		t.Fatalf("expected 1 copied file in folder, got len=%d err=%v", len(items), err)
	}
	if items[0].ZipOffset != 4096 || items[0].ZipCompSize != 98 || items[0].Color != "#06b6d4" {
		t.Fatalf("copied metadata lost: zipOffset=%d zipCompSize=%d color=%q", items[0].ZipOffset, items[0].ZipCompSize, items[0].Color)
	}
}

func TestWave3UpdateCommandUsesMktempAndSHA256(t *testing.T) {
	cmd := buildTailoredCommand("arch", "AeroDrive-0.9.0-rc2-linux-amd64.pkg.tar.zst", "https://github.com/krrish1411/AeroDrive/releases/download/v0.9.0-rc2/AeroDrive-0.9.0-rc2-linux-amd64.pkg.tar.zst")
	if !strings.Contains(cmd, "mktemp -d") || !strings.Contains(cmd, "SHA256SUMS.txt") || !strings.Contains(cmd, "sha256sum -c") {
		t.Fatalf("expected mktemp + SHA256SUMS verification in update command, got: %s", cmd)
	}
}

func TestWave3VaultColorPreservedAndConcurrentPersistSafe(t *testing.T) {
	ctx := context.Background()
	vdb := vfs.NewVaultDB(filepath.Join(t.TempDir(), "vault.vdb"))
	key := bytes.Repeat([]byte{0x42}, 32)
	if err := vdb.Unlock(ctx, key); err != nil {
		t.Fatalf("Unlock failed: %v", err)
	}
	db, err := vdb.DB()
	if err != nil {
		t.Fatalf("DB failed: %v", err)
	}
	_, err = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, color, is_trashed, created_at, updated_at)
VALUES ('vf-1', 'vault_root', 'SecretFolder', 'folder', '', 'other', 0, '#10b981', 0, 1000, 1000)`)
	if err != nil {
		t.Fatalf("insert vault folder failed: %v", err)
	}

	// Concurrent Persist calls must serialize safely without temp-file collision
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if pErr := vdb.Persist(ctx, key); pErr != nil {
				errs <- pErr
			}
		}()
	}
	wg.Wait()
	close(errs)
	for pErr := range errs {
		t.Fatalf("concurrent VaultDB.Persist failed: %v", pErr)
	}

	_ = vdb.Lock()
	if err := vdb.Unlock(ctx, key); err != nil {
		t.Fatalf("re-Unlock failed: %v", err)
	}
	db2, _ := vdb.DB()
	got, err := vfs.GetNode(ctx, db2, "vf-1")
	if err != nil {
		t.Fatalf("GetNode after unlock failed: %v", err)
	}
	if got.Color != "#10b981" {
		t.Fatalf("expected vault folder color '#10b981' preserved across lock/unlock, got %q", got.Color)
	}
	_ = vdb.Lock()
}

func TestWave3ADVCTruncationDetected(t *testing.T) {
	key := bytes.Repeat([]byte{0x77}, 32)
	plain := bytes.Repeat([]byte("A"), crypto.ADVCPlainBlockSize*2)
	encReader, err := crypto.NewADVCEncryptReader(bytes.NewReader(plain), key)
	if err != nil {
		t.Fatalf("NewADVCEncryptReader failed: %v", err)
	}
	cipherAll, err := io.ReadAll(encReader)
	if err != nil {
		t.Fatalf("ReadAll failed: %v", err)
	}
	// Truncate exactly at block 1 boundary (header + 1 cipher block)
	truncated := cipherAll[:crypto.ADVCHeaderSize+crypto.ADVCCipherBlockSz]

	fetch := func(_ context.Context, offset, length int64) ([]byte, error) {
		if offset >= int64(len(truncated)) {
			return []byte{}, nil
		}
		end := offset + length
		if end > int64(len(truncated)) {
			end = int64(len(truncated))
		}
		return truncated[offset:end], nil
	}
	_, err = crypto.DecryptRange(context.Background(), fetch, key, 0, int64(len(plain)))
	if err == nil {
		t.Fatalf("expected ErrVaultTampered on block-boundary truncated ADVC file, got nil")
	}
}

func TestWave3SearchEscapesWildcards(t *testing.T) {
	_, _, srv, cleanup := setupTestServer(t)
	defer cleanup()
	ctx := context.Background()
	db := srv.normalDB.DB()

	_, _ = vfs.CreateFolder(ctx, db, "w1", "root", "100%_real")
	_, _ = vfs.CreateFolder(ctx, db, "w2", "root", "1000_fake")

	items, total, err := vfs.ListNodes(ctx, db, vfs.ListOptions{SearchQuery: "100%", Limit: 10})
	if err != nil {
		t.Fatalf("ListNodes search failed: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].Name != "100%_real" {
		t.Fatalf("expected only '100%%_real' to match literal '100%%', got total=%d items=%+v", total, items)
	}
}

func TestWave3MountCacheRestartable(t *testing.T) {
	c := mount.NewIdleFreeingLRUCache(1024*1024, 40*time.Millisecond, 20*time.Millisecond)
	c.Put("k1", []byte("hello"), false)
	c.Close()
	c.Restart()
	defer c.Close()
	c.Put("k2", []byte("world"), false)
	time.Sleep(110 * time.Millisecond)
	if _, ok := c.Get("k2"); ok {
		t.Fatalf("expected restarted LRU cache sweep loop to evict idle entry")
	}
}
