package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/secrets"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) requireAuthMgr(w http.ResponseWriter) bool {
	if s.authMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "AUTH_NOT_CONFIGURED", "Telegram auth manager is not configured.")
		return false
	}
	return true
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, _ *http.Request) {
	if !s.requireAuthMgr(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.authMgr.Status())
}

func (s *Server) handleAuthCredentials(w http.ResponseWriter, r *http.Request) {
	if !s.requireAuthMgr(w) {
		return
	}
	var body struct {
		APIID   int    `json:"api_id"`
		APIHash string `json:"api_hash"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid credentials payload.")
		return
	}
	if body.APIID <= 0 || len(body.APIHash) != 32 {
		writeError(w, http.StatusBadRequest, "ERR_INVALID_API_CREDENTIALS", "API ID must be a positive number and API Hash must be exactly 32 hex characters.")
		return
	}
	for _, ch := range body.APIHash {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			writeError(w, http.StatusBadRequest, "ERR_INVALID_API_CREDENTIALS", "API Hash must contain only hex characters (0-9, a-f).")
			return
		}
	}
	prevSnap := s.authMgr.Status()
	// Flush and lock Vault BEFORE SaveCredentials wipes active sessions when credentials change.
	credChanged := s.authMgr.CredentialsDiffer(body.APIID, body.APIHash)
	if credChanged && s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
		s.flushAndLockVault(r.Context(), "api_credentials_changed")
	}
	if err := s.authMgr.SaveCredentials(body.APIID, body.APIHash); err != nil {
		if errors.Is(err, tg.ErrInvalidAPICredentials) {
			writeError(w, http.StatusBadRequest, "ERR_INVALID_API_CREDENTIALS", "Invalid api_id or api_hash.")
			return
		}
		log.Printf("aerodrive: credentials save failed: %v", err)
		writeError(w, http.StatusInternalServerError, "CREDENTIALS_SAVE_FAILED", "Failed to save encrypted Telegram credentials.")
		return
	}
	nextSnap := s.authMgr.Status()
	if prevSnap.HasCredentials && (prevSnap.APIID != nextSnap.APIID || prevSnap.APIHashHint != nextSnap.APIHashHint || (prevSnap.LoggedIn && !nextSnap.LoggedIn)) {
		if s.resetTGClient != nil {
			s.resetTGClient()
		}
		if s.botMgr != nil {
			_ = s.botMgr.HydratePool()
		}
		s.BumpAuthEpoch()
	} else if s.resetTGClient != nil {
		s.resetTGClient()
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved_encrypted": true})
}

var (
	phoneAuthMu      sync.Mutex
	phoneAuthLastReq = make(map[string]time.Time)
)

const otpCooldown = 30 * time.Second

func normalizePhoneCooldownKey(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "+" + b.String()
}

func (s *Server) handleAuthPhone(w http.ResponseWriter, r *http.Request) {
	if !s.requireAuthMgr(w) {
		return
	}
	var body struct {
		Phone string `json:"phone"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid phone payload.")
		return
	}
	key := normalizePhoneCooldownKey(body.Phone)
	phoneAuthMu.Lock()
	now := time.Now()
	for k, ts := range phoneAuthLastReq {
		if now.Sub(ts) > 5*time.Minute {
			delete(phoneAuthLastReq, k)
		}
	}
	if key != "" {
		if last, ok := phoneAuthLastReq[key]; ok && now.Sub(last) < otpCooldown {
			phoneAuthMu.Unlock()
			writeError(w, http.StatusTooManyRequests, "OTP_COOLDOWN", "Please wait 30 seconds before requesting another OTP code.")
			return
		}
		phoneAuthLastReq[key] = now
	}
	phoneAuthMu.Unlock()
	snap, err := s.authMgr.StartPhoneAuth(r.Context(), body.Phone)
	if err != nil {
		phoneAuthMu.Lock()
		delete(phoneAuthLastReq, key)
		phoneAuthMu.Unlock()
		writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleAuthOTP(w http.ResponseWriter, r *http.Request) {
	if !s.requireAuthMgr(w) {
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid OTP payload.")
		return
	}
	snap, err := s.authMgr.SubmitOTP(r.Context(), body.Code)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleAuth2FA(w http.ResponseWriter, r *http.Request) {
	if !s.requireAuthMgr(w) {
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid 2FA payload.")
		return
	}
	snap, err := s.authMgr.Submit2FA(r.Context(), body.Password)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleAuthQRStart(w http.ResponseWriter, r *http.Request) {
	if s.qrMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "AUTH_NOT_CONFIGURED", "QR login manager is not configured.")
		return
	}
	state, err := s.qrMgr.Start(s.baseCtx)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleAuthQRCancel(w http.ResponseWriter, _ *http.Request) {
	if s.qrMgr != nil {
		s.qrMgr.Cancel()
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": true})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if !s.requireAuthMgr(w) {
		return
	}
	var body struct {
		ForceDiscard bool `json:"force_discard"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if pErr := s.persistVaultIfUnlocked(r.Context()); pErr != nil && !body.ForceDiscard {
		writeError(w, http.StatusConflict, "SYNC_FLUSH_FAILED", "Failed to save Vault index before logout: "+pErr.Error())
		return
	}
	if err := s.flushDirtyDrivesBeforeWipe(r.Context()); err != nil && !body.ForceDiscard {
		writeError(w, http.StatusConflict, "SYNC_FLUSH_FAILED", "Unsynced changes could not be flushed to Telegram before logout: "+err.Error())
		return
	}
	s.cancelAllActiveTransfers(800 * time.Millisecond)
	if s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
		s.vaultHolder.Lock("logout")
	} else {
		s.WipeVaultRuntimeState("logout")
	}
	if s.thumbCache != nil {
		s.thumbCache.ClearDisk()
	}
	ClearThumbNegCache()
	if s.streamCache != nil {
		s.streamCache.ClearAll()
	}
	if s.mountMgr != nil {
		_ = s.mountMgr.Unmount()
	}
	if s.pcSync != nil {
		s.pcSync.ClearAllWatches(r.Context())
	} else if ldb := s.localStateDB(); ldb != nil {
		_, _ = ldb.ExecContext(r.Context(), `DELETE FROM sync_folder_files`)
		_, _ = ldb.ExecContext(r.Context(), `DELETE FROM sync_folder_modes`)
		_, _ = ldb.ExecContext(r.Context(), `DELETE FROM sync_folders`)
	}
	if p := s.paths.VaultDBPath(); p != "" {
		_ = os.Remove(p)
		_ = os.Remove(p + ".bak")
	}
	if p := s.vaultHeaderPath(); p != "" {
		_ = os.Remove(p)
		_ = os.Remove(p + ".bak")
	}
	if s.paths.DataDir != "" {
		_ = os.Remove(filepath.Join(s.paths.DataDir, "vault_lockout.json"))
		_ = os.Remove(filepath.Join(s.paths.DataDir, "vault_lockout.json.bak"))
		resetVaultRateLimit()
	}
	if err := s.authMgr.Logout(r.Context()); err != nil {
		log.Printf("aerodrive: logout failed: %v", err)
		writeError(w, http.StatusInternalServerError, "LOGOUT_FAILED", "Failed to log out from Telegram.")
		return
	}
	if s.resetTGClient != nil {
		s.resetTGClient()
	}
	tg.PurgeRefCaches()
	s.BumpAuthEpoch()
	if s.normalDB != nil {
		_ = vfs.ResetNormalDriveData(r.Context(), s.normalDB.DB())
		_, _ = s.normalDB.DB().ExecContext(r.Context(), `DELETE FROM meta WHERE key LIKE 'storage_channel_%' OR key LIKE 'topic_%' OR key LIKE 'last_pulled_%' OR key = 'has_ever_synced_non_empty'`)
	}
	writeJSON(w, http.StatusOK, map[string]any{"logged_out": true})
}

func writeAuthError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tg.ErrInvalidAPICredentials), errors.Is(err, secrets.ErrNotFound):
		writeError(w, http.StatusBadRequest, "ERR_INVALID_API_CREDENTIALS", "Please configure your Telegram API ID and API Hash first.")
	case errors.Is(err, tg.ErrAuthStateInvalid):
		writeError(w, http.StatusConflict, "ERR_AUTH_STATE_INVALID", err.Error())
	default:
		log.Printf("aerodrive: auth error: %v", err)
		writeError(w, http.StatusBadGateway, "AUTH_ERROR", "Telegram authentication failed. Check your connection and retry.")
	}
}
