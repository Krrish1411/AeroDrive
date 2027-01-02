package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/pcsync"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) requirePCSync(w http.ResponseWriter) bool {
	if s.pcSync == nil {
		writeError(w, http.StatusServiceUnavailable, "PCSYNC_NOT_CONFIGURED", "PC folder sync watcher is not configured.")
		return false
	}
	return true
}

func (s *Server) handleListPCSyncFolders(w http.ResponseWriter, r *http.Request) {
	if !s.requirePCSync(w) {
		return
	}
	folders, err := s.pcSync.ListFolders(r.Context())
	if err != nil {
		log.Printf("api.pcsync.list: %v", err)
		writeError(w, http.StatusInternalServerError, "PCSYNC_LIST_FAILED", "Failed to list sync folders.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": folders})
}

func (s *Server) handleAddPCSyncFolder(w http.ResponseWriter, r *http.Request) {
	if !s.requirePCSync(w) {
		return
	}
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "ERR_OFFLINE_READ_ONLY", "Offline mode is enabled. Changes are disabled while offline.")
		return
	}
	var body struct {
		LocalPath      string `json:"local_path"`
		RemoteFolderID string `json:"remote_folder_id"`
		Drive          string `json:"drive"`
		SyncMode       string `json:"sync_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid sync folder payload.")
		return
	}
	if body.Drive != "vault" {
		body.Drive = "normal"
	}
	if body.Drive == "vault" && body.SyncMode == pcsync.SyncModeInitialBundle {
		writeError(w, http.StatusBadRequest, "PCSYNC_BUNDLE_UNSUPPORTED", "initial_bundle is supported on Normal Drive only.")
		return
	}
	targetDB, ok := s.resolveDriveDB(w, body.Drive)
	if !ok {
		return
	}
	rootID := vfs.NormalRootID
	if body.Drive == "vault" {
		rootID = vfs.VaultRootID
	}
	if body.RemoteFolderID == "" || body.RemoteFolderID == "root" || body.RemoteFolderID == vfs.NormalRootID || body.RemoteFolderID == vfs.VaultRootID {
		folderName := filepath.Base(filepath.Clean(body.LocalPath))
		if folderName == "" || folderName == "." || folderName == string(filepath.Separator) {
			folderName = "Synced Folder"
		}
		var existingID string
		qErr := targetDB.QueryRowContext(r.Context(), `
SELECT id FROM nodes WHERE parent_id = ? AND name = ? AND node_type = 'folder' AND is_trashed = 0 LIMIT 1`,
			rootID, folderName).Scan(&existingID)
		if qErr == nil && existingID != "" {
			body.RemoteFolderID = existingID
		} else {
			created, cErr := vfs.CreateFolder(r.Context(), targetDB, uuid.NewString(), rootID, folderName)
			if cErr != nil {
				log.Printf("api.pcsync.add.createFolder(%s): %v", body.Drive, cErr)
				writeError(w, http.StatusInternalServerError, "PCSYNC_FOLDER_CREATE_FAILED", "Failed to create remote sync folder.")
				return
			}
			body.RemoteFolderID = created.ID
			s.markDriveDirty(body.Drive)
			s.hub.Broadcast("drive.refresh", map[string]any{"drive": body.Drive})
		}
	}
	folder, err := s.pcSync.AddFolder(r.Context(), body.LocalPath, body.RemoteFolderID, body.Drive)
	if err != nil {
		log.Printf("api.pcsync.add(%s): %v", body.Drive, err)
		writeError(w, http.StatusBadRequest, "PCSYNC_ADD_FAILED", "Could not add sync folder. Check that the folder exists and is accessible.")
		return
	}
	if body.SyncMode != "" && s.pcSyncUploader != nil {
		_ = s.pcSyncUploader.SetSyncMode(r.Context(), folder.ID, body.SyncMode)
	}
	s.bgWG.Add(1)
	go func(f pcsync.SyncFolder, mode string) {
		defer s.bgWG.Done()
		if s.baseCtx.Err() != nil || s.IsOffline() {
			return
		}
		_, _ = s.pcSync.ScanNow(s.baseCtx)
		if s.baseCtx.Err() != nil || s.IsOffline() || f.Drive == "vault" {
			return
		}
		if mode == pcsync.SyncModeInitialBundle && s.pcSyncUploader != nil && s.blobFetcher != nil && s.commitVol != nil {
			s.pcSync.WaitSettleIdle(s.baseCtx)
			if s.baseCtx.Err() != nil || s.IsOffline() {
				return
			}
			s.pcSyncUploader.WaitIdle(s.baseCtx)
			if s.baseCtx.Err() != nil || s.IsOffline() {
				return
			}
			if ldb := s.localStateDB(); ldb != nil {
				var stillExists int
				if ldb.QueryRowContext(s.baseCtx, `SELECT 1 FROM sync_folders WHERE id = ? LIMIT 1`, f.ID).Scan(&stillExists) != nil {
					return
				}
			}
			packed, rErr := pcsync.RepackFolderToBundle(
				s.baseCtx, s.normalDB.DB(), f.RemoteFolderID, s.blobFetcher,
				func(cCtx context.Context, filename string, reader io.Reader) (pcsync.CommittedBundle, error) {
					upCtx := tg.WithUploadMeta(cCtx, filename, "application/zip")
					bid, chID, tid, mid, cErr := s.commitVol(upCtx, "zip_volume", reader)
					return pcsync.CommittedBundle{BlobID: bid, ChannelID: chID, TopicID: tid, MessageID: mid}, cErr
				},
				func(dCtx context.Context, refs []vfs.TelegramBlobRef) { s.deleteTelegramBlobs(dCtx, refs) },
				func(ev string, payload any) { s.hub.Broadcast(ev, payload) },
				filepath.Join(s.paths.DataDir, "spool"),
			)
			if rErr == nil && packed > 0 {
				s.markDriveDirty(f.Drive)
			}
			if s.baseCtx.Err() == nil {
				_ = s.pcSyncUploader.SetSyncMode(s.baseCtx, f.ID, pcsync.SyncModeIndividual)
			}
		}
	}(folder, body.SyncMode)
	writeJSON(w, http.StatusCreated, map[string]any{"folder": folder})
}

func (s *Server) handleDeletePCSyncFolder(w http.ResponseWriter, r *http.Request) {
	if !s.requirePCSync(w) {
		return
	}
	id := r.PathValue("id")
	if err := s.pcSync.RemoveFolder(r.Context(), id); err != nil {
		if errors.Is(err, pcsync.ErrFolderNotFound) {
			writeError(w, http.StatusNotFound, "SYNC_FOLDER_NOT_FOUND", "Sync folder not found.")
			return
		}
		log.Printf("api.pcsync.delete(%s): %v", id, err)
		writeError(w, http.StatusInternalServerError, "PCSYNC_DELETE_FAILED", "Failed to remove sync folder.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": true})
}

func (s *Server) handlePCSyncScan(w http.ResponseWriter, r *http.Request) {
	if !s.requirePCSync(w) {
		return
	}
	queued, err := s.pcSync.ScanNow(r.Context())
	if err != nil {
		log.Printf("api.pcsync.scan: %v", err)
		writeError(w, http.StatusInternalServerError, "PCSYNC_SCAN_FAILED", "Failed to scan sync folders.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"queued_files": queued})
}

func (s *Server) handlePCSyncRepack(w http.ResponseWriter, r *http.Request) {
	if !s.requirePCSync(w) {
		return
	}
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "ERR_OFFLINE_READ_ONLY", "Offline mode is enabled.")
		return
	}
	var body struct {
		FolderID string `json:"folder_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid repack request.")
		return
	}
	db := s.normalDB.DB()
	localDB := s.localStateDB()
	if localDB == nil {
		writeError(w, http.StatusServiceUnavailable, "LOCAL_DB_UNAVAILABLE", "Local state database is unavailable.")
		return
	}
	var remoteID, drive string
	if err := localDB.QueryRowContext(r.Context(), `SELECT remote_folder_id, drive FROM sync_folders WHERE id = ?`, body.FolderID).Scan(&remoteID, &drive); err != nil {
		writeError(w, http.StatusNotFound, "SYNC_FOLDER_NOT_FOUND", "Sync folder not found.")
		return
	}
	if remoteID == "" {
		remoteID = vfs.NormalRootID
	}
	var count int
	_ = db.QueryRowContext(r.Context(), `
SELECT COUNT(1) FROM nodes n
JOIN blobs b ON b.id = n.blob_id
WHERE n.parent_id = ? AND n.node_type = 'file' AND n.is_trashed = 0 AND b.kind = 'individual'`, remoteID).Scan(&count)
	if count < 2 {
		writeJSON(w, http.StatusOK, map[string]any{
			"folder_id":        body.FolderID,
			"remote_folder_id": remoteID,
			"individual_files": count,
			"status":           "nothing_to_repack",
		})
		return
	}
	if s.blobFetcher == nil || s.commitVol == nil {
		writeError(w, http.StatusServiceUnavailable, "REPACK_NOT_CONFIGURED", "Telegram storage worker is not configured.")
		return
	}
	releaseRepack, acquired := s.tryAcquireRepackLock(drive, remoteID)
	if !acquired {
		writeError(w, http.StatusConflict, "REPACK_IN_PROGRESS", "A repack is already running for this folder.")
		return
	}
	var folderName string
	_ = db.QueryRowContext(r.Context(), `SELECT name FROM nodes WHERE id = ?`, remoteID).Scan(&folderName)
	if folderName == "" {
		folderName = "Synced Folder"
	}

	s.bgWG.Add(1)
	go func(targetFolderID, targetDrive, targetName string) {
		defer s.bgWG.Done()
		defer releaseRepack()
		ctx := s.baseCtx
		packed, err := pcsync.RepackFolderToBundle(
			ctx, db, targetFolderID, s.blobFetcher,
			func(cCtx context.Context, filename string, reader io.Reader) (pcsync.CommittedBundle, error) {
				upCtx := tg.WithUploadMeta(cCtx, filename, "application/zip")
				blobID, chID, topicID, msgID, cErr := s.commitVol(upCtx, "zip_volume", reader)
				if cErr != nil {
					return pcsync.CommittedBundle{}, cErr
				}
				return pcsync.CommittedBundle{BlobID: blobID, ChannelID: chID, TopicID: topicID, MessageID: msgID}, nil
			},
			func(dCtx context.Context, refs []vfs.TelegramBlobRef) {
				s.deleteTelegramBlobs(dCtx, refs)
			},
			func(ev string, payload any) {
				s.hub.Broadcast(ev, payload)
			},
			filepath.Join(s.paths.DataDir, "spool"),
		)
		if err != nil {
			log.Printf("aerodrive: pcsync repack failed (%s): %v", targetFolderID, err)
			s.hub.Broadcast("transfer.progress", map[string]any{
				"job_id": "repack-" + targetFolderID, "name": targetName, "drive": targetDrive,
				"direction": "repack", "bytes_done": 0, "bytes_total": 0,
				"phase": "failed", "status": "failed", "error": "Folder optimization failed.",
			})
			return
		}
		if packed > 0 {
			s.markDriveDirty(targetDrive)
		}
	}(remoteID, drive, folderName)

	writeJSON(w, http.StatusAccepted, map[string]any{
		"folder_id":        body.FolderID,
		"remote_folder_id": remoteID,
		"individual_files": count,
		"status":           "running",
	})
}
