package vfs

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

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

	if (kind == "individual" || kind == "vault_volume") && (nodeType == "file" || nodeType == "file_part") {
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
