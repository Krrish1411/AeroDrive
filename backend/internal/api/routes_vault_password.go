package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
)

func (s *Server) handleVaultChangePassword(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled. Changes are disabled while offline.")
		return
	}
	var body struct {
		CurrentPassword string `json:"current_password"`
		Mnemonic        string `json:"mnemonic"`
		NewPassword     string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid password change payload.")
		return
	}
	if utf8.RuneCountInString(body.NewPassword) < crypto.MinPasswordLength {
		writeError(w, http.StatusBadRequest, "WEAK_PASSWORD", "New password must be at least 10 characters.")
		return
	}
	if body.CurrentPassword == "" && body.Mnemonic == "" {
		writeError(w, http.StatusBadRequest, "MISSING_CREDENTIALS", "Provide current_password or 24-word mnemonic.")
		return
	}

	if !s.IsOffline() && s.syncPullFn != nil {
		pCtx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		_, pullErr := s.syncPullFn(pCtx)
		cancel()
		if pullErr != nil {
			writeError(w, http.StatusServiceUnavailable, "VAULT_SYNC_CHECK_FAILED", "Could not verify latest cloud Vault header before password change: "+pullErr.Error())
			return
		}
	}

	raw, err := os.ReadFile(s.vaultHeaderPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "VAULT_NOT_INITIALIZED", "Vault has not been initialized yet.")
			return
		}
		writeError(w, http.StatusInternalServerError, "VAULT_HEADER_READ_FAILED", err.Error())
		return
	}

	var hdr crypto.VaultHeader
	if err := json.Unmarshal(raw, &hdr); err != nil {
		writeError(w, http.StatusInternalServerError, "VAULT_HEADER_CORRUPT", "Vault header is corrupted.")
		return
	}

	setVaultLockoutDataDir(s.paths.DataDir)
	vaultKdfMu.Lock()
	if retrySec, blocked := checkVaultRateLimit(); blocked {
		vaultKdfMu.Unlock()
		w.Header().Set("Retry-After", strconv.Itoa(retrySec))
		writeError(w, http.StatusTooManyRequests, "VAULT_RATE_LIMITED", "Too many failed attempts. Please wait and retry.")
		return
	}
	updatedHdr, err := crypto.ChangePassword(hdr, body.CurrentPassword, body.Mnemonic, body.NewPassword)
	if err != nil {
		switch {
		case errors.Is(err, crypto.ErrWeakPassword):
			vaultKdfMu.Unlock()
			writeError(w, http.StatusBadRequest, "WEAK_PASSWORD", err.Error())
		case errors.Is(err, crypto.ErrInvalidPassword), errors.Is(err, crypto.ErrInvalidMnemonic):
			recordVaultFailure()
			vaultKdfMu.Unlock()
			writeError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Current password or recovery phrase is incorrect.")
		default:
			vaultKdfMu.Unlock()
			writeError(w, http.StatusInternalServerError, "VAULT_CHANGE_PASSWORD_FAILED", err.Error())
		}
		return
	}
	resetVaultRateLimit()
	vaultKdfMu.Unlock()

	prevHdr := hdr
	if err := writeVaultHeaderAtomic(s.vaultHeaderPath(), updatedHdr); err != nil {
		writeError(w, http.StatusInternalServerError, "VAULT_HEADER_WRITE_FAILED", err.Error())
		return
	}
	if s.normalDB != nil && s.normalDB.DB() != nil {
		_, _ = s.normalDB.DB().ExecContext(r.Context(), `INSERT OR REPLACE INTO meta (key, value) VALUES ('dirty_vault_header', '1')`)
	}
	s.markDriveDirty("vault")
	if s.cloudSync != nil && !s.IsOffline() {
		syncDone := make(chan error, 1)
		go func() { syncDone <- s.cloudSync.FlushNow("vault") }()
		var syncErr error
		select {
		case syncErr = <-syncDone:
		case <-time.After(20 * time.Second):
			syncErr = errors.New("cloud sync timed out")
		}
		if syncErr != nil {
			_ = writeVaultHeaderAtomic(s.vaultHeaderPath(), prevHdr)
			if s.normalDB != nil && s.normalDB.DB() != nil {
				_, _ = s.normalDB.DB().ExecContext(r.Context(), `INSERT OR REPLACE INTO meta (key, value) VALUES ('dirty_vault_header', '0')`)
			}
			if strings.Contains(syncErr.Error(), "ERR_VAULT_REMOTE_CONFLICT") {
				writeError(w, http.StatusConflict, "VAULT_PASSWORD_SYNC_CONFLICT", "Another device updated the Vault password. Synced state rolled back: "+syncErr.Error())
				return
			}
			writeError(w, http.StatusBadGateway, "VAULT_PASSWORD_SYNC_FAILED", "Could not sync new Vault password to Telegram. Local password was rolled back: "+syncErr.Error())
			return
		}
	}
	s.BumpVaultEpoch()
	writeJSON(w, http.StatusOK, map[string]any{"changed": true})
}
