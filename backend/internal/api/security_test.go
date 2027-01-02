package api

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestLoopbackOriginRejectsLookalikeHosts(t *testing.T) {
	allowed := []string{
		"http://127.0.0.1:5173",
		"http://localhost:18420",
		"https://localhost",
		"capacitor://localhost",
		"wails://localhost",
		"wails://wails",
		"wails://wails.localhost",
		"http://wails.localhost",
		"https://wails.localhost",
		"http://wails.localhost:34115",
	}
	for _, o := range allowed {
		if !isLoopbackOrigin(o) {
			t.Fatalf("expected origin %q to be allowed", o)
		}
	}

	rejected := []string{
		"http://localhost.evil.com",
		"http://127.0.0.1.evil.com",
		"http://wails.localhost.evil.com",
		"http://wails",
		"https://evil.com",
		"http://localhost@evil.com",
		"http://localhost/path",
	}
	for _, o := range rejected {
		if isLoopbackOrigin(o) {
			t.Fatalf("expected origin %q to be rejected", o)
		}
	}
}

type fakeQRAuthBackend struct{}

func (fakeQRAuthBackend) SendCode(context.Context, int, string, string) (string, error) {
	return "", nil
}
func (fakeQRAuthBackend) SignIn(context.Context, string, string, string) (tg.AuthUser, string, error) {
	return tg.AuthUser{}, "", nil
}
func (fakeQRAuthBackend) CheckPassword(context.Context, string) (tg.AuthUser, error) {
	return tg.AuthUser{}, nil
}
func (fakeQRAuthBackend) ExportQRToken(context.Context, int, string) ([]byte, int64, error) {
	return []byte("qr-tok-1"), time.Now().Add(30 * time.Second).Unix(), nil
}

func TestQRStartSurvivesRequestContextAndCancelsOnShutdown(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	ctx := context.Background()
	dir := t.TempDir()
	paths, _ := config.ResolvePaths(dir)
	cfg := config.DefaultConfig(paths.DataDir)
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(dir, "normal_vfs.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = normalDB.Close() }()
	vaultDB := vfs.NewVaultDB(filepath.Join(dir, "vault_vfs.vdb"))
	token, _ := GenerateLaunchToken()

	store := secrets.NewStore(dir)
	authMgr := tg.NewAuthManager(store, nil, fakeQRAuthBackend{})
	if err := authMgr.SaveCredentials(12345, "0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatalf("SaveCredentials failed: %v", err)
	}
	qrMgr := tg.NewQRLoginManager(authMgr, nil)

	srv, err := NewServer(Deps{
		Version: "0.2.0-test", Token: token, Paths: paths, Config: cfg,
		NormalDB: normalDB, VaultDB: vaultDB, AuthMgr: authMgr, QRMgr: qrMgr,
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	addr, err := srv.Start(0)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	req, _ := http.NewRequest(http.MethodPost, "http://"+addr.String()+"/api/v1/auth/qr/start", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST qr/start failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}
	if cur := qrMgr.Current(); cur.Status != tg.AuthStateQRPending {
		t.Fatalf("expected qr_pending after HTTP response closed, got %+v", cur)
	}

	shCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_ = srv.Shutdown(shCtx)
	if cur := qrMgr.Current(); cur.Status != tg.AuthStateIdle {
		t.Fatalf("expected idle after server shutdown, got %+v", cur)
	}
}
