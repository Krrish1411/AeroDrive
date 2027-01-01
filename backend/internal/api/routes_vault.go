package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
)

const vaultHeaderFileName = "vault_header.json"

func (s *Server) vaultHeaderPath() string {
	return filepath.Join(s.paths.DataDir, vaultHeaderFileName)
}

var (
	vaultProbeMu   sync.Mutex
	lastVaultProbe time.Time
)

func (s *Server) handleVaultStatus(w http.ResponseWriter, r *http.Request) {
	_, err := os.Stat(s.vaultHeaderPath())
	if err != nil && !s.IsOffline() && s.syncPullFn != nil {
		vaultProbeMu.Lock()
		shouldProbe := time.Since(lastVaultProbe) >= 15*time.Second
		if shouldProbe {
			lastVaultProbe = time.Now()
		}
		vaultProbeMu.Unlock()
		if shouldProbe {
			pCtx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
			_, _ = s.syncPullFn(pCtx)
			cancel()
			_, err = os.Stat(s.vaultHeaderPath())
		}
	}
	initialized := err == nil
	unlocked := s.vaultDB.IsUnlocked()
	if s.vaultHolder != nil {
		unlocked = unlocked && s.vaultHolder.IsUnlocked()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"initialized": initialized,
		"unlocked":    unlocked,
	})
}

func (s *Server) checkRemoteVaultExists(ctx context.Context) (int, string) {
	if !s.IsOffline() && s.syncPullFn != nil {
		if _, pErr := s.syncPullFn(ctx); pErr != nil {
			return http.StatusServiceUnavailable, "VAULT_SYNC_CHECK_FAILED"
		}
	}
	if _, err := os.Stat(s.vaultHeaderPath()); err == nil {
		return http.StatusConflict, "VAULT_ALREADY_INITIALIZED"
	}
	if _, err := os.Stat(s.paths.VaultDBPath()); err == nil {
		return http.StatusConflict, "VAULT_ALREADY_INITIALIZED"
	}
	return 0, ""
}

func (s *Server) handleVaultSetup(w http.ResponseWriter, r *http.Request) {
	if s.vaultHolder == nil {
		writeError(w, http.StatusServiceUnavailable, "VAULT_NOT_CONFIGURED", "Vault key holder is not configured.")
		return
	}
	s.vaultSetupMu.Lock()
	defer s.vaultSetupMu.Unlock()
	if _, err := os.Stat(s.vaultHeaderPath()); err == nil {
		writeError(w, http.StatusConflict, "VAULT_ALREADY_INITIALIZED", "Vault is already initialized.")
		return
	}
	if code, errCode := s.checkRemoteVaultExists(r.Context()); code != 0 {
		msg := "A Vault already exists in this Telegram group. Unlock it with your password or 24 recovery words."
		if errCode == "VAULT_SYNC_CHECK_FAILED" {
			msg = "Could not verify whether a Vault already exists on Telegram. Check your connection and retry."
		}
		writeError(w, code, errCode, msg)
		return
	}

	var body struct {
		Password  string `json:"password"`
		StageOnly bool   `json:"stage_only"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid vault setup payload.")
		return
	}

	hdr, mnemonic, mk, err := crypto.CreateVaultHeader(body.Password)
	if err != nil {
		if errors.Is(err, crypto.ErrWeakPassword) {
			writeError(w, http.StatusBadRequest, "ERR_VAULT_WEAK_PASSWORD", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "VAULT_SETUP_FAILED", err.Error())
		return
	}
	if body.StageOnly {
		var nonceBuf [16]byte
		_, _ = rand.Read(nonceBuf[:])
		nonce := hex.EncodeToString(nonceBuf[:])
		st := &stagedVaultSetup{hdr: hdr, mk: mk, nonce: nonce, expiresAt: time.Now().Add(10 * time.Minute)}
		s.stagedVaultMu.Lock()
		if s.stagedVault != nil {
			clear(s.stagedVault.mk)
			s.stagedVault.nonce = ""
		}
		s.stagedVault = st
		s.stagedVaultMu.Unlock()
		time.AfterFunc(10*time.Minute, func() {
			s.stagedVaultMu.Lock()
			if s.stagedVault == st {
				clear(s.stagedVault.mk)
				s.stagedVault.nonce = ""
				s.stagedVault = nil
			}
			s.stagedVaultMu.Unlock()
		})
		writeJSON(w, http.StatusOK, map[string]any{"mnemonic_24": mnemonic, "staged": true, "setup_nonce": nonce})
		return
	}
	defer clear(mk)

	hdrPath := s.vaultHeaderPath()
	if err := writeVaultHeaderAtomic(hdrPath, hdr); err != nil {
		writeError(w, http.StatusInternalServerError, "VAULT_HEADER_WRITE_FAILED", err.Error())
		return
	}
	if err := s.vaultHolder.Unlock(mk); err != nil {
		_ = os.Remove(hdrPath)
		writeError(w, http.StatusInternalServerError, "VAULT_UNLOCK_FAILED", err.Error())
		return
	}
	if err := s.vaultDB.Unlock(r.Context(), mk); err != nil {
		s.vaultHolder.Lock("setup_error")
		_ = os.Remove(hdrPath)
		writeError(w, http.StatusInternalServerError, "VAULT_DB_UNLOCK_FAILED", err.Error())
		return
	}
	if err := s.vaultDB.Persist(r.Context(), mk); err != nil {
		_ = s.vaultDB.Lock()
		s.vaultHolder.Lock("setup_error")
		_ = os.Remove(hdrPath)
		writeError(w, http.StatusInternalServerError, "VAULT_DB_PERSIST_FAILED", err.Error())
		return
	}
	s.BumpVaultEpoch()
	s.markDriveDirty("vault")
	writeJSON(w, http.StatusCreated, map[string]any{"mnemonic_24": mnemonic})
}

func (s *Server) handleVaultUnlock(w http.ResponseWriter, r *http.Request) {
	if s.vaultHolder == nil {
		writeError(w, http.StatusServiceUnavailable, "VAULT_NOT_CONFIGURED", "Vault key holder is not configured.")
		return
	}
	var body struct {
		Password   string `json:"password"`
		Mnemonic24 string `json:"mnemonic_24"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid unlock payload.")
		return
	}
	if strings.TrimSpace(body.Password) == "" && strings.TrimSpace(body.Mnemonic24) == "" {
		writeError(w, http.StatusBadRequest, "MISSING_CREDENTIALS", "Enter your Vault password or 24-word recovery phrase.")
		return
	}

	raw, err := config.ReadFileWithBackupFallback(s.vaultHeaderPath())
	if err != nil && errors.Is(err, os.ErrNotExist) && !s.IsOffline() && s.syncPullFn != nil {
		pCtx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		_, _ = s.syncPullFn(pCtx)
		cancel()
		raw, err = config.ReadFileWithBackupFallback(s.vaultHeaderPath())
	}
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
		if bakRaw, bakErr := os.ReadFile(s.vaultHeaderPath() + ".bak"); bakErr == nil && json.Unmarshal(bakRaw, &hdr) == nil {
			log.Printf("aerodrive: recovered vault_header.json from .bak")
		} else {
			writeError(w, http.StatusInternalServerError, "VAULT_HEADER_CORRUPT", "Vault header is corrupted.")
			return
		}
	}

	setVaultLockoutDataDir(s.paths.DataDir)
	var mk []byte
	vaultKdfMu.Lock()
	if retrySec, blocked := checkVaultRateLimit(); blocked {
		vaultKdfMu.Unlock()
		w.Header().Set("Retry-After", strconv.Itoa(retrySec))
		writeError(w, http.StatusTooManyRequests, "VAULT_RATE_LIMITED", "Too many failed attempts. Please wait and retry.")
		return
	}
	if body.Mnemonic24 != "" {
		mk, err = crypto.UnlockWithMnemonic(hdr, body.Mnemonic24)
	} else {
		mk, err = crypto.UnlockWithPassword(hdr, body.Password)
	}
	if err != nil {
		recordVaultFailure()
		vaultKdfMu.Unlock()
		writeError(w, http.StatusUnauthorized, "ERR_VAULT_INVALID_PASSWORD", "Invalid password or recovery phrase.")
		return
	}
	resetVaultRateLimit()
	vaultKdfMu.Unlock()
	defer clear(mk)

	if err := s.vaultDB.Unlock(r.Context(), mk); err != nil {
		writeError(w, http.StatusUnauthorized, "ERR_VAULT_CORRUPTED", err.Error())
		return
	}
	if err := s.vaultHolder.Unlock(mk); err != nil {
		_ = s.vaultDB.Lock()
		writeError(w, http.StatusInternalServerError, "VAULT_UNLOCK_FAILED", err.Error())
		return
	}
	s.BumpVaultEpoch()
	go func() {
		pCtx, cancel := context.WithTimeout(s.baseCtx, 30*time.Second)
		defer cancel()
		s.PurgeExpiredTrashAll(pCtx)
	}()
	writeJSON(w, http.StatusOK, map[string]any{"unlocked": true})
}

// PersistVaultIfUnlocked encrypts and saves the active Vault in-memory DB to disk if unlocked.
func (s *Server) PersistVaultIfUnlocked(ctx context.Context) error {
	return s.persistVaultIfUnlocked(ctx)
}

func (s *Server) persistVaultIfUnlocked(ctx context.Context) error {
	if s.vaultHolder == nil || !s.vaultDB.IsUnlocked() {
		return nil
	}
	mk, err := s.vaultHolder.CopyKey()
	if err != nil {
		log.Printf("aerodrive: vault persist failed (copy key): %v", err)
		return err
	}
	defer clear(mk)
	pCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if err := s.vaultDB.Persist(pCtx, mk); err != nil {
		log.Printf("aerodrive: vault persist failed: %v", err)
		return err
	}
	return nil
}

func (s *Server) handleVaultTouch(w http.ResponseWriter, _ *http.Request) {
	if s.vaultHolder != nil && s.vaultDB != nil && s.vaultDB.IsUnlocked() {
		s.vaultHolder.Touch()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func writeVaultHeaderAtomic(target string, hdr crypto.VaultHeader) error {
	encoded, err := json.MarshalIndent(hdr, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFileDurable(target, encoded, 0o600)
}
