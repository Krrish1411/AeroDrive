package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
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

func consumeRestoreOverride(ctx context.Context, ndb *sql.DB, drive string) bool {
	if ndb == nil {
		return false
	}
	key := "restore_override_" + drive
	var val string
	if err := ndb.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&val); err != nil || val != "1" {
		return false
	}
	execMetaSet(ctx, ndb, key, "0")
	return true
}

func preUploadCheckNormal(ctx context.Context, ndb *sql.DB, blobStore *tg.GotdBlobStore, vaultDBPath string, vaultUnlocked bool) error {
	if ndb == nil || blobStore == nil {
		return nil
	}
	if consumeRestoreOverride(ctx, ndb, "normal") {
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
	if consumeRestoreOverride(ctx, ndb, "vault") {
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
