//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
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
	nodeID := uuid.NewString()
	fn := &fuseFileNode{mgr: d.mgr, drive: d.drive, nodeID: nodeID, size: 0, mtime: uint64(time.Now().Unix())}
	fh := &fuseWriteHandle{
		mgr:      d.mgr,
		drive:    d.drive,
		parentID: d.nodeID,
		nodeID:   nodeID,
		name:     name,
		fileNode: fn,
	}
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
	return d.trashChild(ctx, name)
}

func (d *fuseDirNode) trashChild(ctx context.Context, name string) syscall.Errno {
	if d.drive == "vault" && !d.mgr.isVaultUnlocked() {
		return syscall.EACCES
	}
	db := d.mgr.driveDB(d.drive)
	if db == nil {
		return syscall.EACCES
	}
	var id string
	if err := db.QueryRowContext(ctx, `SELECT id FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 LIMIT 1`, d.nodeID, name).Scan(&id); err != nil {
		return syscall.ENOENT
	}
	if _, err := db.ExecContext(ctx, `UPDATE nodes SET is_trashed = 1, trashed_at = ?, updated_at = ? WHERE id = ?`, time.Now().Unix(), time.Now().Unix(), id); err != nil {
		return syscall.EIO
	}
	d.mgr.notifyChanged(ctx, d.drive)
	return 0
}

func (d *fuseDirNode) Rename(ctx context.Context, name string, newParent fs.InodeEmbedder, newName string, _ uint32) syscall.Errno {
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
	var id string
	if err := db.QueryRowContext(ctx, `SELECT id FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 LIMIT 1`, d.nodeID, name).Scan(&id); err != nil {
		return syscall.ENOENT
	}
	if _, err := db.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, name = ?, updated_at = ? WHERE id = ?`, np.nodeID, newName, time.Now().Unix(), id); err != nil {
		return syscall.EIO
	}
	d.mgr.notifyChanged(ctx, d.drive)
	return 0
}
