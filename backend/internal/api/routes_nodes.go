package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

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
	if s.cloudSync != nil {
		s.cloudSync.MarkDirty(drive)
		return
	}
	if s.normalDB != nil && s.normalDB.DB() != nil {
		base := s.baseCtx
		if base == nil {
			base = context.Background()
		}
		dCtx, cancel := context.WithTimeout(base, 5*time.Second)
		if err := vfs.MarkDriveDirtyDB(dCtx, s.normalDB.DB(), drive); err != nil {
			log.Printf("api.markDriveDirty(%s): %v", drive, err)
		}
		cancel()
	}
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
		log.Printf("api.nodes.list(%s): %v", drive, err)
		writeError(w, http.StatusInternalServerError, "LIST_NODES_FAILED", "Failed to list drive items.")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items":       items,
		"total_count": total,
		"offline":     s.IsOffline(),
	})
}

func isValidFolderColor(c string) bool {
	switch c {
	case "", "cyan", "blue", "indigo", "violet", "emerald", "teal", "amber", "coral", "rose", "slate":
		return true
	}
	if len(c) != 7 || c[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		ch := c[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return false
		}
	}
	return true
}

func (s *Server) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "ERR_OFFLINE_READ_ONLY", "Offline mode is enabled. Changes are disabled while offline.")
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
	if !isValidFolderColor(body.Color) {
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
		log.Printf("api.nodes.createFolder(%s): %v", body.Drive, err)
		writeError(w, http.StatusBadRequest, "CREATE_FOLDER_FAILED", "Failed to create folder.")
		return
	}
	if body.Color != "" {
		if _, cErr := db.ExecContext(r.Context(), `UPDATE nodes SET color = ? WHERE id = ?`, body.Color, node.ID); cErr != nil {
			log.Printf("api.nodes.createFolder(%s): set color failed for %s: %v", body.Drive, node.ID, cErr)
		} else {
			node.Color = body.Color
		}
	}
	if !s.mustPersistVault(w, r.Context(), body.Drive) { return }
	s.emitOpsEventAsync(body.Drive, "mkdir", node.ID, node.Name, parentID)
	s.markDriveDirty(body.Drive)
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": body.Drive})
	writeJSON(w, http.StatusCreated, map[string]any{"node": node})
}

func (s *Server) handlePatchNode(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "ERR_OFFLINE_READ_ONLY", "Offline mode is read-only.")
		return
	}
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
	if body.Color != nil && !isValidFolderColor(*body.Color) {
		writeError(w, http.StatusBadRequest, "INVALID_COLOR", "Unsupported folder color preset.")
		return
	}
	var node vfs.Node
	var err error
	if body.Name != nil || body.ParentID != nil || body.Color != nil {
		parentID := body.ParentID
		if parentID != nil && *parentID == "" {
			root := vfs.NormalRootID
			if body.Drive == "vault" {
				root = vfs.VaultRootID
			}
			parentID = &root
		}
		node, err = vfs.RenameOrMoveNode(r.Context(), db, id, body.Name, parentID, body.Color)
	} else {
		node, err = vfs.GetNode(r.Context(), db, id)
	}
	if err != nil {
		if errors.Is(err, vfs.ErrNodeNotFound) {
			writeError(w, http.StatusNotFound, "NODE_NOT_FOUND", "Node not found.")
			return
		}
		if errors.Is(err, vfs.ErrNodeTrashed) {
			writeError(w, http.StatusConflict, "ERR_NODE_TRASHED", "Restore this item from Trash before renaming or moving it.")
			return
		}
		log.Printf("api.nodes.patch(%s): %v", body.Drive, err)
		writeError(w, http.StatusBadRequest, "UPDATE_NODE_FAILED", "Failed to update item.")
		return
	}
	if body.Name != nil || body.ParentID != nil {
		op := "rename"
		if body.ParentID != nil {
			op = "move"
		}
		parentIDStr := ""
		if node.ParentID != nil {
			parentIDStr = *node.ParentID
		}
		s.emitOpsEventAsync(body.Drive, op, node.ID, node.Name, parentIDStr)
	}
	if !s.mustPersistVault(w, r.Context(), body.Drive) { return }
	// Intentionally omits emitOpsEventAsync: soft-trash/restore are reversible local VFS state changes
	// and Telegram rebuild replays only permanent mkdir/rename/move/delete ops.
	s.markDriveDirty(body.Drive)
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": body.Drive})
	writeJSON(w, http.StatusOK, map[string]any{"node": node})
}

func (s *Server) handleTrashNodes(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "ERR_OFFLINE_READ_ONLY", "Offline mode is enabled. Changes are disabled while offline.")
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
		log.Printf("api.nodes.trash(%s): %v", body.Drive, err)
		writeError(w, http.StatusInternalServerError, "TRASH_FAILED", "Failed to move items to trash.")
		return
	}
	if !s.mustPersistVault(w, r.Context(), body.Drive) { return }
	// Intentionally omits emitOpsEventAsync: soft-trash/restore are reversible local VFS state changes
	// and Telegram rebuild replays only permanent mkdir/rename/move/delete ops.
	s.markDriveDirty(body.Drive)
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": body.Drive})
	writeJSON(w, http.StatusOK, map[string]any{"trashed_count": updated})
}

func (s *Server) handleRestoreNodes(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "ERR_OFFLINE_READ_ONLY", "Offline mode is enabled. Changes are disabled while offline.")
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
		log.Printf("api.nodes.restore(%s): %v", body.Drive, err)
		writeError(w, http.StatusInternalServerError, "RESTORE_FAILED", "Failed to restore items from trash.")
		return
	}
	if !s.mustPersistVault(w, r.Context(), body.Drive) { return }
	// Intentionally omits emitOpsEventAsync: soft-trash/restore are reversible local VFS state changes
	// and Telegram rebuild replays only permanent mkdir/rename/move/delete ops.
	s.markDriveDirty(body.Drive)
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": body.Drive})
	writeJSON(w, http.StatusOK, map[string]any{"restored_count": updated})
}

