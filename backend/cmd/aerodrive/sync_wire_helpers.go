package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

func execMetaSet(ctx context.Context, db *sql.DB, key, value string) {
	if db == nil {
		return
	}
	if _, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`, key, value); err != nil {
		log.Printf("aerodrive: sync meta write (%s) failed: %v", key, err)
	}
}

func execMetaUpsert(ctx context.Context, db *sql.DB, key, value string) {
	if db == nil {
		return
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
		log.Printf("aerodrive: sync meta upsert (%s) failed: %v", key, err)
	}
}

func latestRemoteSnapshotMsgID(ctx context.Context, blobStore *tg.GotdBlobStore, drive string) (int64, error) {
	if blobStore == nil {
		return 0, nil
	}
	snaps, err := blobStore.ListRemoteSnapshots(ctx, drive)
	if err != nil {
		return 0, err
	}
	var maxID int64
	for _, s := range snaps {
		if s.MsgID > maxID {
			maxID = s.MsgID
		}
	}
	return maxID, nil
}

func readMetaInt64Ctx(ctx context.Context, db *sql.DB, key string) int64 {
	if db == nil {
		return 0
	}
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&raw); err != nil {
		return 0
	}
	v, _ := strconv.ParseInt(raw, 10, 64)
	return v
}

func hasRestoreOverride(ctx context.Context, ndb *sql.DB, drive string) bool {
	if ndb == nil {
		return false
	}
	key := "restore_override_" + drive
	var val string
	return ndb.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&val) == nil && val == "1"
}

func clearRestoreOverride(ctx context.Context, ndb *sql.DB, drive string) {
	if ndb == nil {
		return
	}
	execMetaSet(ctx, ndb, "restore_override_"+drive, "0")
}

func preUploadCheckNormal(ctx context.Context, ndb *sql.DB, blobStore *tg.GotdBlobStore, vaultDBPath string, vaultUnlocked bool) error {
	if ndb == nil || blobStore == nil {
		return nil
	}
	if hasRestoreOverride(ctx, ndb, "normal") {
		log.Printf("aerodrive: sync: Time Machine restore override active for normal drive; pushing restored snapshot")
		return nil
	}
	lastPulled := readMetaInt64Ctx(ctx, ndb, "last_pulled_normal_msg_id")
	remoteMsgID, err := latestRemoteSnapshotMsgID(ctx, blobStore, "normal")
	if err != nil {
		log.Printf("aerodrive: sync: pre-upload normal check failed: %v", err)
		return fmt.Errorf("pre-upload normal check: %w", err)
	}
	if remoteMsgID > lastPulled {
		log.Printf("aerodrive: sync: remote normal snapshot (%d) newer than local (%d); pulling and merging before upload", remoteMsgID, lastPulled)
		if _, pullErr := blobStore.PullLatestVFSSnapshots(ctx, ndb, vaultDBPath, vaultUnlocked); pullErr != nil {
			return fmt.Errorf("pre-upload normal merge: %w", pullErr)
		}
	}
	return nil
}

func preUploadCheckVault(ctx context.Context, ndb *sql.DB, blobStore *tg.GotdBlobStore) error {
	if ndb == nil || blobStore == nil {
		return nil
	}
	if hasRestoreOverride(ctx, ndb, "vault") {
		log.Printf("aerodrive: sync: Time Machine restore override active for vault drive; pushing restored snapshot")
		return nil
	}
	lastPulled := readMetaInt64Ctx(ctx, ndb, "last_pulled_vault_msg_id")
	remoteMsgID, err := latestRemoteSnapshotMsgID(ctx, blobStore, "vault")
	if err != nil {
		log.Printf("aerodrive: sync: pre-upload vault check failed: %v", err)
		return fmt.Errorf("pre-upload vault check: %w", err)
	}
	if remoteMsgID > lastPulled {
		log.Printf("aerodrive: sync: CONFLICT — remote vault snapshot (%d) newer than local (%d); aborting overwrite", remoteMsgID, lastPulled)
		return fmt.Errorf("ERR_VAULT_REMOTE_CONFLICT: remote snapshot %d is newer than local %d", remoteMsgID, lastPulled)
	}
	return nil
}

func syncTimeoutForContext(parent context.Context) time.Duration {
	if parent != nil && parent.Err() != nil {
		return 12 * time.Second
	}
	return 45 * time.Second
}

// maybeUploadVaultHeader uploads vault_header.json when missing remotely, when its SHA-256
// changed (password rotation), when dirty_vault_header='1', or when it lags >25 snapshots behind.
func maybeUploadVaultHeader(ctx context.Context, dataDir string, ndb *sql.DB, blobStore *tg.GotdBlobStore, latestVaultMsgID int64) {
	if blobStore == nil || ndb == nil {
		return
	}
	vhPath := filepath.Join(dataDir, "vault_header.json")
	vhRaw, err := os.ReadFile(vhPath)
	if err != nil || len(vhRaw) == 0 {
		return
	}
	sum := sha256.Sum256(vhRaw)
	hashHex := hex.EncodeToString(sum[:])

	var uploadedHdr, uploadedHash, dirtyHdr string
	_ = ndb.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'last_pulled_vault_header_msg_id'`).Scan(&uploadedHdr)
	_ = ndb.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'last_uploaded_vault_header_hash'`).Scan(&uploadedHash)
	_ = ndb.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'dirty_vault_header'`).Scan(&dirtyHdr)
	uploadedHdrMsgID, _ := strconv.ParseInt(uploadedHdr, 10, 64)

	needsUpload := uploadedHdr == "" ||
		uploadedHash != hashHex ||
		dirtyHdr == "1" ||
		(latestVaultMsgID > 0 && uploadedHdrMsgID > 0 && latestVaultMsgID-uploadedHdrMsgID > 25)
	if !needsUpload {
		return
	}
	hCtx := tg.WithUploadMeta(ctx, "vault_header.json", "application/json")
	_, _, _, hMsgID, hErr := blobStore.CommitVolume(hCtx, "vfs_vault_snapshot", bytes.NewReader(vhRaw))
	if hErr != nil {
		log.Printf("aerodrive: sync: upload vault_header.json failed: %v", hErr)
		return
	}
	if hMsgID > 0 {
		execMetaSet(ctx, ndb, "last_pulled_vault_header_msg_id", strconv.FormatInt(hMsgID, 10))
		execMetaSet(ctx, ndb, "last_uploaded_vault_header_hash", hashHex)
		execMetaSet(ctx, ndb, "dirty_vault_header", "0")
	}
}
