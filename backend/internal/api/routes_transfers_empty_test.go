package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestUploadEmptyFileNormalAndVault(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(tmp, "normal.db"))
	if err != nil {
		t.Fatalf("open normal db: %v", err)
	}
	defer func() { _ = normalDB.Close() }()

	vaultDB := vfs.NewVaultDB(filepath.Join(tmp, "vault.vdb"))
	holder := crypto.NewVaultKeyHolder(0, nil)
	mk := bytes.Repeat([]byte{0x11}, 32)
	if err := holder.Unlock(mk); err != nil {
		t.Fatalf("unlock holder: %v", err)
	}
	if err := vaultDB.Unlock(ctx, mk); err != nil {
		t.Fatalf("unlock vault db: %v", err)
	}

	commitCalled := false
	srv, err := NewServer(Deps{
		Token:       "tok",
		Paths:       config.Paths{DataDir: tmp},
		NormalDB:    normalDB,
		VaultDB:     vaultDB,
		VaultHolder: holder,
		VaultKeyFn:  holder.CopyKey,
		CommitVol: func(_ context.Context, _ string, _ io.Reader) (string, int64, int64, int64, error) {
			commitCalled = true
			return "blob-should-not-happen", 1, 2, 3, nil
		},
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	defer func() { _ = srv.Shutdown(ctx) }()

	for _, drive := range []string{"normal", "vault"} {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, err := mw.CreateFormFile("file", "empty.txt")
		if err != nil {
			t.Fatalf("create form file: %v", err)
		}
		_ = fw
		_ = mw.Close()

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/transfers/upload?drive="+drive+"&name=empty.txt&size_bytes=0", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		srv.handleStreamUpload(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("drive=%s expected 201, got %d (%s)", drive, rec.Code, rec.Body.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode resp: %v", err)
		}
		nodeID, _ := resp["node_id"].(string)
		if nodeID == "" {
			t.Fatalf("drive=%s missing node_id", drive)
		}
		db := normalDB.DB()
		if drive == "vault" {
			db, _ = vaultDB.DB()
		}
		var sz int64
		if err := db.QueryRowContext(ctx, `SELECT size_bytes FROM nodes WHERE id = ?`, nodeID).Scan(&sz); err != nil {
			t.Fatalf("drive=%s query node: %v", drive, err)
		}
		if sz != 0 {
			t.Fatalf("drive=%s expected size_bytes=0, got %d", drive, sz)
		}
	}
	if commitCalled {
		t.Fatalf("expected zero-byte files to skip Telegram CommitVol")
	}
}
