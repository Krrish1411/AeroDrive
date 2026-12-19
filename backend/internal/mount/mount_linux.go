//go:build linux && !android

package mount

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

// Manager controls the Linux Pure-Go FUSE mount via hanwen/go-fuse/v2 (CGO_ENABLED=0).
type Manager struct {
	mu         sync.Mutex
	server     *fuse.Server
	mountPoint string
}

// NewManager creates a Linux FUSE mount manager.
func NewManager() *Manager {
	return &Manager{}
}

// Status reports current mount availability and state on Linux.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, err := os.Stat("/dev/fuse")
	return Status{
		Available:  err == nil,
		Mounted:    m.server != nil,
		MountPoint: m.mountPoint,
		Driver:     "go-fuse-pure",
		Reason: func() string {
			if err != nil {
				return "dev_fuse_unavailable"
			}
			return ""
		}(),
	}
}

// Mount attaches a pure-Go FUSE root at mountPoint (defaults to ~/AeroDrive).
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

	root := &fs.Inode{}
	opts := &fs.Options{
		MountOptions: fuse.MountOptions{
			Name:   "aerodrive",
			FsName: "aerodrive",
		},
	}
	srv, err := fs.Mount(mountPoint, root, opts)
	if err != nil {
		return fmt.Errorf("mount.linux: fuse mount: %w", err)
	}
	m.server = srv
	m.mountPoint = mountPoint
	return nil
}

// Unmount cleanly detaches the FUSE mount.
func (m *Manager) Unmount() error {
	m.mu.Lock()
	srv := m.server
	m.server = nil
	m.mountPoint = ""
	m.mu.Unlock()
	if srv == nil {
		return nil
	}
	return srv.Unmount()
}
