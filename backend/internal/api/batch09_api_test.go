package api

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestWaitForStreamNetworkDoesNotToggleGlobalOffline(t *testing.T) {
	srv, _, _, _ := newBatch08TestServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if srv.waitForStreamNetwork(ctx, "j1", "video.mp4", "normal", 1024) {
		t.Fatal("expected false on cancelled context")
	}
	if srv.pauseGate.IsNetworkOffline() {
		t.Fatal("M2-H06: stream wait must never set global pauseGate.netOffline=true")
	}
}

func TestStreamTicketEndpointScopeAndLockedVault(t *testing.T) {
	now := time.Now()
	streamTicket, _ := IssueStreamTicketScoped("sec", "stream", "normal", "n1", time.Minute, 0, now)
	if !VerifyStreamTicketScoped("sec", streamTicket, "stream", "normal", "n1", 0, now) {
		t.Fatal("expected stream ticket valid for stream endpoint")
	}
	if VerifyStreamTicketScoped("sec", streamTicket, "thumbs", "normal", "n1", 0, now) {
		t.Fatal("M-L28: stream ticket must not validate for thumbs endpoint")
	}

	srv, _, _, _ := newBatch08TestServer(t)
	// M2-L07: invalid node_id chars rejected with 400.
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/stream/ticket", bytes.NewBufferString(`{"drive":"normal","node_id":"../etc/passwd"}`))
	badRec := httptest.NewRecorder()
	srv.handleIssueStreamTicket(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid node_id, got %d", badRec.Code)
	}
	// M2-L07: locked Vault rejected with 423.
	lockReq := httptest.NewRequest(http.MethodPost, "/api/v1/stream/ticket", bytes.NewBufferString(`{"drive":"vault","node_id":"v1"}`))
	lockRec := httptest.NewRecorder()
	srv.handleIssueStreamTicket(lockRec, lockReq)
	if lockRec.Code != http.StatusLocked {
		t.Fatalf("expected 423 for locked vault ticket, got %d", lockRec.Code)
	}
}

func TestVaultNegCacheClearedOnEpochBump(t *testing.T) {
	srv, _, _, _ := newBatch08TestServer(t)
	recordThumbNeg("vault:n1", 2*time.Minute)
	recordThumbNeg("normal:n2", 2*time.Minute)
	srv.BumpVaultEpoch()

	thumbFlightMu.Lock()
	_, hasVault := thumbNegCache["vault:n1"]
	_, hasNormal := thumbNegCache["normal:n2"]
	thumbFlightMu.Unlock()
	if hasVault || !hasNormal {
		t.Fatalf("M-M19: expected vault neg cleared and normal kept, got hasVault=%v hasNormal=%v", hasVault, hasNormal)
	}
	ClearThumbNegCache()
}

func TestDownloadSanitizeAndDestContainment(t *testing.T) {
	got := sanitizeDownloadFilename(`bad<>:"|?*.txt.  `)
	if got != "bad.txt" {
		t.Fatalf("M2-M56: sanitizeDownloadFilename = %q, want %q", got, "bad.txt")
	}
	root := t.TempDir()
	if _, err := verifyDestContainmentNoSymlink(root, "../escape.txt"); err == nil {
		t.Fatal("M2-M50: expected error for path escaping destRoot")
	}
	outside := t.TempDir()
	linkPath := filepath.Join(root, "symdir")
	if err := os.Symlink(outside, linkPath); err == nil {
		if _, err := verifyDestContainmentNoSymlink(root, "symdir/file.txt"); err == nil {
			t.Fatal("M2-M50: expected error traversing symlink directory")
		}
	}
}

type packTestFetcher struct {
	mu    sync.Mutex
	calls int
	data  []byte
}

func (p *packTestFetcher) FetchBlobRange(_ context.Context, _ string, off, ln int64) ([]byte, error) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	time.Sleep(10 * time.Millisecond)
	end := min(int64(len(p.data)), off+ln)
	out := make([]byte, end-off)
	copy(out, p.data[off:end])
	return out, nil
}

func TestFetchNormalPackCachedRespectsLargerWaiterMinEnd(t *testing.T) {
	purgeAllPackCache()
	f := &packTestFetcher{data: bytes.Repeat([]byte{0x5A}, 2*1024*1024)}
	var wg sync.WaitGroup
	var gotBig []byte
	var errBig error
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = fetchNormalPackCached(context.Background(), f, "pack-m20", 1024)
	}()
	go func() {
		defer wg.Done()
		time.Sleep(2 * time.Millisecond)
		gotBig, errBig = fetchNormalPackCached(context.Background(), f, "pack-m20", 1500*1024)
	}()
	wg.Wait()
	if errBig != nil || len(gotBig) < 1500*1024 {
		t.Fatalf("M-M20: expected >= %d bytes, got len=%d err=%v", 1500*1024, len(gotBig), errBig)
	}
	purgeAllPackCache()
	_ = crypto.ErrVaultLocked
}

func TestServeThumbFallbackVaultSkipsPlaintextTmp(t *testing.T) {
	srv, _, vdb, _ := newBatch08TestServer(t)
	mk := make([]byte, 32)
	mk[0] = 3
	if err := vdb.Unlock(t.Context(), mk); err != nil {
		t.Fatalf("vdb.Unlock: %v", err)
	}
	t.Cleanup(func() { _ = vdb.Lock() })
	sqlDB, err := vdb.DB()
	if err != nil {
		t.Fatalf("vdb.DB: %v", err)
	}
	srv.blobFetcher = &packTestFetcher{data: bytes.Repeat([]byte{0x25}, 64)}
	now := time.Now().Unix()
	if _, err := sqlDB.Exec(`INSERT OR IGNORE INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, created_at)
		VALUES ('blob-v', 'individual', 1, 1, 1, 64, 'hash-v', 2, ?)`, now); err != nil {
		t.Fatalf("insert blob-v: %v", err)
	}
	cases := []struct {
		id   string
		name string
		mime string
		cat  string
	}{
		{id: "v-pdf-1", name: "secret.pdf", mime: "application/pdf", cat: "doc"},
		{id: "v-vid-1", name: "secret.mp4", mime: "video/mp4", cat: "video"},
	}
	for _, tc := range cases {
		_, err := sqlDB.Exec(`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, created_at, updated_at)
			VALUES (?, ?, ?, 'file', ?, ?, 64, 'blob-v', ?, ?)`, tc.id, vfs.VaultRootID, tc.name, tc.mime, tc.cat, now, now)
		if err != nil {
			t.Fatalf("insert %s: %v", tc.id, err)
		}
		tmpBefore, _ := filepath.Glob(filepath.Join(os.TempDir(), "ad-*-fb-*"))
		req := httptest.NewRequest(http.MethodGet, "/api/v1/thumbs/vault/"+tc.id, nil)
		rec := httptest.NewRecorder()
		srv.serveThumbFallback(rec, req, sqlDB, "vault", tc.id, "vault:"+tc.id, sql.NullString{String: "blob-v", Valid: true}, mk)
		tmpAfter, _ := filepath.Glob(filepath.Join(os.TempDir(), "ad-*-fb-*"))
		if len(tmpAfter) > len(tmpBefore) {
			t.Fatalf("M2-H19: vault fallback for %s created plaintext /tmp file(s): %v", tc.id, tmpAfter)
		}
		for _, p := range tmpAfter {
			if strings.Contains(filepath.Base(p), "ad-pdf-fb-") || strings.Contains(filepath.Base(p), "ad-vid-fb-") {
				t.Fatalf("M2-H19: unexpected temp file %s", p)
			}
		}
		if rec.Code == http.StatusOK {
			t.Fatalf("M2-H19: expected non-200 for vault %s fallback, got 200", tc.id)
		}
		_ = vfs.ErrNodeNotFound
	}
}
