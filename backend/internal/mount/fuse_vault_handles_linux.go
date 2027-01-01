//go:build linux && !android && (amd64 || arm64)

package mount

import "sync"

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
		h.dirty = false
		h.flushed = true
		h.mu.Unlock()
	}
}
