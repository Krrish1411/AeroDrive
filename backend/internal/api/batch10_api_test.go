package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/secrets"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

func TestHandleAuthLogoutCancelsTransfersAndClearsCaches(t *testing.T) {
	srv, _, _, _ := newBatch08TestServer(t)
	srv.authMgr = tg.NewAuthManager(secrets.NewStore(t.TempDir()), &sync.Mutex{}, nil)

	var cancelled atomic.Bool
	srv.registerDriveTransferCancel("vault-job", "vault", func() {
		cancelled.Store(true)
	})
	recordThumbNeg("normal:logout-test", 2*time.Minute)
	_, _ = srv.streamCache.GetOrFetch(context.Background(), "b-logout", 0, false, func(context.Context) ([]byte, error) {
		return []byte("cached-bytes"), nil
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", bytes.NewBufferString(`{"force_discard":true}`))
	rec := httptest.NewRecorder()
	srv.handleAuthLogout(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !cancelled.Load() {
		t.Fatal("M-H15/M3-M02: expected active vault transfer cancelled during logout")
	}
	thumbFlightMu.Lock()
	_, negStillPresent := thumbNegCache["normal:logout-test"]
	thumbFlightMu.Unlock()
	if negStillPresent {
		t.Fatal("M-H15: expected thumbNegCache cleared during logout")
	}
}
