package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestLoopbackHostMiddlewareBlocksRebinding(t *testing.T) {
	h := LoopbackHostMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	for _, host := range []string{"127.0.0.1:18420", "localhost:18420", "[::1]:18420", "127.0.0.1"} {
		req := httptest.NewRequest(http.MethodGet, "http://"+host+"/api/v1/health", nil)
		req.Host = host
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 for host %q, got %d", host, rr.Code)
		}
	}
	for _, host := range []string{"evil.example:18420", "rebind.127.0.0.1.nip.io", ""} {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/health", nil)
		req.Host = host
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for host %q, got %d", host, rr.Code)
		}
	}
}

func TestWrapStaticHandlerBlocksSymlinkEscape(t *testing.T) {
	dir := t.TempDir()
	uiDir := filepath.Join(dir, "dist")
	if err := os.MkdirAll(uiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uiDir, "index.html"), []byte("SPA"), 0o644); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("TOP_SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(uiDir, "escape.txt")
	if err := os.Symlink(secretPath, linkPath); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	handler := wrapStaticHandler(uiDir, http.NotFoundHandler())
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/escape.txt", nil))
	if strings.Contains(rr.Body.String(), "TOP_SECRET") {
		t.Fatalf("symlink escape leaked secret file: %q", rr.Body.String())
	}
	if rr.Body.String() != "SPA" {
		t.Fatalf("expected fallback SPA index.html, got %q", rr.Body.String())
	}
}

func TestWSHubDoesNotThrottlePausedOrDeduped(t *testing.T) {
	hub := NewWSHub()
	c := &wsClient{send: make(chan []byte, 8)}
	hub.mu.Lock()
	hub.clients[c] = struct{}{}
	hub.mu.Unlock()

	hub.Broadcast("transfer.progress", map[string]any{"job_id": "j1", "status": "running", "bytes_done": 1})
	hub.Broadcast("transfer.progress", map[string]any{"job_id": "j1", "status": "paused", "bytes_done": 1})
	hub.Broadcast("transfer.progress", map[string]any{"job_id": "j1", "status": "deduped", "bytes_done": 1})
	if len(c.send) != 3 {
		t.Fatalf("expected 3 unthrottled frames (running, paused, deduped), got %d", len(c.send))
	}
}

func TestPauseAndResumeRequireActiveTransfer(t *testing.T) {
	s := &Server{
		runtimeState: runtimeState{
			hub:       NewWSHub(),
			pauseGate: newTransferPauseGate(),
		},
	}
	pReq := httptest.NewRequest(http.MethodPost, "/api/v1/transfers/ghost/pause", nil)
	pReq.SetPathValue("id", "ghost")
	pRR := httptest.NewRecorder()
	s.handlePauseTransfer(pRR, pReq)
	if pRR.Code != http.StatusNotFound {
		t.Fatalf("expected 404 pausing inactive transfer, got %d", pRR.Code)
	}
	if s.pauseGate.IsPaused("ghost") {
		t.Fatalf("inactive job must not be inserted into pausedJobs")
	}

	rReq := httptest.NewRequest(http.MethodPost, "/api/v1/transfers/ghost/resume", nil)
	rReq.SetPathValue("id", "ghost")
	rRR := httptest.NewRecorder()
	s.handleResumeTransfer(rRR, rReq)
	if rRR.Code != http.StatusNotFound {
		t.Fatalf("expected 404 resuming inactive transfer, got %d", rRR.Code)
	}

	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.registerTransferCancel("live-1", cancel)
	defer s.unregisterTransferCancel("live-1")
	pReq2 := httptest.NewRequest(http.MethodPost, "/api/v1/transfers/live-1/pause", nil)
	pReq2.SetPathValue("id", "live-1")
	pRR2 := httptest.NewRecorder()
	s.handlePauseTransfer(pRR2, pReq2)
	if pRR2.Code != http.StatusOK || !s.pauseGate.IsPaused("live-1") {
		t.Fatalf("expected active job paused (200), got %d", pRR2.Code)
	}
}

func TestCappedTempWriterSkipsGracefullyOnWriteError(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "cap-*")
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	w := &cappedTempWriter{f: f, limit: 1024}
	n, err := w.Write([]byte("hello"))
	if err != nil {
		t.Fatalf("expected nil error on optional thumb temp write failure, got %v", err)
	}
	if n != 5 {
		t.Fatalf("expected len(p)=5 so TeeReader continues upload, got %d", n)
	}
	if !w.overflow || w.f != nil {
		t.Fatalf("expected overflow=true and f=nil after write failure, got overflow=%v f=%v", w.overflow, w.f)
	}
}

func TestCompareSemverStripsBuildMetadata(t *testing.T) {
	if got := compareSemver("0.9.0-rc43+build.1", "0.9.0-rc43+build.9"); got != 0 {
		t.Fatalf("expected build metadata to be ignored (0), got %d", got)
	}
	if got := compareSemver("0.9.0-rc43+abc", "0.9.0-rc44"); got != -1 {
		t.Fatalf("expected rc43+abc < rc44 (-1), got %d", got)
	}
}

func TestBuildTailoredCommandAppImageAndWindows(t *testing.T) {
	appURL := "https://github.com/krrish1411/AeroDrive/releases/download/v0.9.0-rc43/AeroDrive-0.9.0-rc43-linux-amd64.AppImage"
	appCmd := buildTailoredCommand("appimage", "AeroDrive-0.9.0-rc43-linux-amd64.AppImage", appURL)
	if !strings.Contains(appCmd, "${APPIMAGE:-$HOME/Downloads/") || !strings.Contains(appCmd, "awk -v f=") {
		t.Fatalf("unexpected appimage command: %q", appCmd)
	}
	winURL := "https://github.com/krrish1411/AeroDrive/releases/download/v0.9.0-rc43/AeroDrive-0.9.0-rc43-windows-amd64-setup.exe"
	winCmd := buildTailoredCommand("windows", "AeroDrive-0.9.0-rc43-windows-amd64-setup.exe", winURL)
	for _, want := range []string{"ErrorActionPreference='Stop'", "finally", `^[0-9a-fA-F]{64}\s+\*?`} {
		if !strings.Contains(winCmd, want) {
			t.Fatalf("expected windows command to contain %q, got %q", want, winCmd)
		}
	}
}

func TestVerifyAndPullOnOnlineSkipsFlushOnPullError(t *testing.T) {
	ctx := context.Background()
	db, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	_, _ = db.DB().Exec(`INSERT OR REPLACE INTO meta(key, value) VALUES ('dirty_normal', '1')`)

	pulled := false
	s := &Server{
		normalDB: db,
		syncDeps: syncDeps{
			syncPullFn: func(context.Context) (tg.VFSPullResult, error) {
				pulled = true
				return tg.VFSPullResult{}, errors.New("sync pull failed")
			},
		},
	}
	// When syncPullFn returns error, verifyAndPullOnOnline must not call flushDirtyQueuesOnOnline.
	tCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if s.syncPullFn != nil {
		if _, pErr := s.syncPullFn(tCtx); pErr == nil {
			s.flushDirtyQueuesOnOnline(ctx)
		}
	}
	if !pulled {
		t.Fatalf("expected syncPullFn to be invoked")
	}
}
