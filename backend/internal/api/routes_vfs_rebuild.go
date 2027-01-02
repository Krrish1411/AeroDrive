package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) registerStorageAndVFSRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/storage/channels", s.handleListStorageChannels)
	mux.HandleFunc("POST /api/v1/storage/select", s.handleSelectStorageChannel)
	mux.HandleFunc("POST /api/v1/storage/create", s.handleCreateStorageChannel)
	mux.HandleFunc("POST /api/v1/storage/reset-cache", s.handleResetStorageCache)
	mux.HandleFunc("GET /api/v1/storage/verify", s.handleVerifyStorageChannel)
	mux.HandleFunc("POST /api/v1/storage/rebuild", s.handleRebuildFromTelegram)
	mux.HandleFunc("GET /api/v1/vfs/status", s.handleVFSStatus)
	mux.HandleFunc("POST /api/v1/vfs/backup-now", s.handleVFSBackupNow)
	mux.HandleFunc("GET /api/v1/vfs/snapshots", s.handleListVFSSnapshots)
	mux.HandleFunc("POST /api/v1/vfs/snapshots/restore", s.handleRestoreVFSSnapshot)
	mux.HandleFunc("GET /api/v1/vault/status", s.handleVaultStatus)
	mux.HandleFunc("POST /api/v1/vault/setup", s.handleVaultSetup)
	mux.HandleFunc("POST /api/v1/vault/setup/commit", s.handleVaultSetupCommit)
	mux.HandleFunc("POST /api/v1/vault/setup/cancel", s.handleVaultSetupCancel)
	mux.HandleFunc("POST /api/v1/vault/unlock", s.handleVaultUnlock)
	mux.HandleFunc("POST /api/v1/vault/lock", s.handleVaultLock)
	mux.HandleFunc("POST /api/v1/vault/touch", s.handleVaultTouch)
	mux.HandleFunc("POST /api/v1/vault/keepalive", s.handleVaultKeepalive)
	mux.HandleFunc("POST /api/v1/vault/change-password", s.handleVaultChangePassword)
	mux.HandleFunc("POST /api/v1/config/export", s.handleConfigExport)
	mux.HandleFunc("POST /api/v1/config/import", s.handleConfigImport)
	mux.HandleFunc("GET /api/v1/mount/status", s.handleMountStatus)
	mux.HandleFunc("POST /api/v1/mount/enable", s.handleMountEnable)
	mux.HandleFunc("POST /api/v1/mount/disable", s.handleMountDisable)
}

func (s *Server) isVFSReadOnlyLocked(ctx context.Context) bool {
	if s.normalDB == nil || s.normalDB.DB() == nil {
		return false
	}
	userVer, minVer, err := vfs.ReadSchemaInfo(ctx, s.normalDB.DB())
	if err != nil {
		return true
	}
	return userVer > vfs.CurrentSchemaVersion || minVer > vfs.CurrentSchemaVersion
}

var (
	backupNowInFlight atomic.Bool
	rebuildInFlight   atomic.Bool
)

func (s *Server) handleVFSBackupNow(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled.")
		return
	}
	if s.isVFSReadOnlyLocked(r.Context()) {
		writeError(w, http.StatusLocked, "VFS_READ_ONLY_LOCKED", "Newer storage format detected — update AeroDrive before backing up.")
		return
	}
	if !backupNowInFlight.CompareAndSwap(false, true) {
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "already_running": true})
		return
	}
	if s.cloudSync != nil {
		includeVault := s.vaultDB != nil && s.vaultDB.IsUnlocked()
		s.spawnBG(func(_ context.Context) {
			defer backupNowInFlight.Store(false)
			s.cloudSync.FlushManual("normal")
			if includeVault {
				s.cloudSync.FlushManual("vault")
			}
		})
	} else {
		backupNowInFlight.Store(false)
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (s *Server) handleListVFSSnapshots(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled.")
		return
	}
	if s.listSnapshots == nil {
		writeJSON(w, http.StatusOK, map[string]any{"drive": "normal", "snapshots": []any{}})
		return
	}
	drive := r.URL.Query().Get("drive")
	if drive != "vault" {
		drive = "normal"
	}
	snaps, err := s.listSnapshots(r.Context(), drive)
	if err != nil {
		writeError(w, http.StatusBadGateway, "SNAPSHOT_LIST_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"drive": drive, "snapshots": snaps})
}

func (s *Server) handleRestoreVFSSnapshot(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled.")
		return
	}
	if s.isVFSReadOnlyLocked(r.Context()) {
		writeError(w, http.StatusLocked, "VFS_READ_ONLY_LOCKED", "Newer storage format detected — update AeroDrive before restoring.")
		return
	}
	if s.restoreSnapshot == nil {
		writeError(w, http.StatusServiceUnavailable, "SNAPSHOT_RESTORE_UNAVAILABLE", "Snapshot restore is not configured.")
		return
	}
	var body struct {
		Drive string `json:"drive"`
		MsgID int64  `json:"msg_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.MsgID <= 0 {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Expected JSON with valid msg_id.")
		return
	}
	if body.Drive != "vault" {
		body.Drive = "normal"
	}
	if body.Drive == "vault" && s.vaultDB != nil && s.vaultDB.IsUnlocked() {
		writeError(w, http.StatusConflict, "VAULT_UNLOCKED", "Lock Vault before restoring a Vault snapshot.")
		return
	}
	restored, err := s.restoreSnapshot(r.Context(), body.Drive, body.MsgID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "SNAPSHOT_RESTORE_FAILED", err.Error())
		return
	}
	s.markDriveDirty(body.Drive)
	if s.cloudSync != nil {
		d := body.Drive
		s.spawnBG(func(_ context.Context) { _ = s.cloudSync.FlushNow(d) })
	}
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": body.Drive, "reason": "snapshot_restore"})
	writeJSON(w, http.StatusOK, map[string]any{"restored_nodes": restored, "msg_id": body.MsgID})
}

func (s *Server) handleVFSStatus(w http.ResponseWriter, r *http.Request) {
	userVer, minVer, err := vfs.ReadSchemaInfo(r.Context(), s.normalDB.DB())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "VFS_STATUS_FAILED", err.Error())
		return
	}
	locked := userVer > vfs.CurrentSchemaVersion || minVer > vfs.CurrentSchemaVersion
	writeJSON(w, http.StatusOK, map[string]any{
		"schema_version":     userVer,
		"min_reader_version": minVer,
		"supported_version":  vfs.CurrentSchemaVersion,
		"read_only_locked":   locked,
	})
}

func (s *Server) handleRebuildFromTelegram(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled. Disable offline mode to rebuild from Telegram.")
		return
	}
	if s.isVFSReadOnlyLocked(r.Context()) {
		writeError(w, http.StatusLocked, "VFS_READ_ONLY_LOCKED", "Newer storage format detected — update AeroDrive before rebuilding.")
		return
	}
	if s.rebuildFromTG == nil {
		writeError(w, http.StatusServiceUnavailable, "REBUILD_UNAVAILABLE", "Telegram rebuild engine is not configured.")
		return
	}
	if !rebuildInFlight.CompareAndSwap(false, true) {
		writeError(w, http.StatusConflict, "REBUILD_IN_PROGRESS", "A Telegram index rebuild is already running.")
		return
	}
	defer rebuildInFlight.Store(false)
	var body struct {
		Drive string `json:"drive"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && err.Error() != "EOF" {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid rebuild request body.")
		return
	}
	drive := body.Drive
	if drive == "" {
		drive = "normal"
	}
	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		return
	}
	var vaultMK []byte
	if drive == "vault" {
		if s.vaultKeyFn == nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked. Unlock before rebuilding.")
			return
		}
		mk, err := s.vaultKeyFn()
		if err != nil || len(mk) != 32 {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked. Unlock before rebuilding.")
			return
		}
		vaultMK = mk
		defer clear(vaultMK)
	}

	report, err := s.rebuildFromTG(r.Context(), db, drive, vaultMK)
	if err != nil {
		if errors.Is(err, vfs.ErrVaultLocked) {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked. Unlock before rebuilding.")
			return
		}
		writeError(w, http.StatusBadGateway, "REBUILD_FAILED", err.Error())
		return
	}
	if drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}
	s.markDriveDirty(drive)
	ClearThumbNegCache()
	engine.ClearMultiPartCache()
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": drive, "reason": "rebuild"})
	writeJSON(w, http.StatusOK, report)
}
