package tg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram/auth"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

type fakeAuthBackend struct {
	need2FA bool
	wrap2FA bool
}

func (f *fakeAuthBackend) SendCode(_ context.Context, _ int, _, _ string) (string, error) {
	return "hash-123", nil
}

func (f *fakeAuthBackend) SignIn(_ context.Context, _, _, code string) (AuthUser, string, error) {
	if f.wrap2FA {
		return AuthUser{}, "my pet", fmt.Errorf("callback: %w", ErrPasswordNeeded)
	}
	if f.need2FA {
		return AuthUser{}, "my pet", ErrPasswordNeeded
	}
	if code != "12345" {
		return AuthUser{}, "", errors.New("invalid code")
	}
	return AuthUser{ID: 42, Username: "aerouser"}, "", nil
}

func (f *fakeAuthBackend) CheckPassword(_ context.Context, pw string) (AuthUser, error) {
	if pw != "secret2fa" {
		return AuthUser{}, errors.New("wrong password")
	}
	return AuthUser{ID: 42, Username: "aerouser"}, nil
}

func (f *fakeAuthBackend) ExportQRToken(_ context.Context, _ int, _ string) ([]byte, int64, error) {
	return []byte("sample-login-token"), time.Now().Add(30 * time.Second).Unix(), nil
}

func TestEncryptedSessionStorageUserAndBotIsolation(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	ctx := context.Background()
	store := secrets.NewStore(t.TempDir())
	var mu sync.Mutex

	userStore := NewEncryptedSessionStorage(store, &mu, "")
	botStore := NewEncryptedSessionStorage(store, &mu, "bot-1")

	if _, err := userStore.LoadSession(ctx); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("expected session.ErrNotFound, got %v", err)
	}

	if err := userStore.StoreSession(ctx, []byte("USER_AUTH_KEY")); err != nil {
		t.Fatalf("user StoreSession failed: %v", err)
	}
	if err := botStore.StoreSession(ctx, []byte("BOT1_AUTH_KEY")); err != nil {
		t.Fatalf("bot StoreSession failed: %v", err)
	}

	gotUser, err := userStore.LoadSession(ctx)
	if err != nil || !bytes.Equal(gotUser, []byte("USER_AUTH_KEY")) {
		t.Fatalf("unexpected user session: %q err=%v", gotUser, err)
	}
	gotBot, err := botStore.LoadSession(ctx)
	if err != nil || !bytes.Equal(gotBot, []byte("BOT1_AUTH_KEY")) {
		t.Fatalf("unexpected bot session: %q err=%v", gotBot, err)
	}
}

func TestAuthFlowPhoneOTP2FAAndLogout(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	ctx := context.Background()
	store := secrets.NewStore(t.TempDir())
	var mu sync.Mutex
	mgr := NewAuthManager(store, &mu, &fakeAuthBackend{need2FA: true})

	if err := mgr.SaveCredentials(0, "short"); !errors.Is(err, ErrInvalidAPICredentials) {
		t.Fatalf("expected ErrInvalidAPICredentials, got %v", err)
	}
	if err := mgr.SaveCredentials(123456, "0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatalf("SaveCredentials failed: %v", err)
	}

	snap, err := mgr.StartPhoneAuth(ctx, "+919876543210")
	if err != nil || snap.Status != AuthStateAwaitingOTP {
		t.Fatalf("StartPhoneAuth failed: %+v err=%v", snap, err)
	}

	snap, err = mgr.SubmitOTP(ctx, "12345")
	if err != nil || snap.Status != AuthStateAwaiting2FA || snap.Hint != "my pet" {
		t.Fatalf("SubmitOTP expected awaiting_2fa: %+v err=%v", snap, err)
	}

	snap, err = mgr.Submit2FA(ctx, "secret2fa")
	if err != nil || !snap.LoggedIn || snap.Status != AuthStateAuthenticated {
		t.Fatalf("Submit2FA failed: %+v err=%v", snap, err)
	}

	if err := mgr.Logout(ctx); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if got := mgr.Status(); got.LoggedIn || got.Status != AuthStateIdle {
		t.Fatalf("expected logged out idle state, got %+v", got)
	}
}

func TestQRLoginStartAndCancel(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	ctx := context.Background()
	store := secrets.NewStore(t.TempDir())
	var mu sync.Mutex
	mgr := NewAuthManager(store, &mu, &fakeAuthBackend{})
	if err := mgr.SaveCredentials(123456, "0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatalf("SaveCredentials failed: %v", err)
	}

	var emittedEvent string
	qr := NewQRLoginManager(mgr, func(ev string, _ any) {
		emittedEvent = ev
	})

	state, err := qr.Start(ctx)
	if err != nil {
		t.Fatalf("QR Start failed: %v", err)
	}
	if !strings.HasPrefix(state.QRURI, "tg://login?token=") || emittedEvent != "auth.qr_token" {
		t.Fatalf("unexpected QR state/event: %+v ev=%q", state, emittedEvent)
	}

	qr.Cancel()
	if cur := qr.Current(); cur.Status != AuthStateIdle {
		t.Fatalf("expected idle after Cancel, got %+v", cur)
	}
}

func TestAuthFlowWrapped2FAError(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	ctx := context.Background()
	store := secrets.NewStore(t.TempDir())
	var mu sync.Mutex
	mgr := NewAuthManager(store, &mu, &fakeAuthBackend{wrap2FA: true})
	if err := mgr.SaveCredentials(123456, "0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatalf("SaveCredentials failed: %v", err)
	}
	if _, err := mgr.StartPhoneAuth(ctx, "+919876543210"); err != nil {
		t.Fatalf("StartPhoneAuth failed: %v", err)
	}
	snap, err := mgr.SubmitOTP(ctx, "12345")
	if err != nil || snap.Status != AuthStateAwaiting2FA || snap.Hint != "my pet" {
		t.Fatalf("expected awaiting_2fa on wrapped ErrPasswordNeeded, got %+v err=%v", snap, err)
	}
}

type fakeQR2FABackend struct{ fakeAuthBackend }

func (fakeQR2FABackend) ExportQRToken(_ context.Context, _ int, _ string) ([]byte, int64, error) {
	return nil, 0, ErrPasswordNeeded
}

func TestIs2FANeededDetectsGotdErrPasswordAuthNeeded(t *testing.T) {
	if !is2FANeeded(auth.ErrPasswordAuthNeeded) {
		t.Fatal("expected is2FANeeded(auth.ErrPasswordAuthNeeded) to be true")
	}
	if !is2FANeeded(fmt.Errorf("callback: %w", auth.ErrPasswordAuthNeeded)) {
		t.Fatal("expected is2FANeeded(wrapped auth.ErrPasswordAuthNeeded) to be true")
	}
	if !is2FANeeded(ErrPasswordNeeded) {
		t.Fatal("expected is2FANeeded(ErrPasswordNeeded) to be true")
	}
}

func TestQRLogin2FARequiredTransitionsToAwaiting2FA(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	ctx := context.Background()
	store := secrets.NewStore(t.TempDir())
	var mu sync.Mutex
	mgr := NewAuthManager(store, &mu, &fakeQR2FABackend{})
	if err := mgr.SaveCredentials(123456, "0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatalf("SaveCredentials failed: %v", err)
	}
	qr := NewQRLoginManager(mgr, nil)
	state, err := qr.Start(ctx)
	if err != nil || state.Status != AuthStateAwaiting2FA {
		t.Fatalf("expected QR Start awaiting_2fa, got %+v err=%v", state, err)
	}
	if st := mgr.Status(); st.Status != AuthStateAwaiting2FA {
		t.Fatalf("expected AuthManager status awaiting_2fa, got %+v", st)
	}
	snap, err := mgr.Submit2FA(ctx, "secret2fa")
	if err != nil || !snap.LoggedIn || snap.Status != AuthStateAuthenticated {
		t.Fatalf("expected Submit2FA after QR to authenticate, got %+v err=%v", snap, err)
	}
}

func TestUnverifiedSessionBlobNotLoggedIn(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	store := secrets.NewStore(t.TempDir())
	if err := store.Seal(secrets.SecretsPayload{
		APIID:           123456,
		APIHash:         "0123456789abcdef0123456789abcdef",
		AuthVerified:    false,
		UserSessionBlob: []byte("unauthenticated-handshake-key"),
	}); err != nil {
		t.Fatalf("Seal failed: %v", err)
	}
	var mu sync.Mutex
	mgr := NewAuthManager(store, &mu, &fakeAuthBackend{})
	got := mgr.Status()
	if got.LoggedIn || got.Status != AuthStateIdle {
		t.Fatalf("expected unverified session to stay idle/logged out, got %+v", got)
	}
}
