package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestR02_ZipBundleCommitRejectsStaleVaultEpochAndRollsBack(t *testing.T) {
	ndb, err := vfs.OpenNormalDB(context.Background(), filepath.Join(t.TempDir(), "r02.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	holder := crypto.NewVaultKeyHolder(0, nil)
	mk := make([]byte, 32)
	for i := range mk {
		mk[i] = byte(i + 1)
	}
	holder.Unlock(mk)
	defer holder.Lock("test")

	var mu sync.Mutex
	var deleted []vfs.TelegramBlobRef
	srv := &Server{
		vaultDeps:    vaultDeps{vaultHolder: holder},
		runtimeState: runtimeState{hub: NewWSHub()},
		tgDeps: tgDeps{
			deleteMsgs: func(_ context.Context, chID int64, msgIDs []int) error {
				mu.Lock()
				for _, mid := range msgIDs {
					deleted = append(deleted, vfs.TelegramBlobRef{ChannelID: chID, MessageID: int64(mid)})
				}
				mu.Unlock()
				return nil
			},
		},
	}

	startEpoch := srv.VaultEpoch()
	srv.BumpVaultEpoch()

	rec := httptest.NewRecorder()
	srv.commitZipBundleUpload(rec, zipBundleCommitParams{
		ctx:             context.Background(),
		db:              db,
		drive:           "vault",
		jobID:           "job-r02-zip",
		parentID:        vfs.VaultRootID,
		zipFolderID:     "zf-r02",
		bundleName:      "secret-bundle",
		blobID:          "blob-r02",
		blobKind:        "vault_volume",
		chatID:          100123,
		topicID:         42,
		msgID:           999,
		zipBytes:        128,
		totalSize:       64,
		isEnc:           1,
		startVaultEpoch: startEpoch,
	})

	if rec.Code != http.StatusLocked {
		t.Fatalf("expected 423 Locked, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err == nil && resp.Error.Code != "" && resp.Error.Code != "ERR_VAULT_LOCKED" {
		t.Fatalf("expected ERR_VAULT_LOCKED, got %q", resp.Error.Code)
	}

	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM nodes WHERE id = 'zf-r02'`).Scan(&count); err != nil {
		t.Fatalf("count nodes: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 committed nodes on stale epoch, got %d", count)
	}
	mu.Lock()
	gotDeleted := len(deleted)
	mu.Unlock()
	if gotDeleted != 1 || deleted[0].MessageID != 999 {
		t.Fatalf("expected orphan Telegram blob 999 deleted, got %+v", deleted)
	}
}

func TestR02_LocalDirZipCommitRejectsWhenVaultGuardFails(t *testing.T) {
	ndb, err := vfs.OpenNormalDB(context.Background(), filepath.Join(t.TempDir(), "r02_2.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	err = commitLocalDirZipTx(context.Background(), db, localDirZipCommit{
		zipNodeID:  "zf-dir-r02",
		parentID:   vfs.VaultRootID,
		bundleName: "dir-secret",
		blobID:     "blob-dir-r02",
		blobKind:   "vault_volume",
		chatID:     -1001,
		topicID:    2,
		msgID:      777,
		zipBytes:   100,
		totalSize:  50,
		isEnc:      1,
		vaultGuard: func() bool { return false },
	})
	if !errors.Is(err, crypto.ErrVaultLocked) {
		t.Fatalf("expected ErrVaultLocked, got %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM nodes WHERE id = 'zf-dir-r02'`).Scan(&count); err != nil {
		t.Fatalf("count nodes: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 committed nodes, got %d", count)
	}
}

func TestR02_CommitMultiPartRejectsStaleVaultEpochAndRollsBack(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "vault_test.db")
	ndb, err := vfs.OpenNormalDB(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	holder := crypto.NewVaultKeyHolder(0, nil)
	mk := make([]byte, 32)
	holder.Unlock(mk)
	defer holder.Lock("test")

	srv := &Server{vaultDeps: vaultDeps{vaultHolder: holder}, runtimeState: runtimeState{hub: NewWSHub()}}
	startEpoch := srv.VaultEpoch()
	srv.BumpVaultEpoch()

	rolledBack := false
	_, err = srv.commitMultiPartUpload(context.Background(), multiPartUploadReq{
		drive:           "vault",
		parentID:        vfs.VaultRootID,
		fileName:        "big.bin",
		mimeType:        "application/octet-stream",
		cat:             "other",
		db:              db,
		startVaultEpoch: startEpoch,
	}, "node-mp-r02", "grp-mp-r02", "vault_volume", 1, 100, []uploadedPartInfo{
		{nodeID: "node-mp-r02", blobID: "blob-mp-r02", chatID: -1, topicID: 1, msgID: 55, plainBytes: 100, partIdx: 0},
	}, func() { rolledBack = true })

	if !errors.Is(err, crypto.ErrVaultLocked) {
		t.Fatalf("expected ErrVaultLocked, got %v", err)
	}
	if !rolledBack {
		t.Fatalf("expected rollback callback to run")
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM nodes WHERE id = 'node-mp-r02'`).Scan(&count); err != nil {
		t.Fatalf("count nodes: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 committed nodes, got %d", count)
	}
}

func TestR02_DirFileUploadParamsIncludesStartVaultEpoch(t *testing.T) {
	p := dirFileUploadParams{startVaultEpoch: 42}
	if p.startVaultEpoch != 42 {
		t.Fatalf("expected startVaultEpoch 42, got %d", p.startVaultEpoch)
	}
	// Compile-time check that multiPartUploadReq accepts startVaultEpoch from dirFileUploadParams.
	r := multiPartUploadReq{startVaultEpoch: p.startVaultEpoch}
	if r.startVaultEpoch != 42 || !strings.Contains("startVaultEpoch", "Epoch") {
		t.Fatalf("unexpected epoch %d", r.startVaultEpoch)
	}
}
