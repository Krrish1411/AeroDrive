//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"database/sql"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// Manager controls the Linux Pure-Go FUSE mount via hanwen/go-fuse/v2 (CGO_ENABLED=0).
type Manager struct {
	mu          sync.Mutex
	server      *fuse.Server
	mountPoint  string
	normalDB    *vfs.NormalDB
	vaultDB     *vfs.VaultDB
	vaultHolder *crypto.VaultKeyHolder
	adapter     *Adapter
	cache       *IdleFreeingLRUCache
	blobFetcher engine.BlobRangeFetcher
	writeHooks  WriteHooks
}
// SetBlobFetcher attaches the live or mock Telegram blob range fetcher for FUSE reads.
func (m *Manager) SetBlobFetcher(fetcher engine.BlobRangeFetcher) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.blobFetcher = fetcher
}

func (m *Manager) getBlobFetcher() engine.BlobRangeFetcher {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.blobFetcher
}

// NewManager creates a Linux FUSE mount manager wired to the Dual VFS stores.
func NewManager(
	normalDB *vfs.NormalDB,
	vaultDB *vfs.VaultDB,
	vaultHolder *crypto.VaultKeyHolder,
	adapter *Adapter,
	cache *IdleFreeingLRUCache,
) *Manager {
	if adapter == nil {
		adapter = NewAdapter(DefaultCapMB, true, nil)
	}
	return &Manager{
		normalDB:    normalDB,
		vaultDB:     vaultDB,
		vaultHolder: vaultHolder,
		adapter:     adapter,
		cache:       cache,
	}
}

// Status reports current mount availability and state on Linux.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, err := os.Stat("/dev/fuse")
	reason := ""
	if err != nil {
		reason = "dev_fuse_unavailable"
	}
	return Status{
		Available:  err == nil,
		Mounted:    m.server != nil,
		MountPoint: m.mountPoint,
		Driver:     "go-fuse-pure",
		Reason:     reason,
	}
}

// Mount attaches a pure-Go FUSE root exposing Normal Drive and (when unlocked) Encrypted Vault.
func (m *Manager) Mount(mountPoint string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.server != nil {
		return nil
	}
	if mountPoint == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("mount.linux: home dir: %w", err)
		}
		mountPoint = filepath.Join(home, "AeroDrive")
	}
	if err := os.MkdirAll(mountPoint, 0o700); err != nil {
		return fmt.Errorf("mount.linux: mkdir: %w", err)
	}

	root := &fuseRootNode{mgr: m}
	opts := &fs.Options{
		UID: currentUID,
		GID: currentGID,
		MountOptions: fuse.MountOptions{Name: "aerodrive", FsName: "aerodrive"},
	}
	srv, err := fs.Mount(mountPoint, root, opts)
	if err != nil {
		return fmt.Errorf("mount.linux: fuse mount: %w", err)
	}
	if m.cache != nil {
		m.cache.Restart()
	}
	m.server = srv
	m.mountPoint = mountPoint
	return nil
}

// Unmount cleanly detaches the FUSE mount and releases cached RAM chunks.
func (m *Manager) Unmount() error {
	m.mu.Lock()
	srv := m.server
	m.server = nil
	m.mountPoint = ""
	cache := m.cache
	m.mu.Unlock()
	if cache != nil {
		cache.Close()
	}
	if srv == nil {
		return nil
	}
	return srv.Unmount()
}

func (m *Manager) isVaultUnlocked() bool {
	return m.vaultHolder != nil && m.vaultHolder.IsUnlocked()
}

func (m *Manager) driveDB(drive string) *sql.DB {
	if drive == "vault" {
		if m.vaultDB == nil || !m.isVaultUnlocked() {
			return nil
		}
		db, err := m.vaultDB.DB()
		if err != nil {
			return nil
		}
		return db
	}
	if m.normalDB == nil {
		return nil
	}
	return m.normalDB.DB()
}

func stableIno(drive, id string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(drive + ":" + id))
	v := h.Sum64()
	if v == 0 {
		return 1
	}
	return v
}

type fuseRootNode struct {
	fs.Inode
	mgr *Manager
}

var _ = (fs.NodeGetattrer)((*fuseRootNode)(nil))
var _ = (fs.NodeReaddirer)((*fuseRootNode)(nil))
var _ = (fs.NodeLookuper)((*fuseRootNode)(nil))

func (r *fuseRootNode) Getattr(_ context.Context, _ fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	applyDirAttr(&out.Attr)
	return 0
}

func (r *fuseRootNode) Readdir(_ context.Context) (fs.DirStream, syscall.Errno) {
	entries := r.mgr.adapter.RootEntries(r.mgr.isVaultUnlocked())
	list := make([]fuse.DirEntry, 0, len(entries))
	for _, name := range entries {
		list = append(list, fuse.DirEntry{
			Name: name,
			Mode: syscall.S_IFDIR,
			Ino:  stableIno("root", name),
		})
	}
	return fs.NewListDirStream(list), 0
}

func (r *fuseRootNode) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	switch name {
	case NormalMountDir:
		child := &fuseDirNode{mgr: r.mgr, drive: "normal", nodeID: vfs.NormalRootID}
		applyDirAttr(&out.Attr)
		return r.NewInode(ctx, child, fs.StableAttr{Mode: syscall.S_IFDIR, Ino: stableIno("normal", vfs.NormalRootID)}), 0
	case VaultMountDir:
		if !r.mgr.isVaultUnlocked() {
			return nil, syscall.ENOENT
		}
		child := &fuseDirNode{mgr: r.mgr, drive: "vault", nodeID: vfs.VaultRootID}
		applyDirAttr(&out.Attr)
		return r.NewInode(ctx, child, fs.StableAttr{Mode: syscall.S_IFDIR, Ino: stableIno("vault", vfs.VaultRootID)}), 0
	default:
		return nil, syscall.ENOENT
	}
}

type fuseDirNode struct {
	fs.Inode
	mgr    *Manager
	drive  string
	nodeID string
}

var _ = (fs.NodeGetattrer)((*fuseDirNode)(nil))
var _ = (fs.NodeReaddirer)((*fuseDirNode)(nil))
var _ = (fs.NodeLookuper)((*fuseDirNode)(nil))

func (d *fuseDirNode) Getattr(_ context.Context, _ fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	applyDirAttr(&out.Attr)
	return 0
}

func (d *fuseDirNode) Readdir(ctx context.Context) (fs.DirStream, syscall.Errno) {
	db := d.mgr.driveDB(d.drive)
	if db == nil {
		return fs.NewListDirStream(nil), 0
	}
	rows, err := db.QueryContext(ctx, `SELECT id, name, node_type FROM nodes WHERE parent_id = ? AND is_trashed = 0 ORDER BY name ASC`, d.nodeID)
	if err != nil {
		return nil, syscall.EIO
	}
	defer func() { _ = rows.Close() }()
	var list []fuse.DirEntry
	seen := make(map[string]int)
	for rows.Next() {
		var id, name, nodeType string
		if scanErr := rows.Scan(&id, &name, &nodeType); scanErr != nil {
			continue
		}
		clean := dedupeFuseEntryName(sanitizeFuseEntryName(name), seen)
		mode := uint32(syscall.S_IFREG)
		if nodeType == "folder" || nodeType == "zip_folder" {
			mode = syscall.S_IFDIR
		}
		list = append(list, fuse.DirEntry{Name: clean, Mode: mode, Ino: stableIno(d.drive, id)})
	}
	return fs.NewListDirStream(list), 0
}

func (d *fuseDirNode) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	db := d.mgr.driveDB(d.drive)
	if db == nil {
		return nil, syscall.ENOENT
	}
	var id, nodeType string
	var size, updatedAt int64
	err := db.QueryRowContext(ctx, `SELECT id, node_type, size_bytes, COALESCE(updated_at, 0) FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 LIMIT 1`, d.nodeID, name).Scan(&id, &nodeType, &size, &updatedAt)
	if err != nil {
		// Legacy fallback: match zip_entry rows whose stored name still contains '/'.
		rows, qErr := db.QueryContext(ctx, `SELECT id, name, node_type, size_bytes, COALESCE(updated_at, 0) FROM nodes WHERE parent_id = ? AND is_trashed = 0 ORDER BY name ASC`, d.nodeID)
		if qErr != nil {
			return nil, syscall.ENOENT
		}
		defer func() { _ = rows.Close() }()
		found := false
		for rows.Next() {
			var cid, cname, ctype string
			var csize, cupd int64
			if rows.Scan(&cid, &cname, &ctype, &csize, &cupd) == nil && sanitizeFuseEntryName(cname) == name {
				id, nodeType, size, updatedAt, found = cid, ctype, csize, cupd, true
				break
			}
		}
		if !found {
			return nil, syscall.ENOENT
		}
	}
	ino := stableIno(d.drive, id)
	mt := uint64(0)
	if updatedAt > 0 {
		mt = uint64(updatedAt)
	}
	if nodeType == "folder" || nodeType == "zip_folder" {
		applyDirAttrWithTime(&out.Attr, mt)
		return d.NewInode(ctx, &fuseDirNode{mgr: d.mgr, drive: d.drive, nodeID: id}, fs.StableAttr{Mode: syscall.S_IFDIR, Ino: ino}), 0
	}
	applyFileAttrWithTime(&out.Attr, uint64(size), mt)
	return d.NewInode(ctx, &fuseFileNode{mgr: d.mgr, drive: d.drive, nodeID: id, size: uint64(size), mtime: mt}, fs.StableAttr{Mode: syscall.S_IFREG, Ino: ino}), 0
}
