package api

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestRebuildInFlightGuardAndVault423(t *testing.T) {
	srv, _, _, _ := newBatch08TestServer(t)
	// M2-M63: locked vault rebuild returns 423 ERR_VAULT_LOCKED.
	srv.rebuildFromTG = func(_ context.Context, _ *sql.DB, _ string, _ []byte) (vfs.RebuildReport, error) {
		return vfs.RebuildReport{}, nil
	}
	reqV := httptest.NewRequest(http.MethodPost, "/api/v1/storage/rebuild", bytes.NewBufferString(`{"drive":"vault"}`))
	recV := httptest.NewRecorder()
	srv.handleRebuildFromTelegram(recV, reqV)
	if recV.Code != http.StatusLocked || !strings.Contains(recV.Body.String(), "ERR_VAULT_LOCKED") {
		t.Fatalf("M2-M63: got %d %s, want 423 ERR_VAULT_LOCKED", recV.Code, recV.Body.String())
	}

	// M-H03: concurrent rebuild returns 409 REBUILD_IN_PROGRESS.
	entered := make(chan struct{})
	release := make(chan struct{})
	srv.rebuildFromTG = func(_ context.Context, _ *sql.DB, _ string, _ []byte) (vfs.RebuildReport, error) {
		close(entered)
		<-release
		return vfs.RebuildReport{}, nil
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/storage/rebuild", bytes.NewBufferString(`{"drive":"normal"}`))
		srv.handleRebuildFromTelegram(httptest.NewRecorder(), r)
	}()
	<-entered
	rec2 := httptest.NewRecorder()
	srv.handleRebuildFromTelegram(rec2, httptest.NewRequest(http.MethodPost, "/api/v1/storage/rebuild", bytes.NewBufferString(`{"drive":"normal"}`)))
	close(release)
	wg.Wait()
	if rec2.Code != http.StatusConflict || !strings.Contains(rec2.Body.String(), "REBUILD_IN_PROGRESS") {
		t.Fatalf("M-H03: got %d %s, want 409 REBUILD_IN_PROGRESS", rec2.Code, rec2.Body.String())
	}
}

func TestConfigImportRejectsTruncatedAndInvalidAPIHash(t *testing.T) {
	srv, _, _, _ := newBatch08TestServer(t)
	srv.secrets = secrets.NewStore(t.TempDir())
	if isValidAPIHash(strings.Repeat("z", 32)) {
		t.Fatal("M-M26: expected non-hex APIHash rejected")
	}
	if !isValidAPIHash("0123456789abcdef0123456789ABCDEF") {
		t.Fatal("M-M26: expected valid 32-char hex APIHash accepted")
	}
	// Reset rate limiter for deterministic test.
	configImportMu.Lock()
	configImportTimes = nil
	configImportMu.Unlock()

	// M-H18: short envelope rejected with 400 before Argon2id.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/config/import", bytes.NewBufferString(`{"passphrase":"secret","envelope_b64":"c2hvcnQ="}`))
	rec := httptest.NewRecorder()
	srv.handleConfigImport(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("M-H18: got %d, want 400 for truncated envelope", rec.Code)
	}
}

func TestSanitizeDownloadFilenameWindowsReserved(t *testing.T) {
	for _, in := range []string{"CON", "NUL.txt", "COM1.pdf", "LPT1"} {
		got := sanitizeDownloadFilename(in)
		if !strings.HasPrefix(got, "_") {
			t.Fatalf("M-H33: sanitizeDownloadFilename(%q) = %q, want '_' prefix", in, got)
		}
	}
}

func TestCommitMultiPartUploadVaultEpochGuardAndZeroing(t *testing.T) {
	srv, _, vdb, _ := newBatch08TestServer(t)
	mk := make([]byte, 32)
	mk[0] = 7
	if err := vdb.Unlock(context.Background(), mk); err != nil {
		t.Fatalf("vdb.Unlock: %v", err)
	}
	t.Cleanup(func() { _ = vdb.Lock() })
	sqlDB, err := vdb.DB()
	if err != nil {
		t.Fatalf("vdb.DB: %v", err)
	}
	srv.BumpVaultEpoch()
	startEp := srv.VaultEpoch()
	// Simulate Vault lock/epoch bump before commit.
	srv.BumpVaultEpoch()

	var synced atomic.Bool
	srv.thumbSync = func(_ context.Context, _ string, _ string, _ []byte) {
		synced.Store(true)
	}
	thumb := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x01, 0x02}
	rolledBack := false
	_, cErr := srv.commitMultiPartUpload(
		context.Background(),
		multiPartUploadReq{
			drive: "vault", parentID: vfs.VaultRootID, fileName: "big.bin",
			mimeType: "application/octet-stream", cat: "other", db: sqlDB,
			thumbWebP: thumb, startVaultEpoch: startEp,
		},
		"mp-node-1", "mp-grp-1", "vault_volume", 1, 1024,
		[]uploadedPartInfo{{nodeID: "mp-node-1", blobID: "1:99", chatID: 1, topicID: 1, msgID: 99, plainBytes: 1024, partIdx: 0}},
		func() { rolledBack = true },
	)
	if cErr != crypto.ErrVaultLocked || !rolledBack {
		t.Fatalf("M2-H07/M-H30: expected ErrVaultLocked + rollback, got err=%v rolledBack=%v", cErr, rolledBack)
	}
	for _, b := range thumb {
		if b != 0 {
			t.Fatal("M-H30: expected thumbWebP buffer zeroed after commit abort")
		}
	}
	if synced.Load() {
		t.Fatal("M-H30: expected thumbSync skipped when Vault epoch changed")
	}
}

func TestCopyNodeRecursiveIncrementsThumbBlobRefCount(t *testing.T) {
	_, ndb, _, _ := newBatch08TestServer(t)
	sqlDB := ndb.DB()
	now := time.Now().Unix()
	if _, err := sqlDB.Exec(`INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, created_at)
		VALUES ('b-main', 'individual', 1, 1, 1, 100, 'hm', 1, ?), ('b-thumb', 'thumb_pack', 1, 2, 2, 50, 'ht', 1, ?)`, now, now); err != nil {
		t.Fatalf("insert blobs: %v", err)
	}
	if _, err := sqlDB.Exec(`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, thumb_blob_id, thumb_offset, thumb_size, is_trashed, created_at, updated_at)
		VALUES ('n-src', ?, 'pic.jpg', 'file', 'image/jpeg', 'photo', 100, 'b-main', 'b-thumb', 0, 50, 0, ?, ?)`, vfs.NormalRootID, now, now); err != nil {
		t.Fatalf("insert node: %v", err)
	}
	if err := vfs.WithImmediateWriteTx(context.Background(), sqlDB, func(tx *sql.Tx) error {
		_, cErr := copyNodeRecursive(context.Background(), tx, "n-src", vfs.NormalRootID, 0)
		return cErr
	}); err != nil {
		t.Fatalf("copyNodeRecursive: %v", err)
	}
	var mainRef, thumbRef int
	_ = sqlDB.QueryRow(`SELECT ref_count FROM blobs WHERE id = 'b-main'`).Scan(&mainRef)
	_ = sqlDB.QueryRow(`SELECT ref_count FROM blobs WHERE id = 'b-thumb'`).Scan(&thumbRef)
	if mainRef != 2 || thumbRef != 2 {
		t.Fatalf("M3-H31: expected mainRef=2 thumbRef=2, got mainRef=%d thumbRef=%d", mainRef, thumbRef)
	}
}

func TestPCSyncRepackLockAndResetCacheGuardAndRAMSeekOverflow(t *testing.T) {
	srv, _, _, _ := newBatch08TestServer(t)
	// M-H34: repack lock blocks concurrent duplicate repack.
	rel, ok := srv.tryAcquireRepackLock("normal", "folder-1")
	if !ok {
		t.Fatal("expected initial repack lock acquired")
	}
	if _, ok2 := srv.tryAcquireRepackLock("normal", "folder-1"); ok2 {
		t.Fatal("M-H34: expected second repack lock denied")
	}
	rel()

	// M-M20: cacheResetInFlight guard returns 409 RESET_IN_PROGRESS.
	if !cacheResetInFlight.CompareAndSwap(false, true) {
		t.Fatal("expected cacheResetInFlight acquired")
	}
	rec := httptest.NewRecorder()
	srv.handleResetStorageCache(rec, httptest.NewRequest(http.MethodPost, "/api/v1/storage/reset-cache", bytes.NewBufferString(`{}`)))
	cacheResetInFlight.Store(false)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "RESET_IN_PROGRESS") {
		t.Fatalf("M-M20: got %d %s, want 409 RESET_IN_PROGRESS", rec.Code, rec.Body.String())
	}

	// M3-L28: chunkedRAMReader.Seek guards int64 overflow.
	r := &chunkedRAMReader{buf: &cappedRAMZipBuf{length: 100}, pos: 10}
	if _, err := r.Seek(math.MaxInt64, io.SeekCurrent); err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Fatalf("M3-L28: SeekCurrent overflow got err=%v", err)
	}
	if _, err := r.Seek(math.MaxInt64, io.SeekEnd); err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Fatalf("M3-L28: SeekEnd overflow got err=%v", err)
	}
}
