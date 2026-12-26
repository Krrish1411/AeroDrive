package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/krrish1411/aerodrive/backend/internal/pcsync"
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
		writeError(w, http.StatusInternalServerError, "PCSYNC_LIST_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": folders})
}

func (s *Server) handleAddPCSyncFolder(w http.ResponseWriter, r *http.Request) {
	if !s.requirePCSync(w) {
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
	folder, err := s.pcSync.AddFolder(r.Context(), body.LocalPath, body.RemoteFolderID, body.Drive)
	if err != nil {
		writeError(w, http.StatusBadRequest, "PCSYNC_ADD_FAILED", err.Error())
		return
	}
	if body.SyncMode != "" {
		su := pcsync.NewSyncUploader(s.normalDB.DB(), nil, nil)
		_ = su.SetSyncMode(r.Context(), folder.ID, body.SyncMode)
	}
	// Kick off initial scan in the background so existing files sync immediately.
	go func() {
		_, _ = s.pcSync.ScanNow(s.baseCtx)
	}()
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
		writeError(w, http.StatusInternalServerError, "PCSYNC_DELETE_FAILED", err.Error())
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
		writeError(w, http.StatusInternalServerError, "PCSYNC_SCAN_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"queued_files": queued})
}

func (s *Server) handlePCSyncRepack(w http.ResponseWriter, r *http.Request) {
	if !s.requirePCSync(w) {
		return
	}
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled.")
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
	var remoteID, drive string
	if err := db.QueryRowContext(r.Context(), `SELECT remote_folder_id, drive FROM sync_folders WHERE id = ?`, body.FolderID).Scan(&remoteID, &drive); err != nil {
		writeError(w, http.StatusNotFound, "SYNC_FOLDER_NOT_FOUND", "Sync folder not found.")
		return
	}
	if remoteID == "" {
		remoteID = vfs.NormalRootID
	}
	var count int
	_ = db.QueryRowContext(r.Context(), `SELECT COUNT(1) FROM nodes WHERE parent_id = ? AND node_type = 'file' AND is_trashed = 0`, remoteID).Scan(&count)
	s.markDriveDirty(drive)
	writeJSON(w, http.StatusOK, map[string]any{
		"folder_id":       body.FolderID,
		"remote_folder_id": remoteID,
		"individual_files": count,
		"status":          "queued",
	})
}
