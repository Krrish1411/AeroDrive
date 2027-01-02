package vfs

import (
	"context"
	"database/sql"
	"fmt"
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
	// and deduplicate colliding sibling names before clearing is_trashed=0.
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

var countNodesByBlobFn = func(ctx context.Context, tx *sql.Tx, volID string) (int, error) {
	var remaining int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE blob_id = ?`, volID).Scan(&remaining)
	return remaining, err
}

// PermanentDelete removes nodeIDs + descendants in one transaction and updates ref_count / dead_bytes.
func PermanentDelete(ctx context.Context, db *sql.DB, nodeIDs []string, repackThresholdPct int) (DeleteResult, error) {
	if len(nodeIDs) == 0 {
		return DeleteResult{}, nil
	}
	if repackThresholdPct <= 0 {
		repackThresholdPct = 30
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return DeleteResult{}, fmt.Errorf("vfs.permanentDelete: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	allIDs, err := expandDeleteTargets(ctx, tx, nodeIDs)
	if err != nil {
		return DeleteResult{}, fmt.Errorf("vfs.permanentDelete: expand: %w", err)
	}
	if len(allIDs) == 0 {
		return DeleteResult{}, nil
	}

	// Expand multi-part files from primary nodes to hidden file_part siblings only.
	allIDs, err = expandPartGroupIDs(ctx, tx, allIDs)
	if err != nil {
		return DeleteResult{}, fmt.Errorf("vfs.permanentDelete: expand parts: %w", err)
	}

	type deletedNodeInfo struct {
		nodeType    string
		blobID      string
		sizeBytes   int64
		zipCompSize int64
		zipOffset   int64
	}
	var deletedInfos []deletedNodeInfo
	result := DeleteResult{}
	touchedVolumes := make(map[string]struct{})
	blobsToDelete := make(map[string]TelegramBlobRef)

	for _, id := range allIDs {
		var nodeType string
		var sizeBytes, zipCompSize, zipOffset int64
		var blobID sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT node_type, blob_id, size_bytes, zip_comp_size, zip_offset FROM nodes WHERE id = ?`, id).
			Scan(&nodeType, &blobID, &sizeBytes, &zipCompSize, &zipOffset); err != nil {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id); err != nil {
			return DeleteResult{}, fmt.Errorf("vfs.permanentDelete: delete node %s: %w", id, err)
		}
		if blobID.Valid && blobID.String != "" {
			deletedInfos = append(deletedInfos, deletedNodeInfo{nodeType: nodeType, blobID: blobID.String, sizeBytes: sizeBytes, zipCompSize: zipCompSize, zipOffset: zipOffset})
		}
		result.DeletedNodes++
		result.DeletedNodeIDs = append(result.DeletedNodeIDs, id)
	}
	for _, info := range deletedInfos {
		if err := reconcileDeletedBlob(ctx, tx, info.nodeType, info.blobID, info.sizeBytes, info.zipCompSize, info.zipOffset, touchedVolumes, blobsToDelete); err != nil {
			return DeleteResult{}, fmt.Errorf("vfs.permanentDelete: blob %s: %w", info.blobID, err)
		}
	}

	for volID := range touchedVolumes {
		var sizeBytes, deadBytes, chID, topicID, msgID int64
		var kind string
		err := tx.QueryRowContext(ctx, `SELECT kind, channel_id, topic_id, message_id, size_bytes, dead_bytes FROM blobs WHERE id = ?`, volID).
			Scan(&kind, &chID, &topicID, &msgID, &sizeBytes, &deadBytes)
		if err != nil {
			continue
		}
		remaining, cErr := countNodesByBlobFn(ctx, tx, volID)
		if cErr != nil {
			return DeleteResult{}, fmt.Errorf("vfs.permanentDelete: count refs for %s: %w", volID, cErr)
		}
		if remaining == 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = 0 WHERE id = ?`, volID); err != nil {
				return DeleteResult{}, fmt.Errorf("vfs.permanentDelete: zero ref_count %s: %w", volID, err)
			}
			blobsToDelete[volID] = TelegramBlobRef{BlobID: volID, Kind: kind, ChannelID: chID, TopicID: topicID, MessageID: msgID}
		} else if sizeBytes > 0 {
			pct := float64(deadBytes) * 100.0 / float64(sizeBytes)
			if pct >= float64(repackThresholdPct) {
				result.RepackCandidates = append(result.RepackCandidates, RepackCandidate{
					BlobID: volID, SizeBytes: sizeBytes, DeadBytes: deadBytes, DeadPct: pct,
				})
			}
		}
	}

	for id, ref := range blobsToDelete {
		if _, err := tx.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, id); err != nil {
			return DeleteResult{}, fmt.Errorf("vfs.permanentDelete: delete blob %s: %w", id, err)
		}
		result.TelegramBlobsToDelete = append(result.TelegramBlobsToDelete, ref)
	}

	if err := tx.Commit(); err != nil {
		return DeleteResult{}, fmt.Errorf("vfs.permanentDelete: commit: %w", err)
	}
	if result.DeletedNodes > 0 {
		_ = AllowExplicitBulkDrop(ctx, db, 2*time.Minute)
	}
	return result, nil
}

// PurgeExpiredTrash permanently deletes trashed nodes older than retentionDays.
