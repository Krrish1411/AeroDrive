package api

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/krrish1411/aerodrive/backend/internal/secrets"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

func isLocalAuthValidationError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, tg.ErrInvalidAPICredentials) ||
		errors.Is(err, secrets.ErrNotFound) ||
		errors.Is(err, tg.ErrAuthStateInvalid) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "empty phone number") ||
		strings.Contains(msg, "auth backend not configured")
}

func writeAuthError(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	msg := tg.RedactBotTokens(err.Error())
	lower := strings.ToLower(msg)
	switch {
	case errors.Is(err, tg.ErrInvalidAPICredentials), errors.Is(err, secrets.ErrNotFound):
		writeError(w, http.StatusBadRequest, "ERR_INVALID_API_CREDENTIALS", "Please configure your Telegram API ID and API Hash first.")
	case errors.Is(err, tg.ErrAuthStateInvalid):
		writeError(w, http.StatusConflict, "ERR_AUTH_STATE_INVALID", msg)
	case strings.Contains(lower, "rate limit active") || strings.Contains(lower, "flood_wait"):
		writeError(w, http.StatusTooManyRequests, "FLOOD_WAIT", cleanAuthErrorMsg(msg))
	case strings.Contains(lower, "invalid otp code") || strings.Contains(lower, "otp code expired") ||
		strings.Contains(lower, "incorrect 2fa") || strings.Contains(lower, "invalid phone number") ||
		strings.Contains(lower, "no telegram account") || strings.Contains(lower, "restricted or banned") ||
		strings.Contains(lower, "invalid telegram api id") || strings.Contains(lower, "reset the login session"):
		writeError(w, http.StatusBadRequest, "AUTH_ERROR", cleanAuthErrorMsg(msg))
	case strings.Contains(lower, "empty phone number"):
		writeError(w, http.StatusBadRequest, "AUTH_ERROR", "Please enter a valid phone number.")
	default:
		log.Printf("aerodrive: auth error: %s", msg)
		writeError(w, http.StatusBadGateway, "AUTH_ERROR", "Telegram authentication failed. Check your connection and retry.")
	}
}

func cleanAuthErrorMsg(msg string) string {
	for _, prefix := range []string{"tg.auth.startPhone: sendCode: ", "tg.auth.submitOTP: signIn: ", "tg.auth.submit2FA: checkPassword: ", "tg.qr.start: export token: "} {
		msg = strings.TrimPrefix(msg, prefix)
	}
	return msg
}
