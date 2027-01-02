package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/syncer"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestVaultChangePasswordRollbackOnSyncFailure(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(dir, "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	hdr, _, mk, err := crypto.CreateVaultHeader("OldPass#2026")
	if err != nil {
		t.Fatalf("CreateVaultHeader: %v", err)
	}
	clear(mk)

	cs := syncer.NewCloudSync("dev-1", func(_ string) error {
		return errors.New("ERR_VAULT_REMOTE_CONFLICT")
	}, nil)
	srv := &Server{
		paths:     config.Paths{DataDir: dir},
		normalDB:  ndb,
		vaultDeps: vaultDeps{vaultDB: vfs.NewVaultDB(filepath.Join(dir, "vault.vdb"))},
		syncDeps:  syncDeps{cloudSync: cs},
	}
	if err := writeVaultHeaderAtomic(srv.vaultHeaderPath(), hdr); err != nil {
		t.Fatalf("write header: %v", err)
	}

	body, _ := json.Marshal(map[string]string{
		"current_password": "OldPass#2026",
		"new_password":     "NewPass#2026!",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/vault/change-password", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.handleVaultChangePassword(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on remote conflict, got %d (%s)", rec.Code, rec.Body.String())
	}

	raw, err := os.ReadFile(srv.vaultHeaderPath())
	if err != nil {
		t.Fatalf("read header: %v", err)
	}
	var after crypto.VaultHeader
	if err := json.Unmarshal(raw, &after); err != nil {
		t.Fatalf("unmarshal header: %v", err)
	}
	if after.PWWrappedMK != hdr.PWWrappedMK {
		t.Fatalf("expected local vault header to roll back to previous wrapped MK")
	}
	var dirty string
	_ = ndb.DB().QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'dirty_vault_header'`).Scan(&dirty)
	if dirty != "0" {
		t.Fatalf("expected dirty_vault_header=0 after clean rollback, got %q", dirty)
	}
}

func TestVaultRepackRegistersCancelAndChecksEpoch(t *testing.T) {
	s := &Server{}
	cancelled := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	s.registerDriveTransferCancel("repack-b1", "vault", cancel)
	go func() {
		<-ctx.Done()
		close(cancelled)
	}()
	if s.activeDriveTransferCount("vault") != 1 {
		t.Fatalf("expected repack job registered in activeTransfers")
	}
	s.WipeVaultRuntimeState("timeout")
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatalf("expected WipeVaultRuntimeState(timeout) to cancel vault repack")
	}
	s.unregisterTransferCancel("repack-b1")
	if s.activeDriveTransferCount("vault") != 0 {
		t.Fatalf("expected repack job unregistered")
	}
}

func TestVaultLockUnlockSerialized(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(dir, "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	vdb := vfs.NewVaultDB(filepath.Join(dir, "vault.vdb"))
	vh := crypto.NewVaultKeyHolder(0, func(string) { _ = vdb.Lock() })
	mk := make([]byte, crypto.VaultKeySize)
	mk[0] = 3
	if err := vh.Unlock(mk); err != nil {
		t.Fatalf("vh.Unlock: %v", err)
	}
	if err := vdb.Unlock(ctx, mk); err != nil {
		t.Fatalf("vdb.Unlock: %v", err)
	}
	srv := &Server{
		paths:     config.Paths{DataDir: dir},
		normalDB:  ndb,
		vaultDeps: vaultDeps{vaultDB: vdb, vaultHolder: vh},
	}

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/vault/lock", bytes.NewReader([]byte(`{}`)))
			rec := httptest.NewRecorder()
			srv.handleVaultLock(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("expected 200 on lock, got %d (%s)", rec.Code, rec.Body.String())
			}
		}()
	}
	wg.Wait()
	if vh.IsUnlocked() || vdb.IsUnlocked() {
		t.Fatalf("expected vault fully locked after concurrent locks")
	}
}
