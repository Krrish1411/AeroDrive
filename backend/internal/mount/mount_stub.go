//go:build android || (linux && !amd64 && !arm64)

package mount

import (
	"errors"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

var ErrUnsupportedPlatform = errors.New("ERR_MOUNT_UNSUPPORTED_PLATFORM")

// Manager is a no-op stub on Android (native mount is Desktop-only).
type Manager struct{}

func NewManager(
	_ *vfs.NormalDB,
	_ *vfs.VaultDB,
	_ *crypto.VaultKeyHolder,
	_ *Adapter,
	_ *IdleFreeingLRUCache,
) *Manager {
	return &Manager{}
}

func (m *Manager) Status() Status {
	return Status{
		Available: false,
		Mounted:   false,
		Reason:    "unsupported_platform",
	}
}

// SetBlobFetcher is a no-op on Android (native mount is Desktop-only).
func (m *Manager) SetBlobFetcher(_ engine.BlobRangeFetcher) {}

// SetWriteHooks is a no-op on Android (native mount is Desktop-only).
func (m *Manager) SetWriteHooks(_ WriteHooks) {}

// SetVaultEpochFn is a no-op on platforms without native FUSE mount.
func (m *Manager) SetVaultEpochFn(_ func() uint64) {}

// SetSyncFoldersProvider is a no-op on platforms without native FUSE mount.
func (m *Manager) SetSyncFoldersProvider(_ func() []string) {}

// SetCacheLimitMB is a no-op on platforms without native FUSE mount.
func (m *Manager) SetCacheLimitMB(_ int) {}

func (m *Manager) Mount(_ string) error { return ErrUnsupportedPlatform }
func (m *Manager) Unmount() error       { return nil }

// OnVaultLock is a no-op on platforms without native FUSE mount.
func (m *Manager) OnVaultLock() {}
