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

// SetWriteHooks is a no-op on Windows until WinFsp write callbacks are mounted.
func (m *Manager) SetWriteHooks(_ WriteHooks) {}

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
		Available:   false,
		Mounted:     false,
		Driver:      "winfsp",
		Reason:      "windows_mount_not_implemented",
		DownloadURL: winFspDownloadURL,
	}
}

// Mount returns an explicit error until native WinFsp filesystem callbacks are implemented (Finding #18).
func (m *Manager) Mount(_ string) error {
	return fmt.Errorf("mount.windows: virtual drive mounting is not yet implemented on Windows")
}

// Unmount clears the active Windows drive mount.
func (m *Manager) Unmount() error {
	m.mountPoint = ""
	if m.cache != nil {
		m.cache.Close()
	}
	return nil
}

// OnVaultLock evicts cached decrypted Vault chunks from RAM.
func (m *Manager) OnVaultLock() {
	if m != nil && m.cache != nil {
		m.cache.InvalidatePrefix("vault:")
	}
}
