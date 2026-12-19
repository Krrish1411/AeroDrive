package api

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestThumbRouteOfflineCachedMissAndVaultLocked(t *testing.T) {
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
	cache := thumbs.NewThumbCache(filepath.Join(dir, "thumb_cache"), 1024*1024, 1024*1024)
	cache.Put("normal", "cached-1", []byte("RIFF\x00\x00\x00\x00WEBP_OK"))

	token, _ := GenerateLaunchToken()
	srv, err := NewServer(Deps{
		Version: "0.4.1-test", Token: token, Paths: paths, Config: cfg,
		NormalDB: normalDB, VaultDB: vaultDB, ThumbCache: cache, VaultKeyFn: nil,
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	srv.SetNetworkOffline(true)

	addr, err := srv.Start(0)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer func() {
		shCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
	}()

	// 1. Cached thumbnail serves 200 OK even while offline.
	req, _ := http.NewRequest(http.MethodGet, "http://"+addr.String()+"/api/v1/thumbs/normal/cached-1?token="+token, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET cached thumb failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/webp" {
		t.Fatalf("expected 200 image/webp for cached thumb offline, got %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	// 2. Uncached thumbnail returns 404 immediately while offline.
	mReq, _ := http.NewRequest(http.MethodGet, "http://"+addr.String()+"/api/v1/thumbs/normal/missing-1?token="+token, nil)
	mResp, err := http.DefaultClient.Do(mReq)
	if err != nil {
		t.Fatalf("GET missing thumb failed: %v", err)
	}
	_ = mResp.Body.Close()
	if mResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for uncached thumb offline, got %d", mResp.StatusCode)
	}

	// 3. Vault thumbnail fails closed with 423 Locked when vaultKeyFn is nil.
	vReq, _ := http.NewRequest(http.MethodGet, "http://"+addr.String()+"/api/v1/thumbs/vault/secret-1?token="+token, nil)
	vResp, err := http.DefaultClient.Do(vReq)
	if err != nil {
		t.Fatalf("GET vault thumb failed: %v", err)
	}
	_ = vResp.Body.Close()
	if vResp.StatusCode != http.StatusLocked {
		t.Fatalf("expected 423 Locked for vault thumb, got %d", vResp.StatusCode)
	}
}
