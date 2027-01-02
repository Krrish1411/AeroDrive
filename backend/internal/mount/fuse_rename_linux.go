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

	var srcID, srcType, srcMime, srcCat string
	var srcBlob, srcThumbBlob, srcPartGrp sql.NullString
	var srcSize, srcZipOff, srcZipComp, srcZipMeth, srcPartIdx, srcThumbOff, srcThumbSize int64
	if err := tx.QueryRowContext(ctx, `SELECT id, node_type, mime_type, category, size_bytes, blob_id, COALESCE(zip_offset, 0), COALESCE(zip_comp_size, 0), COALESCE(zip_comp_method, 0), COALESCE(part_index, 0), part_group_id, thumb_blob_id, thumb_offset, thumb_size FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 LIMIT 1`, d.nodeID, name).
		Scan(&srcID, &srcType, &srcMime, &srcCat, &srcSize, &srcBlob, &srcZipOff, &srcZipComp, &srcZipMeth, &srcPartIdx, &srcPartGrp, &srcThumbBlob, &srcThumbOff, &srcThumbSize); err != nil {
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
	var dstOldBlob sql.NullString
	dstErr := tx.QueryRowContext(ctx, `SELECT id, node_type, blob_id FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 AND id != ? LIMIT 1`, np.nodeID, newName, srcID).Scan(&dstID, &dstType, &dstOldBlob)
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
	var delChID, delMsgID int64
	if dstID != "" {
		var tBlob, bVal, pGrp any
		if srcThumbBlob.Valid && srcThumbBlob.String != "" && srcThumbSize > 0 {
			tBlob = srcThumbBlob.String
		} else if finalCat == "photo" || strings.HasPrefix(finalMime, "image/") || isPdf {
			needThumb = dstID
		}
		if srcBlob.Valid {
			bVal = srcBlob.String
		}
		if srcPartGrp.Valid && srcPartGrp.String != "" {
			pGrp = srcPartGrp.String
		}
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET node_type = ?, mime_type = ?, category = ?, size_bytes = ?, blob_id = ?, zip_offset = ?, zip_comp_size = ?, zip_comp_method = ?, part_index = ?, part_group_id = ?, thumb_blob_id = ?, thumb_offset = ?, thumb_size = ?, updated_at = ? WHERE id = ?`, srcType, finalMime, finalCat, srcSize, bVal, srcZipOff, srcZipComp, srcZipMeth, srcPartIdx, pGrp, tBlob, srcThumbOff, srcThumbSize, now, dstID); err != nil {
			return syscall.EIO
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ? OR (parent_id = ? AND name = ? AND node_type = 'file' AND is_trashed = 0 AND id != ?)`, srcID, np.nodeID, newName, dstID); err != nil {
			return syscall.EIO
		}
		if dstOldBlob.Valid && dstOldBlob.String != "" && (!srcBlob.Valid || dstOldBlob.String != srcBlob.String) {
			var refs int
			if rErr := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE blob_id = ?`, dstOldBlob.String).Scan(&refs); rErr != nil {
				return syscall.EIO
			}
			if refs == 0 {
				var kind string
				if qErr := tx.QueryRowContext(ctx, `SELECT kind, channel_id, message_id FROM blobs WHERE id = ?`, dstOldBlob.String).Scan(&kind, &delChID, &delMsgID); qErr == nil && kind == "individual" {
					_, _ = tx.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, dstOldBlob.String)
				} else {
					delChID, delMsgID = 0, 0
				}
			}
		}
		if d.mgr.cache != nil {
			d.mgr.cache.InvalidatePrefix(d.drive + ":" + srcID + ":")
			d.mgr.cache.InvalidatePrefix(d.drive + ":" + dstID + ":")
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, name = ?, mime_type = ?, category = ?, updated_at = ? WHERE id = ?`, np.nodeID, newName, finalMime, finalCat, now, srcID); err != nil {
			return syscall.EIO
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
	if delChID != 0 && delMsgID > 0 {
		if h := d.mgr.getWriteHooks(); h.DeleteMessages != nil {
			bgCtx := d.mgr.managerBGCtx()
			d.mgr.bgWG.Add(1)
			go func(ch, msg int64) {
				defer d.mgr.bgWG.Done()
				dCtx, cancel := context.WithTimeout(bgCtx, 20*time.Second)
				defer cancel()
				_ = h.DeleteMessages(dCtx, ch, []int{int(msg)})
			}(delChID, delMsgID)
		}
	}
	if needThumb != "" {
		if h := d.mgr.getWriteHooks(); h.EnqueueThumb != nil {
			d.mgr.bgWG.Add(1)
			go func(dr, nid string) {
				defer d.mgr.bgWG.Done()
				h.EnqueueThumb(dr, nid)
			}(d.drive, needThumb)
		}
	}
	d.mgr.notifyChanged(ctx, d.drive)
	return 0
}
