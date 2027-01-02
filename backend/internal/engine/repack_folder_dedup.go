package engine

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type repackBlobOffsetKey struct {
	blobID string
	offset int64
}

// groupFolderDescendantsDedup deduplicates zip_entry descendants sharing the same
// (oldBlobID, zip_offset) so each shared payload is uploaded once during folder repack.
func groupFolderDescendantsDedup(desc []folderDescendant) (unique []folderDescendant, groups [][]folderDescendant) {
	idxByKey := make(map[repackBlobOffsetKey]int, len(desc))
	for _, d := range desc {
		if d.node.NodeType == "zip_entry" && d.oldBlobID != "" {
			k := repackBlobOffsetKey{blobID: d.oldBlobID, offset: d.node.ZipOffset}
			if idx, ok := idxByKey[k]; ok {
				groups[idx] = append(groups[idx], d)
				continue
			}
			idxByKey[k] = len(unique)
		}
		unique = append(unique, d)
		groups = append(groups, []folderDescendant{d})
	}
	return unique, groups
}

// reconcileRepackedOldBlobs recomputes ref_count from live rows and adds dead_bytes
// once per distinct (oldBlobID, zip_offset) that has zero remaining references.
func reconcileRepackedOldBlobs(
	ctx context.Context,
	tx *sql.Tx,
	oldBlobID string,
	touchedOffsets map[string]map[repackBlobOffsetKey]int64,
) ([]vfs.TelegramBlobRef, error) {
	var refsToDelete []vfs.TelegramBlobRef
	for looseID, offsets := range touchedOffsets {
		if looseID == "" || looseID == oldBlobID {
			continue
		}
		var deadAdd int64
		for k, dead := range offsets {
			if k.blobID == "" {
				continue
			}
			var liveLeft int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ? AND zip_offset = ? AND is_trashed = 0`, k.blobID, k.offset).Scan(&liveLeft); err != nil {
				return nil, fmt.Errorf("engine.repackFolder: check offset refs %s:%d: %w", k.blobID, k.offset, err)
			}
			if liveLeft == 0 {
				deadAdd += dead
			}
		}
		var totalRefs int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ?`, looseID).Scan(&totalRefs); err != nil {
			return nil, fmt.Errorf("engine.repackFolder: recount blob %s: %w", looseID, err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ?, dead_bytes = dead_bytes + ? WHERE id = ?`, totalRefs, deadAdd, looseID); err != nil {
			return nil, fmt.Errorf("engine.repackFolder: update blob %s ref_count: %w", looseID, err)
		}
		if totalRefs == 0 {
			var r vfs.TelegramBlobRef
			if sErr := tx.QueryRowContext(ctx, `SELECT id, kind, channel_id, topic_id, message_id FROM blobs WHERE id = ?`, looseID).Scan(&r.BlobID, &r.Kind, &r.ChannelID, &r.TopicID, &r.MessageID); sErr == nil {
				if _, dErr := tx.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, looseID); dErr == nil && r.MessageID > 0 {
					refsToDelete = append(refsToDelete, r)
				}
			}
		}
	}
	return refsToDelete, nil
}

func checkFolderTrashedCount(ctx context.Context, db *sql.DB, folderID, oldBlobID string) error {
	var trashedCount int
	if oldBlobID != "" {
		if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ? AND is_trashed = 1`, oldBlobID).Scan(&trashedCount); err != nil {
			return fmt.Errorf("engine.repackFolder: check blob trashed: %w", err)
		}
	}
	if trashedCount == 0 {
		if err := db.QueryRowContext(ctx, `
WITH RECURSIVE sub(id) AS (
  SELECT id FROM nodes WHERE id = ?
  UNION ALL
  SELECT n.id FROM nodes n JOIN sub s ON n.parent_id = s.id
)
SELECT COUNT(1) FROM nodes WHERE id IN (SELECT id FROM sub) AND is_trashed = 1`, folderID).Scan(&trashedCount); err != nil {
			return fmt.Errorf("engine.repackFolder: check subtree trashed: %w", err)
		}
	}
	if trashedCount > 0 {
		return ErrRepackHasTrashedEntries
	}
	return nil
}
