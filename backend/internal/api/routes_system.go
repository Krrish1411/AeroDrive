package api

import (
	"encoding/json"
	"net/http"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	s.cfgMu.RLock()
	cfg := s.cfg
	s.cfgMu.RUnlock()

	var cacheUsed int64
	if s.thumbCache != nil {
		cacheUsed = s.thumbCache.DiskUsedBytes()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":                 "ok",
		"version":                s.version,
		"ram_alloc_bytes":        mem.Alloc,
		"ram_cap_mb":             cfg.RAMCapMB,
		"local_cache_cap_mb":     cfg.LocalCacheCapMB,
		"local_cache_used_bytes": cacheUsed,
		"offline_mode":           cfg.OfflineMode,
		"vault_unlocked":         s.vaultDB.IsUnlocked(),
	})
}

func (s *Server) handleGetConfig(w http.ResponseWriter, _ *http.Request) {
	s.cfgMu.RLock()
	cfg := s.cfg
	s.cfgMu.RUnlock()
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handlePatchConfig(w http.ResponseWriter, r *http.Request) {
	s.cfgMu.Lock()
	wasOffline := s.cfg.OfflineMode
	next := s.cfg
	if err := json.NewDecoder(r.Body).Decode(&next); err != nil {
		s.cfgMu.Unlock()
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid config JSON payload.")
		return
	}
	next.DataDir = s.paths.DataDir
	next.Sanitize()

	if err := config.Save(s.paths, next); err != nil {
		s.cfgMu.Unlock()
		writeError(w, http.StatusInternalServerError, "CONFIG_SAVE_FAILED", err.Error())
		return
	}
	s.cfg = next
	s.cfgMu.Unlock()

	debug.SetMemoryLimit(int64(next.RAMCapMB) << 20)
	if s.thumbCache != nil && next.LocalCacheCapMB > 0 {
		s.thumbCache.SetMaxDiskBytes(int64(next.LocalCacheCapMB) << 20)
	}
	if s.vaultHolder != nil {
		s.vaultHolder.SetAutoLock(time.Duration(next.VaultAutoLockMinutes) * time.Minute)
	}
	if s.setTransferMode != nil {
		s.setTransferMode(next.TransferMode)
	}
	if s.setMountPolicy != nil {
		s.setMountPolicy(next.MountInPlaceCapMB, next.ShowMountEditWarning)
	}
	s.hub.Broadcast("ram.stats", map[string]any{"ram_cap_mb": next.RAMCapMB})
	if !wasOffline && next.OfflineMode && s.resetTGClient != nil {
		s.resetTGClient()
	}
	if wasOffline && !next.OfflineMode && s.baseCtx != nil {
		go s.verifyAndPullOnOnline(s.baseCtx)
	}
	writeJSON(w, http.StatusOK, next)
}

func (s *Server) handleGetStats(w http.ResponseWriter, r *http.Request) {
	drive := r.URL.Query().Get("drive")
	if drive == "" {
		drive = "normal"
	}
	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		return
	}

	stats, err := vfs.GetStorageStats(r.Context(), db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "STATS_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}
