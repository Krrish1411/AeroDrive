package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/syncer"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) handleListConflicts(w http.ResponseWriter, _ *http.Request) {
	if s.cloudSync == nil {
		writeJSON(w, http.StatusOK, map[string]any{"conflicts": []syncer.Conflict{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conflicts": s.cloudSync.ListConflicts()})
}

func duplicateConflictingLocalNode(ctx context.Context, db *sql.DB, nodeID string) error {
	if db == nil || strings.TrimSpace(nodeID) == "" || nodeID == "root" {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("conflict keep_both: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var parentID, name, nodeType, mimeType, category, color, extJSON string
	var blobID, partGroupID, thumbBlobID sql.NullString
	var sizeBytes, zipOffset, zipCompSize, thumbOffset, thumbSize int64
	var zipCompMethod, partIndex int
	qErr := tx.QueryRowContext(ctx,
		`SELECT parent_id, name, node_type, mime_type, category, size_bytes, blob_id,
		        zip_offset, zip_comp_size, zip_comp_method, part_index, part_group_id,
		        thumb_blob_id, thumb_offset, thumb_size, color, ext_json
		 FROM nodes WHERE id = ? AND is_trashed = 0`,
		nodeID,
	).Scan(&parentID, &name, &nodeType, &mimeType, &category, &sizeBytes, &blobID,
		&zipOffset, &zipCompSize, &zipCompMethod, &partIndex, &partGroupID,
		&thumbBlobID, &thumbOffset, &thumbSize, &color, &extJSON)
	if errors.Is(qErr, sql.ErrNoRows) {
		return nil
	}
	if qErr != nil {
		return fmt.Errorf("conflict keep_both: read node %s: %w", nodeID, qErr)
	}
	if nodeType == "folder" || nodeType == "zip_folder" {
		return nil
	}

	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	stamp := time.Now().Format("2006-01-02 1504")
	rawCopyName := fmt.Sprintf("%s (Conflict Copy %s)%s", stem, stamp, ext)
	safeName, sErr := vfs.SanitizeNodeName(rawCopyName)
	if sErr != nil {
		safeName = fmt.Sprintf("conflict-copy-%s%s", stamp, ext)
	}
	uniqueName, uErr := vfs.UniqueChildNameTx(ctx, tx, parentID, safeName, false)
	if uErr != nil {
		uniqueName = safeName
	}

	newID := uuid.NewString()
	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id,
		                    zip_offset, zip_comp_size, zip_comp_method, part_index, part_group_id,
		                    thumb_blob_id, thumb_offset, thumb_size, color, ext_json, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		newID, parentID, uniqueName, nodeType, mimeType, category, sizeBytes, blobID,
		zipOffset, zipCompSize, zipCompMethod, partIndex, partGroupID,
		thumbBlobID, thumbOffset, thumbSize, color, extJSON, now, now,
	); err != nil {
		return fmt.Errorf("conflict keep_both: insert copy: %w", err)
	}
	if blobID.Valid && blobID.String != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ref_count + 1 WHERE id = ?`, blobID.String); err != nil {
			return fmt.Errorf("conflict keep_both: bump ref_count: %w", err)
		}
	}
	if thumbBlobID.Valid && thumbBlobID.String != "" && thumbBlobID.String != blobID.String {
		if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ref_count + 1 WHERE id = ?`, thumbBlobID.String); err != nil {
			return fmt.Errorf("conflict keep_both: bump thumb ref_count: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO node_props (node_id, namespace, key, value_json, created_at, updated_at)
		 SELECT ?, namespace, key, value_json, ?, ? FROM node_props WHERE node_id = ?`,
		newID, now, now, nodeID,
	); err != nil {
		return fmt.Errorf("conflict keep_both: copy props: %w", err)
	}
	return tx.Commit()
}

func (s *Server) handleResolveConflict(w http.ResponseWriter, r *http.Request) {
	if s.cloudSync == nil {
		writeError(w, http.StatusServiceUnavailable, "SYNC_NOT_CONFIGURED", "Cloud sync is not configured.")
		return
	}
	id := r.PathValue("id")
	var body struct {
		Resolution string `json:"resolution"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid resolution payload.")
		return
	}
	if body.Resolution == "keep_remote" {
		body.Resolution = syncer.ResolutionKeepCloud
	}
	if err := syncer.ValidateResolution(body.Resolution); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_RESOLUTION", err.Error())
		return
	}
	var targetConflict *syncer.Conflict
	for _, c := range s.cloudSync.ListConflicts() {
		if c.ID == id {
			cc := c
			targetConflict = &cc
			break
		}
	}
	if targetConflict == nil {
		writeError(w, http.StatusNotFound, "CONFLICT_NOT_FOUND", "Conflict not found.")
		return
	}
	if targetConflict.Drive == "vault" {
		if body.Resolution == syncer.ResolutionKeepBoth {
			writeError(w, http.StatusBadRequest, "UNSUPPORTED_RESOLUTION", "Keep Both is not supported for encrypted Vault snapshot conflicts. Choose Keep Local or Keep Cloud.")
			return
		}
		if body.Resolution == syncer.ResolutionKeepCloud && s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
			writeError(w, http.StatusConflict, "VAULT_LOCK_REQUIRED", "Lock Vault before applying remote Vault snapshot.")
			return
		}
	}

	pullCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Second)
	defer cancel()

	if targetConflict.Drive == "vault" {
		if body.Resolution == syncer.ResolutionKeepCloud && s.syncPullFn != nil {
			if _, pErr := s.syncPullFn(tg.WithForcePull(pullCtx)); pErr != nil {
				writeError(w, http.StatusBadGateway, "SYNC_PULL_FAILED", pErr.Error())
				return
			}
		}
	} else if body.Resolution == syncer.ResolutionKeepCloud {
		if s.syncPullFn != nil {
			if _, pErr := s.syncPullFn(tg.WithForcePull(pullCtx)); pErr != nil {
				writeError(w, http.StatusBadGateway, "SYNC_PULL_FAILED", pErr.Error())
				return
			}
		}
	} else if body.Resolution == syncer.ResolutionKeepBoth {
		if s.syncPullFn != nil {
			if _, pErr := s.syncPullFn(tg.WithForcePull(pullCtx)); pErr != nil {
				writeError(w, http.StatusBadGateway, "SYNC_PULL_FAILED", pErr.Error())
				return
			}
		}
		if s.normalDB != nil && s.normalDB.DB() != nil {
			if dErr := duplicateConflictingLocalNode(pullCtx, s.normalDB.DB(), targetConflict.RowID); dErr != nil {
				writeError(w, http.StatusInternalServerError, "CONFLICT_COPY_FAILED", dErr.Error())
				return
			}
		}
	}

	resolved, err := s.cloudSync.Resolve(id, body.Resolution)
	if err != nil {
		if errors.Is(err, syncer.ErrConflictNotFound) {
			writeError(w, http.StatusNotFound, "CONFLICT_NOT_FOUND", "Conflict not found.")
			return
		}
		writeError(w, http.StatusBadRequest, "INVALID_RESOLUTION", err.Error())
		return
	}
	if resolved.Drive == "vault" {
		if body.Resolution == syncer.ResolutionKeepLocal {
			if s.normalDB != nil && s.normalDB.DB() != nil {
				_, _ = s.normalDB.DB().ExecContext(pullCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('restore_override_vault', '1')`)
			}
			s.spawnBG(func(_ context.Context) { _ = s.cloudSync.FlushNow("vault") })
		} else if body.Resolution == syncer.ResolutionKeepCloud && s.normalDB != nil && s.normalDB.DB() != nil {
			_, _ = s.normalDB.DB().ExecContext(pullCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('dirty_vault', '0')`)
		}
	} else if body.Resolution == syncer.ResolutionKeepLocal {
		s.markDriveDirty("normal")
		s.spawnBG(func(_ context.Context) { _ = s.cloudSync.FlushNow("normal") })
	} else if body.Resolution == syncer.ResolutionKeepCloud {
		if s.normalDB != nil && s.normalDB.DB() != nil {
			_, _ = s.normalDB.DB().ExecContext(pullCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('dirty_normal', '0')`)
		}
	} else if body.Resolution == syncer.ResolutionKeepBoth {
		s.markDriveDirty("normal")
		s.spawnBG(func(_ context.Context) { _ = s.cloudSync.FlushNow("normal") })
	}
	writeJSON(w, http.StatusOK, map[string]any{"conflict": resolved})
}

func (s *Server) handleSyncPush(w http.ResponseWriter, r *http.Request) {
	if s.cloudSync == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "noop"})
		return
	}
	drive := r.URL.Query().Get("drive")
	if drive == "" {
		drive = "normal"
	}
	s.spawnBG(func(_ context.Context) { _ = s.cloudSync.FlushNow(drive) })
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "syncing", "drive": drive})
}

func (s *Server) handleSyncPull(w http.ResponseWriter, r *http.Request) {
	if s.syncPullFn == nil {
		writeJSON(w, http.StatusOK, map[string]any{"restored_nodes": 0, "skipped_reason": "not_configured"})
		return
	}
	res, err := s.syncPullFn(tg.WithForcePull(r.Context()))
	if err != nil {
		writeError(w, http.StatusBadGateway, "SYNC_PULL_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
