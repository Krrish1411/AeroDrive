package api

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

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
