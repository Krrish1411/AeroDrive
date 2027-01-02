//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"os"
	"sync"
)

var (
	vaultHandlesMu sync.Mutex
	vaultHandles   = make(map[*fuseWriteHandle]struct{})
)

func registerVaultHandle(h *fuseWriteHandle) {
	if h == nil || h.drive != "vault" {
		return
	}
	vaultHandlesMu.Lock()
	vaultHandles[h] = struct{}{}
	vaultHandlesMu.Unlock()
}

func unregisterVaultHandle(h *fuseWriteHandle) {
	if h == nil || h.drive != "vault" {
		return
	}
	vaultHandlesMu.Lock()
	delete(vaultHandles, h)
	vaultHandlesMu.Unlock()
}

// SetVaultEpochFn wires the backend Vault epoch counter for FUSE read TOCTOU checks.
func (m *Manager) SetVaultEpochFn(fn func() uint64) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.vaultEpochFn = fn
	m.mu.Unlock()
}

func (m *Manager) vaultEpoch() uint64 {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	fn := m.vaultEpochFn
	m.mu.Unlock()
	ep := m.localEpoch.Load()
	if fn != nil {
		ep += fn()
	}
	return ep
}

// OnVaultLock immediately bumps the local Vault epoch, wipes open write buffers, and evicts cached Vault chunks.
func (m *Manager) OnVaultLock() {
	if m == nil {
		return
	}
	m.vaultMu.Lock()
	m.localEpoch.Add(1)
	if m.cache != nil {
		m.cache.InvalidatePrefix("vault:")
	}
	m.vaultMu.Unlock()
	m.wipeAllVaultHandles()
}

func (m *Manager) wipeAllVaultHandles() {
	vaultHandlesMu.Lock()
	snapshot := make([]*fuseWriteHandle, 0, len(vaultHandles))
	for h := range vaultHandles {
		if h.mgr == m {
			snapshot = append(snapshot, h)
		}
	}
	vaultHandlesMu.Unlock()

	for _, h := range snapshot {
		h.mu.Lock()
		h.invalidated = true
		if len(h.ramBuf) > 0 {
			clear(h.ramBuf)
			h.ramBuf = nil
		}
		if h.tmpFile != nil {
			name := h.tmpFile.Name()
			_ = h.tmpFile.Close()
			h.tmpFile = nil
			if name != "" {
				_ = os.Remove(name)
			}
		}
		if h.tmpPath != "" {
			_ = os.Remove(h.tmpPath)
			h.tmpPath = ""
		}
		h.dirty = false
		h.flushed = true
		h.mu.Unlock()
	}
}
