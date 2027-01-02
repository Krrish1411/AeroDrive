package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/pcsync"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) handleRepackCandidates(w http.ResponseWriter, r *http.Request) {
	drive := r.URL.Query().Get("drive")
	if drive == "" {
		drive = "normal"
	}
	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		return
	}

	s.cfgMu.RLock()
	threshold := s.cfg.RepackDeadThresholdPct
	s.cfgMu.RUnlock()
	if threshold <= 0 {
		threshold = 30
	}
	if raw := r.URL.Query().Get("threshold"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
			threshold = parsed
		}
	}

	candidates, err := engine.ListRepackCandidates(r.Context(), db, threshold)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "REPACK_LIST_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"drive":         drive,
		"threshold_pct": threshold,
		"candidates":    candidates,
	})
}

func (s *Server) handleRepackVolume(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "ERR_OFFLINE_READ_ONLY", "Offline mode is enabled. Changes are disabled while offline.")
		return
	}
	blobID := r.PathValue("blobId")
	drive := r.URL.Query().Get("drive")
	if drive == "" {
		drive = "normal"
	}
	releaseRepack, acquired := s.tryAcquireRepackLock(drive, blobID)
	if !acquired {
		writeError(w, http.StatusConflict, "REPACK_IN_PROGRESS", "A repack is already running for this volume.")
		return
	}
	defer releaseRepack()

	var masterKey []byte
	var startEpoch uint64
	var err error
	if drive == "vault" {
		if s.vaultKeyFn == nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		startEpoch = s.VaultEpoch()
		masterKey, err = s.vaultKeyFn()
		if err != nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		defer clear(masterKey)
	}

	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		return
	}
	if s.blobFetcher == nil || s.commitVol == nil {
		writeError(w, http.StatusServiceUnavailable, "REPACK_NOT_CONFIGURED", "Volume repack fetcher/committer not configured.")
		return
	}
	s.ramPurger.Touch()
	s.touchVaultActivity(drive)
	defer s.ramPurger.PurgeNow(false)

	repackJobID := "repack-" + blobID
	repackCtx, repackCancel := context.WithCancel(r.Context())
	s.registerDriveTransferCancel(repackJobID, drive, repackCancel)
	defer func() { repackCancel(); s.unregisterTransferCancel(repackJobID) }()

	purgeTrashed := r.URL.Query().Get("purge_trashed") == "true"
	res, err := engine.RepackVolume(repackCtx, db, blobID, s.blobFetcher, masterKey, s.commitVol, engine.RepackOptions{
		PurgeTrashed: purgeTrashed,
		Rollback:     func(c context.Context, refs []vfs.TelegramBlobRef) { s.deleteTelegramBlobs(c, refs) },
	})
	if err != nil {
		if errors.Is(err, engine.ErrRepackHasTrashedEntries) {
			writeError(w, http.StatusConflict, "REPACK_HAS_TRASHED", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "REPACK_FAILED", err.Error())
		return
	}
	if drive == "vault" && s.VaultEpoch() != startEpoch {
		if len(res.NewTelegramRefs) > 0 {
			s.deleteTelegramBlobs(context.WithoutCancel(r.Context()), res.NewTelegramRefs)
		}
		writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault was locked during repack.")
		return
	}
	if drive == "vault" {
		if pErr := s.persistVaultIfUnlocked(r.Context()); pErr != nil {
			// res.NewBlobID is already committed in the in-memory Vault DB; keep both old and new Telegram
			// volumes alive and mark dirty so the next persist retry succeeds without orphaning live data.
			s.markDriveDirty(drive)
			writeError(w, http.StatusInternalServerError, "VAULT_PERSIST_FAILED", "Vault metadata could not be persisted; old volume was kept safe.")
			return
		}
	}
	if res.OldTelegramRef.MessageID > 0 {
		s.deleteTelegramBlobs(r.Context(), []vfs.TelegramBlobRef{res.OldTelegramRef})
	}
	s.markDriveDirty(drive)
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": drive})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRepackFolder(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "ERR_OFFLINE_READ_ONLY", "Offline mode is enabled. Changes are disabled while offline.")
		return
	}
	nodeID := r.PathValue("nodeId")
	drive := r.URL.Query().Get("drive")
	if drive == "" {
		drive = "normal"
	}
	if nodeID == "" || nodeID == vfs.NormalRootID || nodeID == vfs.VaultRootID {
		writeError(w, http.StatusBadRequest, "INVALID_REPACK_TARGET", "Cannot repack drive root.")
		return
	}
	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		return
	}
	lockIDs := resolveFolderRepackLockIDs(r.Context(), db, nodeID)
	releaseRepack, acquired := s.tryAcquireRepackLocks(drive, lockIDs...)
	if !acquired {
		writeError(w, http.StatusConflict, "REPACK_IN_PROGRESS", "A repack is already running for this folder or volume.")
		return
	}
	defer releaseRepack()
	if s.blobFetcher == nil || s.commitVol == nil {
		writeError(w, http.StatusServiceUnavailable, "REPACK_NOT_CONFIGURED", "Volume repack fetcher/committer not configured.")
		return
	}
	s.ramPurger.Touch()
	s.touchVaultActivity(drive)
	defer s.ramPurger.PurgeNow(false)

	var nodeType string
	if err := db.QueryRowContext(r.Context(), `SELECT node_type FROM nodes WHERE id = ? AND is_trashed = 0`, nodeID).Scan(&nodeType); err != nil {
		writeError(w, http.StatusNotFound, "NODE_NOT_FOUND", "Folder not found.")
		return
	}
	if nodeType == "zip_folder" {
		var masterKey []byte
		var startEpoch uint64
		if drive == "vault" {
			if s.vaultKeyFn == nil {
				writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
				return
			}
			startEpoch = s.VaultEpoch()
			var kErr error
			masterKey, kErr = s.vaultKeyFn()
			if kErr != nil {
				writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
				return
			}
			defer clear(masterKey)
		}
		repackJobID := "repack-" + nodeID
		repackCtx, repackCancel := context.WithCancel(r.Context())
		s.registerDriveTransferCancel(repackJobID, drive, repackCancel)
		defer func() { repackCancel(); s.unregisterTransferCancel(repackJobID) }()

		purgeTrashed := r.URL.Query().Get("purge_trashed") == "true"
		res, err := engine.RepackFolderTree(repackCtx, db, nodeID, drive, s.blobFetcher, masterKey, s.commitVol, func(ev string, payload any) {
			s.hub.Broadcast(ev, payload)
		}, engine.RepackOptions{
			PurgeTrashed: purgeTrashed,
			Rollback:     func(c context.Context, refs []vfs.TelegramBlobRef) { s.deleteTelegramBlobs(c, refs) },
		})
		if err != nil {
			if errors.Is(err, engine.ErrRepackHasTrashedEntries) {
				writeError(w, http.StatusConflict, "REPACK_HAS_TRASHED", err.Error())
				return
			}
			writeError(w, http.StatusInternalServerError, "REPACK_FAILED", err.Error())
			return
		}
		if drive == "vault" && s.VaultEpoch() != startEpoch {
			if len(res.NewTelegramRefs) > 0 {
				s.deleteTelegramBlobs(context.WithoutCancel(r.Context()), res.NewTelegramRefs)
			}
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault was locked during repack.")
			return
		}
		if drive == "vault" {
			if pErr := s.persistVaultIfUnlocked(r.Context()); pErr != nil {
				s.markDriveDirty(drive)
				writeError(w, http.StatusInternalServerError, "VAULT_PERSIST_FAILED", "Vault metadata could not be persisted; old volume was kept safe.")
				return
			}
		}
		if len(res.OldTelegramRefs) > 0 {
			s.deleteTelegramBlobs(r.Context(), res.OldTelegramRefs)
		}
		s.markDriveDirty(drive)
		s.hub.Broadcast("drive.refresh", map[string]any{"drive": drive})
		writeJSON(w, http.StatusOK, res)
		return
	}

	if drive == "vault" {
		writeError(w, http.StatusBadRequest, "REPACK_UNSUPPORTED", "Loose folder repack is supported on Normal Drive.")
		return
	}
	repackJobID := "repack-" + nodeID
	repackCtx, repackCancel := context.WithCancel(r.Context())
	s.registerDriveTransferCancel(repackJobID, drive, repackCancel)
	defer func() { repackCancel(); s.unregisterTransferCancel(repackJobID) }()
	packed, err := pcsync.RepackFolderToBundle(
		repackCtx, db, nodeID, s.blobFetcher,
		func(cCtx context.Context, filename string, reader io.Reader) (pcsync.CommittedBundle, error) {
			upCtx := tg.WithUploadMeta(cCtx, filename, "application/zip")
			newID, chID, topicID, msgID, cErr := s.commitVol(upCtx, "zip_volume", reader)
			if cErr != nil {
				return pcsync.CommittedBundle{}, cErr
			}
			return pcsync.CommittedBundle{BlobID: newID, ChannelID: chID, TopicID: topicID, MessageID: msgID}, nil
		},
		func(dCtx context.Context, refs []vfs.TelegramBlobRef) { s.deleteTelegramBlobs(dCtx, refs) },
		func(ev string, payload any) { s.hub.Broadcast(ev, payload) },
		filepath.Join(s.paths.DataDir, "spools"),
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "REPACK_FAILED", err.Error())
		return
	}
	s.markDriveDirty(drive)
	writeJSON(w, http.StatusOK, map[string]any{"packed_files": packed, "status": "completed"})
}
