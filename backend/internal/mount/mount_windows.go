//go:build windows

package mount

import (
	"fmt"
	"syscall"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const winFspDownloadURL = "https://winfsp.dev"

// Manager probes WinFsp dynamically on Windows without requiring CGO.
type Manager struct {
	mountPoint string
	cache      *IdleFreeingLRUCache
}

// NewManager creates a Windows WinFsp mount manager.
func NewManager(
	_ *vfs.NormalDB,
	_ *vfs.VaultDB,
	_ *crypto.VaultKeyHolder,
	_ *Adapter,
	cache *IdleFreeingLRUCache,
) *Manager {
	return &Manager{cache: cache}
}

// SetBlobFetcher is a no-op on Windows until WinFsp data callbacks are mounted.
func (m *Manager) SetBlobFetcher(_ engine.BlobRangeFetcher) {}

// Status reports whether winfsp-x64.dll is installed on the host.
func (m *Manager) Status() Status {
	dll := syscall.NewLazyDLL("winfsp-x64.dll")
	if err := dll.Load(); err != nil {
		return Status{
			Available:   false,
			Mounted:     false,
			Driver:      "winfsp",
			Reason:      "winfsp_missing",
			DownloadURL: winFspDownloadURL,
		}
	}
	return Status{
		Available:  true,
		Mounted:    m.mountPoint != "",
		MountPoint: m.mountPoint,
		Driver:     "winfsp",
	}
}

// Mount checks WinFsp availability and prepares the configured drive letter.
func (m *Manager) Mount(mountPoint string) error {
	st := m.Status()
	if !st.Available {
		return fmt.Errorf("mount.windows: WinFsp not installed (%s)", winFspDownloadURL)
	}
	if mountPoint == "" {
		mountPoint = "T:\\"
	}
	m.mountPoint = mountPoint
	return nil
}

// Unmount clears the active Windows drive mount.
func (m *Manager) Unmount() error {
	m.mountPoint = ""
	if m.cache != nil {
		m.cache.Close()
	}
	return nil
}
