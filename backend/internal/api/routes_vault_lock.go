package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
)

type stagedVaultSetup struct {
	hdr       crypto.VaultHeader
	mk        []byte
	nonce     string
	expiresAt time.Time
	timer     *time.Timer
}

func (s *Server) clearStagedVaultLocked() {
	if s.stagedVault == nil {
		return
	}
	if s.stagedVault.timer != nil {
		s.stagedVault.timer.Stop()
		s.stagedVault.timer = nil
	}
	clear(s.stagedVault.mk)
	s.stagedVault.nonce = ""
	s.stagedVault = nil
}

func (s *Server) touchVaultActivity(drive string) {
	if drive == "vault" && s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
		s.vaultHolder.Touch()
	}
}

func (s *Server) handleVaultKeepalive(w http.ResponseWriter, _ *http.Request) {
	if s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
		s.vaultHolder.Touch()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleVaultSetupCommit(w http.ResponseWriter, r *http.Request) {
	if s.vaultHolder == nil {
		writeError(w, http.StatusServiceUnavailable, "VAULT_NOT_CONFIGURED", "Vault key holder is not configured.")
		return
	}
	var body struct {
		SetupNonce string `json:"setup_nonce"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid setup commit payload.")
			return
		}
	}

	s.vaultSetupMu.Lock()
	defer s.vaultSetupMu.Unlock()

	s.stagedVaultMu.Lock()
	st := s.stagedVault
	if st == nil || time.Now().After(st.expiresAt) {
		s.clearStagedVaultLocked()
		s.stagedVaultMu.Unlock()
		writeError(w, http.StatusBadRequest, "VAULT_SETUP_EXPIRED", "Vault setup session expired. Please start again.")
		return
	}
	if body.SetupNonce == "" || st.nonce != body.SetupNonce {
		s.stagedVaultMu.Unlock()
		writeError(w, http.StatusConflict, "VAULT_SETUP_NONCE_MISMATCH", "Setup session changed. Please restart Vault setup.")
		return
	}
	hdr := st.hdr
	mkCopy := make([]byte, len(st.mk))
	copy(mkCopy, st.mk)
	s.stagedVaultMu.Unlock()
	defer clear(mkCopy)

	consumeStaged := func() {
		s.stagedVaultMu.Lock()
		if s.stagedVault == st {
			s.clearStagedVaultLocked()
		}
		s.stagedVaultMu.Unlock()
	}

	hdrPath := s.vaultHeaderPath()
	if _, err := os.Stat(hdrPath); err == nil {
		consumeStaged()
		writeError(w, http.StatusConflict, "VAULT_ALREADY_INITIALIZED", "Vault is already initialized.")
		return
	}
	if _, err := os.Stat(s.paths.VaultDBPath()); err == nil {
		consumeStaged()
		writeError(w, http.StatusConflict, "VAULT_ALREADY_INITIALIZED", "An encrypted Vault index already exists for this group.")
		return
	}
	if code, msg := s.checkRemoteVaultExists(r.Context()); code != 0 {
		if code == http.StatusConflict {
			consumeStaged()
		}
		writeError(w, code, msg, "Vault already exists on Telegram or could not verify cloud state.")
		return
	}
	s.vaultStateMu.Lock()
	code, errCode, msg := s.commitNewVault(r.Context(), hdr, mkCopy)
	s.vaultStateMu.Unlock()
	if code != 0 {
		if code == http.StatusConflict {
			consumeStaged()
		}
		writeError(w, code, errCode, msg)
		return
	}
	consumeStaged()
	writeJSON(w, http.StatusCreated, map[string]any{"initialized": true})
}

func (s *Server) handleVaultSetupCancel(w http.ResponseWriter, _ *http.Request) {
	s.stagedVaultMu.Lock()
	s.clearStagedVaultLocked()
	s.stagedVaultMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": true})
}

// WipeVaultRuntimeState locks the in-memory Vault DB and zeroes all Vault RAM caches.
func (s *Server) WipeVaultRuntimeState(reason string) {
	if reason == "timeout" || reason == "session_expired" {
		s.cancelDriveTransfers("vault")
	}
	s.stagedVaultMu.Lock()
	s.clearStagedVaultLocked()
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
	if s.activeDriveTransferCount("vault") > 0 {
		s.cancelDriveTransfers("vault")
		deadline := time.Now().Add(800 * time.Millisecond)
		for time.Now().Before(deadline) && s.activeDriveTransferCount("vault") > 0 {
			time.Sleep(25 * time.Millisecond)
		}
	}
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
		qCtx, qCancel := context.WithTimeout(base, 2*time.Second)
		if s.normalDB.DB().QueryRowContext(qCtx, `SELECT value FROM meta WHERE key = 'dirty_vault'`).Scan(&dirty) == nil && dirty == "1" {
			s.spawnBG(func(_ context.Context) { _ = s.cloudSync.FlushNow("vault") })
		}
		qCancel()
	}
	return err
}

func (s *Server) handleVaultLock(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ForceCancel  bool `json:"force_cancel"`
		ForceDiscard bool `json:"force_discard"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid vault lock payload.")
			return
		}
	}
	// Serialize concurrent lock calls without holding vaultStateMu during slow drain/flush/persist (M2-H43).
	s.vaultLockMu.Lock()
	defer s.vaultLockMu.Unlock()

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
	if !body.ForceDiscard {
		if s.vaultThumbFlush != nil {
			fCtx, fCancel := context.WithTimeout(r.Context(), 5*time.Second)
			if fErr := s.vaultThumbFlush(fCtx); fErr != nil {
				log.Printf("aerodrive: vault thumb flush before lock failed: %v", fErr)
			}
			fCancel()
		}
		persistCtx, persistCancel := context.WithTimeout(context.Background(), 15*time.Second)
		persistErr := s.persistVaultIfUnlocked(persistCtx)
		persistCancel()
		if persistErr != nil {
			writeError(w, http.StatusInternalServerError, "VAULT_PERSIST_FAILED", "Failed to save encrypted Vault index before locking.")
			return
		}
	}
	lockReason := "manual_flushed"
	if body.ForceDiscard {
		lockReason = "force_discard"
	}
	s.vaultStateMu.Lock()
	if s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
		s.vaultHolder.Lock(lockReason)
	}
	if s.vaultDB != nil && s.vaultDB.IsUnlocked() {
		s.WipeVaultRuntimeState(lockReason)
	}
	s.vaultStateMu.Unlock()
	if s.normalDB != nil && s.normalDB.DB() != nil && s.cloudSync != nil {
		var dirty string
		qCtx, qCancel := context.WithTimeout(r.Context(), 2*time.Second)
		if s.normalDB.DB().QueryRowContext(qCtx, `SELECT value FROM meta WHERE key = 'dirty_vault'`).Scan(&dirty) == nil && dirty == "1" {
			s.spawnBG(func(_ context.Context) { _ = s.cloudSync.FlushNow("vault") })
		}
		qCancel()
	}
	writeJSON(w, http.StatusOK, map[string]any{"locked": true})
}
