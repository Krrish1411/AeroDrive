package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestOfflineReadOnlyGuard(t *testing.T) {
	baseURL, token, srv, cleanup := setupTestServer(t)
	defer cleanup()

	srv.SetNetworkOffline(true)

	// Local read succeeds with X-AeroDrive-Offline: true.
	req, _ := http.NewRequest(http.MethodGet, baseURL+"/api/v1/nodes?drive=normal", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET nodes offline failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("X-AeroDrive-Offline") != "true" {
		t.Fatalf("expected 200 OK with X-AeroDrive-Offline=true, got status=%d hdr=%q", resp.StatusCode, resp.Header.Get("X-AeroDrive-Offline"))
	}

	// Cloud-dependent routes return 503 ERR_OFFLINE_READ_ONLY.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/transfers/upload"},
		{http.MethodGet, "/api/v1/stream/normal/abc"},
		{http.MethodPost, "/api/v1/sync/push"},
	} {
		cReq, _ := http.NewRequest(tc.method, baseURL+tc.path, nil)
		cReq.Header.Set("Authorization", "Bearer "+token)
		cResp, err := http.DefaultClient.Do(cReq)
		if err != nil {
			t.Fatalf("%s %s failed: %v", tc.method, tc.path, err)
		}
		var env errorEnvelope
		_ = json.NewDecoder(cResp.Body).Decode(&env)
		_ = cResp.Body.Close()
		if cResp.StatusCode != http.StatusServiceUnavailable || env.Error.Code != "ERR_OFFLINE_READ_ONLY" {
			t.Fatalf("%s %s expected 503 ERR_OFFLINE_READ_ONLY, got %d %+v", tc.method, tc.path, cResp.StatusCode, env)
		}
	}
}
