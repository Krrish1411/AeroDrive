//go:build windows && !desktop_mount

package mount

import (
	"fmt"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// Manager is a stub on Windows until native WinFsp filesystem callbacks are implemented.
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

// SetVaultEpochFn is a no-op on Windows until WinFsp data callbacks are mounted.
func (m *Manager) SetVaultEpochFn(_ func() uint64) {}

// SetSyncFoldersProvider is a no-op on Windows until WinFsp data callbacks are mounted.
func (m *Manager) SetSyncFoldersProvider(_ func() []string) {}

// SetCacheLimitMB updates the idle-freeing LRU cache budget on Windows.
func (m *Manager) SetCacheLimitMB(mb int) {
	if m.cache != nil {
		m.cache.SetMaxMB(mb)
	}
}

// Status reports that native Windows WinFsp mounting is not yet implemented.
func (m *Manager) Status() Status {
	return Status{
		Available: false,
		Mounted:   false,
		Driver:    "winfsp",
		Reason:    "windows_mount_not_implemented",
	}
}

// Mount returns an explicit error until native WinFsp filesystem callbacks are implemented (Finding #18).
func (m *Manager) Mount(_ string) error {
	return fmt.Errorf("%w: virtual drive mounting is not yet implemented on Windows", ErrUnsupportedPlatform)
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
