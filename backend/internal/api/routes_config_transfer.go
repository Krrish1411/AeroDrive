package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

func (s *Server) handleConfigExport(w http.ResponseWriter, r *http.Request) {
	if s.secrets == nil {
		writeError(w, http.StatusServiceUnavailable, "SECRETS_NOT_CONFIGURED", "Secrets store is not configured.")
		return
	}
	var body struct {
		Passphrase string `json:"passphrase"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid export payload.")
		return
	}
	if len(body.Passphrase) < 8 {
		writeError(w, http.StatusBadRequest, "WEAK_PASSPHRASE", "Passphrase must be at least 8 characters.")
		return
	}

	payload, err := s.secrets.Unseal()
	if err != nil && !errors.Is(err, secrets.ErrNotFound) {
		log.Printf("aerodrive: secrets read failed: %v", err)
		writeError(w, http.StatusInternalServerError, "SECRETS_READ_FAILED", "Failed to read local encrypted secrets.")
		return
	}

	s.cfgMu.RLock()
	settings := map[string]any{
		"theme":                     s.cfg.Theme,
		"accent_color":              s.cfg.AccentColor,
		"default_view":              s.cfg.DefaultView,
		"custom_shortcuts":          s.cfg.CustomShortcuts,
		"ram_cap_mb":                s.cfg.RAMCapMB,
		"vault_lock_on_blur":        s.cfg.VaultLockOnBlur,
		"vault_auto_lock_minutes":   s.cfg.VaultAutoLockMinutes,
		"repack_dead_threshold_pct": s.cfg.RepackDeadThresholdPct,
		"transfer_mode":             s.cfg.TransferMode,
		"mount_in_place_cap_mb":     s.cfg.MountInPlaceCapMB,
		"show_mount_edit_warning":   s.cfg.ShowMountEditWarning,
		"mount_lru_cache_mb":        s.cfg.MountLRUCacheMB,
		"local_cache_cap_mb":        s.cfg.LocalCacheCapMB,
		"safe_gpu_fallback":         s.cfg.SafeGPUFallback,
	}
	s.cfgMu.RUnlock()

	blob, err := secrets.ExportAeroConfig(payload, settings, body.Passphrase)
	if err != nil {
		log.Printf("aerodrive: config export failed: %v", err)
		writeError(w, http.StatusInternalServerError, "CONFIG_EXPORT_FAILED", "Failed to export configuration.")
		return
	}
	b64 := base64.StdEncoding.EncodeToString(blob)
	writeJSON(w, http.StatusOK, map[string]any{
		"envelope_b64": b64,
		"qr_chunks":    []string{b64},
	})
}

func (s *Server) handleConfigImport(w http.ResponseWriter, r *http.Request) {
	if s.secrets == nil {
		writeError(w, http.StatusServiceUnavailable, "SECRETS_NOT_CONFIGURED", "Secrets store is not configured.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var body struct {
		Passphrase  string `json:"passphrase"`
		EnvelopeB64 string `json:"envelope_b64"`
		PayloadB64  string `json:"payload_b64"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid import payload.")
		return
	}
	if strings.TrimSpace(body.Passphrase) == "" {
		writeError(w, http.StatusBadRequest, "ERR_EMPTY_PASSPHRASE", "Passphrase is required.")
		return
	}
	if isConfigImportRateLimited() {
		writeError(w, http.StatusTooManyRequests, "TOO_MANY_REQUESTS", "Too many config import attempts. Please wait 30 seconds.")
		return
	}
	encoded := body.EnvelopeB64
	if encoded == "" {
		encoded = body.PayloadB64
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		recordConfigImportFailure()
		writeError(w, http.StatusBadRequest, "ERR_INVALID_AEROCONFIG", "Invalid base64 envelope.")
		return
	}

	imported, err := secrets.ImportAeroConfig(raw, body.Passphrase)
	if err != nil {
		recordConfigImportFailure()
		if errors.Is(err, secrets.ErrInvalidPassphrase) {
			writeError(w, http.StatusUnauthorized, "ERR_INVALID_PASSPHRASE", "Invalid passphrase.")
			return
		}
		log.Printf("aerodrive: config import failed: %v", err)
		writeError(w, http.StatusBadRequest, "ERR_INVALID_AEROCONFIG", "Invalid or corrupted configuration backup.")
		return
	}

	current, err := s.secrets.Unseal()
	if err != nil && !errors.Is(err, secrets.ErrNotFound) {
		log.Printf("aerodrive: secrets read failed: %v", err)
		writeError(w, http.StatusInternalServerError, "SECRETS_READ_FAILED", "Failed to read local encrypted secrets.")
		return
	}
	if imported.APIID <= 0 || len(strings.TrimSpace(imported.APIHash)) != 32 {
		recordConfigImportFailure()
		writeError(w, http.StatusBadRequest, "ERR_INVALID_AEROCONFIG", "Backup contains invalid Telegram API credentials.")
		return
	}
	apiChanged := (current.APIID != 0 && current.APIID != imported.APIID) ||
		(current.APIHash != "" && current.APIHash != imported.APIHash)

	// Persist & lock Vault and cancel all active transfers BEFORE wiping Telegram session on API change.
	if apiChanged {
		s.flushAndLockVault(r.Context(), "config_import")
	}

	s.cfgMu.Lock()
	prevCfg := s.cfg
	if imported.Settings != nil {
		if v, ok := imported.Settings["theme"].(string); ok && v != "" {
			s.cfg.Theme = v
		}
		if v, ok := imported.Settings["accent_color"].(string); ok && v != "" {
			s.cfg.AccentColor = v
		}
		if rawMap, ok := imported.Settings["custom_shortcuts"].(map[string]any); ok {
			cs := make(map[string]string, len(rawMap))
			for k, val := range rawMap {
				if sv, ok := val.(string); ok && sv != "" {
					cs[k] = sv
				}
			}
			s.cfg.CustomShortcuts = cs
		}
		if v, ok := imported.Settings["default_view"].(string); ok && v != "" {
			s.cfg.DefaultView = v
		}
		if v, ok := imported.Settings["ram_cap_mb"].(float64); ok && v > 0 {
			s.cfg.RAMCapMB = int(v)
		}
		if v, ok := imported.Settings["vault_lock_on_blur"].(bool); ok {
			s.cfg.VaultLockOnBlur = v
		}
		if v, ok := imported.Settings["vault_auto_lock_minutes"].(float64); ok && v >= 0 {
			s.cfg.VaultAutoLockMinutes = int(v)
		}
		if v, ok := imported.Settings["repack_dead_threshold_pct"].(float64); ok && v > 0 {
			s.cfg.RepackDeadThresholdPct = int(v)
		}
		if v, ok := imported.Settings["mount_in_place_cap_mb"].(float64); ok && v > 0 {
			s.cfg.MountInPlaceCapMB = int(v)
		}
		if v, ok := imported.Settings["show_mount_edit_warning"].(bool); ok {
			s.cfg.ShowMountEditWarning = v
		}
		if v, ok := imported.Settings["mount_lru_cache_mb"].(float64); ok && v >= 0 {
			s.cfg.MountLRUCacheMB = int(v)
		}
		if v, ok := imported.Settings["local_cache_cap_mb"].(float64); ok && v > 0 {
			s.cfg.LocalCacheCapMB = int(v)
		}
		if v, ok := imported.Settings["safe_gpu_fallback"].(bool); ok {
			s.cfg.SafeGPUFallback = v
		}
		if v, ok := imported.Settings["transfer_mode"].(string); ok && v != "" {
			s.cfg.TransferMode = config.TransferMode(v)
		}
		s.cfg.Sanitize()
		if err := config.Save(s.paths, s.cfg); err != nil {
			s.cfg = prevCfg
			s.cfgMu.Unlock()
			log.Printf("aerodrive: config save failed: %v", err)
			writeError(w, http.StatusInternalServerError, "CONFIG_SAVE_FAILED", "Failed to save configuration.")
			return
		}
	}
	current.APIID = imported.APIID
	current.APIHash = imported.APIHash
	current.BotTokens = imported.BotTokens
	if apiChanged {
		current.UserSessionBlob = nil
		current.AuthVerified = false
		current.BotSessions = nil
	} else if len(current.BotSessions) > 0 {
		allowed := make(map[string]bool, len(imported.BotTokens))
		for _, bt := range imported.BotTokens {
			allowed[bt.ID] = true
		}
		for k := range current.BotSessions {
			if !allowed[k] {
				delete(current.BotSessions, k)
			}
		}
	}
	if err := s.secrets.Seal(current); err != nil {
		s.cfg = prevCfg
		if imported.Settings != nil {
			_ = config.Save(s.paths, prevCfg)
		}
		s.cfgMu.Unlock()
		log.Printf("aerodrive: secrets save failed: %v", err)
		writeError(w, http.StatusInternalServerError, "SECRETS_SAVE_FAILED", "Failed to save imported secrets.")
		return
	}
	nextCfg := s.cfg
	s.cfgMu.Unlock()

	if s.botMgr != nil {
		_ = s.botMgr.HydratePool()
	}
	debug.SetMemoryLimit(int64(nextCfg.RAMCapMB) << 20)
	if s.thumbCache != nil && nextCfg.LocalCacheCapMB > 0 {
		s.thumbCache.SetMaxDiskBytes(int64(nextCfg.LocalCacheCapMB) << 20)
	}
	if s.vaultHolder != nil {
		s.vaultHolder.SetAutoLock(time.Duration(nextCfg.VaultAutoLockMinutes) * time.Minute)
	}
	if s.setTransferMode != nil {
		s.setTransferMode(nextCfg.TransferMode)
	}
	if s.setMountPolicy != nil {
		s.setMountPolicy(nextCfg.MountInPlaceCapMB, nextCfg.ShowMountEditWarning)
	}
	if s.mountMgr != nil {
		s.mountMgr.SetCacheLimitMB(nextCfg.MountLRUCacheMB)
	}
	if apiChanged {
		tg.PurgeRefCaches()
		if s.authMgr != nil {
			_ = s.authMgr.LogoutLocal()
		}
		if s.resetTGClient != nil {
			s.resetTGClient()
		}
		s.BumpAuthEpoch()
		s.hub.Broadcast("auth.session_reset", map[string]any{"reason": "config_import"})
	}
	s.hub.Broadcast("ram.stats", map[string]any{"ram_cap_mb": nextCfg.RAMCapMB})
	writeJSON(w, http.StatusOK, map[string]any{"imported": true, "session_reset": apiChanged, "settings": imported.Settings})
}

var (
	configImportMu    sync.Mutex
	configImportTimes []time.Time
)

func isConfigImportRateLimited() bool {
	configImportMu.Lock()
	defer configImportMu.Unlock()
	cutoff := time.Now().Add(-30 * time.Second)
	kept := configImportTimes[:0]
	for _, t := range configImportTimes {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	configImportTimes = kept
	return len(kept) >= 5
}

func recordConfigImportFailure() {
	configImportMu.Lock()
	defer configImportMu.Unlock()
	cutoff := time.Now().Add(-30 * time.Second)
	kept := configImportTimes[:0]
	for _, t := range configImportTimes {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	configImportTimes = append(kept, time.Now())
}
