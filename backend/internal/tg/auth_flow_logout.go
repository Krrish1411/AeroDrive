package tg

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

// Logout cancels active QR polling, invokes best-effort remote auth.logOut (#21), and wipes local session.
func (m *AuthManager) Logout(ctx context.Context) error {
	if rl, ok := m.backend.(interface{ RemoteLogout(context.Context) error }); ok && ctx != nil {
		if err := rl.RemoteLogout(ctx); err != nil {
			log.Printf("aerodrive: best-effort remote Telegram logout skipped: %v", err)
		}
	}
	return m.LogoutLocal()
}

// LogoutLocal clears local auth state and stored session blobs without calling remote auth.logOut.
func (m *AuthManager) LogoutLocal() error {
	m.bumpAuthGen()
	PurgeRefCaches()
	m.mu.Lock()
	qr := m.qrMgr
	m.status, m.phone, m.phoneCodeHash, m.hint, m.user = AuthStateIdle, "", "", "", nil
	m.hasSession = false
	m.mu.Unlock()
	if qr != nil {
		qr.Cancel()
	}
	m.storeMu.Lock()
	defer m.storeMu.Unlock()
	payload, err := m.store.Unseal()
	if err != nil {
		if errors.Is(err, secrets.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("tg.auth.logout: unseal: %w", err)
	}
	payload.AuthVerified, payload.UserSessionBlob, payload.BotSessions = false, nil, nil
	if err := m.store.Seal(payload); err != nil {
		return fmt.Errorf("tg.auth.logout: seal: %w", err)
	}
	return nil
}

func (m *AuthManager) resetInMemoryAuth() {
	m.bumpAuthGen()
	PurgeRefCaches()
	m.mu.Lock()
	qr := m.qrMgr
	m.status, m.phone, m.phoneCodeHash, m.hint, m.user = AuthStateIdle, "", "", "", nil
	m.hasSession = false
	m.mu.Unlock()
	if qr != nil {
		qr.Cancel()
	}
}
