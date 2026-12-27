package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func setupTestServer(t *testing.T) (string, string, *Server, func()) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	paths, err := config.ResolvePaths(dir)
	if err != nil {
		t.Fatalf("ResolvePaths failed: %v", err)
	}
	cfg := config.DefaultConfig(paths.DataDir)
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(dir, "normal_vfs.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	vaultDB := vfs.NewVaultDB(filepath.Join(dir, "vault_vfs.vdb"))
	token, err := GenerateLaunchToken()
	if err != nil {
		t.Fatalf("GenerateLaunchToken failed: %v", err)
	}

	srv, err := NewServer(Deps{
		Version:  "0.1.0-test",
		Token:    token,
		Paths:    paths,
		Config:   cfg,
		NormalDB: normalDB,
		VaultDB:  vaultDB,
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	addr, err := srv.Start(0)
	if err != nil {
		t.Fatalf("srv.Start failed: %v", err)
	}

	cleanup := func() {
		shCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
		_ = vaultDB.Lock()
		_ = normalDB.Close()
	}
	return "http://" + addr.String(), token, srv, cleanup
}

func TestHealthAuthAndVaultLocked(t *testing.T) {
	baseURL, token, _, cleanup := setupTestServer(t)
	defer cleanup()

	// Without token -> 401
	resp, err := http.Get(baseURL + "/api/v1/health")
	if err != nil {
		t.Fatalf("GET health failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// With Bearer token -> 200
	req, _ := http.NewRequest(http.MethodGet, baseURL+"/api/v1/health", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET health with token failed: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with token, got %d", resp.StatusCode)
	}

	// Vault locked -> 423 Locked
	vReq, _ := http.NewRequest(http.MethodGet, baseURL+"/api/v1/nodes?drive=vault", nil)
	vReq.Header.Set("Authorization", "Bearer "+token)
	vResp, err := http.DefaultClient.Do(vReq)
	if err != nil {
		t.Fatalf("GET vault nodes failed: %v", err)
	}
	defer func() { _ = vResp.Body.Close() }()
	if vResp.StatusCode != http.StatusLocked {
		t.Fatalf("expected 423 Locked for locked vault, got %d", vResp.StatusCode)
	}
}

func TestConfigAndNodeCRUDCycle(t *testing.T) {
	baseURL, token, _, cleanup := setupTestServer(t)
	defer cleanup()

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

	// PATCH config clamps RAMCapMB
	pResp := doJSON(http.MethodPatch, "/api/v1/config", map[string]any{"ram_cap_mb": 4, "offline_mode": true})
	var cfg config.AppConfig
	_ = json.NewDecoder(pResp.Body).Decode(&cfg)
	_ = pResp.Body.Close()
	if pResp.StatusCode != http.StatusOK || cfg.RAMCapMB != config.MinRAMCapMB || !cfg.OfflineMode {
		t.Fatalf("unexpected patched config: status=%d cfg=%+v", pResp.StatusCode, cfg)
	}

	// Offline read-only guard rejects writes while offline_mode is true (Finding #17)
	offResp := doJSON(http.MethodPost, "/api/v1/nodes/folder", map[string]any{"drive": "normal", "name": "BlockedOffline"})
	_ = offResp.Body.Close()
	if offResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 while offline_mode=true, got %d", offResp.StatusCode)
	}
	// Disable offline mode before CRUD cycle
	onResp := doJSON(http.MethodPatch, "/api/v1/config", map[string]any{"offline_mode": false})
	_ = onResp.Body.Close()

	// Create folder
	cResp := doJSON(http.MethodPost, "/api/v1/nodes/folder", map[string]any{"drive": "normal", "name": "Projects"})
	var created struct {
		Node vfs.Node `json:"node"`
	}
	_ = json.NewDecoder(cResp.Body).Decode(&created)
	_ = cResp.Body.Close()
	if cResp.StatusCode != http.StatusCreated || created.Node.ID == "" {
		t.Fatalf("create folder failed: status=%d node=%+v", cResp.StatusCode, created.Node)
	}

	// Trash -> Restore -> Delete
	tResp := doJSON(http.MethodPost, "/api/v1/nodes/trash", map[string]any{"drive": "normal", "node_ids": []string{created.Node.ID}})
	_ = tResp.Body.Close()
	if tResp.StatusCode != http.StatusOK {
		t.Fatalf("trash failed: %d", tResp.StatusCode)
	}

	rResp := doJSON(http.MethodPost, "/api/v1/nodes/restore", map[string]any{"drive": "normal", "node_ids": []string{created.Node.ID}})
	_ = rResp.Body.Close()
	if rResp.StatusCode != http.StatusOK {
		t.Fatalf("restore failed: %d", rResp.StatusCode)
	}

	dResp := doJSON(http.MethodPost, "/api/v1/nodes/delete", map[string]any{"drive": "normal", "node_ids": []string{created.Node.ID}})
	_ = dResp.Body.Close()
	if dResp.StatusCode != http.StatusOK {
		t.Fatalf("delete failed: %d", dResp.StatusCode)
	}

	sResp := doJSON(http.MethodGet, "/api/v1/stats?drive=normal", nil)
	_ = sResp.Body.Close()
	if sResp.StatusCode != http.StatusOK {
		t.Fatalf("stats failed: %d", sResp.StatusCode)
	}
}

func TestWSHubAuthAndProgressThrottle(t *testing.T) {
	baseURL, token, srv, cleanup := setupTestServer(t)
	defer cleanup()

	wsURL := strings.Replace(baseURL, "http://", "ws://", 1) + "/ws?token=" + token
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}
	defer func() { _ = conn.Close() }()

	// Wait briefly for hub registration.
	deadline := time.Now().Add(time.Second)
	for srv.Hub().ClientCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	// Burst 10 transfer.progress frames -> throttle should allow only 1 within 250ms.
	for i := 0; i < 10; i++ {
		srv.Hub().Broadcast("transfer.progress", map[string]any{"bytes_done": i * 100})
	}
	srv.Hub().Broadcast("sync.status", map[string]any{"state": "idle"})

	_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	var received []WSEvent
	for len(received) < 2 {
		var ev WSEvent
		if err := conn.ReadJSON(&ev); err != nil {
			t.Fatalf("read ws event %d failed: %v", len(received), err)
		}
		if ev.Type == "network.status" {
			continue
		}
		received = append(received, ev)
	}
	if received[0].Type != "transfer.progress" || received[1].Type != "sync.status" {
		t.Fatalf("unexpected throttled event sequence: %+v", received)
	}
}
