package vfs

import (
	"context"
	"database/sql"
	"fmt"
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
	BlobID    string  `json:"blob_id"`
	SizeBytes int64   `json:"size_bytes"`
	DeadBytes int64   `json:"dead_bytes"`
	DeadPct   float64 `json:"dead_pct"`
}

// DeleteResult reports nodes removed, Telegram messages eligible for deletion, and repack alerts.
type DeleteResult struct {
	DeletedNodes          int               `json:"deleted_nodes"`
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
	if len(allIDs) == 0 {
		return 0, nil
	}

	stmt, err := tx.PrepareContext(ctx, `UPDATE nodes SET is_trashed = 1, trashed_at = ?, updated_at = ? WHERE id = ?`)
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

func resolveDriveRootID(ctx context.Context, tx *sql.Tx) string {
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM nodes WHERE id = ? LIMIT 1`, VaultRootID).Scan(&exists); err == nil && exists == 1 {
		return VaultRootID
	}
	return NormalRootID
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
	restoringSet := make(map[string]bool, len(allIDs))
	for _, id := range allIDs {
		restoringSet[id] = true
	}
	rootID := resolveDriveRootID(ctx, tx)

	// Reparent any explicitly restored root whose parent is still trashed or missing.
	for _, id := range nodeIDs {
		if id == NormalRootID || id == VaultRootID {
			continue
		}
		var parentID sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT parent_id FROM nodes WHERE id = ?`, id).Scan(&parentID); err != nil {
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
		if needsReparent {
			if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, updated_at = ? WHERE id = ?`, rootID, now, id); err != nil {
				return 0, fmt.Errorf("vfs.restoreFromTrash: reparent %s: %w", id, err)
			}
		}
	}

	stmt, err := tx.PrepareContext(ctx, `UPDATE nodes SET is_trashed = 0, trashed_at = NULL, updated_at = ? WHERE id = ?`)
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

	result := DeleteResult{}
	touchedVolumes := make(map[string]struct{})
	blobsToDelete := make(map[string]TelegramBlobRef)

	for _, id := range allIDs {
		var nodeType string
		var sizeBytes, zipCompSize int64
		var blobID sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT node_type, blob_id, size_bytes, zip_comp_size FROM nodes WHERE id = ?`, id).
			Scan(&nodeType, &blobID, &sizeBytes, &zipCompSize)
		if err != nil {
			continue
		}

		if blobID.Valid && blobID.String != "" {
			if err := applyBlobDeletion(ctx, tx, nodeType, blobID.String, sizeBytes, zipCompSize, touchedVolumes, blobsToDelete); err != nil {
				return DeleteResult{}, fmt.Errorf("vfs.permanentDelete: blob %s: %w", blobID.String, err)
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id); err != nil {
			return DeleteResult{}, fmt.Errorf("vfs.permanentDelete: delete node %s: %w", id, err)
		}
		result.DeletedNodes++
	}

	for volID := range touchedVolumes {
		var sizeBytes, deadBytes, chID, topicID, msgID int64
		var kind string
		err := tx.QueryRowContext(ctx, `SELECT kind, channel_id, topic_id, message_id, size_bytes, dead_bytes FROM blobs WHERE id = ?`, volID).
			Scan(&kind, &chID, &topicID, &msgID, &sizeBytes, &deadBytes)
		if err != nil {
			continue
		}
		var remaining int
		_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE blob_id = ?`, volID).Scan(&remaining)
		if remaining == 0 || (sizeBytes > 0 && deadBytes >= sizeBytes) {
			_, _ = tx.ExecContext(ctx, `UPDATE blobs SET ref_count = 0 WHERE id = ?`, volID)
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
	return result, nil
}

// PurgeExpiredTrash permanently deletes trashed nodes older than retentionDays.
func PurgeExpiredTrash(ctx context.Context, db *sql.DB, retentionDays, repackThresholdPct int) (DeleteResult, error) {
	if retentionDays <= 0 {
		retentionDays = 30
	}
	cutoff := time.Now().Unix() - int64(retentionDays)*86400
	rows, err := db.QueryContext(ctx, `SELECT id FROM nodes WHERE is_trashed = 1 AND trashed_at IS NOT NULL AND trashed_at <= ?`, cutoff)
	if err != nil {
		return DeleteResult{}, fmt.Errorf("vfs.purgeExpiredTrash: query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return DeleteResult{}, fmt.Errorf("vfs.purgeExpiredTrash: scan: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return DeleteResult{}, fmt.Errorf("vfs.purgeExpiredTrash: rows: %w", err)
	}
	return PermanentDelete(ctx, db, ids, repackThresholdPct)
}

func applyBlobDeletion(
	ctx context.Context,
	tx *sql.Tx,
	nodeType, blobID string,
	sizeBytes, zipCompSize int64,
	touchedVolumes map[string]struct{},
	blobsToDelete map[string]TelegramBlobRef,
) error {
	var kind string
	var chID, topicID, msgID, refCount int64
	if err := tx.QueryRowContext(ctx, `SELECT kind, channel_id, topic_id, message_id, ref_count FROM blobs WHERE id = ?`, blobID).
		Scan(&kind, &chID, &topicID, &msgID, &refCount); err != nil {
		return nil
	}

	if kind == "individual" && nodeType == "file" {
		next := refCount - 1
		if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ? WHERE id = ?`, next, blobID); err != nil {
			return err
		}
		if next <= 0 {
			blobsToDelete[blobID] = TelegramBlobRef{BlobID: blobID, Kind: kind, ChannelID: chID, TopicID: topicID, MessageID: msgID}
		}
		return nil
	}

	if (kind == "zip_volume" || kind == "vault_volume") && nodeType == "zip_entry" {
		dead := zipCompSize
		if dead <= 0 {
			dead = sizeBytes
		}
		if _, err := tx.ExecContext(ctx, `UPDATE blobs SET dead_bytes = dead_bytes + ? WHERE id = ?`, dead, blobID); err != nil {
			return err
		}
		touchedVolumes[blobID] = struct{}{}
	}
	return nil
}

func expandDescendants(ctx context.Context, tx *sql.Tx, roots []string) ([]string, error) {
	placeholders := make([]string, len(roots))
	args := make([]any, len(roots))
	for i, id := range roots {
		placeholders[i] = "?"
		args[i] = id
	}
	q := `
WITH RECURSIVE tree(id) AS (
    SELECT id FROM nodes WHERE id IN (` + strings.Join(placeholders, ",") + `)
    UNION
    SELECT n.id FROM nodes n JOIN tree t ON n.parent_id = t.id
)
SELECT id FROM tree`

	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}


// expandDeleteTargets expands nodeIDs to descendants while protecting any restored
// (is_trashed = 0) children under a trashed folder by reparenting them to drive root.
func expandDeleteTargets(ctx context.Context, tx *sql.Tx, roots []string) ([]string, error) {
	rootID := resolveDriveRootID(ctx, tx)
	now := time.Now().Unix()

	rootTrashed := make(map[string]bool, len(roots))
	for _, id := range roots {
		var tr int
		if err := tx.QueryRowContext(ctx, `SELECT is_trashed FROM nodes WHERE id = ?`, id).Scan(&tr); err == nil {
			rootTrashed[id] = (tr == 1)
		}
	}

	all, err := expandDescendants(ctx, tx, roots)
	if err != nil {
		return nil, err
	}
	rootSet := make(map[string]bool, len(roots))
	anyTrashedRoot := false
	for _, id := range roots {
		rootSet[id] = true
		if rootTrashed[id] {
			anyTrashedRoot = true
		}
	}
	if !anyTrashedRoot {
		return all, nil
	}

	filtered := make([]string, 0, len(all))
	for _, id := range all {
		if rootSet[id] {
			filtered = append(filtered, id)
			continue
		}
		var tr int
		if err := tx.QueryRowContext(ctx, `SELECT is_trashed FROM nodes WHERE id = ?`, id).Scan(&tr); err != nil {
			continue
		}
		if tr == 0 {
			// Protect restored active child from being deleted with its trashed ancestor.
			_, _ = tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, updated_at = ? WHERE id = ?`, rootID, now, id)
			continue
		}
		filtered = append(filtered, id)
	}
	return filtered, nil
}
