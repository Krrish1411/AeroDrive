package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func newBatch08TestServer(t *testing.T) (*Server, *vfs.NormalDB, *vfs.VaultDB, *crypto.VaultKeyHolder) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(dir, "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	t.Cleanup(func() { _ = ndb.Close() })
	vdb := vfs.NewVaultDB(filepath.Join(dir, "vault.vdb"))
	holder := crypto.NewVaultKeyHolder(time.Minute, nil)
	srv, err := NewServer(Deps{
		Version:     "0.9.0-rc43",
		Token:       "test-token",
		Paths:       config.Paths{DataDir: dir},
		NormalDB:    ndb,
		VaultDB:     vdb,
		VaultHolder: holder,
		VaultKeyFn:  func() ([]byte, error) { return holder.CopyKey() },
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })
	return srv, ndb, vdb, holder
}

func TestLocalDirZipUploadOrphanCleanupAndIncompleteGuard(t *testing.T) {
	srv, ndb, _, _ := newBatch08TestServer(t)
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(srcFile, []byte("hello batch 08"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}

	// M-H03: non-cancel upload error with chatID/msgID must queue delete.
	var mu sync.Mutex
	var deletedMsgIDs []int
	srv.deleteMsgs = func(_ context.Context, _ int64, msgIDs []int) error {
		mu.Lock()
		deletedMsgIDs = append(deletedMsgIDs, msgIDs...)
		mu.Unlock()
		return nil
	}
	srv.commitVol = func(_ context.Context, _ string, r io.Reader) (string, int64, int64, int64, error) {
		_, _ = io.Copy(io.Discard, r)
		return "B-FAIL", 1001, 2, 777, errors.New("simulated network failure")
	}
	srv.runLocalDirZipUpload("zf-err", "normal", vfs.NormalRootID, dir, "err-bundle", ndb.DB(), nil, 0, []string{srcFile}, nil)

	mu.Lock()
	gotDeleted := append([]int(nil), deletedMsgIDs...)
	mu.Unlock()
	if len(gotDeleted) != 1 || gotDeleted[0] != 777 {
		t.Fatalf("M-H03: expected orphan msgID 777 deleted, got %v", gotDeleted)
	}

	// M-H04: incomplete confirmation (empty blobID / zero msgID) must NOT commit DB rows.
	srv.commitVol = func(_ context.Context, _ string, r io.Reader) (string, int64, int64, int64, error) {
		_, _ = io.Copy(io.Discard, r)
		return "", 1001, 2, 0, nil
	}
	srv.runLocalDirZipUpload("zf-inc", "normal", vfs.NormalRootID, dir, "inc-bundle", ndb.DB(), nil, 0, []string{srcFile}, nil)
	var cnt int
	if err := ndb.DB().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM nodes WHERE id = 'zf-inc'`).Scan(&cnt); err != nil {
		t.Fatalf("query node: %v", err)
	}
	if cnt != 0 {
		t.Fatalf("M-H04: expected no ghost zip_folder row committed, got %d", cnt)
	}
}

func TestRepackEndpointRejectsConcurrentInFlight(t *testing.T) {
	srv, _, _, _ := newBatch08TestServer(t)
	release, ok := srv.tryAcquireRepackLock("normal", "blob-busy")
	if !ok {
		t.Fatal("expected initial repack lock acquire to succeed")
	}
	defer release()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/repack/blob-busy?drive=normal", nil)
	req.SetPathValue("blobId", "blob-busy")
	rec := httptest.NewRecorder()
	srv.handleRepackVolume(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 REPACK_IN_PROGRESS, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("REPACK_IN_PROGRESS")) {
		t.Fatalf("expected REPACK_IN_PROGRESS error code, got %s", rec.Body.String())
	}
}

func TestCommitUploadedNodeVaultEpochMismatchAborts(t *testing.T) {
	srv, _, vdb, holder := newBatch08TestServer(t)
	ctx := context.Background()
	mk := bytes.Repeat([]byte{0x42}, crypto.VaultKeySize)
	if err := holder.Unlock(mk); err != nil {
		t.Fatalf("holder.Unlock: %v", err)
	}
	if err := vdb.Unlock(ctx, mk); err != nil {
		t.Fatalf("Unlock vault db: %v", err)
	}
	db, err := vdb.DB()
	if err != nil {
		t.Fatalf("vault db: %v", err)
	}
	startEpoch := srv.VaultEpoch()
	srv.BumpVaultEpoch() // Simulate lock/unlock during upload.

	req := httptest.NewRequest(http.MethodPost, "/api/v1/transfers/upload?drive=vault", nil)
	rec := httptest.NewRecorder()
	srv.commitUploadedNode(rec, req, uploadCommitParams{
		ctx:             ctx,
		drive:           "vault",
		db:              db,
		parentID:        vfs.VaultRootID,
		fileName:        "secret.bin",
		mimeType:        "application/octet-stream",
		cat:             "other",
		nodeID:          "v-stale-node",
		blobID:          "vb-stale",
		chatID:          1001,
		topicID:         3,
		msgID:           999,
		sizeBytes:       128,
		thumbWebP:       []byte{1, 2, 3, 4},
		startVaultEpoch: startEpoch,
	})
	if rec.Code != http.StatusLocked {
		t.Fatalf("expected 423 Locked on stale VaultEpoch, got %d body=%s", rec.Code, rec.Body.String())
	}
	var cnt int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = 'v-stale-node'`).Scan(&cnt)
	if cnt != 0 {
		t.Fatalf("expected stale vault node NOT committed, got %d", cnt)
	}
}

func TestSpawnAsyncMediaThumbRespectsSemaphore(t *testing.T) {
	srv, _, _, _ := newBatch08TestServer(t)
	// Fill mediaFallbackSem and verify spawnAsyncMediaThumb does not deadlock and exits cleanly.
	mediaFallbackSem <- struct{}{}
	done := make(chan struct{})
	go func() {
		srv.spawnAsyncMediaThumb("normal", "n-vid", "/nonexistent/video.mp4", true)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("spawnAsyncMediaThumb blocked caller")
	}
	<-mediaFallbackSem
}

func TestPartStallWatchdogCancelIdempotentAndChunkedRAMBuf(t *testing.T) {
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	var paused atomic.Bool
	_, cancel := startPartStallWatchdog(context.Background(), &last, &paused, time.Minute)
	cancel()
	cancel() // must not panic

	rb := &cappedRAMZipBuf{max: 1024 * 1024}
	payload := bytes.Repeat([]byte{0xAB}, 700*1024)
	if _, err := rb.Write(payload); err != nil {
		t.Fatalf("rb.Write: %v", err)
	}
	r := &chunkedRAMReader{buf: rb}
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("chunkedRAMReader mismatch: len %d vs %d", len(got), len(payload))
	}
	if _, err := rb.Write(bytes.Repeat([]byte{1}, 400*1024)); err == nil {
		t.Fatal("expected error exceeding cappedRAMZipBuf max")
	}
	rb.clearAll()
	if rb.length != 0 {
		t.Fatalf("expected length 0 after clearAll, got %d", rb.length)
	}
}
