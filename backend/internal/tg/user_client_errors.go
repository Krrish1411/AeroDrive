package tg

import (
	"errors"
	"io"
	"runtime"
	"strings"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tgerr"
	"github.com/krrish1411/aerodrive/backend/internal/config"
)

// ErrSessionExpired indicates Telegram rejected or revoked the stored MTProto auth key.
var ErrSessionExpired = errors.New("SESSION_EXPIRED")

// IsSessionRevokedErr reports whether err is a permanent Telegram 401/revoked session error.
func IsSessionRevokedErr(err error) bool {
	if err == nil {
		return false
	}
	if tgerr.Is(err, "AUTH_KEY_UNREGISTERED") ||
		tgerr.Is(err, "AUTH_KEY_DUPLICATED") ||
		tgerr.Is(err, "SESSION_REVOKED") ||
		tgerr.Is(err, "AUTH_KEY_INVALID") ||
		tgerr.Is(err, "USER_DEACTIVATED") ||
		tgerr.Is(err, "USER_DEACTIVATED_BAN") {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "AUTH_KEY_UNREGISTERED") ||
		strings.Contains(msg, "AUTH_KEY_DUPLICATED") ||
		strings.Contains(msg, "SESSION_REVOKED") ||
		strings.Contains(msg, "AUTH_KEY_INVALID")
}

func isBrokenConnErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection closed") || strings.Contains(msg, "use of closed network connection")
}

// AeroDriveDeviceConfig returns a stable MTProto DeviceConfig so Telegram recognizes
// the same device across app restarts, updates, and QR DC migrations.
func AeroDriveDeviceConfig() telegram.DeviceConfig {
	return telegram.DeviceConfig{
		DeviceModel:    "AeroDrive " + runtime.GOOS,
		SystemVersion:  runtime.GOOS + "/" + runtime.GOARCH,
		AppVersion:     config.AppVersion,
		SystemLangCode: "en",
		LangCode:       "en",
	}
}
