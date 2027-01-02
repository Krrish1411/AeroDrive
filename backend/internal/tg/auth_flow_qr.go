package tg

import (
	"crypto/subtle"
	"strings"
)

// CredentialsDiffer compares apiID and full apiHash against the stored encrypted credentials.
func (m *AuthManager) CredentialsDiffer(apiID int, apiHash string) bool {
	if m == nil || m.store == nil {
		return false
	}
	m.storeMu.Lock()
	payload, err := m.store.Unseal()
	m.storeMu.Unlock()
	if err != nil || payload.APIID <= 0 || payload.APIHash == "" {
		return false
	}
	if payload.APIID != apiID {
		return true
	}
	a := strings.TrimSpace(payload.APIHash)
	b := strings.TrimSpace(apiHash)
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) != 1
}

// CompleteQRAuth marks an active QR login session as verified and authenticated.
func (m *AuthManager) CompleteQRAuth() {
	m.CompleteQRAuthWithGen(m.AuthGen())
}

// CompleteQRAuthWithGen marks an active QR login session authenticated if authGen still matches gen.
func (m *AuthManager) CompleteQRAuthWithGen(gen uint64) bool {
	m.mu.Lock()
	if m.AuthGen() != gen {
		m.mu.Unlock()
		return false
	}
	m.hint = ""
	m.phoneCodeHash = ""
	m.status = AuthStateAuthenticated
	m.mu.Unlock()
	m.setAuthVerified(true)
	return true
}

// RequireQR2FA transitions an active QR login flow to awaiting_2fa so Submit2FA can complete it.
func (m *AuthManager) RequireQR2FA(hint string) {
	m.RequireQR2FAWithGen(hint, m.AuthGen())
}

// RequireQR2FAWithGen transitions to awaiting_2fa if authGen still matches gen.
func (m *AuthManager) RequireQR2FAWithGen(hint string, gen uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.AuthGen() != gen {
		return false
	}
	m.status = AuthStateAwaiting2FA
	m.hint = hint
	return true
}
