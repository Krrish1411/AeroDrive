package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestPhase2StreamTicketScopedAndExpiring(t *testing.T) {
	baseURL, token, _, cleanup := setupTestServer(t)
	defer cleanup()

	reqBody, _ := json.Marshal(map[string]string{
		"drive":   "normal",
		"node_id": "node-ticket-1",
	})
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/stream/ticket", bytes.NewReader(reqBody))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("ticket request failed: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var out struct {
		Ticket    string `json:"ticket"`
		ExpiresAt int64  `json:"expires_at"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if out.Ticket == "" || out.ExpiresAt <= time.Now().Unix() {
		t.Fatalf("invalid ticket response: %+v", out)
	}

	// Ticket must pass auth for exact (normal, node-ticket-1) -> 404 node not found (NOT 401)
	r1, err := http.Get(baseURL + "/api/v1/stream/normal/node-ticket-1?ticket=" + out.Ticket)
	if err != nil {
		t.Fatalf("stream with valid ticket failed: %v", err)
	}
	_ = r1.Body.Close()
	if r1.StatusCode == http.StatusUnauthorized {
		t.Fatalf("expected valid ticket to pass auth, got 401")
	}

	// Ticket must be REJECTED (401) for a different nodeId
	r2, err := http.Get(baseURL + "/api/v1/stream/normal/other-node?ticket=" + out.Ticket)
	if err != nil {
		t.Fatalf("stream with wrong nodeId failed: %v", err)
	}
	_ = r2.Body.Close()
	if r2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for mismatched nodeId, got %d", r2.StatusCode)
	}

	// Ticket must be REJECTED (401) for a different drive
	r3, err := http.Get(baseURL + "/api/v1/stream/vault/node-ticket-1?ticket=" + out.Ticket)
	if err != nil {
		t.Fatalf("stream with wrong drive failed: %v", err)
	}
	_ = r3.Body.Close()
	if r3.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for mismatched drive, got %d", r3.StatusCode)
	}

	// Expired ticket must fail verification
	expiredTicket, _ := IssueStreamTicket(token, "normal", "node-ticket-1", time.Now().Add(-10*time.Minute))
	if VerifyStreamTicket(token, expiredTicket, "normal", "node-ticket-1", time.Now()) {
		t.Fatalf("expected expired ticket to fail verification")
	}
	r4, err := http.Get(baseURL + "/api/v1/stream/normal/node-ticket-1?ticket=" + expiredTicket)
	if err != nil {
		t.Fatalf("stream with expired ticket failed: %v", err)
	}
	_ = r4.Body.Close()
	if r4.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for expired ticket, got %d", r4.StatusCode)
	}

	t.Run("external purpose issues 4h ticket", func(t *testing.T) {
		extBody, _ := json.Marshal(map[string]string{
			"drive":   "normal",
			"node_id": "n1",
			"purpose": "external",
		})
		extReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/stream/ticket", bytes.NewReader(extBody))
		extReq.Header.Set("Authorization", "Bearer "+token)
		extResp, err := http.DefaultClient.Do(extReq)
		if err != nil {
			t.Fatalf("external ticket request failed: %v", err)
		}
		defer func() { _ = extResp.Body.Close() }()
		if extResp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", extResp.StatusCode)
		}
		var extOut struct {
			Ticket    string `json:"ticket"`
			ExpiresAt int64  `json:"expires_at"`
		}
		if err := json.NewDecoder(extResp.Body).Decode(&extOut); err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		now := time.Now()
		wantMin := now.Add(3*time.Hour + 55*time.Minute).Unix()
		wantMax := now.Add(4*time.Hour + 5*time.Minute).Unix()
		if extOut.ExpiresAt < wantMin || extOut.ExpiresAt > wantMax {
			t.Fatalf("expected expires_at around +4h, got %d (want %d..%d)", extOut.ExpiresAt, wantMin, wantMax)
		}
		if !VerifyStreamTicketBound(token, extOut.Ticket, "normal", "n1", 0, now) {
			t.Fatalf("expected external ticket to pass VerifyStreamTicketBound at epoch 0")
		}
		if VerifyStreamTicketBound(token, extOut.Ticket, "normal", "n1", 1, now) {
			t.Fatalf("expected external ticket to fail after authEpoch bump")
		}
	})
}
