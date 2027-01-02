package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
	"github.com/krrish1411/aerodrive/backend/internal/syncer"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type failingAuthBackend struct {
	sendCodeErr error
}

func (f failingAuthBackend) SendCode(context.Context, int, string, string) (string, error) {
	return "", f.sendCodeErr
}
func (failingAuthBackend) SignIn(context.Context, string, string, string) (tg.AuthUser, string, error) {
	return tg.AuthUser{}, "", nil
}
func (failingAuthBackend) CheckPassword(context.Context, string) (tg.AuthUser, error) {
	return tg.AuthUser{}, nil
}
func (failingAuthBackend) ExportQRToken(context.Context, int, string) ([]byte, int64, error) {
	return nil, 0, nil
}

func TestWriteAuthErrorClassifiesFriendlyMTProtoErrors(t *testing.T) {
	cases := []struct {
		err      error
		wantCode int
		wantSub  string
	}{
		{errors.New("tg.auth.submitOTP: signIn: Invalid OTP code. Please check Telegram and try again."), http.StatusBadRequest, "Invalid OTP code"},
		{errors.New("tg.auth.submit2FA: checkPassword: Incorrect 2FA cloud password. Please try again."), http.StatusBadRequest, "Incorrect 2FA"},
		{errors.New("tg.auth.startPhone: sendCode: Telegram rate limit active. Please wait 15 seconds and retry."), http.StatusTooManyRequests, "rate limit active"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		writeAuthError(rec, tc.err)
		if rec.Code != tc.wantCode {
			t.Fatalf("err=%q: expected HTTP %d, got %d (%s)", tc.err, tc.wantCode, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), tc.wantSub) {
			t.Fatalf("M-H24 regression: expected %q in body %s", tc.wantSub, rec.Body.String())
		}
	}
}

func TestHandleAuthCredentialsTrimsAPIHashWhitespace(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	store := secrets.NewStore(t.TempDir())
	var mu sync.Mutex
	srv := &Server{
		tgDeps: tgDeps{authMgr: tg.NewAuthManager(store, &mu, failingAuthBackend{})},
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/credentials",
		bytes.NewBufferString(`{"api_id":123456,"api_hash":"  0123456789abcdef0123456789abcdef  "}`))
	rec := httptest.NewRecorder()
	srv.handleAuthCredentials(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("M-M19 regression: expected 200 after trimming whitespace, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestHandleAuthPhoneKeepsCooldownOnUpstreamError(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	store := secrets.NewStore(t.TempDir())
	var mu sync.Mutex
	authMgr := tg.NewAuthManager(store, &mu, failingAuthBackend{
		sendCodeErr: errors.New("Telegram rate limit active. Please wait 30 seconds and retry."),
	})
	if err := authMgr.SaveCredentials(123456, "0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatalf("SaveCredentials: %v", err)
	}
	phone := "+15550001122"
	key := normalizePhoneCooldownKey(phone)
	phoneAuthMu.Lock()
	delete(phoneAuthLastReq, key)
	phoneAuthMu.Unlock()
	t.Cleanup(func() {
		phoneAuthMu.Lock()
		delete(phoneAuthLastReq, key)
		phoneAuthMu.Unlock()
	})

	srv := &Server{tgDeps: tgDeps{authMgr: authMgr}}
	rec1 := httptest.NewRecorder()
	srv.handleAuthPhone(rec1, httptest.NewRequest(http.MethodPost, "/api/v1/auth/phone", bytes.NewBufferString(`{"phone":"`+phone+`"}`)))
	if rec1.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 from upstream rate limit, got %d", rec1.Code)
	}
	rec2 := httptest.NewRecorder()
	srv.handleAuthPhone(rec2, httptest.NewRequest(http.MethodPost, "/api/v1/auth/phone", bytes.NewBufferString(`{"phone":"`+phone+`"}`)))
	if !strings.Contains(rec2.Body.String(), "OTP_COOLDOWN") {
		t.Fatalf("M2-L10 regression: expected OTP_COOLDOWN on immediate retry, got %d (%s)", rec2.Code, rec2.Body.String())
	}
}

func TestHandleAuthLogoutPreservesLocalVaultOnLogoutError(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	dir := t.TempDir()
	hdrPath := filepath.Join(dir, vaultHeaderFileName)
	if err := os.WriteFile(hdrPath, []byte(`{"pw_salt":"x"}`), 0o600); err != nil {
		t.Fatalf("write hdr: %v", err)
	}
	// Make secrets dir a regular file so store.Unseal() fails during LogoutLocal().
	badSecretsDir := filepath.Join(dir, "bad_secrets")
	if err := os.WriteFile(badSecretsDir, []byte("not-a-dir"), 0o600); err != nil {
		t.Fatalf("write badSecretsDir: %v", err)
	}
	var mu sync.Mutex
	srv := &Server{
		paths: config.Paths{DataDir: dir},
		tgDeps: tgDeps{
			authMgr: tg.NewAuthManager(secrets.NewStore(badSecretsDir), &mu, failingAuthBackend{}),
		},
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", bytes.NewBufferString(`{"force_discard":true}`))
	rec := httptest.NewRecorder()
	srv.handleAuthLogout(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 LOGOUT_FAILED, got %d (%s)", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(hdrPath); err != nil {
		t.Fatalf("M-H14 regression: vault_header.json was wiped despite Logout failure: %v", err)
	}
}

func TestHandleVaultSetupCommitPreservesStagedOnTransientCheckError(t *testing.T) {
	dir := t.TempDir()
	srv := &Server{
		paths: config.Paths{DataDir: dir},
		vaultDeps: vaultDeps{
			vaultHolder: crypto.NewVaultKeyHolder(0, nil),
			stagedVault: &stagedVaultSetup{
				mk:        make([]byte, crypto.VaultKeySize),
				nonce:     "nonce-123",
				expiresAt: time.Now().Add(5 * time.Minute),
			},
		},
		syncDeps: syncDeps{
			syncPullFn: func(context.Context) (tg.VFSPullResult, error) {
				return tg.VFSPullResult{}, errors.New("temporary offline")
			},
		},
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/vault/setup/commit", bytes.NewBufferString(`{"setup_nonce":"nonce-123"}`))
	rec := httptest.NewRecorder()
	srv.handleVaultSetupCommit(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 VAULT_SYNC_CHECK_FAILED, got %d (%s)", rec.Code, rec.Body.String())
	}
	srv.stagedVaultMu.Lock()
	stillPresent := srv.stagedVault != nil && srv.stagedVault.nonce == "nonce-123"
	srv.stagedVaultMu.Unlock()
	if !stillPresent {
		t.Fatal("M3-H05 regression: stagedVault was wiped on transient sync check failure")
	}
}

func TestHandleVaultLockMalformedJSONAndNoDoubleFlush(t *testing.T) {
	var flushCount atomic.Int32
	holder := crypto.NewVaultKeyHolder(0, nil)
	holder.SetOnBeforeLock(func(string) { flushCount.Add(1) })
	_ = holder.Unlock(make([]byte, crypto.VaultKeySize))

	srv := &Server{
		vaultDeps: vaultDeps{
			vaultHolder:     holder,
			vaultThumbFlush: func(context.Context) error { flushCount.Add(1); return nil },
			vaultDB:         vfs.NewVaultDB(filepath.Join(t.TempDir(), "vault.vdb")),
		},
	}
	// M2-L46: malformed non-EOF JSON returns 400.
	badRec := httptest.NewRecorder()
	srv.handleVaultLock(badRec, httptest.NewRequest(http.MethodPost, "/api/v1/vault/lock", bytes.NewBufferString(`{bad json`)))
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("M2-L46 regression: expected 400 INVALID_JSON, got %d", badRec.Code)
	}
	// M3-H06: manual lock must flush exactly once, not twice via onBeforeLock.
	okRec := httptest.NewRecorder()
	srv.handleVaultLock(okRec, httptest.NewRequest(http.MethodPost, "/api/v1/vault/lock", bytes.NewBufferString(`{}`)))
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 locked, got %d (%s)", okRec.Code, okRec.Body.String())
	}
	if flushCount.Load() != 1 {
		t.Fatalf("M3-H06 regression: expected 1 flush on manual lock, got %d", flushCount.Load())
	}
}

func TestHandleVaultChangePasswordAmbiguousTimeoutKeepsDirtyAndHeader(t *testing.T) {
	dir := t.TempDir()
	oldPW := "OldPass!1234"
	newPW := "NewPass!5678"
	hdr, _, mk, err := crypto.CreateVaultHeader(oldPW)
	if err != nil {
		t.Fatalf("CreateVaultHeader: %v", err)
	}
	clear(mk)
	hdrPath := filepath.Join(dir, vaultHeaderFileName)
	if err := writeVaultHeaderAtomic(hdrPath, hdr); err != nil {
		t.Fatalf("writeVaultHeaderAtomic: %v", err)
	}
	ndb, err := vfs.OpenNormalDB(context.Background(), filepath.Join(dir, "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()
	cs := syncer.NewCloudSync("dev-1", func(string) error { return context.DeadlineExceeded }, nil)

	srv := &Server{
		paths:    config.Paths{DataDir: dir},
		normalDB: ndb,
		syncDeps: syncDeps{cloudSync: cs},
	}
	body, _ := json.Marshal(map[string]string{"current_password": oldPW, "new_password": newPW})
	rec := httptest.NewRecorder()
	srv.handleVaultChangePassword(rec, httptest.NewRequest(http.MethodPost, "/api/v1/vault/password", bytes.NewReader(body)))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("M2-H04 regression: expected 502 VAULT_PASSWORD_SYNC_PENDING on timeout, got %d (%s)", rec.Code, rec.Body.String())
	}
	var dirty string
	_ = ndb.DB().QueryRow(`SELECT value FROM meta WHERE key = 'dirty_vault_header'`).Scan(&dirty)
	if dirty != "1" {
		t.Fatalf("M2-H04 regression: expected dirty_vault_header='1' on ambiguous timeout, got %q", dirty)
	}
}
