//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// Manager controls the Linux Pure-Go FUSE mount via hanwen/go-fuse/v2 (CGO_ENABLED=0).
type Manager struct {
	mu              sync.Mutex
	vaultMu         sync.RWMutex
	mounting        bool
	server          *fuse.Server
	mountPoint      string
	createdMountDir bool
	normalDB    *vfs.NormalDB
	vaultDB     *vfs.VaultDB
	vaultHolder *crypto.VaultKeyHolder
	adapter     *Adapter
	cache       *IdleFreeingLRUCache
	blobFetcher         engine.BlobRangeFetcher
	writeHooks          WriteHooks
	vaultEpochFn        func() uint64
	syncFoldersProvider func() []string
	localEpoch          atomic.Uint64
	bgCtx               context.Context
	bgCancel            context.CancelFunc
	bgShuttingDown      bool
	bgWG                sync.WaitGroup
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
	mounted := m.server != nil
	mp := m.mountPoint
	m.mu.Unlock()
	_, devErr := os.Stat("/dev/fuse")
	_, fm3Err := exec.LookPath("fusermount3")
	_, fmErr := exec.LookPath("fusermount")
	reason := ""
	available := true
	if devErr != nil {
		available, reason = false, "dev_fuse_unavailable"
	} else if fm3Err != nil && fmErr != nil {
		available, reason = false, "fusermount_missing"
	}
	return Status{Available: available, Mounted: mounted, MountPoint: mp, Driver: "go-fuse-pure", Reason: reason}
}

func forceLazyUnmount(mp string) error {
	if mp == "" || !isAeroDriveMountInProcMounts(mp) { return nil }
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if bin, err := exec.LookPath("fusermount3"); err == nil { return exec.CommandContext(ctx, bin, "-uz", mp).Run() }
	if bin, err := exec.LookPath("fusermount"); err == nil { return exec.CommandContext(ctx, bin, "-uz", mp).Run() }
	return nil
}

// Mount attaches a pure-Go FUSE root exposing Normal Drive and (when unlocked) Encrypted Vault.
func (m *Manager) Mount(mountPoint string) error {
	mp, err := validateSafeMountPoint(mountPoint)
	if err != nil { return err }
	mountPoint = mp
	if err := m.checkMountSyncOverlap(mountPoint); err != nil { return err }
	m.mu.Lock()
	if m.server != nil || m.mounting { m.mu.Unlock(); return nil }
	m.mounting = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.mounting = false
		m.mu.Unlock()
	}()
	needPreUnmount := isPathMountedInProcMounts(mountPoint)
	if !needPreUnmount {
		if _, statErr := os.Stat(mountPoint); statErr != nil && !os.IsNotExist(statErr) { needPreUnmount = true }
	}
	if needPreUnmount { _ = forceLazyUnmount(mountPoint) }
	createdDir := false
	if _, statErr := os.Stat(mountPoint); os.IsNotExist(statErr) { createdDir = true }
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
	m.mu.Lock()
	if m.cache != nil {
		m.cache.Restart()
	}
	m.resetBGCtx()
	m.server = srv
	m.mountPoint = mountPoint
	m.createdMountDir = createdDir
	m.mu.Unlock()
	return nil
}

// Unmount cleanly detaches the FUSE mount (falling back to lazy unmount on timeout/EBUSY).
func (m *Manager) Unmount() error {
	m.cancelBGCtx()
	m.mu.Lock()
	srv, mp, createdDir, cache := m.server, m.mountPoint, m.createdMountDir, m.cache
	m.mu.Unlock()
	bgDone := make(chan struct{})
	go func() { m.bgWG.Wait(); close(bgDone) }()
	select {
	case <-bgDone:
	case <-time.After(700 * time.Millisecond):
	}
	if srv == nil {
		if cache != nil {
			cache.Close()
		}
		m.mu.Lock()
		m.server, m.mountPoint, m.createdMountDir = nil, "", false
		m.mu.Unlock()
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- srv.Unmount() }()
	var unmountErr error
	select {
	case err := <-done:
		unmountErr = err
		if err != nil {
			unmountErr = forceLazyUnmount(mp)
		}
	case <-time.After(700 * time.Millisecond):
		unmountErr = forceLazyUnmount(mp)
	}
	stillMounted := mp != "" && isAeroDriveMountInProcMounts(mp)
	if !stillMounted {
		if cache != nil {
			cache.Close()
		}
		m.mu.Lock()
		m.server, m.mountPoint, m.createdMountDir = nil, "", false
		m.mu.Unlock()
		if mp != "" && createdDir {
			_ = os.Remove(mp)
		}
	} else {
		m.resetBGCtx()
	}
	return unmountErr
}

func (m *Manager) isVaultUnlocked() bool {
	return m.vaultHolder != nil && m.vaultHolder.IsUnlocked()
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
	if err := rows.Err(); err != nil {
		return nil, syscall.EIO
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
		// Deterministic dedupe/sanitize fallback matching Readdir exactly.
		rows, qErr := db.QueryContext(ctx, `SELECT id, name, node_type, size_bytes, COALESCE(updated_at, 0) FROM nodes WHERE parent_id = ? AND is_trashed = 0 ORDER BY name ASC`, d.nodeID)
		if qErr != nil {
			return nil, syscall.ENOENT
		}
		defer func() { _ = rows.Close() }()
		seen := make(map[string]int)
		found := false
		for rows.Next() {
			var cid, cname, ctype string
			var csize, cupd int64
			if rows.Scan(&cid, &cname, &ctype, &csize, &cupd) == nil {
				if dedupeFuseEntryName(sanitizeFuseEntryName(cname), seen) == name {
					id, nodeType, size, updatedAt, found = cid, ctype, csize, cupd, true
					break
				}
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
