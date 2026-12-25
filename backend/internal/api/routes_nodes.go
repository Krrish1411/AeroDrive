package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) resolveDriveDB(w http.ResponseWriter, drive string) (*sql.DB, bool) {
	switch drive {
	case "", "normal":
		return s.normalDB.DB(), true
	case "vault":
		if s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
			s.vaultHolder.Touch()
		}
		db, err := s.vaultDB.DB()
		if err != nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked. Unlock to access.")
			return nil, false
		}
		return db, true
	default:
		writeError(w, http.StatusBadRequest, "INVALID_DRIVE", "drive must be 'normal' or 'vault'.")
		return nil, false
	}
}

func (s *Server) markDriveDirty(drive string) {
	if drive == "" {
		drive = "normal"
	}
	if s.normalDB != nil && s.normalDB.DB() != nil {
		ndb := s.normalDB.DB()
		flagKey := "dirty_" + drive
		genKey := "dirty_" + drive + "_gen"
		_, _ = ndb.Exec(`INSERT OR REPLACE INTO meta (key, value) VALUES (?, '1')`, flagKey)
		var cur int64
		var raw string
		if ndb.QueryRow(`SELECT value FROM meta WHERE key = ?`, genKey).Scan(&raw) == nil {
			cur, _ = strconv.ParseInt(raw, 10, 64)
		}
		_, _ = ndb.Exec(`INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`, genKey, strconv.FormatInt(cur+1, 10))
	}
	if s.cloudSync == nil {
		return
	}
	s.cloudSync.MarkDirty(drive)
}

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	drive := q.Get("drive")
	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		return
	}

	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	onlyTrashed := q.Get("trashed") == "true"

	items, total, err := vfs.ListNodes(r.Context(), db, vfs.ListOptions{
		ParentID:    q.Get("parent_id"),
		Category:    q.Get("category"),
		SearchQuery: q.Get("q"),
		SortBy:      q.Get("sort"),
		SortDir:     q.Get("dir"),
		Limit:       limit,
		Offset:      offset,
		OnlyTrashed: onlyTrashed,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "LIST_NODES_FAILED", err.Error())
		return
	}

	s.cfgMu.RLock()
	offline := s.cfg.OfflineMode
	s.cfgMu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"items":       items,
		"total_count": total,
		"offline":     offline,
	})
}

func (s *Server) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled. Changes are disabled while offline.")
		return
	}
	var body struct {
		Drive    string `json:"drive"`
		ParentID string `json:"parent_id"`
		Name     string `json:"name"`
		Color    string `json:"color"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body.")
		return
	}
	switch body.Color {
	case "", "cyan", "blue", "violet", "emerald", "amber", "rose", "slate":
	default:
		writeError(w, http.StatusBadRequest, "INVALID_COLOR", "Unsupported folder color preset.")
		return
	}
	db, ok := s.resolveDriveDB(w, body.Drive)
	if !ok {
		return
	}
	parentID := body.ParentID
	if parentID == "" {
		if body.Drive == "vault" {
			parentID = vfs.VaultRootID
		} else {
			parentID = vfs.NormalRootID
		}
	}

	node, err := vfs.CreateFolder(r.Context(), db, uuid.NewString(), parentID, body.Name)
	if err != nil {
		writeError(w, http.StatusBadRequest, "CREATE_FOLDER_FAILED", err.Error())
		return
	}
	if body.Color != "" {
		if _, cErr := db.ExecContext(r.Context(), `UPDATE nodes SET color = ? WHERE id = ?`, body.Color, node.ID); cErr == nil {
			node.Color = body.Color
		}
	}
	if body.Drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}
	s.markDriveDirty(body.Drive)
	writeJSON(w, http.StatusCreated, map[string]any{"node": node})
}

func (s *Server) handlePatchNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Drive    string  `json:"drive"`
		Name     *string `json:"name"`
		ParentID *string `json:"parent_id"`
		Color    *string `json:"color"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body.")
		return
	}
	db, ok := s.resolveDriveDB(w, body.Drive)
	if !ok {
		return
	}
	if body.Color != nil {
		switch *body.Color {
		case "", "cyan", "blue", "violet", "emerald", "amber", "rose", "slate":
		default:
			writeError(w, http.StatusBadRequest, "INVALID_COLOR", "Unsupported folder color preset.")
			return
		}
		if _, err := db.ExecContext(r.Context(), `UPDATE nodes SET color = ?, updated_at = strftime('%s','now') WHERE id = ?`, *body.Color, id); err != nil {
			writeError(w, http.StatusInternalServerError, "UPDATE_COLOR_FAILED", err.Error())
			return
		}
	}
	var node vfs.Node
	var err error
	if body.Name != nil || body.ParentID != nil {
		node, err = vfs.RenameOrMoveNode(r.Context(), db, id, body.Name, body.ParentID)
	} else {
		node, err = vfs.GetNode(r.Context(), db, id)
	}
	if err != nil {
		if errors.Is(err, vfs.ErrNodeNotFound) {
			writeError(w, http.StatusNotFound, "NODE_NOT_FOUND", "Node not found.")
			return
		}
		writeError(w, http.StatusBadRequest, "UPDATE_NODE_FAILED", err.Error())
		return
	}
	if body.Drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}
	s.markDriveDirty(body.Drive)
	writeJSON(w, http.StatusOK, map[string]any{"node": node})
}

func (s *Server) handleTrashNodes(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled. Changes are disabled while offline.")
		return
	}
	var body struct {
		Drive   string   `json:"drive"`
		NodeIDs []string `json:"node_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body.")
		return
	}
	db, ok := s.resolveDriveDB(w, body.Drive)
	if !ok {
		return
	}
	updated, err := vfs.MoveToTrash(r.Context(), db, body.NodeIDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "TRASH_FAILED", err.Error())
		return
	}
	if body.Drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}
	s.markDriveDirty(body.Drive)
	writeJSON(w, http.StatusOK, map[string]any{"trashed_count": updated})
}

func (s *Server) handleRestoreNodes(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled. Changes are disabled while offline.")
		return
	}
	var body struct {
		Drive   string   `json:"drive"`
		NodeIDs []string `json:"node_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body.")
		return
	}
	db, ok := s.resolveDriveDB(w, body.Drive)
	if !ok {
		return
	}
	updated, err := vfs.RestoreFromTrash(r.Context(), db, body.NodeIDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "RESTORE_FAILED", err.Error())
		return
	}
	if body.Drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}
	s.markDriveDirty(body.Drive)
	writeJSON(w, http.StatusOK, map[string]any{"restored_count": updated})
}

func (s *Server) handleDeleteNodes(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled. Changes are disabled while offline.")
		return
	}
	var body struct {
		Drive   string   `json:"drive"`
		NodeIDs []string `json:"node_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body.")
		return
	}
	db, ok := s.resolveDriveDB(w, body.Drive)
	if !ok {
		return
	}

	s.cfgMu.RLock()
	threshold := s.cfg.RepackDeadThresholdPct
	s.cfgMu.RUnlock()

	res, err := vfs.PermanentDelete(r.Context(), db, body.NodeIDs, threshold)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DELETE_FAILED", err.Error())
		return
	}
	if body.Drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}
	s.deleteTelegramBlobs(r.Context(), res.TelegramBlobsToDelete)
	s.markDriveDirty(body.Drive)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCopyNodes(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled. Changes are disabled while offline.")
		return
	}
	var body struct {
		Drive          string   `json:"drive"`
		NodeIDs        []string `json:"node_ids"`
		TargetParentID string   `json:"target_parent_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body.")
		return
	}
	db, ok := s.resolveDriveDB(w, body.Drive)
	if !ok {
		return
	}
	parentID := body.TargetParentID
	if parentID == "" {
		if body.Drive == "vault" {
			parentID = vfs.VaultRootID
		} else {
			parentID = vfs.NormalRootID
		}
	}
	for _, id := range body.NodeIDs {
		node, err := vfs.GetNode(r.Context(), db, id)
		if err != nil {
			continue
		}
		if node.NodeType == "folder" || node.NodeType == "zip_folder" {
			writeError(w, http.StatusBadRequest, "FOLDER_COPY_UNSUPPORTED", "Copying folders is not supported yet. Move folders or copy individual files instead.")
			return
		}
	}
	copied := 0
	for _, id := range body.NodeIDs {
		node, err := vfs.GetNode(r.Context(), db, id)
		if err != nil {
			continue
		}
		newID := uuid.NewString()
		if _, err := db.ExecContext(r.Context(), `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, part_index, part_group_id, thumb_blob_id, thumb_offset, thumb_size, color, playback_pos_sec, is_trashed, created_at, updated_at)
SELECT ?, ?, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, part_index, part_group_id, thumb_blob_id, thumb_offset, thumb_size, color, playback_pos_sec, 0, strftime('%s','now'), strftime('%s','now')
FROM nodes WHERE id = ?`,
			newID, parentID, node.ID); err == nil {
			if node.BlobID != nil && *node.BlobID != "" {
				_, _ = db.ExecContext(r.Context(), `UPDATE blobs SET ref_count = ref_count + 1 WHERE id = ?`, *node.BlobID)
			}
			copied++
		}
	}
	if body.Drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}
	s.markDriveDirty(body.Drive)
	writeJSON(w, http.StatusOK, map[string]any{"copied_count": copied})
}
