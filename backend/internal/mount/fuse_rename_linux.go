//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"database/sql"
	"errors"
	"mime"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/hanwen/go-fuse/v2/fs"
)

const (
	fuseRenameNoReplace = 1 << 0 // Linux RENAME_NOREPLACE
	fuseRenameExchange  = 1 << 1 // Linux RENAME_EXCHANGE
	fuseRenameWhiteout  = 1 << 2 // Linux RENAME_WHITEOUT
)

func (d *fuseDirNode) Rename(ctx context.Context, name string, newParent fs.InodeEmbedder, newName string, flags uint32) syscall.Errno {
	if flags&(fuseRenameExchange|fuseRenameWhiteout) != 0 {
		return syscall.EINVAL
	}
	return d.mgr.serializeDriveOp(d.drive, func() syscall.Errno {
		return d.renameLocked(ctx, name, newParent, newName, flags)
	})
}

func (d *fuseDirNode) renameLocked(ctx context.Context, name string, newParent fs.InodeEmbedder, newName string, flags uint32) syscall.Errno {
	if d.drive == "vault" && !d.mgr.isVaultUnlocked() {
		return syscall.EACCES
	}
	np, ok := newParent.(*fuseDirNode)
	if !ok || np.drive != d.drive {
		return syscall.EXDEV
	}
	db := d.mgr.driveDB(d.drive)
	if db == nil {
		return syscall.EACCES
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return syscall.EIO
	}
	defer func() { _ = tx.Rollback() }()

	var srcID, srcType, srcMime string
	var srcBlob, srcThumbBlob, srcPartGrp sql.NullString
	var srcThumbSize int64
	if err := tx.QueryRowContext(ctx, `SELECT id, node_type, mime_type, blob_id, part_group_id, thumb_blob_id, thumb_size FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 LIMIT 1`, d.nodeID, name).
		Scan(&srcID, &srcType, &srcMime, &srcBlob, &srcPartGrp, &srcThumbBlob, &srcThumbSize); err != nil {
		return syscall.ENOENT
	}
	srcIsDir := srcType == "folder" || srcType == "zip_folder"
	if srcIsDir && isDescendantInTx(ctx, tx, srcID, np.nodeID) {
		return syscall.EINVAL
	}
	now := time.Now().Unix()
	finalMime := mime.TypeByExtension(strings.ToLower(filepath.Ext(newName)))
	if finalMime == "" {
		finalMime = srcMime
	}
	if finalMime == "" {
		finalMime = "application/octet-stream"
	}
	finalCat := inferMountCategory(newName, finalMime)
	isPdf := finalMime == "application/pdf" || strings.HasSuffix(strings.ToLower(newName), ".pdf")
	var dstID, dstType string
	var dstOldBlob, dstOldPartGrp, dstOldThumbBlob sql.NullString
	dstErr := tx.QueryRowContext(ctx, `SELECT id, node_type, blob_id, part_group_id, thumb_blob_id FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 AND id != ? LIMIT 1`, np.nodeID, newName, srcID).
		Scan(&dstID, &dstType, &dstOldBlob, &dstOldPartGrp, &dstOldThumbBlob)
	if dstErr != nil && !errors.Is(dstErr, sql.ErrNoRows) {
		return syscall.EIO
	}
	if dstID != "" {
		if flags&fuseRenameNoReplace != 0 {
			return syscall.EEXIST
		}
		dstIsDir := dstType == "folder" || dstType == "zip_folder"
		if srcIsDir && !dstIsDir {
			return syscall.ENOTDIR
		}
		if !srcIsDir && dstIsDir {
			return syscall.EISDIR
		}
		if dstIsDir {
			var hasChild int
			cErr := tx.QueryRowContext(ctx, `SELECT 1 FROM nodes WHERE parent_id = ? AND is_trashed = 0 LIMIT 1`, dstID).Scan(&hasChild)
			if cErr == nil && hasChild == 1 {
				return syscall.ENOTEMPTY
			}
			if cErr != nil && !errors.Is(cErr, sql.ErrNoRows) {
				return syscall.EIO
			}
		}
	}
	needThumb := ""
	var pendingDeletes []fusePendingDelete
	if dstID != "" {
		candidateBlobs := make(map[string]struct{})
		if dstOldBlob.Valid && dstOldBlob.String != "" && (!srcBlob.Valid || dstOldBlob.String != srcBlob.String) {
			candidateBlobs[dstOldBlob.String] = struct{}{}
		}
		if dstOldThumbBlob.Valid && dstOldThumbBlob.String != "" && (!srcThumbBlob.Valid || dstOldThumbBlob.String != srcThumbBlob.String) {
			candidateBlobs[dstOldThumbBlob.String] = struct{}{}
		}
		if dstOldPartGrp.Valid && dstOldPartGrp.String != "" && (!srcPartGrp.Valid || dstOldPartGrp.String != srcPartGrp.String) {
			pRows, pErr := tx.QueryContext(ctx, `SELECT blob_id, thumb_blob_id FROM nodes WHERE part_group_id = ? AND node_type = 'file_part'`, dstOldPartGrp.String)
			if pErr != nil {
				return syscall.EIO
			}
			for pRows.Next() {
				var pBlob, pThumb sql.NullString
				if sErr := pRows.Scan(&pBlob, &pThumb); sErr != nil {
					_ = pRows.Close()
					return syscall.EIO
				}
				if pBlob.Valid && pBlob.String != "" && (!srcBlob.Valid || pBlob.String != srcBlob.String) {
					candidateBlobs[pBlob.String] = struct{}{}
				}
				if pThumb.Valid && pThumb.String != "" && (!srcThumbBlob.Valid || pThumb.String != srcThumbBlob.String) {
					candidateBlobs[pThumb.String] = struct{}{}
				}
			}
			if rErr := pRows.Err(); rErr != nil {
				_ = pRows.Close()
				return syscall.EIO
			}
			_ = pRows.Close()
			if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE part_group_id = ? AND node_type = 'file_part'`, dstOldPartGrp.String); err != nil {
				return syscall.EIO
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, dstID); err != nil {
			return syscall.EIO
		}
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, name = ?, mime_type = ?, category = ?, updated_at = ? WHERE id = ?`, np.nodeID, newName, finalMime, finalCat, now, srcID); err != nil {
			return syscall.EIO
		}
		if srcPartGrp.Valid && srcPartGrp.String != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, updated_at = ? WHERE part_group_id = ? AND node_type = 'file_part'`, np.nodeID, now, srcPartGrp.String); err != nil {
				return syscall.EIO
			}
		}
		if srcThumbSize == 0 && (finalCat == "photo" || strings.HasPrefix(finalMime, "image/") || isPdf) {
			needThumb = srcID
		}
		var cErr syscall.Errno
		pendingDeletes, cErr = cleanupReplacedBlobsTx(ctx, tx, candidateBlobs)
		if cErr != 0 {
			return cErr
		}
		if d.mgr.cache != nil {
			d.mgr.cache.InvalidatePrefix(d.drive + ":" + srcID + ":")
			d.mgr.cache.InvalidatePrefix(d.drive + ":" + dstID + ":")
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, name = ?, mime_type = ?, category = ?, updated_at = ? WHERE id = ?`, np.nodeID, newName, finalMime, finalCat, now, srcID); err != nil {
			return syscall.EIO
		}
		if srcPartGrp.Valid && srcPartGrp.String != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, updated_at = ? WHERE part_group_id = ? AND node_type = 'file_part'`, np.nodeID, now, srcPartGrp.String); err != nil {
				return syscall.EIO
			}
		}
		if srcThumbSize == 0 && (finalCat == "photo" || strings.HasPrefix(finalMime, "image/") || isPdf) {
			needThumb = srcID
		}
		if d.mgr.cache != nil {
			d.mgr.cache.InvalidatePrefix(d.drive + ":" + srcID + ":")
		}
	}
	if err := tx.Commit(); err != nil {
		return syscall.EIO
	}
	if len(pendingDeletes) > 0 {
		if h := d.mgr.getWriteHooks(); h.DeleteMessages != nil {
			if bgCtx, ok := d.mgr.tryStartBG(); ok {
				go func(items []fusePendingDelete) {
					defer d.mgr.bgWG.Done()
					byCh := make(map[int64][]int)
					for _, it := range items {
						if it.chID != 0 && it.msgID > 0 {
							byCh[it.chID] = append(byCh[it.chID], int(it.msgID))
						}
					}
					dCtx, cancel := context.WithTimeout(bgCtx, 20*time.Second)
					defer cancel()
					for ch, msgs := range byCh {
						for i := 0; i < len(msgs); i += 100 {
							end := i + 100
							if end > len(msgs) {
								end = len(msgs)
							}
							_ = h.DeleteMessages(dCtx, ch, msgs[i:end])
						}
					}
				}(pendingDeletes)
			}
		}
	}
	if needThumb != "" {
		if h := d.mgr.getWriteHooks(); h.EnqueueThumb != nil {
			if _, ok := d.mgr.tryStartBG(); ok {
				go func(dr, nid string) {
					defer d.mgr.bgWG.Done()
					h.EnqueueThumb(dr, nid)
				}(d.drive, needThumb)
			}
		}
	}
	d.mgr.notifyChanged(ctx, d.drive)
	return 0
}

func cleanupReplacedBlobsTx(ctx context.Context, tx *sql.Tx, candidateBlobs map[string]struct{}) ([]fusePendingDelete, syscall.Errno) {
	var pending []fusePendingDelete
	for bid := range candidateBlobs {
		var refs int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE blob_id = ? OR thumb_blob_id = ?`, bid, bid).Scan(&refs); err != nil {
			return nil, syscall.EIO
		}
		if refs > 0 {
			_, _ = tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ? WHERE id = ?`, refs, bid)
			continue
		}
		var kind string
		var chID, msgID int64
		qErr := tx.QueryRowContext(ctx, `SELECT kind, channel_id, message_id FROM blobs WHERE id = ?`, bid).Scan(&kind, &chID, &msgID)
		if qErr != nil {
			if errors.Is(qErr, sql.ErrNoRows) {
				continue
			}
			return nil, syscall.EIO
		}
		if kind == "individual" || kind == "file_part" || kind == "thumb_pack" {
			if _, dErr := tx.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, bid); dErr != nil {
				return nil, syscall.EIO
			}
			if chID != 0 && msgID > 0 {
				pending = append(pending, fusePendingDelete{chID: chID, msgID: msgID})
			}
		}
	}
	return pending, 0
}
