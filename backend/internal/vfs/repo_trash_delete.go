package vfs

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type zipOffsetKey struct {
	blobID string
	offset int64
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
	return permanentDeleteInner(ctx, db, nodeIDs, repackThresholdPct, nil)
}

// PurgeExpiredTrash permanently deletes trashed nodes older than retentionDays atomically
// inside a single write transaction so concurrently restored files are never deleted (M2-H30).
func PurgeExpiredTrash(ctx context.Context, db *sql.DB, retentionDays, repackThresholdPct int) (DeleteResult, error) {
	if retentionDays <= 0 {
		retentionDays = 30
	}
	cutoff := time.Now().Unix() - int64(retentionDays)*86400
	return permanentDeleteInner(ctx, db, nil, repackThresholdPct, &cutoff)
}

func permanentDeleteInner(ctx context.Context, db *sql.DB, nodeIDs []string, repackThresholdPct int, expiredCutoff *int64) (DeleteResult, error) {
	if repackThresholdPct <= 0 {
		repackThresholdPct = 30
	}
	var result DeleteResult
	err := WithImmediateWriteTx(ctx, db, func(tx *sql.Tx) error {
		roots := nodeIDs
		if expiredCutoff != nil {
			rows, err := tx.QueryContext(ctx, `SELECT id FROM nodes WHERE is_trashed = 1 AND trashed_at IS NOT NULL AND trashed_at <= ?`, *expiredCutoff)
			if err != nil {
				return fmt.Errorf("vfs.purgeExpiredTrash: query: %w", err)
			}
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					_ = rows.Close()
					return fmt.Errorf("vfs.purgeExpiredTrash: scan: %w", err)
				}
				roots = append(roots, id)
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return fmt.Errorf("vfs.purgeExpiredTrash: rows: %w", err)
			}
			_ = rows.Close()
			if len(roots) == 0 {
				return nil
			}
		}

		allIDs, err := expandDeleteTargets(ctx, tx, roots)
		if err != nil {
			return fmt.Errorf("vfs.permanentDelete: expand: %w", err)
		}
		if len(allIDs) == 0 {
			return nil
		}
		allIDs, err = expandPartGroupIDs(ctx, tx, allIDs)
		if err != nil {
			return fmt.Errorf("vfs.permanentDelete: expand parts: %w", err)
		}

		type deletedNodeInfo struct {
			nodeType    string
			blobID      string
			sizeBytes   int64
			zipCompSize int64
			zipOffset   int64
		}
		var deletedInfos []deletedNodeInfo
		touchedVolumes := make(map[string]struct{})
		touchedThumbs := make(map[string]struct{})
		blobsToDelete := make(map[string]TelegramBlobRef)
		seenZipOffsets := make(map[zipOffsetKey]bool)

		for _, id := range allIDs {
			var nodeType string
			var sizeBytes, zipCompSize, zipOffset int64
			var blobID, thumbBlobID sql.NullString
			if err := tx.QueryRowContext(ctx, `SELECT node_type, blob_id, thumb_blob_id, size_bytes, zip_comp_size, zip_offset FROM nodes WHERE id = ?`, id).
				Scan(&nodeType, &blobID, &thumbBlobID, &sizeBytes, &zipCompSize, &zipOffset); err != nil {
				continue
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id); err != nil {
				return fmt.Errorf("vfs.permanentDelete: delete node %s: %w", id, err)
			}
			if blobID.Valid && blobID.String != "" {
				deletedInfos = append(deletedInfos, deletedNodeInfo{nodeType: nodeType, blobID: blobID.String, sizeBytes: sizeBytes, zipCompSize: zipCompSize, zipOffset: zipOffset})
			}
			if thumbBlobID.Valid && thumbBlobID.String != "" {
				touchedThumbs[thumbBlobID.String] = struct{}{}
			}
			result.DeletedNodes++
			result.DeletedNodeIDs = append(result.DeletedNodeIDs, id)
		}
		for _, info := range deletedInfos {
			if err := reconcileDeletedBlob(ctx, tx, info.nodeType, info.blobID, info.sizeBytes, info.zipCompSize, info.zipOffset, touchedVolumes, blobsToDelete, seenZipOffsets); err != nil {
				return fmt.Errorf("vfs.permanentDelete: blob %s: %w", info.blobID, err)
			}
		}
		for tbID := range touchedThumbs {
			if _, already := blobsToDelete[tbID]; already {
				continue
			}
			var kind string
			var chID, topicID, msgID int64
			if err := tx.QueryRowContext(ctx, `SELECT kind, channel_id, topic_id, message_id FROM blobs WHERE id = ?`, tbID).
				Scan(&kind, &chID, &topicID, &msgID); err != nil {
				continue
			}
			var rem int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE thumb_blob_id = ? OR blob_id = ?`, tbID, tbID).Scan(&rem); err != nil {
				return fmt.Errorf("vfs.permanentDelete: count thumb refs for %s: %w", tbID, err)
			}
			if rem == 0 {
				blobsToDelete[tbID] = TelegramBlobRef{BlobID: tbID, Kind: kind, ChannelID: chID, TopicID: topicID, MessageID: msgID}
			}
		}

		for volID := range touchedVolumes {
			var sizeBytes, deadBytes, chID, topicID, msgID int64
			var kind string
			if err := tx.QueryRowContext(ctx, `SELECT kind, channel_id, topic_id, message_id, size_bytes, dead_bytes FROM blobs WHERE id = ?`, volID).
				Scan(&kind, &chID, &topicID, &msgID, &sizeBytes, &deadBytes); err != nil {
				continue
			}
			remaining, cErr := countNodesByBlobFn(ctx, tx, volID)
			if cErr != nil {
				return fmt.Errorf("vfs.permanentDelete: count refs for %s: %w", volID, cErr)
			}
			if remaining == 0 {
				if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = 0 WHERE id = ?`, volID); err != nil {
					return fmt.Errorf("vfs.permanentDelete: zero ref_count %s: %w", volID, err)
				}
				blobsToDelete[volID] = TelegramBlobRef{BlobID: volID, Kind: kind, ChannelID: chID, TopicID: topicID, MessageID: msgID}
			} else if sizeBytes > 0 {
				pct := float64(deadBytes) * 100.0 / float64(sizeBytes)
				if pct > 100.0 {
					pct = 100.0
				}
				if pct >= float64(repackThresholdPct) {
					result.RepackCandidates = append(result.RepackCandidates, hydrateRepackCandidate(ctx, tx, volID, sizeBytes, deadBytes, pct))
				}
			}
		}

		for id, ref := range blobsToDelete {
			// M2-M03: Detach any lingering thumb_blob_id references before deleting the blob row.
			if _, err := tx.ExecContext(ctx, `UPDATE nodes SET thumb_blob_id = NULL WHERE thumb_blob_id = ?`, id); err != nil {
				return fmt.Errorf("vfs.permanentDelete: clear thumb refs %s: %w", id, err)
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, id); err != nil {
				return fmt.Errorf("vfs.permanentDelete: delete blob %s: %w", id, err)
			}
			result.TelegramBlobsToDelete = append(result.TelegramBlobsToDelete, ref)
		}
		return nil
	})
	if err != nil {
		return DeleteResult{}, err
	}
	if result.DeletedNodes > 0 {
		_ = AllowExplicitBulkDrop(ctx, db, 2*time.Minute)
	}
	return result, nil
}

func hydrateRepackCandidate(ctx context.Context, tx *sql.Tx, volID string, sizeBytes, deadBytes int64, pct float64) RepackCandidate {
	cand := RepackCandidate{BlobID: volID, SizeBytes: sizeBytes, DeadBytes: deadBytes, DeadPct: pct}
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ? AND is_trashed = 0 AND node_type IN ('zip_entry','file')`, volID).Scan(&cand.ActiveFiles)
	var folderName sql.NullString
	if err := tx.QueryRowContext(ctx, `
SELECT p.name FROM nodes n
LEFT JOIN nodes p ON p.id = n.parent_id
WHERE n.blob_id = ? AND n.is_trashed = 0 AND n.node_type = 'zip_entry'
ORDER BY p.name ASC
LIMIT 1`, volID).Scan(&folderName); err == nil && folderName.Valid {
		cand.FolderName = folderName.String
	}
	if cand.FolderName == "" {
		_ = tx.QueryRowContext(ctx, `SELECT name FROM nodes WHERE blob_id = ? AND node_type = 'zip_folder' LIMIT 1`, volID).Scan(&folderName)
		cand.FolderName = folderName.String
	}
	return cand
}
