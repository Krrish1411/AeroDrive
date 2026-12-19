package api

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestStaticUIServingAndAuthBoundary(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	uiDir := filepath.Join(dir, "dist")
	assetsDir := filepath.Join(uiDir, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	indexHTML := "<!doctype html><html><body>AeroDrive SPA</body></html>"
	appJS := "console.log('aerodrive');"
	if err := os.WriteFile(filepath.Join(uiDir, "index.html"), []byte(indexHTML), 0o644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "app.js"), []byte(appJS), 0o644); err != nil {
		t.Fatalf("write app.js: %v", err)
	}

	paths, _ := config.ResolvePaths(dir)
	cfg := config.DefaultConfig(paths.DataDir)
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(dir, "normal_vfs.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = normalDB.Close() }()
	vaultDB := vfs.NewVaultDB(filepath.Join(dir, "vault_vfs.vdb"))

	token, _ := GenerateLaunchToken()
	srv, err := NewServer(Deps{
		Version:  "0.9.0-rc1",
		Token:    token,
		UIDir:    uiDir,
		Paths:    paths,
		Config:   cfg,
		NormalDB: normalDB,
		VaultDB:  vaultDB,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	addr, err := srv.Start(0)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		shCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
	}()
	baseURL := "http://" + addr.String()

	get := func(path, auth string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, baseURL+path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s failed: %v", path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}

	if code, body := get("/", ""); code != http.StatusOK || !strings.Contains(body, "AeroDrive SPA") {
		t.Fatalf("GET / expected 200 index.html, got %d body=%q", code, body)
	}
	if code, body := get("/assets/app.js", ""); code != http.StatusOK || !strings.Contains(body, "aerodrive") {
		t.Fatalf("GET /assets/app.js expected 200 JS, got %d body=%q", code, body)
	}
	if code, body := get("/vault/folder/123", ""); code != http.StatusOK || !strings.Contains(body, "AeroDrive SPA") {
		t.Fatalf("GET SPA route expected 200 fallback index.html, got %d body=%q", code, body)
	}
	if code, _ := get("/api/v1/health", ""); code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/health unauth expected 401, got %d", code)
	}
	if code, _ := get("/api/v1/nodes", ""); code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/nodes unauth expected 401, got %d", code)
	}
	if code, _ := get("/api/v1/health", "Bearer "+token); code != http.StatusOK {
		t.Fatalf("GET /api/v1/health with token expected 200, got %d", code)
	}
}
