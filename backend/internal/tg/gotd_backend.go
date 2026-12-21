package tg

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

// GotdAuthBackend implements PhoneAuthBackend using live gotd/td MTProto RPCs
// backed by OS-encrypted session storage.
type GotdAuthBackend struct {
	store   *secrets.Store
	storeMu *sync.Mutex

	mu      sync.Mutex
	apiID   int
	apiHash string
}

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
	})
}

func (b *GotdAuthBackend) creds() (int, string, error) {
	b.mu.Lock()
	apiID, apiHash := b.apiID, b.apiHash
	b.mu.Unlock()
	if apiID > 0 && apiHash != "" {
		return apiID, apiHash, nil
	}
	if b.store == nil {
		return 0, "", ErrInvalidAPICredentials
	}
	b.storeMu.Lock()
	p, err := b.store.Unseal()
	b.storeMu.Unlock()
	if err != nil || p.APIID <= 0 || p.APIHash == "" {
		return 0, "", ErrInvalidAPICredentials
	}
	return p.APIID, p.APIHash, nil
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
	if err != nil {
		return "", friendlyMTProtoAuthError("sendCode", err)
	}
	return phoneCodeHash, nil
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
		return AuthUser{}, friendlyMTProtoAuthError("checkPassword", runErr)
	}
	return out, nil
}

// ExportQRToken invokes MTProto auth.exportLoginToken for QR login flows.
func (b *GotdAuthBackend) ExportQRToken(ctx context.Context, apiID int, apiHash string) ([]byte, int64, error) {
	if apiID <= 0 || apiHash == "" {
		return nil, 0, ErrInvalidAPICredentials
	}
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

func is2FANeeded(err error) bool {
	return errors.Is(err, ErrPasswordNeeded) ||
		errors.Is(err, auth.ErrPasswordAuthNeeded) ||
		tgerr.Is(err, "SESSION_PASSWORD_NEEDED")
}

func friendlyMTProtoAuthError(op string, err error) error {
	switch {
	case tgerr.Is(err, "PHONE_NUMBER_INVALID"):
		return fmt.Errorf("Invalid phone number. Include country code (e.g. +91...).")
	case tgerr.Is(err, "PHONE_CODE_INVALID"):
		return fmt.Errorf("Invalid OTP code. Please check Telegram and try again.")
	case tgerr.Is(err, "PHONE_CODE_EXPIRED"):
		return fmt.Errorf("OTP code expired. Please request a new code.")
	case tgerr.Is(err, "PASSWORD_HASH_INVALID"):
		return fmt.Errorf("Incorrect 2FA cloud password. Please try again.")
	case tgerr.Is(err, "API_ID_INVALID"):
		return fmt.Errorf("Invalid Telegram API ID or API Hash.")
	default:
		return fmt.Errorf("tg.gotd.%s: %w", op, err)
	}
}
