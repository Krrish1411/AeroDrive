package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
)

type stagedVaultSetup struct {
	hdr       crypto.VaultHeader
	mk        []byte
	expiresAt time.Time
}

func (s *Server) handleVaultSetupCommit(w http.ResponseWriter, r *http.Request) {
	if s.vaultHolder == nil {
		writeError(w, http.StatusServiceUnavailable, "VAULT_NOT_CONFIGURED", "Vault key holder is not configured.")
		return
	}
	s.stagedVaultMu.Lock()
	st := s.stagedVault
	s.stagedVault = nil
	s.stagedVaultMu.Unlock()
	if st == nil || time.Now().After(st.expiresAt) {
		if st != nil {
			clear(st.mk)
		}
		writeError(w, http.StatusBadRequest, "VAULT_SETUP_EXPIRED", "Vault setup session expired. Please start again.")
		return
	}
	defer clear(st.mk)

	hdrPath := s.vaultHeaderPath()
	if _, err := os.Stat(hdrPath); err == nil {
		writeError(w, http.StatusConflict, "VAULT_ALREADY_INITIALIZED", "Vault is already initialized.")
		return
	}
	if err := writeVaultHeaderAtomic(hdrPath, st.hdr); err != nil {
		writeError(w, http.StatusInternalServerError, "VAULT_HEADER_WRITE_FAILED", err.Error())
		return
	}
	if err := s.vaultHolder.Unlock(st.mk); err != nil {
		_ = os.Remove(hdrPath)
		writeError(w, http.StatusInternalServerError, "VAULT_UNLOCK_FAILED", err.Error())
		return
	}
	if err := s.vaultDB.Unlock(r.Context(), st.mk); err != nil {
		s.vaultHolder.Lock("setup_error")
		_ = os.Remove(hdrPath)
		writeError(w, http.StatusInternalServerError, "VAULT_DB_UNLOCK_FAILED", err.Error())
		return
	}
	if err := s.vaultDB.Persist(r.Context(), st.mk); err != nil {
		_ = s.vaultDB.Lock()
		s.vaultHolder.Lock("setup_error")
		_ = os.Remove(hdrPath)
		writeError(w, http.StatusInternalServerError, "VAULT_DB_PERSIST_FAILED", err.Error())
		return
	}
	s.BumpVaultEpoch()
	s.markDriveDirty("vault")
	writeJSON(w, http.StatusCreated, map[string]any{"initialized": true})
}

// WipeVaultRuntimeState locks the in-memory Vault DB and zeroes all Vault RAM caches.
// Safe to call from manual lock, auto-lock callback, logout, config import, and cache reset.
func (s *Server) WipeVaultRuntimeState(reason string) {
	s.stagedVaultMu.Lock()
	if s.stagedVault != nil {
		clear(s.stagedVault.mk)
		s.stagedVault = nil
	}
	s.stagedVaultMu.Unlock()
	if s.vaultDB != nil {
		_ = s.vaultDB.Lock()
	}
	s.BumpVaultEpoch()
	if s.thumbCache != nil {
		s.thumbCache.WipeVaultCache()
	}
	if s.streamCache != nil {
		s.streamCache.WipeVault()
	}
	engine.ClearVaultHeaderCache()
	engine.ClearMultiPartCache()
	if s.vaultThumbWipe != nil {
		s.vaultThumbWipe()
	}
	if s.mountMgr != nil {
		s.mountMgr.OnVaultLock()
	}
	if s.hub != nil && reason != "" {
		s.hub.Broadcast("vault.locked", map[string]any{"reason": reason})
	}
}

// FlushVaultBeforeLock flushes pending Vault thumbnails and persists vault_vfs.vdb while the
// Master Key is still valid in RAM, then kicks off cloud sync if Vault has unsent changes.
func (s *Server) FlushVaultBeforeLock(ctx context.Context) error {
	base := context.WithoutCancel(ctx)
	if s.vaultThumbFlush != nil {
		fCtx, fCancel := context.WithTimeout(base, 5*time.Second)
		_ = s.vaultThumbFlush(fCtx)
		fCancel()
	}
	persistCtx, persistCancel := context.WithTimeout(base, 15*time.Second)
	err := s.persistVaultIfUnlocked(persistCtx)
	persistCancel()
	if s.normalDB != nil && s.normalDB.DB() != nil && s.cloudSync != nil {
		var dirty string
		if s.normalDB.DB().QueryRow(`SELECT value FROM meta WHERE key = 'dirty_vault'`).Scan(&dirty) == nil && dirty == "1" {
			go s.cloudSync.FlushNow("vault")
		}
	}
	return err
}

func (s *Server) handleVaultLock(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ForceCancel  bool `json:"force_cancel"`
		ForceDiscard bool `json:"force_discard"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if active := s.activeDriveTransferCount("vault"); active > 0 {
		if !body.ForceCancel {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": map[string]any{
					"code":         "VAULT_TRANSFER_ACTIVE",
					"message":      "Vault transfers are currently in progress.",
					"active_count": active,
				},
			})
			return
		}
		s.cancelDriveTransfers("vault")
		deadline := time.Now().Add(800 * time.Millisecond)
		for time.Now().Before(deadline) && s.activeDriveTransferCount("vault") > 0 {
			time.Sleep(25 * time.Millisecond)
		}
	}
	if s.vaultThumbFlush != nil {
		fCtx, fCancel := context.WithTimeout(r.Context(), 5*time.Second)
		_ = s.vaultThumbFlush(fCtx)
		fCancel()
	}
	persistCtx, persistCancel := context.WithTimeout(context.Background(), 15*time.Second)
	persistErr := s.persistVaultIfUnlocked(persistCtx)
	persistCancel()
	if persistErr != nil && !body.ForceDiscard {
		writeError(w, http.StatusInternalServerError, "VAULT_PERSIST_FAILED", "Failed to save encrypted Vault index before locking: "+persistErr.Error())
		return
	}
	if s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
		s.vaultHolder.Lock("manual") // invokes onLock -> s.WipeVaultRuntimeState("manual") once
	}
	if s.vaultDB != nil && s.vaultDB.IsUnlocked() {
		s.WipeVaultRuntimeState("manual")
	}
	// Finding #4: If the Vault had unsent changes persisted right before locking,
	// trigger an immediate background flush of the encrypted vault.vdb so changes are never lost.
	if s.normalDB != nil && s.normalDB.DB() != nil && s.cloudSync != nil {
		var dirty string
		if s.normalDB.DB().QueryRow(`SELECT value FROM meta WHERE key = 'dirty_vault'`).Scan(&dirty) == nil && dirty == "1" {
			go s.cloudSync.FlushNow("vault")
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"locked": true})
}
