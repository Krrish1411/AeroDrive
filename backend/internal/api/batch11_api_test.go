package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/pcsync"
)

func TestAddPCSyncFolderOfflineAndVaultGuards(t *testing.T) {
	srv, _, _, _ := newBatch08TestServer(t)
	fw, err := pcsync.NewFolderWatcher(srv.localStateDB(), 0, nil)
	if err != nil {
		t.Fatalf("NewFolderWatcher: %v", err)
	}
	defer func() { _ = fw.Close() }()
	srv.pcSync = fw

	// M-M29: offline mode must reject POST /api/v1/pcsync/folders with 503.
	srv.SetNetworkOffline(true)
	offReq := httptest.NewRequest(http.MethodPost, "/api/v1/pcsync/folders", bytes.NewBufferString(`{"local_path":"`+t.TempDir()+`","drive":"normal"}`))
	offRec := httptest.NewRecorder()
	srv.handleAddPCSyncFolder(offRec, offReq)
	if offRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("M-M29: expected 503 when offline, got %d body=%s", offRec.Code, offRec.Body.String())
	}
	srv.SetNetworkOffline(false)

	// M2-M14: initial_bundle rejected on Vault.
	vReq := httptest.NewRequest(http.MethodPost, "/api/v1/pcsync/folders", bytes.NewBufferString(`{"local_path":"`+t.TempDir()+`","drive":"vault","sync_mode":"initial_bundle"}`))
	vRec := httptest.NewRecorder()
	srv.handleAddPCSyncFolder(vRec, vReq)
	if vRec.Code != http.StatusBadRequest {
		t.Fatalf("M2-M14: expected 400 for vault initial_bundle, got %d body=%s", vRec.Code, vRec.Body.String())
	}
	// M-M09: locked Vault rejected with 423 instead of creating folder in normalDB.
	lockReq := httptest.NewRequest(http.MethodPost, "/api/v1/pcsync/folders", bytes.NewBufferString(`{"local_path":"`+t.TempDir()+`","drive":"vault"}`))
	lockRec := httptest.NewRecorder()
	srv.handleAddPCSyncFolder(lockRec, lockReq)
	if lockRec.Code != http.StatusLocked {
		t.Fatalf("M-M09: expected 423 for locked vault pc sync folder, got %d body=%s", lockRec.Code, lockRec.Body.String())
	}
}
