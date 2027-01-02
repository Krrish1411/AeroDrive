//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"database/sql"
	"mime"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// SetWriteHooks attaches commit/sync/UI callbacks for writable FUSE operations.
func (m *Manager) SetWriteHooks(hooks WriteHooks) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writeHooks = hooks
}

func (m *Manager) getWriteHooks() WriteHooks {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.writeHooks
}

func (m *Manager) notifyChanged(ctx context.Context, drive string) {
	h := m.getWriteHooks()
	if drive == "vault" && h.PersistVault != nil {
		h.PersistVault(ctx)
	}
	if h.MarkDirty != nil {
		h.MarkDirty(drive)
	}
	if h.RefreshUI != nil {
		h.RefreshUI(drive)
	}
}

var _ = (fs.NodeMkdirer)((*fuseDirNode)(nil))
var _ = (fs.NodeCreater)((*fuseDirNode)(nil))
var _ = (fs.NodeUnlinker)((*fuseDirNode)(nil))
var _ = (fs.NodeRmdirer)((*fuseDirNode)(nil))
var _ = (fs.NodeRenamer)((*fuseDirNode)(nil))

func (d *fuseDirNode) Mkdir(ctx context.Context, name string, _ uint32, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	if d.drive == "vault" && !d.mgr.isVaultUnlocked() {
		return nil, syscall.EACCES
	}
	db := d.mgr.driveDB(d.drive)
	if db == nil {
		return nil, syscall.EACCES
	}
	node, err := vfs.CreateFolder(ctx, db, uuid.NewString(), d.nodeID, name)
	if err != nil {
		return nil, syscall.EIO
	}
	d.mgr.notifyChanged(ctx, d.drive)
	applyDirAttr(&out.Attr)
	return d.NewInode(ctx, &fuseDirNode{mgr: d.mgr, drive: d.drive, nodeID: node.ID}, fs.StableAttr{
		Mode: syscall.S_IFDIR,
		Ino:  stableIno(d.drive, node.ID),
	}), 0
}

func (d *fuseDirNode) Create(ctx context.Context, name string, _ uint32, _ uint32, out *fuse.EntryOut) (*fs.Inode, fs.FileHandle, uint32, syscall.Errno) {
	if d.drive == "vault" && !d.mgr.isVaultUnlocked() {
		return nil, nil, 0, syscall.EACCES
	}
	db := d.mgr.driveDB(d.drive)
	if db == nil {
		return nil, nil, 0, syscall.EACCES
	}
	var nodeID string
	_ = db.QueryRowContext(ctx, `SELECT id FROM nodes WHERE parent_id = ? AND name = ? AND node_type = 'file' AND is_trashed = 0 LIMIT 1`, d.nodeID, name).Scan(&nodeID)
	if nodeID == "" {
		nodeID = uuid.NewString()
	}
	fn := &fuseFileNode{mgr: d.mgr, drive: d.drive, nodeID: nodeID, size: 0, mtime: uint64(time.Now().Unix())}
	fh := &fuseWriteHandle{
		mgr:      d.mgr,
		drive:    d.drive,
		parentID: d.nodeID,
		nodeID:   nodeID,
		name:     name,
		fileNode: fn,
		dirty:    true,
	}
	registerVaultHandle(fh)
	applyFileAttrWithTime(&out.Attr, 0, fn.mtime)
	inode := d.NewInode(ctx, fn, fs.StableAttr{
		Mode: syscall.S_IFREG,
		Ino:  stableIno(d.drive, nodeID),
	})
	return inode, fh, fuse.FOPEN_DIRECT_IO, 0
}

func (d *fuseDirNode) Unlink(ctx context.Context, name string) syscall.Errno {
	return d.trashChild(ctx, name)
}

func (d *fuseDirNode) Rmdir(ctx context.Context, name string) syscall.Errno {
	if d.drive == "vault" && !d.mgr.isVaultUnlocked() { return syscall.EACCES }
	db := d.mgr.driveDB(d.drive)
	if db == nil { return syscall.EACCES }
	tx, err := db.BeginTx(ctx, nil)
	if err != nil { return syscall.EIO }
	defer func() { _ = tx.Rollback() }()
	var id, nodeType string
	if err := tx.QueryRowContext(ctx, `SELECT id, node_type FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 LIMIT 1`, d.nodeID, name).Scan(&id, &nodeType); err != nil { return syscall.ENOENT }
	if nodeType != "folder" && nodeType != "zip_folder" { return syscall.ENOTDIR }
	var hasChild int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM nodes WHERE parent_id = ? AND is_trashed = 0 LIMIT 1`, id).Scan(&hasChild); err == nil && hasChild == 1 { return syscall.ENOTEMPTY }
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET is_trashed = 1, trashed_at = ?, updated_at = ? WHERE id = ?`, time.Now().Unix(), time.Now().Unix(), id); err != nil { return syscall.EIO }
	if err := tx.Commit(); err != nil { return syscall.EIO }
	d.mgr.notifyChanged(ctx, d.drive)
	return 0
}

func (d *fuseDirNode) trashChild(ctx context.Context, name string) syscall.Errno {
	if d.drive == "vault" && !d.mgr.isVaultUnlocked() { return syscall.EACCES }
	db := d.mgr.driveDB(d.drive)
	if db == nil { return syscall.EACCES }
	var id, nodeType string
	if err := db.QueryRowContext(ctx, `SELECT id, node_type FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 LIMIT 1`, d.nodeID, name).Scan(&id, &nodeType); err != nil { return syscall.ENOENT }
	if nodeType == "folder" || nodeType == "zip_folder" { return syscall.EISDIR }
	if _, err := vfs.MoveToTrash(ctx, db, []string{id}); err != nil { return syscall.EIO }
	if d.mgr.cache != nil { d.mgr.cache.InvalidatePrefix(d.drive + ":" + id + ":") }
	d.mgr.notifyChanged(ctx, d.drive)
	return 0
}

func (d *fuseDirNode) Rename(ctx context.Context, name string, newParent fs.InodeEmbedder, newName string, _ uint32) syscall.Errno {
	return d.mgr.serializeDriveOp(d.drive, func() syscall.Errno {
		return d.renameLocked(ctx, name, newParent, newName)
	})
}

func (d *fuseDirNode) renameLocked(ctx context.Context, name string, newParent fs.InodeEmbedder, newName string) syscall.Errno {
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
	var srcBlob, srcThumbBlob sql.NullString
	var srcSize, srcZipOff, srcZipComp, srcZipMeth, srcThumbOff, srcThumbSize int64
	if err := tx.QueryRowContext(ctx, `SELECT id, node_type, mime_type, category, size_bytes, blob_id, COALESCE(zip_offset, 0), COALESCE(zip_comp_size, 0), COALESCE(zip_comp_method, 0), thumb_blob_id, thumb_offset, thumb_size FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 LIMIT 1`, d.nodeID, name).
		Scan(&srcID, &srcType, &srcMime, &srcCat, &srcSize, &srcBlob, &srcZipOff, &srcZipComp, &srcZipMeth, &srcThumbBlob, &srcThumbOff, &srcThumbSize); err != nil {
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
	_ = tx.QueryRowContext(ctx, `SELECT id, node_type, blob_id FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 AND id != ? LIMIT 1`, np.nodeID, newName, srcID).Scan(&dstID, &dstType, &dstOldBlob)
	if dstID != "" {
		dstIsDir := dstType == "folder" || dstType == "zip_folder"
		if srcIsDir && !dstIsDir {
			return syscall.ENOTDIR
		}
		if !srcIsDir && dstIsDir {
			return syscall.EISDIR
		}
		if dstIsDir {
			var hasChild int
			if tx.QueryRowContext(ctx, `SELECT 1 FROM nodes WHERE parent_id = ? AND is_trashed = 0 LIMIT 1`, dstID).Scan(&hasChild) == nil && hasChild == 1 {
				return syscall.ENOTEMPTY
			}
		}
	}
	needThumb := ""
	var delChID, delMsgID int64
	if dstID != "" {
		// POSIX atomic replace: update existing destination node in-place, preserve thumb if present, and remove temp/duplicate rows.
		var tBlob any
		if srcThumbBlob.Valid && srcThumbBlob.String != "" && srcThumbSize > 0 {
			tBlob = srcThumbBlob.String
		} else if finalCat == "photo" || strings.HasPrefix(finalMime, "image/") || isPdf {
			needThumb = dstID
		}
		var bVal any
		if srcBlob.Valid {
			bVal = srcBlob.String
		}
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET node_type = ?, mime_type = ?, category = ?, size_bytes = ?, blob_id = ?, zip_offset = ?, zip_comp_size = ?, zip_comp_method = ?, thumb_blob_id = ?, thumb_offset = ?, thumb_size = ?, updated_at = ? WHERE id = ?`, srcType, finalMime, finalCat, srcSize, bVal, srcZipOff, srcZipComp, srcZipMeth, tBlob, srcThumbOff, srcThumbSize, now, dstID); err != nil {
			return syscall.EIO
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ? OR (parent_id = ? AND name = ? AND node_type = 'file' AND is_trashed = 0 AND id != ?)`, srcID, np.nodeID, newName, dstID); err != nil {
			return syscall.EIO
		}
		if dstOldBlob.Valid && dstOldBlob.String != "" && (!srcBlob.Valid || dstOldBlob.String != srcBlob.String) {
			var refs int
			_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE blob_id = ?`, dstOldBlob.String).Scan(&refs)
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
			if dstID != "" {
				d.mgr.cache.InvalidatePrefix(d.drive + ":" + dstID + ":")
			}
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
