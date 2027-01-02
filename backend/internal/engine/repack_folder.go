package engine

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// RepackFolderResult summarizes a folder-tree repack (including empty conversion and loose blob cleanup).
type RepackFolderResult struct {
	OldBlobID       string                `json:"old_blob_id"`
	NewBlobID       string                `json:"new_blob_id"`
	OldSizeBytes    int64                 `json:"old_size_bytes"`
	NewSizeBytes    int64                 `json:"new_size_bytes"`
	ReclaimedBytes  int64                 `json:"reclaimed_bytes"`
	ActiveEntries   int                   `json:"active_entries"`
	OldTelegramRefs []vfs.TelegramBlobRef `json:"-"`
}

// RepackFolderTree recursively repacks all active descendants (both zip_entry and loose file nodes)
// under folderID. When 0 active files remain, a zip_folder is cleanly downgraded to an empty folder.
func RepackFolderTree(
	ctx context.Context,
	db *sql.DB,
	folderID string,
	drive string,
	fetcher BlobRangeFetcher,
	masterKey []byte,
	commitVol VolumeCommitFunc,
	emit func(ev string, payload any),
	opts ...RepackOptions,
) (RepackFolderResult, error) {
	opt := resolveRepackOpts(opts)
	var folderName string
	var oldBlobNull sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT name, blob_id FROM nodes WHERE id = ? AND is_trashed = 0`, folderID).Scan(&folderName, &oldBlobNull); err != nil {
		return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: load folder: %w", err)
	}
	oldBlobID := ""
	if oldBlobNull.Valid {
		oldBlobID = oldBlobNull.String
	}

	var oldRef vfs.TelegramBlobRef
	var oldSize, isEncrypted int64
	if oldBlobID != "" {
		if err := db.QueryRowContext(ctx, `
SELECT id, kind, channel_id, topic_id, message_id, size_bytes, is_encrypted
FROM blobs WHERE id = ?`, oldBlobID).Scan(&oldRef.BlobID, &oldRef.Kind, &oldRef.ChannelID, &oldRef.TopicID, &oldRef.MessageID, &oldSize, &isEncrypted); err != nil {
			return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: load old blob: %w", err)
		}
	}
	if drive == "vault" {
		isEncrypted = 1
	}
	if isEncrypted == 1 && len(masterKey) != crypto.VaultKeySize {
		return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: %w", crypto.ErrVaultLocked)
	}
	if !opt.PurgeTrashed {
		var trashedCount int
		if oldBlobID != "" {
			if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ? AND is_trashed = 1`, oldBlobID).Scan(&trashedCount); err != nil {
				return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: check blob trashed: %w", err)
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
				return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: check subtree trashed: %w", err)
			}
		}
		if trashedCount > 0 {
			return RepackFolderResult{}, ErrRepackHasTrashedEntries
		}
	}

	desc, err := collectActiveDescendants(ctx, db, folderID)
	if err != nil {
		return RepackFolderResult{}, err
	}

	now := time.Now().Unix()
	// Case A: 0 active repackable files remain -> downgrade zip_folder ONLY if no active multipart files exist.
	if len(desc) == 0 {
		hasMP, mpErr := hasActiveMultiPartDescendant(ctx, db, folderID)
		if mpErr != nil {
			return RepackFolderResult{}, mpErr
		}
		if hasMP {
			return RepackFolderResult{OldBlobID: oldBlobID, OldSizeBytes: oldSize}, nil
		}
		tx, txErr := db.BeginTx(ctx, nil)
		if txErr != nil {
			return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: begin empty tx: %w", txErr)
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET node_type = 'folder', blob_id = NULL, category = 'other', size_bytes = 0, updated_at = ?
WHERE id = ?`, now, folderID); err != nil {
			return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: downgrade folder: %w", err)
		}
		var refs []vfs.TelegramBlobRef
		if oldBlobID != "" {
			if opt.PurgeTrashed {
				if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE blob_id = ? AND node_type = 'zip_entry' AND is_trashed = 1`, oldBlobID); err != nil {
					return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: purge trashed entries: %w", err)
				}
			} else {
				var trashedMid int
				if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ? AND is_trashed = 1`, oldBlobID).Scan(&trashedMid); err != nil || trashedMid > 0 {
					if err != nil { return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: recheck trashed: %w", err) }
					return RepackFolderResult{}, ErrRepackHasTrashedEntries
				}
			}
			var left int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ?`, oldBlobID).Scan(&left); err == nil && left == 0 {
				if _, err := tx.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, oldBlobID); err == nil && oldRef.MessageID > 0 {
					refs = append(refs, oldRef)
				}
			}
		}
		if err := tx.Commit(); err != nil {
			return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: commit empty tx: %w", err)
		}
		return RepackFolderResult{
			OldBlobID:       oldBlobID,
			OldSizeBytes:    oldSize,
			ReclaimedBytes:  oldSize,
			ActiveEntries:   0,
			OldTelegramRefs: refs,
		}, nil
	}

	// Case B: >= 1 active files (mix of old zip_entry + loose file nodes).
	items := make([]UploadItem, 0, len(desc))
	var totalBytes int64
	for _, d := range desc {
		items = append(items, &repackEntryItem{node: d.node, ctx: ctx, fetcher: fetcher, masterKey: masterKey})
		totalBytes += d.node.SizeBytes
	}
	kind := "zip_volume"
	if isEncrypted == 1 {
		kind = "vault_volume"
	}
	jobID := "repack-" + folderID
	repackDone := false
	if emit != nil {
		emit("transfer.progress", map[string]any{"job_id": jobID, "name": folderName, "drive": drive, "direction": "repack", "bytes_done": 0, "bytes_total": totalBytes, "parts_done": 0, "parts_total": len(desc), "phase": "packing", "status": "running"})
		defer func() {
			if !repackDone {
				emit("transfer.progress", map[string]any{"job_id": jobID, "name": folderName, "drive": drive, "direction": "repack", "bytes_done": 0, "bytes_total": totalBytes, "phase": "failed", "status": "failed"})
			}
		}()
	}

	wrapProgress := func(r io.Reader) io.Reader {
		return &progressReader{r: r, start: time.Now(), onTick: func(done, speed int64) {
			if emit != nil {
				emit("transfer.progress", map[string]any{
					"job_id": jobID, "name": folderName, "drive": drive,
					"direction": "repack", "bytes_done": done, "bytes_total": totalBytes,
					"speed_bps": speed, "parts_done": 0, "parts_total": len(desc), "phase": "uploading", "status": "running",
				})
			}
		}}
	}
	vols, err := streamRepackVolumes(ctx, items, kind, int(isEncrypted), masterKey, commitVol, wrapProgress)
	committed := false
	defer func() {
		if !committed && opt.Rollback != nil && len(vols) > 0 {
			opt.Rollback(context.Background(), volumeTelegramRefs(vols, kind))
		}
	}()
	if err != nil {
		return RepackFolderResult{}, err
	}
	totalEntries := 0
	var blobSize int64
	for _, v := range vols {
		totalEntries += len(v.Entries)
		blobSize += v.BlobSize
	}
	if totalEntries != len(desc) {
		return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: entry count mismatch (%d vs %d)", totalEntries, len(desc))
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	looseDec := make(map[string]int)
	looseDead := make(map[string]int64)
	for _, v := range vols {
		refCnt := max(1, len(v.Entries))
		if _, err := tx.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
			v.BlobID, kind, v.ChannelID, v.TopicID, v.MessageID, v.BlobSize, refCnt, isEncrypted, now); err != nil {
			return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: insert new blob: %w", err)
		}
		for i, e := range v.Entries {
			d := desc[v.StartIndex+i]
			if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET node_type = 'zip_entry', blob_id = ?, zip_offset = ?, zip_comp_size = ?, zip_comp_method = ?, updated_at = ?
WHERE id = ?`, v.BlobID, e.DataOffset, e.CompSize, e.Method, now, d.node.ID); err != nil {
				return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: update node %s: %w", d.node.ID, err)
			}
			if d.oldBlobID != "" && d.oldBlobID != oldBlobID && (d.blobKind == "individual" || d.blobKind == "zip_volume" || d.blobKind == "vault_volume") {
				looseDec[d.oldBlobID]++
				dead := d.node.ZipCompSize
				if dead <= 0 {
					dead = d.node.SizeBytes
				}
				if d.blobKind == "zip_volume" || d.blobKind == "vault_volume" {
					looseDead[d.oldBlobID] += dead
				}
			}
		}
	}
	newBlobID := vols[0].BlobID
	if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET node_type = 'zip_folder', blob_id = ?, category = 'other', size_bytes = ?, updated_at = ?
WHERE id = ?`, newBlobID, blobSize, now, folderID); err != nil {
		return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: update target folder: %w", err)
	}

	var refsToDelete []vfs.TelegramBlobRef
	for looseID, dec := range looseDec {
		if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ref_count - ?, dead_bytes = dead_bytes + ? WHERE id = ?`, dec, looseDead[looseID], looseID); err != nil {
			return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: update blob %s ref_count: %w", looseID, err)
		}
		var left int
		var r vfs.TelegramBlobRef
		if qErr := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ?`, looseID).Scan(&left); qErr == nil && left == 0 {
			if sErr := tx.QueryRowContext(ctx, `SELECT id, kind, channel_id, topic_id, message_id FROM blobs WHERE id = ?`, looseID).Scan(&r.BlobID, &r.Kind, &r.ChannelID, &r.TopicID, &r.MessageID); sErr == nil {
				if _, dErr := tx.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, looseID); dErr == nil && r.MessageID > 0 {
					refsToDelete = append(refsToDelete, r)
				}
			}
		}
	}
	if oldBlobID != "" && oldBlobID != newBlobID {
		if opt.PurgeTrashed {
			if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE blob_id = ? AND node_type = 'zip_entry' AND is_trashed = 1`, oldBlobID); err != nil {
				return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: purge trashed entries: %w", err)
			}
		} else {
			var trashedMid int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ? AND is_trashed = 1`, oldBlobID).Scan(&trashedMid); err != nil {
				return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: recheck trashed: %w", err)
			}
			if trashedMid > 0 {
				return RepackFolderResult{}, ErrRepackHasTrashedEntries
			}
		}
		var left int
		if qErr := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ?`, oldBlobID).Scan(&left); qErr == nil && left == 0 {
			if _, dErr := tx.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, oldBlobID); dErr == nil && oldRef.MessageID > 0 {
				refsToDelete = append(refsToDelete, oldRef)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return RepackFolderResult{}, fmt.Errorf("engine.repackFolder: commit tx: %w", err)
	}
	committed = true
	repackDone = true
	if emit != nil {
		emit("transfer.progress", map[string]any{
			"job_id": jobID, "name": folderName, "drive": drive,
			"direction": "repack", "bytes_done": totalBytes, "bytes_total": totalBytes,
			"parts_done": len(desc), "parts_total": len(desc), "phase": "completed", "status": "completed",
		})
	}
	reclaimed := oldSize - blobSize
	if reclaimed < 0 {
		reclaimed = 0
	}
	return RepackFolderResult{
		OldBlobID:       oldBlobID,
		NewBlobID:       newBlobID,
		OldSizeBytes:    oldSize,
		NewSizeBytes:    blobSize,
		ReclaimedBytes:  reclaimed,
		ActiveEntries:   totalEntries,
		OldTelegramRefs: refsToDelete,
	}, nil
}
