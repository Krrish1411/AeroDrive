package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) handleListStorageChannels(w http.ResponseWriter, r *http.Request) {
	if s.channelMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "CHANNELS_UNAVAILABLE", "Channel manager is not configured.")
		return
	}
	if r.URL.Query().Get("local") == "true" {
		id, title := s.channelMgr.ActiveChannel(r.Context())
		writeJSON(w, http.StatusOK, map[string]any{
			"active_channel_id":    id,
			"active_channel_title": title,
		})
		return
	}
	res, err := s.channelMgr.ListChannels(r.Context())
	if err != nil {
		if errors.Is(err, tg.ErrSessionExpired) {
			writeError(w, http.StatusUnauthorized, "SESSION_EXPIRED", "Telegram session expired. Please sign in again.")
			return
		}
		writeError(w, http.StatusBadGateway, "CHANNELS_LIST_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSelectStorageChannel(w http.ResponseWriter, r *http.Request) {
	if s.channelMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "CHANNELS_UNAVAILABLE", "Channel manager is not configured.")
		return
	}
	var body struct {
		ChannelID int64 `json:"channel_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Expected JSON with channel_id.")
		return
	}
	prevID, _ := s.channelMgr.ActiveChannel(r.Context())
	if prevID != 0 && prevID != body.ChannelID {
		s.cancelAllActiveTransfers(800 * time.Millisecond)
		s.flushAndLockVault(r.Context(), "channel_switch")
		tg.PurgeRefCaches()
	}
	topo, title, err := s.channelMgr.SelectAndProvisionChannel(r.Context(), body.ChannelID)
	if err != nil {
		if errors.Is(err, tg.ErrSessionExpired) {
			writeError(w, http.StatusUnauthorized, "SESSION_EXPIRED", "Telegram session expired. Please sign in again.")
			return
		}
		writeError(w, http.StatusBadGateway, "CHANNEL_SELECT_FAILED", err.Error())
		return
	}
	if prevID != 0 && prevID != body.ChannelID {
		s.resetStateForNewChannel(r.Context(), false)
	} else if s.normalDB != nil {
		_, _ = s.normalDB.DB().ExecContext(r.Context(), `DELETE FROM meta WHERE key LIKE 'last_pulled_%' OR key = 'has_ever_synced_non_empty'`)
	}
	resp := map[string]any{"topology": topo, "title": title}
	restoredNodes := 0
	if s.syncPullFn != nil {
		pullCtx, cancel := context.WithTimeout(tg.WithForcePull(r.Context()), 25*time.Second)
		pullRes, pErr := s.syncPullFn(pullCtx)
		cancel()
		if pErr == nil {
			restoredNodes = pullRes.RestoredNodes
			resp["restored_nodes"] = pullRes.RestoredNodes
			resp["vault_restored"] = pullRes.VaultRestored
		}
	}
	if restoredNodes == 0 && s.probeChannelFiles != nil {
		probeCtx, pCancel := context.WithTimeout(r.Context(), 12*time.Second)
		hasNormal, hasVault, _ := s.probeChannelFiles(probeCtx)
		pCancel()
		resp["has_normal_files"] = hasNormal
		resp["has_vault_files"] = hasVault
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleCreateStorageChannel(w http.ResponseWriter, r *http.Request) {
	if s.channelMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "CHANNELS_UNAVAILABLE", "Channel manager is not configured.")
		return
	}
	var body struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Expected JSON with title.")
		return
	}
	prevID, _ := s.channelMgr.ActiveChannel(r.Context())
	prevMissing := prevID == 0
	if prevID > 0 {
		exists, _, _, reason := s.channelMgr.VerifyActiveChannel(r.Context())
		prevMissing = !exists && reason == "channel_missing"
	}
	topo, title, err := s.channelMgr.CreateAndProvisionChannel(r.Context(), body.Title)
	if err != nil {
		if errors.Is(err, tg.ErrSessionExpired) {
			writeError(w, http.StatusUnauthorized, "SESSION_EXPIRED", "Telegram session expired. Please sign in again.")
			return
		}
		writeError(w, http.StatusBadGateway, "CHANNEL_CREATE_FAILED", err.Error())
		return
	}
	switchingChannel := prevID != 0 && prevID != topo.ChannelID
	shouldReset := prevMissing || switchingChannel
	if shouldReset {
		s.resetStateForNewChannel(r.Context(), switchingChannel)
	}
	if s.hub != nil {
		s.hub.Broadcast("sync.status", map[string]any{
			"state":        "synced",
			"drive":        "normal",
			"error":        "",
			"last_sync_at": time.Now().Unix(),
			"vfs_msg_id":   0,
		})
	}
	writeJSON(w, http.StatusCreated, map[string]any{"topology": topo, "title": title, "cache_reset": shouldReset})
}

func (s *Server) resetStateForNewChannel(ctx context.Context, switchingExisting bool) {
	if switchingExisting {
		s.cancelAllActiveTransfers(800 * time.Millisecond)
		s.flushAndLockVault(ctx, "channel_switch")
		tg.PurgeRefCaches()
	}
	s.resetLocalDriveState(ctx, false)
	if s.hub != nil {
		s.hub.Broadcast("drive.refresh", map[string]any{"drive": "normal"})
	}
}

func (s *Server) resetLocalDriveState(ctx context.Context, clearChannelMeta bool) {
	if s.normalDB != nil {
		_ = vfs.ResetNormalDriveData(ctx, s.normalDB.DB())
		q := `DELETE FROM meta WHERE key LIKE 'last_pulled_%' OR key LIKE 'last_weekly_snapshot_%' OR key LIKE 'ops_msg:%' OR key = 'has_ever_synced_non_empty' OR key = 'dirty_normal'`
		if clearChannelMeta {
			q = `DELETE FROM meta WHERE key LIKE 'storage_channel_%' OR key LIKE 'topic_%' OR key LIKE 'last_pulled_%' OR key LIKE 'last_weekly_snapshot_%' OR key LIKE 'ops_msg:%' OR key = 'has_ever_synced_non_empty' OR key = 'dirty_normal'`
		}
		_, _ = s.normalDB.DB().ExecContext(ctx, q)
	}
	if ldb := s.localStateDB(); ldb != nil {
		_, _ = ldb.ExecContext(ctx, `DELETE FROM pending_tg_deletes`)
		_, _ = ldb.ExecContext(ctx, `DELETE FROM transfer_jobs`)
		_, _ = ldb.ExecContext(ctx, `DELETE FROM sync_conflicts`)
	}
	if s.thumbCache != nil {
		s.thumbCache.ClearDisk()
	}
	ClearThumbNegCache()
	if s.streamCache != nil {
		s.streamCache.ClearAll()
	}
}

func (s *Server) flushDirtyDrivesBeforeWipe(ctx context.Context) error {
	if s.normalDB == nil || s.normalDB.DB() == nil || s.cloudSync == nil {
		return nil
	}
	ndb := s.normalDB.DB()
	for _, drive := range []string{"normal", "vault"} {
		var dirty string
		_ = ndb.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, "dirty_"+drive).Scan(&dirty)
		if dirty != "1" {
			continue
		}
		if err := s.cloudSync.FlushNow(drive); err != nil {
			return err
		}
		var stillDirty string
		_ = ndb.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, "dirty_"+drive).Scan(&stillDirty)
		if stillDirty == "1" {
			return errors.New("dirty_" + drive + " remains unsynced")
		}
	}
	return nil
}

var cacheResetInFlight atomic.Bool

func (s *Server) handleResetStorageCache(w http.ResponseWriter, r *http.Request) {
	if s.normalDB == nil {
		writeError(w, http.StatusServiceUnavailable, "DB_UNAVAILABLE", "Normal drive database is not available.")
		return
	}
	if !cacheResetInFlight.CompareAndSwap(false, true) {
		writeError(w, http.StatusConflict, "RESET_IN_PROGRESS", "A cache reset is already in progress.")
		return
	}
	defer cacheResetInFlight.Store(false)
	var body struct {
		ForceDiscard bool `json:"force_discard"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if pErr := s.persistVaultIfUnlocked(r.Context()); pErr != nil && !body.ForceDiscard {
		writeError(w, http.StatusConflict, "SYNC_FLUSH_FAILED", "Failed to save Vault index before reset: "+pErr.Error())
		return
	}
	if err := s.flushDirtyDrivesBeforeWipe(r.Context()); err != nil && !body.ForceDiscard {
		writeError(w, http.StatusConflict, "SYNC_FLUSH_FAILED", "Unsynced changes could not be flushed before cache reset: "+err.Error())
		return
	}
	var vaultHeaderSynced string
	_ = s.normalDB.DB().QueryRowContext(r.Context(), `SELECT value FROM meta WHERE key = 'last_pulled_vault_header_msg_id'`).Scan(&vaultHeaderSynced)

	s.cancelAllActiveTransfers(800 * time.Millisecond)
	if s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
		s.vaultHolder.Lock("cache_reset")
	} else {
		s.WipeVaultRuntimeState("cache_reset")
	}
	if s.thumbCache != nil {
		s.thumbCache.ClearDisk()
	}
	ClearThumbNegCache()
	if s.streamCache != nil {
		s.streamCache.ClearAll()
	}
	if p := s.paths.VaultDBPath(); p != "" {
		_ = os.Remove(p)
	}
	if body.ForceDiscard || vaultHeaderSynced != "" {
		if p := s.vaultHeaderPath(); p != "" {
			_ = os.Remove(p)
		}
	}
	if err := vfs.ResetNormalDriveData(r.Context(), s.normalDB.DB()); err != nil {
		writeError(w, http.StatusInternalServerError, "RESET_CACHE_FAILED", err.Error())
		return
	}
	_, _ = s.normalDB.DB().ExecContext(r.Context(), `
DELETE FROM meta WHERE key LIKE 'last_pulled_%'
   OR key LIKE 'last_weekly_snapshot_%'
   OR key LIKE 'ops_msg:%'
   OR key = 'has_ever_synced_non_empty'`)
	if s.hub != nil {
		s.hub.Broadcast("vault.locked", map[string]any{"reason": "cache_reset"})
		s.hub.Broadcast("drive.refresh", map[string]any{"drive": "normal"})
		s.hub.Broadcast("drive.refresh", map[string]any{"drive": "vault"})
	}
	writeJSON(w, http.StatusOK, map[string]any{"reset": true})
}

func (s *Server) handleVerifyStorageChannel(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeJSON(w, http.StatusOK, map[string]any{"exists": true, "offline": true})
		return
	}
	if s.channelMgr == nil {
		writeJSON(w, http.StatusOK, map[string]any{"exists": false, "reason": "not_configured"})
		return
	}
	exists, id, title, reason := s.channelMgr.VerifyActiveChannel(r.Context())
	if !exists && reason == "channel_missing" {
		if s.syncPullFn != nil {
			go func() {
				pCtx, cancel := context.WithTimeout(s.baseCtx, 20*time.Second)
				defer cancel()
				_, _ = s.syncPullFn(pCtx)
			}()
		} else if s.hub != nil {
			s.hub.Broadcast("storage.channel_missing", map[string]any{"reason": "Telegram storage channel was deleted or is no longer accessible."})
			s.hub.Broadcast("sync.status", map[string]any{"state": "error", "error": "Storage channel not found", "last_sync_at": 0})
		}
	}
	resp := map[string]any{
		"exists":               exists,
		"active_channel_id":    id,
		"active_channel_title": title,
	}
	if reason != "" {
		resp["reason"] = reason
	}
	writeJSON(w, http.StatusOK, resp)
}
