package vfs

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// TelegramBlobRef identifies a Telegram message eligible for permanent deletion.
type TelegramBlobRef struct {
	BlobID    string `json:"blob_id"`
	Kind      string `json:"kind"`
	ChannelID int64  `json:"channel_id"`
	TopicID   int64  `json:"topic_id"`
	MessageID int64  `json:"message_id"`
}

// RepackCandidate describes a ZIP or Vault volume exceeding the dead-byte repack threshold.
type RepackCandidate struct {
	BlobID      string  `json:"blob_id"`
	FolderName  string  `json:"folder_name,omitempty"`
	ActiveFiles int     `json:"active_files,omitempty"`
	SizeBytes   int64   `json:"size_bytes"`
	DeadBytes   int64   `json:"dead_bytes"`
	DeadPct     float64 `json:"dead_pct"`
}

// DeleteResult reports nodes removed, Telegram messages eligible for deletion, and repack alerts.
type DeleteResult struct {
	DeletedNodes          int               `json:"deleted_nodes"`
	DeletedNodeIDs        []string          `json:"-"`
	TelegramBlobsToDelete []TelegramBlobRef `json:"telegram_blobs_to_delete"`
	RepackCandidates      []RepackCandidate `json:"repack_candidates"`
}

// MoveToTrash soft-deletes nodeIDs and their descendants WITHOUT decrementing blobs.ref_count.
func MoveToTrash(ctx context.Context, db *sql.DB, nodeIDs []string) (int, error) {
	if len(nodeIDs) == 0 {
		return 0, nil
	}
	now := time.Now().Unix()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("vfs.moveToTrash: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	allIDs, err := expandDescendants(ctx, tx, nodeIDs)
	if err != nil {
		return 0, fmt.Errorf("vfs.moveToTrash: expand: %w", err)
	}
	allIDs, err = expandPartGroupIDs(ctx, tx, allIDs)
	if err != nil {
		return 0, fmt.Errorf("vfs.moveToTrash: expand parts: %w", err)
	}
	if len(allIDs) == 0 {
		return 0, nil
	}

	stmt, err := tx.PrepareContext(ctx, `UPDATE nodes SET is_trashed = 1, trashed_at = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ?`)
	if err != nil {
		return 0, fmt.Errorf("vfs.moveToTrash: prepare: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	updated := 0
	for _, id := range allIDs {
		res, err := stmt.ExecContext(ctx, now, now, id)
		if err != nil {
			return 0, fmt.Errorf("vfs.moveToTrash: exec %s: %w", id, err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			updated += int(n)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("vfs.moveToTrash: commit: %w", err)
	}
	return updated, nil
}

// RestoreFromTrash clears is_trashed on nodeIDs and their descendants.
// If a restored node's parent folder is missing or still in the trash (and not being restored),
// the node is safely reparented to the drive root so it remains visible and survives Empty Trash.
func RestoreFromTrash(ctx context.Context, db *sql.DB, nodeIDs []string) (int, error) {
	if len(nodeIDs) == 0 {
		return 0, nil
	}
	now := time.Now().Unix()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("vfs.restoreFromTrash: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	allIDs, err := expandDescendants(ctx, tx, nodeIDs)
	if err != nil {
		return 0, fmt.Errorf("vfs.restoreFromTrash: expand: %w", err)
	}
	allIDs, err = expandPartGroupIDs(ctx, tx, allIDs)
	if err != nil {
		return 0, fmt.Errorf("vfs.restoreFromTrash: expand parts: %w", err)
	}
	restoringSet := make(map[string]bool, len(allIDs))
	for _, id := range allIDs {
		restoringSet[id] = true
	}
	rootID := resolveDriveRootID(ctx, tx)

	// Reparent any explicitly restored root whose parent is still trashed or missing,
	// and deduplicate colliding sibling names (including within the same batch).
	allocatedNames := make(map[string]map[string]bool)
	for _, id := range nodeIDs {
		if id == NormalRootID || id == VaultRootID {
			continue
		}
		var parentID sql.NullString
		var curName, nodeType string
		if err := tx.QueryRowContext(ctx, `SELECT parent_id, name, node_type FROM nodes WHERE id = ?`, id).Scan(&parentID, &curName, &nodeType); err != nil {
			continue
		}
		needsReparent := !parentID.Valid || parentID.String == ""
		if !needsReparent && !restoringSet[parentID.String] {
			var parentTrashed int
			err := tx.QueryRowContext(ctx, `SELECT is_trashed FROM nodes WHERE id = ?`, parentID.String).Scan(&parentTrashed)
			if err != nil || parentTrashed == 1 {
				needsReparent = true
			}
		}
		targetParent := parentID.String
		if needsReparent {
			targetParent = rootID
		}
		isFolder := nodeType == "folder" || nodeType == "zip_folder"
		uniqueName := curName
		if targetParent != "" && nodeType != "file_part" {
			u, uErr := UniqueChildNameExcludingTx(ctx, tx, targetParent, curName, isFolder, id)
			if uErr != nil {
				return 0, fmt.Errorf("vfs.restoreFromTrash: unique name %s: %w", id, uErr)
			}
			uniqueName = u
			used := allocatedNames[targetParent]
			if used == nil {
				used = make(map[string]bool)
				allocatedNames[targetParent] = used
			}
			for n := 2; used[strings.ToLower(uniqueName)]; n++ {
				ext := ""
				base := curName
				if !isFolder {
					ext = filepath.Ext(curName)
					base = strings.TrimSuffix(curName, ext)
				}
				cand := truncateUTF8Name(fmt.Sprintf("%s (%d)%s", base, n, ext), MaxFilenameBytes, isFolder)
				u2, uErr2 := UniqueChildNameExcludingTx(ctx, tx, targetParent, cand, isFolder, id)
				if uErr2 != nil {
					return 0, fmt.Errorf("vfs.restoreFromTrash: unique name retry %s: %w", id, uErr2)
				}
				uniqueName = u2
			}
			used[strings.ToLower(uniqueName)] = true
		}
		if needsReparent {
			if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, name = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ?`, rootID, uniqueName, now, id); err != nil {
				return 0, fmt.Errorf("vfs.restoreFromTrash: reparent %s: %w", id, err)
			}
			var partGroup sql.NullString
			if tx.QueryRowContext(ctx, `SELECT part_group_id FROM nodes WHERE id = ? AND node_type != 'file_part'`, id).Scan(&partGroup) == nil && partGroup.Valid && partGroup.String != "" {
				if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE part_group_id = ? AND node_type = 'file_part'`, rootID, now, partGroup.String); err != nil {
					return 0, fmt.Errorf("vfs.restoreFromTrash: reparent parts %s: %w", id, err)
				}
			}
		} else if uniqueName != curName {
			if _, err := tx.ExecContext(ctx, `UPDATE nodes SET name = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ?`, uniqueName, now, id); err != nil {
				return 0, fmt.Errorf("vfs.restoreFromTrash: rename %s: %w", id, err)
			}
		}
	}

	stmt, err := tx.PrepareContext(ctx, `UPDATE nodes SET is_trashed = 0, trashed_at = NULL, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ?`)
	if err != nil {
		return 0, fmt.Errorf("vfs.restoreFromTrash: prepare: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	updated := 0
	for _, id := range allIDs {
		res, err := stmt.ExecContext(ctx, now, id)
		if err != nil {
			return 0, fmt.Errorf("vfs.restoreFromTrash: exec %s: %w", id, err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			updated += int(n)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("vfs.restoreFromTrash: commit: %w", err)
	}
	return updated, nil
}
