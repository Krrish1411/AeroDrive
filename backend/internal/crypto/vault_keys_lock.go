package crypto

import "time"

// SetOnBeforeLock registers a callback invoked before the Master Key is zeroed on lock.
// The callback runs without holding h.mu so it may safely call CopyKey() to persist Vault state.
func (h *VaultKeyHolder) SetOnBeforeLock(fn func(reason string)) {
	h.mu.Lock()
	h.onBeforeLock = fn
	h.mu.Unlock()
}

// IsUnlocked reports whether a Master Key is currently held in RAM.
func (h *VaultKeyHolder) IsUnlocked() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.mk) == VaultKeySize
}

func skipBeforeLock(reason string) bool {
	switch reason {
	case "setup_error", "logout", "session_expired", "manual_flushed", "force_discard":
		return true
	default:
		return false
	}
}

// Lock runs any pre-lock hook while the Master Key is still valid, zeroes the Master Key bytes
// in RAM, stops the timer, and fires onLock.
func (h *VaultKeyHolder) Lock(reason string) {
	// Serialize concurrent Lock() calls so an in-flight onBeforeLock persist finishes before mk is zeroed.
	if reason != "logout" && reason != "session_expired" {
		h.lockOpMu.Lock()
		defer h.lockOpMu.Unlock()
	}
	h.mu.Lock()
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	gen := h.gen
	wasUnlocked := len(h.mk) > 0
	beforeCb := h.onBeforeLock
	h.mu.Unlock()

	// Run pre-lock flush while Master Key is still valid (skip when already flushed or discarding).
	if wasUnlocked && beforeCb != nil && !skipBeforeLock(reason) {
		beforeCb(reason)
	}

	h.mu.Lock()
	// Abort if a concurrent Unlock() installed a fresh key while onBeforeLock was running.
	if h.gen != gen {
		h.mu.Unlock()
		return
	}
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	stillUnlocked := len(h.mk) > 0
	if h.mk != nil {
		clear(h.mk)
		h.mk = nil
	}
	cb := h.onLock
	h.mu.Unlock()

	if (wasUnlocked || stillUnlocked) && cb != nil {
		cb(reason)
	}
}

func (h *VaultKeyHolder) resetTimerLocked() {
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	if h.autoLock > 0 {
		h.timer = time.AfterFunc(h.autoLock, func() {
			h.Lock("timeout")
		})
	}
}
