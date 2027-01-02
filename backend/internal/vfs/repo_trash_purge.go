package vfs

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

func resolveDriveRootID(ctx context.Context, tx *sql.Tx) string {
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM nodes WHERE id = ? LIMIT 1`, VaultRootID).Scan(&exists); err == nil && exists == 1 {
		return VaultRootID
	}
	return NormalRootID
}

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

func reconcileDeletedBlob(
	ctx context.Context,
	tx *sql.Tx,
	nodeType, blobID string,
	sizeBytes, zipCompSize, zipOffset int64,
	touchedVolumes map[string]struct{},
	blobsToDelete map[string]TelegramBlobRef,
) error {
	var kind string
	var chID, topicID, msgID int64
	if err := tx.QueryRowContext(ctx, `SELECT kind, channel_id, topic_id, message_id FROM blobs WHERE id = ?`, blobID).
		Scan(&kind, &chID, &topicID, &msgID); err != nil {
		return nil
	}

	if (kind == "individual" || kind == "vault_volume") && (nodeType == "file" || nodeType == "file_part") {
		var liveCount int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE blob_id = ?`, blobID).Scan(&liveCount); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ? WHERE id = ?`, liveCount, blobID); err != nil {
			return err
		}
		if liveCount == 0 {
			blobsToDelete[blobID] = TelegramBlobRef{BlobID: blobID, Kind: kind, ChannelID: chID, TopicID: topicID, MessageID: msgID}
		}
		return nil
	}

	if (kind == "zip_volume" || kind == "vault_volume") && nodeType == "zip_folder" {
		touchedVolumes[blobID] = struct{}{}
		return nil
	}

	if (kind == "zip_volume" || kind == "vault_volume") && nodeType == "zip_entry" {
		var sharedCount int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ? AND node_type = 'zip_entry' AND zip_offset = ?`, blobID, zipOffset).Scan(&sharedCount); err != nil {
			return fmt.Errorf("vfs.reconcileDeletedBlob: count shared zip_entry %s: %w", blobID, err)
		}
		if sharedCount > 0 {
			return nil
		}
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

// expandPartGroupIDs appends hidden file_part siblings for any primary (non-file_part) node in ids.
// Never traverses from a stray file_part upward to a live parent file.
func expandPartGroupIDs(ctx context.Context, tx *sql.Tx, ids []string) ([]string, error) {
	seen := make(map[string]bool, len(ids))
	groups := make(map[string]bool)
	for _, id := range ids {
		seen[id] = true
		var nodeType string
		var grp sql.NullString
		if tx.QueryRowContext(ctx, `SELECT node_type, part_group_id FROM nodes WHERE id = ?`, id).Scan(&nodeType, &grp) == nil &&
			nodeType != "file_part" && grp.Valid && grp.String != "" {
			groups[grp.String] = true
		}
	}
	out := append([]string(nil), ids...)
	for grp := range groups {
		rows, err := tx.QueryContext(ctx, `SELECT id FROM nodes WHERE part_group_id = ? AND node_type = 'file_part'`, grp)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var sid string
			if rows.Scan(&sid) == nil && !seen[sid] {
				seen[sid] = true
				out = append(out, sid)
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	return out, nil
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

	type rowState struct {
		id       string
		tr       int
		grp      sql.NullString
		name     string
		nodeType string
	}
	states := make([]rowState, 0, len(all))
	protectedGroups := make(map[string]bool)
	// Pass 1: collect all protected part_group_ids from active (non-trashed) rows first.
	for _, id := range all {
		if rootSet[id] {
			continue
		}
		var tr int
		var grp sql.NullString
		var name, nodeType string
		if err := tx.QueryRowContext(ctx, `SELECT is_trashed, part_group_id, name, node_type FROM nodes WHERE id = ?`, id).Scan(&tr, &grp, &name, &nodeType); err != nil {
			continue
		}
		states = append(states, rowState{id: id, tr: tr, grp: grp, name: name, nodeType: nodeType})
		if tr == 0 && grp.Valid && grp.String != "" {
			protectedGroups[grp.String] = true
		}
	}
	// Pass 2: rescue active rows and skip trashed siblings belonging to protected groups.
	filtered := make([]string, 0, len(all))
	for _, id := range all {
		if rootSet[id] {
			filtered = append(filtered, id)
		}
	}
	for _, st := range states {
		if st.tr == 0 {
			rescueName := st.name
			if st.nodeType != "file_part" && rootID != "" {
				isFolder := st.nodeType == "folder" || st.nodeType == "zip_folder"
				u, uErr := UniqueChildNameExcludingTx(ctx, tx, rootID, st.name, isFolder, st.id)
				if uErr != nil {
					return nil, fmt.Errorf("vfs.expandDeleteTargets: unique name %s: %w", st.id, uErr)
				}
				rescueName = u
			}
			if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, name = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ?`, rootID, rescueName, now, st.id); err != nil {
				return nil, fmt.Errorf("vfs.expandDeleteTargets: rescue %s: %w", st.id, err)
			}
			if st.grp.Valid && st.grp.String != "" {
				if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE part_group_id = ? AND node_type = 'file_part'`, rootID, now, st.grp.String); err != nil {
					return nil, fmt.Errorf("vfs.expandDeleteTargets: rescue parts %s: %w", st.id, err)
				}
			}
			continue
		}
		if st.grp.Valid && st.grp.String != "" && protectedGroups[st.grp.String] {
			continue
		}
		filtered = append(filtered, st.id)
	}
	return filtered, nil
}
