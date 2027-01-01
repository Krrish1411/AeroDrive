package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestVaultLockConflictAndForceCancel(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	paths := config.Paths{DataDir: tmp}
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(tmp, "normal_vfs.db"))
	if err != nil {
		t.Fatalf("open normal db: %v", err)
	}
	defer func() { _ = normalDB.Close() }()

	vaultDB := vfs.NewVaultDB(filepath.Join(tmp, "vault.vdb"))
	holder := crypto.NewVaultKeyHolder(0, nil)
	mk := bytes.Repeat([]byte{0x42}, 32)
	if err := holder.Unlock(mk); err != nil {
		t.Fatalf("unlock holder: %v", err)
	}
	if err := vaultDB.Unlock(ctx, mk); err != nil {
		t.Fatalf("unlock vault db: %v", err)
	}

	srv, err := NewServer(Deps{
		Token:       "test-token",
		Paths:       paths,
		NormalDB:    normalDB,
		VaultDB:     vaultDB,
		VaultHolder: holder,
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	defer func() { _ = srv.Shutdown(ctx) }()

	jobCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	srv.registerDriveTransferCancel("vault-job-1", "vault", cancel)

	// Without force_cancel -> 409 VAULT_TRANSFER_ACTIVE, transfer still alive, vault still unlocked.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/vault/lock", bytes.NewBufferString(`{}`))
	srv.handleVaultLock(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict, got %d (%s)", rec.Code, rec.Body.String())
	}
	var conflict struct {
		Error struct {
			Code        string `json:"code"`
			Message     string `json:"message"`
			ActiveCount int    `json:"active_count"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &conflict); err != nil {
		t.Fatalf("decode conflict: %v", err)
	}
	if conflict.Error.Code != "VAULT_TRANSFER_ACTIVE" {
		t.Fatalf("expected VAULT_TRANSFER_ACTIVE, got %+v", conflict.Error)
	}
	if conflict.Error.ActiveCount != 1 {
		t.Fatalf("expected active_count=1, got %d", conflict.Error.ActiveCount)
	}
	if jobCtx.Err() != nil {
		t.Fatalf("expected vault transfer to remain active without force_cancel")
	}
	if !vaultDB.IsUnlocked() {
		t.Fatalf("expected vault to stay unlocked on 409")
	}

	// With force_cancel: true -> cancels active Vault transfer and locks Vault cleanly.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/vault/lock", bytes.NewBufferString(`{"force_cancel":true}`))
	srv.handleVaultLock(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 OK with force_cancel, got %d (%s)", rec2.Code, rec2.Body.String())
	}
	if jobCtx.Err() != context.Canceled {
		t.Fatalf("expected vault transfer context to be canceled, got %v", jobCtx.Err())
	}
	if vaultDB.IsUnlocked() {
		t.Fatalf("expected vault DB to be locked after force_cancel")
	}
	if holder.IsUnlocked() {
		t.Fatalf("expected vault key holder to be locked after force_cancel")
	}
}
