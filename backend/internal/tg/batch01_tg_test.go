package tg

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

func TestValidateAndCheckBotRedactsTokenOnNetworkError(t *testing.T) {
	secret := "12345678:AABBCCDD_SuperSecretTokenValue"
	prov := &HTTPBotProvisioner{
		BaseURL: "https://api.telegram.org",
		Client: &http.Client{
			Transport: http.RoundTripper(http.DefaultTransport),
		},
	}
	// Force *url.Error containing the full secret URL.
	prov.Client = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("dial tcp: connection refused")
		}),
	}
	if _, _, err := prov.ValidateBotToken(context.Background(), secret); err == nil {
		t.Fatal("expected error from ValidateBotToken")
	} else if strings.Contains(err.Error(), secret) {
		t.Fatalf("M-C01 regression: ValidateBotToken leaked secret token: %v", err)
	}
	if err := prov.CheckBotInChannel(context.Background(), secret, 999); err == nil {
		t.Fatal("expected error from CheckBotInChannel")
	} else if strings.Contains(err.Error(), secret) {
		t.Fatalf("M-C01 regression: CheckBotInChannel leaked secret token: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestCheckBotInChannelAdminRightsAndErrorDescription(t *testing.T) {
	secret := "12345678:AABBCCDD_AdminRightsToken"
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	prov := &HTTPBotProvisioner{BaseURL: srv.URL, Client: srv.Client()}

	// M2-M18: administrator missing delete permission must fail.
	body = `{"ok":true,"result":{"status":"administrator","can_post_messages":true,"can_edit_messages":true,"can_delete_messages":false}}`
	if err := prov.CheckBotInChannel(context.Background(), secret, 42); err == nil || !strings.Contains(err.Error(), "delete messages") {
		t.Fatalf("expected missing delete messages error, got %v", err)
	}

	// M2-M18: full rights passes.
	body = `{"ok":true,"result":{"status":"administrator","can_post_messages":true,"can_edit_messages":true,"can_delete_messages":true}}`
	if err := prov.CheckBotInChannel(context.Background(), secret, 42); err != nil {
		t.Fatalf("expected full admin rights to pass, got %v", err)
	}

	// M3-L10: 429 description must be preserved instead of generic admin message.
	body = `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 15"}`
	err := prov.CheckBotInChannel(context.Background(), secret, 42)
	if err == nil || !strings.Contains(err.Error(), "429") || !strings.Contains(err.Error(), "retry after 15") {
		t.Fatalf("expected 429 retry after 15 error, got %v", err)
	}
}

func TestHTTPBotProvisionerForgetUsernameAndCap(t *testing.T) {
	prov := &HTTPBotProvisioner{}
	for i := int64(1); i <= maxBotUsernamesCache+20; i++ {
		prov.recordUsername(i, fmt.Sprintf("bot%d", i))
	}
	prov.mu.Lock()
	n := len(prov.botUsernames)
	prov.mu.Unlock()
	if n > maxBotUsernamesCache {
		t.Fatalf("expected botUsernames capped at %d, got %d", maxBotUsernamesCache, n)
	}
	prov.ForgetUsername(maxBotUsernamesCache + 20)
	prov.mu.Lock()
	_, exists := prov.botUsernames[maxBotUsernamesCache+20]
	prov.mu.Unlock()
	if exists {
		t.Fatal("expected ForgetUsername to remove entry")
	}
}

func TestBotMTProtoClientWaiterIsolationAndBackoff(t *testing.T) {
	var attempts atomic.Int32
	c := NewBotMTProtoClient(12345, "0123456789abcdef0123456789abcdef", "12345678:AABBCCDD_WorkerToken")
	c.retryBase = 200 * time.Millisecond
	started := make(chan struct{})
	release := make(chan struct{})
	c.connectFn = func(ctx context.Context, _ *telegram.Client, _ string) error {
		attempts.Add(1)
		select {
		case <-started:
		default:
			close(started)
		}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	ctxA, cancelA := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancelA()
	ctxB, cancelB := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancelB()

	errChA := make(chan error, 1)
	errChB := make(chan error, 1)
	go func() { errChA <- c.Run(ctxA, func(context.Context, *telegram.Client) error { return nil }) }()
	<-started
	go func() { errChB <- c.Run(ctxB, func(context.Context, *telegram.Client) error { return nil }) }()
	time.Sleep(15 * time.Millisecond)

	if err := <-errChA; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected caller A deadline exceeded, got %v", err)
	}
	close(release)
	if err := <-errChB; err != nil {
		t.Fatalf("M-H27 regression: caller A timeout killed caller B handshake: %v", err)
	}
	c.Close()

	// Backoff check on auth failure.
	bf := NewBotMTProtoClient(12345, "0123456789abcdef0123456789abcdef", "12345678:AABBCCDD_RevokedToken")
	bf.retryBase = 300 * time.Millisecond
	var failCalls atomic.Int32
	bf.connectFn = func(context.Context, *telegram.Client, string) error {
		failCalls.Add(1)
		return errors.New("TOKEN_INVALID")
	}
	_ = bf.Run(context.Background(), func(context.Context, *telegram.Client) error { return nil })
	err := bf.Run(context.Background(), func(context.Context, *telegram.Client) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "backoff") {
		t.Fatalf("expected reconnect backoff error, got %v", err)
	}
	if failCalls.Load() != 1 {
		t.Fatalf("expected immediate retry to be blocked by backoff, got %d attempts", failCalls.Load())
	}
}

func TestAuthManagerStatusCachesFlags(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	store := secrets.NewStore(t.TempDir())
	var mu sync.Mutex
	mgr := NewAuthManager(store, &mu, &fakeAuthBackend{})
	if err := mgr.SaveCredentials(123456, "0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatalf("SaveCredentials: %v", err)
	}
	// Hold storeMu while calling Status() — must return immediately from cache without deadlock.
	mu.Lock()
	done := make(chan AuthSnapshot, 1)
	go func() { done <- mgr.Status() }()
	select {
	case snap := <-done:
		mu.Unlock()
		if !snap.HasCredentials || snap.APIID != 123456 {
			t.Fatalf("unexpected cached snapshot: %+v", snap)
		}
	case <-time.After(300 * time.Millisecond):
		mu.Unlock()
		t.Fatal("M3-M78 regression: AuthManager.Status blocked on storeMu")
	}
}

type fakeQRHintBackend struct{ fakeAuthBackend }

func (fakeQRHintBackend) ExportQRToken(_ context.Context, _ int, _ string) ([]byte, int64, error) {
	return nil, 0, &PasswordNeededError{Hint: "blue sky"}
}

func TestQRLogin2FAPropagatesPasswordHint(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	store := secrets.NewStore(t.TempDir())
	var mu sync.Mutex
	mgr := NewAuthManager(store, &mu, &fakeQRHintBackend{})
	if err := mgr.SaveCredentials(123456, "0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatalf("SaveCredentials: %v", err)
	}
	qr := NewQRLoginManager(mgr, nil)
	state, err := qr.Start(context.Background())
	if err != nil || state.Status != AuthStateAwaiting2FA {
		t.Fatalf("expected awaiting_2fa, got %+v err=%v", state, err)
	}
	if snap := mgr.Status(); snap.Hint != "blue sky" {
		t.Fatalf("M2-L11 regression: expected 2FA hint 'blue sky', got %q", snap.Hint)
	}
}

func TestUserClientHealthyDedupWindowSkipsDuplicateProbe(t *testing.T) {
	uc := NewUserClient(nil, nil, nil)
	uc.lastVerifiedHealthyAt = time.Now()
	start := time.Now()
	if revoked := uc.handlePotentialRevocation(errors.New("AUTH_KEY_DUPLICATED")); revoked {
		t.Fatal("expected freshly verified session not to be marked revoked")
	}
	if time.Since(start) > 200*time.Millisecond {
		t.Fatal("M2-M78 regression: expected duplicate probe to be skipped immediately")
	}
}
