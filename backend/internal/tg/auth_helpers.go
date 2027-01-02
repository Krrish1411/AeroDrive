package tg

import (
	"fmt"
	"strings"

	"github.com/gotd/td/tgerr"
)

func maskAPIHash(hash string) string {
	h := strings.TrimSpace(hash)
	if len(h) <= 4 {
		return "••••"
	}
	return "••••••••" + h[len(h)-4:]
}

func maskPhone(phone string) string {
	if len(phone) <= 4 {
		return "****"
	}
	return strings.Repeat("*", len(phone)-4) + phone[len(phone)-4:]
}

func normalizePhone(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	for i, r := range trimmed {
		if r == '+' && i == 0 {
			b.WriteRune(r)
		} else if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isAuthRestartError(err error) bool {
	return tgerr.Is(err, "AUTH_RESTART") ||
		tgerr.Is(err, "AUTH_KEY_UNREGISTERED") ||
		tgerr.Is(err, "AUTH_KEY_DUPLICATED") ||
		tgerr.Is(err, "AUTH_KEY_INVALID") ||
		tgerr.Is(err, "SESSION_REVOKED") ||
		tgerr.Is(err, "SESSION_EXPIRED")
}

func friendlyMTProtoAuthError(op string, err error) error {
	switch {
	case isAuthRestartError(err):
		return fmt.Errorf("Telegram reset the login session (AUTH_RESTART). Please try again.")
	case tgerr.Is(err, "PHONE_NUMBER_INVALID"):
		return fmt.Errorf("Invalid phone number. Include country code (e.g. +91...).")
	case tgerr.Is(err, "PHONE_NUMBER_BANNED"):
		return fmt.Errorf("This Telegram phone number is restricted or banned.")
	case tgerr.Is(err, "PHONE_NUMBER_UNOCCUPIED"):
		return fmt.Errorf("No Telegram account exists for this phone number.")
	case tgerr.Is(err, "PHONE_CODE_INVALID"):
		return fmt.Errorf("Invalid OTP code. Please check Telegram and try again.")
	case tgerr.Is(err, "PHONE_CODE_EXPIRED"):
		return fmt.Errorf("OTP code expired. Please request a new code.")
	case tgerr.Is(err, "PASSWORD_HASH_INVALID"):
		return fmt.Errorf("Incorrect 2FA cloud password. Please try again.")
	case tgerr.Is(err, "API_ID_INVALID"):
		return fmt.Errorf("Invalid Telegram API ID or API Hash.")
	default:
		if flood, ok := tgerr.AsFloodWait(err); ok {
			return fmt.Errorf("Telegram rate limit active. Please wait %d seconds and retry.", int(flood.Seconds())+1)
		}
		return fmt.Errorf("tg.gotd.%s: %w", op, err)
	}
}

func (m *AuthManager) loadStatusCache() {
	m.storeMu.Lock()
	payload, err := m.store.Unseal()
	m.storeMu.Unlock()
	hasCreds := err == nil && payload.APIID > 0 && payload.APIHash != ""
	hasSession := err == nil && payload.AuthVerified && len(payload.UserSessionBlob) > 0
	m.updateStatusCache(hasCreds, payload.APIID, payload.APIHash, hasSession)
}

func (m *AuthManager) updateStatusCache(hasCreds bool, apiID int, apiHash string, hasSession bool) {
	m.mu.Lock()
	m.cacheReady = true
	m.hasCreds = hasCreds
	if hasCreds {
		m.apiID = apiID
		m.apiHashHint = maskAPIHash(apiHash)
	} else {
		m.apiID = 0
		m.apiHashHint = ""
	}
	m.hasSession = hasSession
	m.mu.Unlock()
}

func (m *AuthManager) setAuthVerified(verified bool) {
	m.storeMu.Lock()
	payload, err := m.store.Unseal()
	if err != nil {
		m.storeMu.Unlock()
		return
	}
	payload.AuthVerified = verified
	sealErr := m.store.Seal(payload)
	m.storeMu.Unlock()
	if sealErr == nil {
		hasCreds := payload.APIID > 0 && payload.APIHash != ""
		m.updateStatusCache(hasCreds, payload.APIID, payload.APIHash, verified && len(payload.UserSessionBlob) > 0)
	}
}
