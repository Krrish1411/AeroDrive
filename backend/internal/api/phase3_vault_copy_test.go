package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestPhase3RecursiveFolderCopyAndSelfGuard(t *testing.T) {
	baseURL, token, srv, cleanup := setupTestServer(t)
	defer cleanup()
	ctx := context.Background()
	db := srv.normalDB.DB()

	_, err := vfs.CreateFolder(ctx, db, "fld-src", "root", "Projects")
	if err != nil {
		t.Fatalf("create src folder: %v", err)
	}
	_, err = vfs.CreateFolder(ctx, db, "fld-sub", "fld-src", "Nested")
	if err != nil {
		t.Fatalf("create sub folder: %v", err)
	}
	_, err = vfs.CreateFolder(ctx, db, "fld-dst", "root", "Destination")
	if err != nil {
		t.Fatalf("create dst folder: %v", err)
	}
	_, err = db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at)
VALUES ('blob-rec-1', 'individual', 100, 1, 55, 256, 1, 0, 0, 1000)`)
	if err != nil {
		t.Fatalf("insert blob: %v", err)
	}
	_, err = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES ('file-rec-1', 'fld-sub', 'spec.pdf', 'file', 'application/pdf', 'doc', 256, 'blob-rec-1', 0, 1000, 1000)`)
	if err != nil {
		t.Fatalf("insert file: %v", err)
	}

	// Self-descendant copy must be rejected with 400
	badBody, _ := json.Marshal(map[string]any{
		"drive":            "normal",
		"node_ids":         []string{"fld-src"},
		"target_parent_id": "fld-sub",
	})
	badReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/nodes/copy", bytes.NewReader(badBody))
	badReq.Header.Set("Authorization", "Bearer "+token)
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatalf("self copy req: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 copying folder into descendant, got %d", badResp.StatusCode)
	}

	// Recursive copy into fld-dst must copy 3 nodes (fld-src, fld-sub, file-rec-1) & bump ref_count to 2
	okBody, _ := json.Marshal(map[string]any{
		"drive":            "normal",
		"node_ids":         []string{"fld-src"},
		"target_parent_id": "fld-dst",
	})
	okReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/nodes/copy", bytes.NewReader(okBody))
	okReq.Header.Set("Authorization", "Bearer "+token)
	okResp, err := http.DefaultClient.Do(okReq)
	if err != nil {
		t.Fatalf("recursive copy req: %v", err)
	}
	defer func() { _ = okResp.Body.Close() }()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for recursive folder copy, got %d", okResp.StatusCode)
	}
	var out struct {
		CopiedCount int `json:"copied_count"`
	}
	_ = json.NewDecoder(okResp.Body).Decode(&out)
	if out.CopiedCount != 3 {
		t.Fatalf("expected copied_count=3, got %d", out.CopiedCount)
	}
	var refCount int
	if err := db.QueryRowContext(ctx, `SELECT ref_count FROM blobs WHERE id = 'blob-rec-1'`).Scan(&refCount); err != nil {
		t.Fatalf("query ref_count: %v", err)
	}
	if refCount != 2 {
		t.Fatalf("expected blob ref_count=2, got %d", refCount)
	}
}

func TestPhase3VaultChangePassword(t *testing.T) {
	baseURL, token, srv, cleanup := setupTestServer(t)
	srv.vaultHolder = crypto.NewVaultKeyHolder(0, nil)
	defer cleanup()

	doPost := func(path string, payload any) *http.Response {
		b, _ := json.Marshal(payload)
		req, _ := http.NewRequest(http.MethodPost, baseURL+path, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST %s failed: %v", path, err)
		}
		return resp
	}

	rSetup := doPost("/api/v1/vault/setup", map[string]string{"password": "OldPassword123!"})
	_ = rSetup.Body.Close()
	if rSetup.StatusCode != http.StatusCreated {
		t.Fatalf("setup status=%d", rSetup.StatusCode)
	}

	rBad := doPost("/api/v1/vault/change-password", map[string]string{
		"current_password": "WrongPassword!",
		"new_password":     "NewPassword456!",
	})
	_ = rBad.Body.Close()
	if rBad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong current password, got %d", rBad.StatusCode)
	}

	rOK := doPost("/api/v1/vault/change-password", map[string]string{
		"current_password": "OldPassword123!",
		"new_password":     "NewPassword456!",
	})
	_ = rOK.Body.Close()
	if rOK.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on password change, got %d", rOK.StatusCode)
	}

	_ = doPost("/api/v1/vault/lock", map[string]any{}).Body.Close()

	rOld := doPost("/api/v1/vault/unlock", map[string]string{"password": "OldPassword123!"})
	_ = rOld.Body.Close()
	if rOld.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 unlocking with old password, got %d", rOld.StatusCode)
	}

	rNew := doPost("/api/v1/vault/unlock", map[string]string{"password": "NewPassword456!"})
	_ = rNew.Body.Close()
	if rNew.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 unlocking with new password, got %d", rNew.StatusCode)
	}
}
