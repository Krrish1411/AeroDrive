package tg

import (
	"context"
	"log"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// isPermanentSessionRevoked returns true only for definitive primary-DC revocation errors
// (excluding transient AUTH_KEY_DUPLICATED which can occur during reconnect/network switch).
func isPermanentSessionRevoked(err error) bool {
	if err == nil {
		return false
	}
	return tgerr.Is(err, "AUTH_KEY_UNREGISTERED") ||
		tgerr.Is(err, "SESSION_REVOKED") ||
		tgerr.Is(err, "AUTH_KEY_INVALID") ||
		tgerr.Is(err, "USER_DEACTIVATED") ||
		tgerr.Is(err, "USER_DEACTIVATED_BAN")
}

const healthyVerifyDedupWindow = 10 * time.Second

// handlePotentialRevocation resets the client, waits briefly for stale sockets to close,
// and probes UsersGetUsers(InputUserSelf) on the primary DC before declaring the session dead.
// Returns true only when the primary DC definitively confirms the session is revoked.
func (u *UserClient) handlePotentialRevocation(triggerErr error) bool {
	if !u.revoking.CompareAndSwap(false, true) {
		return false
	}
	defer u.revoking.Store(false)
	u.verifyMu.Lock()
	defer u.verifyMu.Unlock()

	if !u.lastVerifiedHealthyAt.IsZero() && time.Since(u.lastVerifiedHealthyAt) < healthyVerifyDedupWindow {
		log.Printf("aerodrive: tg session recently verified healthy — skipping duplicate probe for (%v)", triggerErr)
		return false
	}

	log.Printf("aerodrive: tg session error observed (%v) — verifying on primary DC before expiring", triggerErr)
	u.Reset()

	// Wait briefly so any half-open TCP socket on Telegram's edge drops (prevents AUTH_KEY_DUPLICATED cascade).
	delays := []time.Duration{1500 * time.Millisecond, 3 * time.Second}
	for i, d := range delays {
		time.Sleep(d)
		probeCtx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		client, err := u.ensureConnected(probeCtx)
		if err == nil && client != nil {
			_, err = client.API().UsersGetUsers(probeCtx, []tg.InputUserClass{&tg.InputUserSelf{}})
		}
		cancel()
		if err == nil {
			u.lastVerifiedHealthyAt = time.Now()
			log.Printf("aerodrive: tg session verified healthy on primary DC (attempt %d) — ignoring transient error", i+1)
			return false
		}
		if isPermanentSessionRevoked(err) {
			log.Printf("aerodrive: tg session confirmed permanently revoked on primary DC: %v", err)
			u.Reset()
			return true
		}
		// Transient network error or AUTH_KEY_DUPLICATED — retry once more before giving up.
		log.Printf("aerodrive: tg session probe attempt %d inconclusive (%v)", i+1, err)
		u.Reset()
	}
	// Inconclusive / transient errors must NEVER wipe the user's stored session.
	return false
}
