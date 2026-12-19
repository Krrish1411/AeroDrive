package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestVaultLifecycleConfigTransferAndStreamUpload(t *testing.T) {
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
	holder := crypto.NewVaultKeyHolder(0, func(string) { _ = vaultDB.Lock() })
	secStore := secrets.NewStore(dir)
	_ = secStore.Seal(secrets.SecretsPayload{APIID: 4242, APIHash: "0123456789abcdef0123456789abcdef"})
	thumbCache := thumbs.NewThumbCache(filepath.Join(dir, "thumbs"), 1024*1024, 1024*1024)

	token, _ := GenerateLaunchToken()
	srv, err := NewServer(Deps{
		Version: "0.5.0-test", Token: token, Paths: paths, Config: cfg,
		NormalDB: normalDB, VaultDB: vaultDB, VaultHolder: holder,
		VaultKeyFn: holder.CopyKey, Secrets: secStore, ThumbCache: thumbCache,
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	addr, _ := srv.Start(0)
	baseURL := "http://" + addr.String()
	defer func() {
		shCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
	}()

	doJSON := func(method, path string, body any) *http.Response {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req, _ := http.NewRequest(method, baseURL+path, &buf)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		return resp
	}

	// 1. Vault setup -> 201, duplicate setup -> 409, lock -> 200, wrong pw -> 401, right pw -> 200
	sResp := doJSON(http.MethodPost, "/api/v1/vault/setup", map[string]any{"password": "StrongPass#2026"})
	_ = sResp.Body.Close()
	if sResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 vault setup, got %d", sResp.StatusCode)
	}
	dupResp := doJSON(http.MethodPost, "/api/v1/vault/setup", map[string]any{"password": "StrongPass#2026"})
	_ = dupResp.Body.Close()
	if dupResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 duplicate vault setup, got %d", dupResp.StatusCode)
	}
	lResp := doJSON(http.MethodPost, "/api/v1/vault/lock", nil)
	_ = lResp.Body.Close()
	if lResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 vault lock, got %d", lResp.StatusCode)
	}
	badResp := doJSON(http.MethodPost, "/api/v1/vault/unlock", map[string]any{"password": "WrongPassword!1"})
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 wrong vault password, got %d", badResp.StatusCode)
	}
	okResp := doJSON(http.MethodPost, "/api/v1/vault/unlock", map[string]any{"password": "StrongPass#2026"})
	_ = okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 vault unlock, got %d", okResp.StatusCode)
	}

	// 2. .aeroconfig export / import round-trip
	exResp := doJSON(http.MethodPost, "/api/v1/config/export", map[string]any{"passphrase": "transfer-pass"})
	var exported struct {
		EnvelopeB64 string `json:"envelope_b64"`
	}
	_ = json.NewDecoder(exResp.Body).Decode(&exported)
	_ = exResp.Body.Close()
	if exResp.StatusCode != http.StatusOK || exported.EnvelopeB64 == "" {
		t.Fatalf("config export failed: status=%d", exResp.StatusCode)
	}
	imBad := doJSON(http.MethodPost, "/api/v1/config/import", map[string]any{"passphrase": "wrong-pass", "envelope_b64": exported.EnvelopeB64})
	_ = imBad.Body.Close()
	if imBad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 wrong import passphrase, got %d", imBad.StatusCode)
	}
	imOk := doJSON(http.MethodPost, "/api/v1/config/import", map[string]any{"passphrase": "transfer-pass", "envelope_b64": exported.EnvelopeB64})
	_ = imOk.Body.Close()
	if imOk.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 config import, got %d", imOk.StatusCode)
	}

	// 3. Streaming multipart upload (zero ParseMultipartForm)
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "notes.txt")
	_, _ = fw.Write([]byte("hello streaming aerodrive"))
	_ = mw.Close()
	uReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/transfers/upload?drive=normal&name=notes.txt", &mp)
	uReq.Header.Set("Authorization", "Bearer "+token)
	uReq.Header.Set("Content-Type", mw.FormDataContentType())
	uResp, err := http.DefaultClient.Do(uReq)
	if err != nil {
		t.Fatalf("upload stream failed: %v", err)
	}
	_ = uResp.Body.Close()
	if uResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 upload created, got %d", uResp.StatusCode)
	}

	// 3b. Vault upload strictly writes to vaultDB (never normalDB) and returns 423 when locked.
	var vmp bytes.Buffer
	vmw := multipart.NewWriter(&vmp)
	vfw, _ := vmw.CreateFormFile("file", "secret.txt")
	_, _ = vfw.Write([]byte("top secret vault payload"))
	_ = vmw.Close()
	vuReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/transfers/upload?drive=vault&parent_id=vault_root&name=secret.txt", bytes.NewReader(vmp.Bytes()))
	vuReq.Header.Set("Authorization", "Bearer "+token)
	vuReq.Header.Set("Content-Type", vmw.FormDataContentType())
	vuResp, err := http.DefaultClient.Do(vuReq)
	if err != nil {
		t.Fatalf("vault upload unlocked failed: %v", err)
	}
	_ = vuResp.Body.Close()
	if vuResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 vault upload when unlocked, got %d", vuResp.StatusCode)
	}
	var normalCount, vaultCount int
	_ = normalDB.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE name = 'secret.txt'`).Scan(&normalCount)
	vdb, vErr := vaultDB.DB()
	if vErr != nil {
		t.Fatalf("vaultDB.DB() failed: %v", vErr)
	}
	_ = vdb.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE name = 'secret.txt'`).Scan(&vaultCount)
	if normalCount != 0 || vaultCount != 1 {
		t.Fatalf("vault isolation breach: normalCount=%d vaultCount=%d", normalCount, vaultCount)
	}
	_ = doJSON(http.MethodPost, "/api/v1/vault/lock", nil).Body.Close()
	vlReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/transfers/upload?drive=vault&parent_id=vault_root&name=locked.txt", bytes.NewReader(vmp.Bytes()))
	vlReq.Header.Set("Authorization", "Bearer "+token)
	vlReq.Header.Set("Content-Type", vmw.FormDataContentType())
	vlResp, err := http.DefaultClient.Do(vlReq)
	if err != nil {
		t.Fatalf("vault upload locked failed: %v", err)
	}
	_ = vlResp.Body.Close()
	if vlResp.StatusCode != http.StatusLocked {
		t.Fatalf("expected 423 ERR_VAULT_LOCKED, got %d", vlResp.StatusCode)
	}

	// 4. Offline repack POST -> 503
	srv.SetNetworkOffline(true)
	rpResp := doJSON(http.MethodPost, "/api/v1/repack/vol-1?drive=normal", nil)
	_ = rpResp.Body.Close()
	if rpResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 offline repack, got %d", rpResp.StatusCode)
	}
}
