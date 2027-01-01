package tg

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

// GotdAuthBackend implements PhoneAuthBackend using live gotd/td MTProto RPCs
// backed by OS-encrypted session storage.
type GotdAuthBackend struct {
	store      *secrets.Store
	storeMu    *sync.Mutex
	userClient *UserClient

	mu      sync.Mutex
	apiID   int
	apiHash string
}

// SetUserClient attaches the shared serialized MTProto UserClient for safe remote logout.
func (b *GotdAuthBackend) SetUserClient(uc *UserClient) { b.userClient = uc }

// NewGotdAuthBackend constructs a live MTProto auth backend.
func NewGotdAuthBackend(store *secrets.Store, storeMu *sync.Mutex) *GotdAuthBackend {
	if storeMu == nil {
		storeMu = &sync.Mutex{}
	}
	return &GotdAuthBackend{store: store, storeMu: storeMu}
}

func (b *GotdAuthBackend) newClient(apiID int, apiHash string) *telegram.Client {
	storage := NewEncryptedSessionStorage(b.store, b.storeMu, "")
	return telegram.NewClient(apiID, apiHash, telegram.Options{
		SessionStorage: storage,
		Device: telegram.DeviceConfig{
			DeviceModel: "AeroDrive",
			AppVersion:  config.AppVersion,
		},
	})
}

func (b *GotdAuthBackend) creds() (int, string, error) {
	if b.store != nil {
		b.storeMu.Lock()
		p, err := b.store.Unseal()
		b.storeMu.Unlock()
		if err == nil && p.APIID > 0 && p.APIHash != "" {
			b.mu.Lock()
			b.apiID = p.APIID
			b.apiHash = p.APIHash
			b.mu.Unlock()
			return p.APIID, p.APIHash, nil
		}
		return 0, "", ErrInvalidAPICredentials
	}
	b.mu.Lock()
	apiID, apiHash := b.apiID, b.apiHash
	b.mu.Unlock()
	if apiID > 0 && apiHash != "" {
		return apiID, apiHash, nil
	}
	return 0, "", ErrInvalidAPICredentials
}

func (b *GotdAuthBackend) clearUnverifiedSession() {
	if b.store == nil {
		return
	}
	b.storeMu.Lock()
	defer b.storeMu.Unlock()
	p, err := b.store.Unseal()
	if err != nil || p.AuthVerified {
		return
	}
	p.UserSessionBlob = nil
	_ = b.store.Seal(p)
}

// SendCode invokes MTProto auth.sendCode for the given phone number.
func (b *GotdAuthBackend) SendCode(ctx context.Context, apiID int, apiHash, phone string) (string, error) {
	if apiID <= 0 || apiHash == "" {
		return "", ErrInvalidAPICredentials
	}
	b.mu.Lock()
	b.apiID = apiID
	b.apiHash = apiHash
	b.mu.Unlock()

	// Clear any unverified stale session left over from a prior 406/aborted login
	// before starting a fresh SendCode/SignIn handshake.
	b.clearUnverifiedSession()

	hash, err := b.sendCodeOnce(ctx, apiID, apiHash, phone)
	if err != nil && isAuthRestartError(err) {
		b.clearUnverifiedSession()
		hash, err = b.sendCodeOnce(ctx, apiID, apiHash, phone)
	}
	if err != nil {
		return "", friendlyMTProtoAuthError("sendCode", err)
	}
	return hash, nil
}

func (b *GotdAuthBackend) sendCodeOnce(ctx context.Context, apiID int, apiHash, phone string) (string, error) {
	client := b.newClient(apiID, apiHash)
	var phoneCodeHash string
	err := client.Run(ctx, func(runCtx context.Context) error {
		sent, sendErr := client.Auth().SendCode(runCtx, phone, auth.SendCodeOptions{})
		if sendErr != nil {
			return sendErr
		}
		if sc, ok := sent.(*tg.AuthSentCode); ok {
			phoneCodeHash = sc.PhoneCodeHash
			return nil
		}
		return fmt.Errorf("tg.gotd.sendCode: unexpected response type %T", sent)
	})
	return phoneCodeHash, err
}

// SignIn completes MTProto auth.signIn with the user's OTP code.
func (b *GotdAuthBackend) SignIn(ctx context.Context, phone, phoneCodeHash, code string) (AuthUser, string, error) {
	apiID, apiHash, err := b.creds()
	if err != nil {
		return AuthUser{}, "", err
	}
	client := b.newClient(apiID, apiHash)
	var out AuthUser
	var hint string
	runErr := client.Run(ctx, func(runCtx context.Context) error {
		authRes, signErr := client.Auth().SignIn(runCtx, phone, code, phoneCodeHash)
		if signErr != nil {
			if is2FANeeded(signErr) {
				if pwd, pErr := client.API().AccountGetPassword(runCtx); pErr == nil {
					hint = pwd.Hint
				}
				return ErrPasswordNeeded
			}
			return signErr
		}
		if u, ok := authRes.User.AsNotEmpty(); ok {
			out = AuthUser{
				ID:       u.ID,
				Username: u.Username,
				Phone:    maskPhone(u.Phone),
			}
		}
		return nil
	})
	if runErr != nil {
		if is2FANeeded(runErr) {
			return AuthUser{}, hint, ErrPasswordNeeded
		}
		if isAuthRestartError(runErr) {
			b.clearUnverifiedSession()
		}
		return AuthUser{}, "", friendlyMTProtoAuthError("signIn", runErr)
	}
	return out, "", nil
}

// CheckPassword verifies the user's 2FA cloud password via MTProto.
func (b *GotdAuthBackend) CheckPassword(ctx context.Context, password string) (AuthUser, error) {
	apiID, apiHash, err := b.creds()
	if err != nil {
		return AuthUser{}, err
	}
	client := b.newClient(apiID, apiHash)
	var out AuthUser
	runErr := client.Run(ctx, func(runCtx context.Context) error {
		authRes, pErr := client.Auth().Password(runCtx, password)
		if pErr != nil {
			return pErr
		}
		if u, ok := authRes.User.AsNotEmpty(); ok {
			out = AuthUser{
				ID:       u.ID,
				Username: u.Username,
				Phone:    maskPhone(u.Phone),
			}
		}
		return nil
	})
	if runErr != nil {
		if isAuthRestartError(runErr) {
			b.clearUnverifiedSession()
		}
		return AuthUser{}, friendlyMTProtoAuthError("checkPassword", runErr)
	}
	return out, nil
}

// ExportQRToken invokes MTProto auth.exportLoginToken for QR login flows.
func (b *GotdAuthBackend) ExportQRToken(ctx context.Context, apiID int, apiHash string) ([]byte, int64, error) {
	if apiID <= 0 || apiHash == "" {
		return nil, 0, ErrInvalidAPICredentials
	}
	token, expiresAt, runErr := b.exportQRTokenOnce(ctx, apiID, apiHash)
	if runErr != nil && isAuthRestartError(runErr) {
		b.clearUnverifiedSession()
		token, expiresAt, runErr = b.exportQRTokenOnce(ctx, apiID, apiHash)
	}
	if runErr != nil {
		if errors.Is(runErr, ErrQRAuthorized) {
			return nil, 0, ErrQRAuthorized
		}
		if is2FANeeded(runErr) {
			return nil, 0, ErrPasswordNeeded
		}
		return nil, 0, friendlyMTProtoAuthError("exportQR", runErr)
	}
	return token, expiresAt, nil
}

func (b *GotdAuthBackend) exportQRTokenOnce(ctx context.Context, apiID int, apiHash string) ([]byte, int64, error) {
	client := b.newClient(apiID, apiHash)
	var token []byte
	var expiresAt int64
	runErr := client.Run(ctx, func(runCtx context.Context) error {
		res, eErr := client.API().AuthExportLoginToken(runCtx, &tg.AuthExportLoginTokenRequest{
			APIID:   apiID,
			APIHash: apiHash,
		})
		if eErr != nil {
			if is2FANeeded(eErr) {
				return ErrPasswordNeeded
			}
			return eErr
		}
		switch lt := res.(type) {
		case *tg.AuthLoginToken:
			token = lt.Token
			expiresAt = int64(lt.Expires)
			return nil
		case *tg.AuthLoginTokenSuccess:
			return ErrQRAuthorized
		case *tg.AuthLoginTokenMigrateTo:
			if mErr := client.MigrateTo(runCtx, lt.DCID); mErr != nil {
				return mErr
			}
			imp, iErr := client.API().AuthImportLoginToken(runCtx, lt.Token)
			if iErr != nil {
				if is2FANeeded(iErr) {
					return ErrPasswordNeeded
				}
				return iErr
			}
			if _, ok := imp.(*tg.AuthLoginTokenSuccess); ok {
				return ErrQRAuthorized
			}
			return fmt.Errorf("tg.gotd.exportQR: unexpected migrate response %T", imp)
		default:
			return fmt.Errorf("tg.gotd.exportQR: unexpected response %T", res)
		}
	})
	return token, expiresAt, runErr
}

func is2FANeeded(err error) bool {
	return errors.Is(err, ErrPasswordNeeded) ||
		errors.Is(err, auth.ErrPasswordAuthNeeded) ||
		tgerr.Is(err, "SESSION_PASSWORD_NEEDED")
}

// RemoteLogout invokes MTProto auth.logOut best-effort with a 5-second timeout (#21).
func (b *GotdAuthBackend) RemoteLogout(ctx context.Context) error {
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if b.userClient != nil {
		if !b.userClient.revoking.CompareAndSwap(false, true) {
			return nil
		}
		defer b.userClient.revoking.Store(false)
		return b.userClient.Run(callCtx, func(runCtx context.Context, client *telegram.Client) error {
			_, err := client.API().AuthLogOut(runCtx)
			return err
		})
	}
	apiID, apiHash, err := b.creds()
	if err != nil {
		return err
	}
	client := b.newClient(apiID, apiHash)
	return client.Run(callCtx, func(runCtx context.Context) error {
		_, err := client.API().AuthLogOut(runCtx)
		return err
	})
}
