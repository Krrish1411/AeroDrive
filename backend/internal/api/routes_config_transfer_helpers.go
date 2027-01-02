package api

import (
	"context"
	"log"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
)

func applyImportedSettings(cfg *config.AppConfig, settings map[string]any) {
	if settings == nil {
		return
	}
	if v, ok := settings["theme"].(string); ok && v != "" {
		cfg.Theme = v
	}
	if v, ok := settings["accent_color"].(string); ok && v != "" {
		cfg.AccentColor = v
	}
	if rawMap, ok := settings["custom_shortcuts"].(map[string]any); ok {
		cs := make(map[string]string, len(rawMap))
		for k, val := range rawMap {
			if sv, ok := val.(string); ok && sv != "" {
				cs[k] = sv
			}
		}
		cfg.CustomShortcuts = cs
	}
	if v, ok := settings["default_view"].(string); ok && v != "" {
		cfg.DefaultView = v
	}
	if v, ok := settings["ram_cap_mb"].(float64); ok && v > 0 {
		cfg.RAMCapMB = int(v)
	}
	if v, ok := settings["vault_lock_on_blur"].(bool); ok {
		cfg.VaultLockOnBlur = v
	}
	if v, ok := settings["vault_auto_lock_minutes"].(float64); ok && v >= 0 {
		cfg.VaultAutoLockMinutes = int(v)
	}
	if v, ok := settings["repack_dead_threshold_pct"].(float64); ok && v > 0 {
		cfg.RepackDeadThresholdPct = int(v)
	}
	if v, ok := settings["mount_in_place_cap_mb"].(float64); ok && v > 0 {
		cfg.MountInPlaceCapMB = int(v)
	}
	if v, ok := settings["show_mount_edit_warning"].(bool); ok {
		cfg.ShowMountEditWarning = v
	}
	if v, ok := settings["mount_lru_cache_mb"].(float64); ok && v >= 0 {
		cfg.MountLRUCacheMB = int(v)
	}
	if v, ok := settings["local_cache_cap_mb"].(float64); ok && v > 0 {
		cfg.LocalCacheCapMB = int(v)
	}
	if v, ok := settings["safe_gpu_fallback"].(bool); ok {
		cfg.SafeGPUFallback = v
	}
	if v, ok := settings["transfer_mode"].(string); ok && v != "" {
		cfg.TransferMode = config.TransferMode(v)
	}
	cfg.Sanitize()
}

// CancelAllActiveTransfers cancels all normal and vault transfers and waits up to wait for them to unregister.
func (s *Server) CancelAllActiveTransfers(wait time.Duration) {
	s.cancelAllActiveTransfers(wait)
}

func (s *Server) cancelAllActiveTransfers(wait time.Duration) {
	if s.activeDriveTransferCount("vault") == 0 && s.activeDriveTransferCount("normal") == 0 {
		return
	}
	s.cancelDriveTransfers("vault")
	s.cancelDriveTransfers("normal")
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) &&
		(s.activeDriveTransferCount("vault") > 0 || s.activeDriveTransferCount("normal") > 0) {
		time.Sleep(25 * time.Millisecond)
	}
}

func (s *Server) flushAndLockVault(ctx context.Context, reason string) {
	s.cancelAllActiveTransfers(800 * time.Millisecond)
	if s.vaultThumbFlush != nil {
		fCtx, fCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_ = s.vaultThumbFlush(fCtx)
		fCancel()
	}
	pCtx, pCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	if pErr := s.persistVaultIfUnlocked(pCtx); pErr != nil {
		log.Printf("[vault] flushAndLockVault persist failed (%s): %v", reason, pErr)
		s.markDriveDirty("vault")
	}
	pCancel()
	if s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
		s.vaultHolder.Lock(reason)
	} else {
		s.WipeVaultRuntimeState(reason)
	}
}
