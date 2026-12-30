package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func newWave1TestServer(t *testing.T, extra func(*Deps)) (*Server, config.Paths) {
	t.Helper()
	ctx := context.Background()
	dataDir := t.TempDir()
	paths := config.Paths{DataDir: dataDir}
	ndb, err := vfs.OpenNormalDB(ctx, paths.NormalDBPath())
	if err != nil {
		t.Fatalf("open normal db: %v", err)
	}
	t.Cleanup(func() { _ = ndb.Close() })
	vdb := vfs.NewVaultDB(paths.VaultDBPath())
	t.Cleanup(func() { _ = vdb.Lock() })
	vh := crypto.NewVaultKeyHolder(15*time.Minute, nil)

	deps := Deps{
		Version:     "0.9.0-rc2",
		Token:       "test-token",
		Paths:       paths,
		Config:      config.DefaultConfig(dataDir),
		NormalDB:    ndb,
		VaultDB:     vdb,
		VaultHolder: vh,
	}
	if extra != nil {
		extra(&deps)
	}
	srv, err := NewServer(deps)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	return srv, paths
}

// TestVaultSetupRefusesWhenCloudVaultExists verifies Finding #2.
func TestVaultSetupRefusesWhenCloudVaultExists(t *testing.T) {
	var pathsRef config.Paths
	srv, paths := newWave1TestServer(t, func(d *Deps) {
		pathsRef = d.Paths
		d.SyncPullFn = func(_ context.Context) (tg.VFSPullResult, error) {
			// Simulate pulling an existing vault_header.json from Telegram cloud.
			_ = os.WriteFile(filepath.Join(pathsRef.DataDir, "vault_header.json"), []byte(`{"version":1}`), 0o600)
			return tg.VFSPullResult{VaultHeaderRestored: true}, nil
		}
	})
	_ = paths

	req := httptest.NewRequest(http.MethodPost, "/api/v1/vault/setup", bytes.NewBufferString(`{"password":"StrongPassword123!"}`))
	req.Header.Set("Authorization", "Bearer test-token")
	rr := httptest.NewRecorder()
	srv.handleVaultSetup(rr, req)

	if rr.Code != http.StatusConflict {
		t.Fatalf("Finding #2 regression: expected 409 Conflict when cloud vault exists, got %d (%s)", rr.Code, rr.Body.String())
	}
}

// TestUploadLocalDirDeduplicatesIdenticalFiles verifies Finding #6.
func TestUploadLocalDirDeduplicatesIdenticalFiles(t *testing.T) {
	var commitCalls atomic.Int32
	srv, _ := newWave1TestServer(t, func(d *Deps) {
		d.CommitVol = func(_ context.Context, _ string, r io.Reader) (string, int64, int64, int64, error) {
			_, _ = io.Copy(io.Discard, r)
			n := commitCalls.Add(1)
			return "blob-1", 1001, 2, int64(500 + n), nil
		}
	})

	dir := t.TempDir()
	content := []byte("identical file content for dedup test")
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), content, 0o600)
	_ = os.WriteFile(filepath.Join(dir, "b.txt"), content, 0o600)

	payload, _ := json.Marshal(map[string]any{"drive": "normal", "parent_id": "root", "dir_path": dir})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/transfers/upload-local-dir", bytes.NewReader(payload))
	rr := httptest.NewRecorder()
	srv.handleUploadLocalDir(rr, req)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted, got %d: %s", rr.Code, rr.Body.String())
	}

	// Wait for background goroutine to finish both files.
	deadline := time.Now().Add(3 * time.Second)
	var fileCount int
	for time.Now().Before(deadline) {
		_ = srv.normalDB.DB().QueryRow(`SELECT COUNT(*) FROM nodes WHERE node_type = 'file'`).Scan(&fileCount)
		if fileCount == 2 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if fileCount != 2 {
		t.Fatalf("Finding #6 regression: expected 2 file nodes for identical files, got %d", fileCount)
	}
	var refCount int
	if err := srv.normalDB.DB().QueryRow(`SELECT ref_count FROM blobs WHERE id = 'blob-1'`).Scan(&refCount); err != nil {
		t.Fatalf("query blob ref_count: %v", err)
	}
	if refCount != 2 {
		t.Fatalf("expected ref_count=2 on deduplicated blob, got %d", refCount)
	}
	if commitCalls.Load() != 1 {
		t.Fatalf("expected 1 Telegram upload for 2 identical files, got %d", commitCalls.Load())
	}
}

// TestPermanentDeleteDeletesTelegramAndQueuesRetry verifies Finding #7.
func TestPermanentDeleteDeletesTelegramAndQueuesRetry(t *testing.T) {
	failOnce := true
	var deletedIDs []int
	srv, _ := newWave1TestServer(t, func(d *Deps) {
		d.DeleteMessages = func(_ context.Context, _ int64, msgIDs []int) error {
			if failOnce {
				failOnce = false
				return errors.New("temporary network error")
			}
			deletedIDs = append(deletedIDs, msgIDs...)
			return nil
		}
	})

	ctx := context.Background()
	_, err := srv.normalDB.DB().ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at)
VALUES ('b-del', 'individual', 9999, 2, 777, 100, 1, 0, 0, 1000)`)
	if err != nil {
		t.Fatalf("seed blob: %v", err)
	}
	_, err = srv.normalDB.DB().ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES ('n-del', 'root', 'gone.txt', 'file', 'text/plain', 'doc', 100, 'b-del', 1, 1000, 1000)`)
	if err != nil {
		t.Fatalf("seed node: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/nodes/delete", bytes.NewBufferString(`{"drive":"normal","node_ids":["n-del"]}`))
	rr := httptest.NewRecorder()
	srv.handleDeleteNodes(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rr.Code, rr.Body.String())
	}

	// First attempt failed -> must be queued in pending_tg_deletes.
	var pending int
	_ = srv.localStateDB().QueryRow(`SELECT COUNT(*) FROM pending_tg_deletes WHERE channel_id = 9999 AND message_id = 777`).Scan(&pending)
	if pending != 1 {
		t.Fatalf("Finding #7 regression: failed Telegram delete not queued (pending=%d)", pending)
	}

	// Drain retry queue -> must call DeleteMessages and clear pending_tg_deletes.
	drained := srv.DrainPendingTelegramDeletes(ctx)
	if drained != 1 || len(deletedIDs) != 1 || deletedIDs[0] != 777 {
		t.Fatalf("expected 1 drained delete for msg 777, got drained=%d deletedIDs=%v", drained, deletedIDs)
	}
	_ = srv.localStateDB().QueryRow(`SELECT COUNT(*) FROM pending_tg_deletes`).Scan(&pending)
	if pending != 0 {
		t.Fatalf("expected pending_tg_deletes empty after drain, got %d", pending)
	}
}
