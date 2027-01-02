//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"database/sql"
	"errors"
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
	var inode *fs.Inode
	errno := d.mgr.serializeDriveOp(d.drive, func() syscall.Errno {
		if d.drive == "vault" && !d.mgr.isVaultUnlocked() {
			return syscall.EACCES
		}
		db := d.mgr.driveDB(d.drive)
		if db == nil {
			return syscall.EACCES
		}
		var existingID string
		qErr := db.QueryRowContext(ctx, `SELECT id FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 LIMIT 1`, d.nodeID, name).Scan(&existingID)
		if qErr == nil && existingID != "" {
			return syscall.EEXIST
		}
		if qErr != nil && !errors.Is(qErr, sql.ErrNoRows) {
			return syscall.EIO
		}
		node, err := vfs.CreateFolder(ctx, db, uuid.NewString(), d.nodeID, name)
		if err != nil {
			return syscall.EIO
		}
		d.mgr.notifyChanged(ctx, d.drive)
		applyDirAttr(&out.Attr)
		inode = d.NewInode(ctx, &fuseDirNode{mgr: d.mgr, drive: d.drive, nodeID: node.ID}, fs.StableAttr{
			Mode: syscall.S_IFDIR,
			Ino:  stableIno(d.drive, node.ID),
		})
		return 0
	})
	return inode, errno
}

func (d *fuseDirNode) Create(ctx context.Context, name string, flags uint32, _ uint32, out *fuse.EntryOut) (*fs.Inode, fs.FileHandle, uint32, syscall.Errno) {
	var inode *fs.Inode
	var fh fs.FileHandle
	errno := d.mgr.serializeDriveOp(d.drive, func() syscall.Errno {
		if d.drive == "vault" && !d.mgr.isVaultUnlocked() {
			return syscall.EACCES
		}
		db := d.mgr.driveDB(d.drive)
		if db == nil {
			return syscall.EACCES
		}
		var nodeID, existingType string
		var existingSize int64
		qErr := db.QueryRowContext(ctx, `SELECT id, node_type, size_bytes FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 LIMIT 1`, d.nodeID, name).Scan(&nodeID, &existingType, &existingSize)
		if qErr != nil && !errors.Is(qErr, sql.ErrNoRows) {
			return syscall.EIO
		}
		if nodeID != "" {
			if existingType == "folder" || existingType == "zip_folder" {
				return syscall.EISDIR
			}
			if flags&uint32(syscall.O_EXCL) != 0 {
				return syscall.EEXIST
			}
			if existingType != "file" {
				return syscall.EEXIST
			}
		}
		existed := nodeID != ""
		if !existed {
			nodeID = uuid.NewString()
		}
		preserve := existed && flags&uint32(syscall.O_TRUNC) == 0 && existingSize > 0
		fnSize := uint64(0)
		if preserve {
			fnSize = uint64(existingSize)
		}
		fn := &fuseFileNode{mgr: d.mgr, drive: d.drive, nodeID: nodeID, size: fnSize, mtime: uint64(time.Now().Unix())}
		wh := &fuseWriteHandle{
			mgr:          d.mgr,
			drive:        d.drive,
			parentID:     d.nodeID,
			nodeID:       nodeID,
			name:         name,
			fileNode:     fn,
			dirty:        !preserve,
			flushed:      preserve,
			needsHydrate: preserve,
			appendMode:   flags&uint32(syscall.O_APPEND) != 0,
			existingSize: existingSize,
		}
		registerVaultHandle(wh)
		applyFileAttrWithTime(&out.Attr, fnSize, fn.mtime)
		inode = d.NewInode(ctx, fn, fs.StableAttr{
			Mode: syscall.S_IFREG,
			Ino:  stableIno(d.drive, nodeID),
		})
		fh = wh
		return 0
	})
	if errno != 0 {
		return nil, nil, 0, errno
	}
	return inode, fh, fuse.FOPEN_DIRECT_IO, 0
}

func (d *fuseDirNode) Unlink(ctx context.Context, name string) syscall.Errno {
	return d.mgr.serializeDriveOp(d.drive, func() syscall.Errno {
		return d.trashChild(ctx, name)
	})
}

func (d *fuseDirNode) Rmdir(ctx context.Context, name string) syscall.Errno {
	return d.mgr.serializeDriveOp(d.drive, func() syscall.Errno {
		if d.drive == "vault" && !d.mgr.isVaultUnlocked() {
			return syscall.EACCES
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
		var id, nodeType string
		if err := tx.QueryRowContext(ctx, `SELECT id, node_type FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 LIMIT 1`, d.nodeID, name).Scan(&id, &nodeType); err != nil {
			return syscall.ENOENT
		}
		if nodeType != "folder" && nodeType != "zip_folder" {
			return syscall.ENOTDIR
		}
		var hasChild int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM nodes WHERE parent_id = ? AND is_trashed = 0 LIMIT 1`, id).Scan(&hasChild); err == nil && hasChild == 1 {
			return syscall.ENOTEMPTY
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return syscall.EIO
		}
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET is_trashed = 1, trashed_at = ?, updated_at = ? WHERE id = ?`, time.Now().Unix(), time.Now().Unix(), id); err != nil {
			return syscall.EIO
		}
		if err := tx.Commit(); err != nil {
			return syscall.EIO
		}
		d.mgr.notifyChanged(ctx, d.drive)
		return 0
	})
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
