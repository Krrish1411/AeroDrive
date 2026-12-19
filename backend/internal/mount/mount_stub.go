//go:build android

package mount

import "errors"

var ErrUnsupportedPlatform = errors.New("ERR_MOUNT_UNSUPPORTED_PLATFORM")

// Manager is a no-op stub on Android (native mount is Desktop-only).
type Manager struct{}

func NewManager() *Manager { return &Manager{} }

func (m *Manager) Status() Status {
	return Status{
		Available: false,
		Mounted:   false,
		Reason:    "unsupported_platform",
	}
}

func (m *Manager) Mount(_ string) error { return ErrUnsupportedPlatform }
func (m *Manager) Unmount() error       { return nil }
