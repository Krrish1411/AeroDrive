package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"strconv"
	"strings"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const maxCopyDepth = 256

var errInvalidCopyTarget = errors.New("cannot copy a folder into itself or its own subfolder")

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

	allDeletedIDs := append([]string(nil), body.NodeIDs...)
	if len(body.NodeIDs) > 0 {
		ph := make([]string, len(body.NodeIDs))
		args := make([]any, len(body.NodeIDs))
		for i, id := range body.NodeIDs {
			ph[i] = "?"
			args[i] = id
		}
		q := `WITH RECURSIVE tree(id) AS (SELECT id FROM nodes WHERE id IN (` + strings.Join(ph, ",") + `) UNION SELECT n.id FROM nodes n JOIN tree t ON n.parent_id = t.id) SELECT id FROM tree`
		if rows, qErr := db.QueryContext(r.Context(), q, args...); qErr == nil {
			var gathered []string
			for rows.Next() {
				var did string
				if rows.Scan(&did) == nil {
					gathered = append(gathered, did)
				}
			}
			_ = rows.Close()
			if len(gathered) > 0 {
				allDeletedIDs = gathered
			}
		}
	}

	res, err := vfs.PermanentDelete(r.Context(), db, body.NodeIDs, threshold)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DELETE_FAILED", err.Error())
		return
	}
	if body.Drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}
	refs := append([]vfs.TelegramBlobRef(nil), res.TelegramBlobsToDelete...)
	if s.normalDB != nil && s.normalDB.DB() != nil {
		chID := s.loadStorageChannelID(r.Context())
		for _, id := range allDeletedIDs {
			metaKey := s.opsMsgMetaKey(body.Drive, id)
			var raw string
			if s.normalDB.DB().QueryRowContext(r.Context(), `SELECT value FROM meta WHERE key = ?`, metaKey).Scan(&raw) == nil {
				if mid, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && mid > 0 && chID > 0 {
					refs = append(refs, vfs.TelegramBlobRef{ChannelID: chID, MessageID: mid})
				}
			}
			_, _ = s.normalDB.DB().ExecContext(r.Context(), `DELETE FROM meta WHERE key = ?`, metaKey)
		}
	}
	s.deleteTelegramBlobs(r.Context(), refs)
	if res.DeletedNodes > 0 && s.thumbPrune != nil {
		idsCopy := append([]string(nil), allDeletedIDs...)
		go s.thumbPrune(s.baseCtx, body.Drive, idsCopy)
	}
	s.markDriveDirty(body.Drive)
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": body.Drive})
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

	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_TX_FAILED", err.Error())
		return
	}
	defer func() { _ = tx.Rollback() }()

	if err := vfs.ValidateLiveFolderTarget(r.Context(), tx, parentID); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_COPY_TARGET", err.Error())
		return
	}

	copied := 0
	for _, id := range body.NodeIDs {
		if isDescendantOrSelf(r.Context(), tx, id, parentID) {
			writeError(w, http.StatusBadRequest, "INVALID_COPY_TARGET", errInvalidCopyTarget.Error())
			return
		}
		n, copyErr := copyNodeRecursive(r.Context(), tx, id, parentID, 0)
		if copyErr != nil {
			if errors.Is(copyErr, sql.ErrNoRows) {
				continue
			}
			writeError(w, http.StatusInternalServerError, "COPY_FAILED", copyErr.Error())
			return
		}
		copied += n
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_COMMIT_FAILED", err.Error())
		return
	}
	if body.Drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}
	s.markDriveDirty(body.Drive)
	writeJSON(w, http.StatusOK, map[string]any{"copied_count": copied})
}

func isDescendantOrSelf(ctx context.Context, tx *sql.Tx, srcID, targetID string) bool {
	if srcID == targetID {
		return true
	}
	cur := targetID
	visited := map[string]bool{}
	for cur != "" && cur != vfs.NormalRootID && cur != vfs.VaultRootID {
		if visited[cur] {
			return true
		}
		visited[cur] = true
		var parent sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT parent_id FROM nodes WHERE id = ?`, cur).Scan(&parent); err != nil || !parent.Valid || parent.String == "" {
			return false
		}
		if parent.String == srcID {
			return true
		}
		cur = parent.String
	}
	return false
}

func copyNodeRecursive(ctx context.Context, tx *sql.Tx, srcID, targetParentID string, depth int) (int, error) {
	if depth > maxCopyDepth {
		return 0, fmt.Errorf("folder copy exceeded max depth %d", maxCopyDepth)
	}
	var nodeType, srcName string
	var blobID, partGroupID sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT node_type, name, blob_id, part_group_id FROM nodes WHERE id = ? AND is_trashed = 0`, srcID).Scan(&nodeType, &srcName, &blobID, &partGroupID); err != nil {
		return 0, err
	}
	isFolder := nodeType == "folder" || nodeType == "zip_folder"
	copyName := srcName
	if u, uErr := vfs.UniqueChildNameTx(ctx, tx, targetParentID, srcName, isFolder); uErr == nil {
		copyName = u
	}
	newID := uuid.NewString()
	newPartGroup := partGroupID
	if partGroupID.Valid && partGroupID.String != "" {
		newPartGroup = sql.NullString{String: uuid.NewString(), Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, part_index, part_group_id, thumb_blob_id, thumb_offset, thumb_size, color, playback_pos_sec, is_trashed, created_at, updated_at)
SELECT ?, ?, ?, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, part_index, ?, thumb_blob_id, thumb_offset, thumb_size, color, playback_pos_sec, 0, strftime('%s','now'), strftime('%s','now')
FROM nodes WHERE id = ?`, newID, targetParentID, copyName, newPartGroup, srcID); err != nil {
		return 0, err
	}
	if blobID.Valid && blobID.String != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ref_count + 1 WHERE id = ?`, blobID.String); err != nil {
			return 0, err
		}
	}
	copied := 1
	if partGroupID.Valid && partGroupID.String != "" {
		pRows, pErr := tx.QueryContext(ctx, `SELECT id, blob_id FROM nodes WHERE part_group_id = ? AND node_type = 'file_part' ORDER BY part_index ASC`, partGroupID.String)
		if pErr != nil {
			return 0, pErr
		}
		type partRef struct{ id string; blobID sql.NullString }
		var parts []partRef
		for pRows.Next() {
			var pr partRef
			if err := pRows.Scan(&pr.id, &pr.blobID); err != nil {
				_ = pRows.Close()
				return 0, err
			}
			parts = append(parts, pr)
		}
		_ = pRows.Close()
		for _, pr := range parts {
			if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, part_index, part_group_id, thumb_blob_id, thumb_offset, thumb_size, color, playback_pos_sec, is_trashed, created_at, updated_at)
SELECT ?, ?, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, part_index, ?, thumb_blob_id, thumb_offset, thumb_size, color, playback_pos_sec, 0, strftime('%s','now'), strftime('%s','now')
FROM nodes WHERE id = ?`, uuid.NewString(), targetParentID, newPartGroup, pr.id); err != nil {
				return 0, err
			}
			if pr.blobID.Valid && pr.blobID.String != "" {
				if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ref_count + 1 WHERE id = ?`, pr.blobID.String); err != nil {
					return 0, err
				}
			}
		}
	}
	if nodeType == "folder" || nodeType == "zip_folder" {
		rows, err := tx.QueryContext(ctx, `SELECT id FROM nodes WHERE parent_id = ? AND is_trashed = 0 AND node_type != 'file_part'`, srcID)
		if err != nil {
			return 0, err
		}
		var childIDs []string
		for rows.Next() {
			var cid string
			if err := rows.Scan(&cid); err != nil {
				_ = rows.Close()
				return 0, err
			}
			childIDs = append(childIDs, cid)
		}
		_ = rows.Close()
		for _, cid := range childIDs {
			n, err := copyNodeRecursive(ctx, tx, cid, newID, depth+1)
			if err != nil {
				return 0, err
			}
			copied += n
		}
	}
	return copied, nil
}
