package tg

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tgerr"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

// ErrSessionExpired indicates Telegram rejected or revoked the stored MTProto auth key.
var ErrSessionExpired = errors.New("SESSION_EXPIRED")

// IsSessionRevokedErr reports whether err is a permanent Telegram 401/revoked session error.
func IsSessionRevokedErr(err error) bool {
	if err == nil {
		return false
	}
	if tgerr.Is(err, "AUTH_KEY_UNREGISTERED") ||
		tgerr.Is(err, "SESSION_REVOKED") ||
		tgerr.Is(err, "AUTH_KEY_INVALID") ||
		tgerr.Is(err, "USER_DEACTIVATED") ||
		tgerr.Is(err, "USER_DEACTIVATED_BAN") {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "AUTH_KEY_UNREGISTERED") ||
		strings.Contains(msg, "SESSION_REVOKED") ||
		strings.Contains(msg, "AUTH_KEY_INVALID")
}

// AeroDriveDeviceConfig returns a stable MTProto DeviceConfig so Telegram recognizes
// the same device across app restarts, updates, and QR DC migrations.
func AeroDriveDeviceConfig() telegram.DeviceConfig {
	return telegram.DeviceConfig{
		DeviceModel:    "AeroDrive " + runtime.GOOS,
		SystemVersion:  runtime.GOOS + "/" + runtime.GOARCH,
		AppVersion:     "0.9.0",
		SystemLangCode: "en",
		LangCode:       "en",
	}
}

// UserClient serializes all MTProto user-session client executions onto one mutex so
// concurrent goroutines never collide on secrets.enc salt/seq_no/auth_key state.
type UserClient struct {
	runMu     sync.Mutex
	store     *secrets.Store
	storeMu   *sync.Mutex
	onExpired func()
}

// NewUserClient creates a serialized MTProto user client wrapper.
func NewUserClient(store *secrets.Store, storeMu *sync.Mutex, onExpired func()) *UserClient {
	if storeMu == nil {
		storeMu = &sync.Mutex{}
	}
	return &UserClient{store: store, storeMu: storeMu, onExpired: onExpired}
}

// Run executes fn with an initialized gotd client strictly serialized under runMu.
func (u *UserClient) Run(ctx context.Context, fn func(runCtx context.Context, client *telegram.Client) error) error {
	u.runMu.Lock()
	defer u.runMu.Unlock()

	if u.store == nil {
		return ErrSessionExpired
	}
	u.storeMu.Lock()
	p, err := u.store.Unseal()
	u.storeMu.Unlock()
	if err != nil || p.APIID <= 0 || p.APIHash == "" || len(p.UserSessionBlob) == 0 {
		return ErrSessionExpired
	}

	client := telegram.NewClient(p.APIID, p.APIHash, telegram.Options{
		SessionStorage: NewEncryptedSessionStorage(u.store, u.storeMu, ""),
		Device:         AeroDriveDeviceConfig(),
	})
	runErr := client.Run(ctx, func(runCtx context.Context) error {
		return fn(runCtx, client)
	})
	if IsSessionRevokedErr(runErr) {
		if u.onExpired != nil {
			u.onExpired()
		}
		return fmt.Errorf("%w: %v", ErrSessionExpired, runErr)
	}
	return runErr
}
