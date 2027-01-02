package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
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
