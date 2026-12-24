package main

import (
	"bytes"
	"context"
	"database/sql"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/krrish1411/aerodrive/backend/internal/api"
	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/syncer"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func newCloudSyncWire(
	ctx context.Context,
	paths config.Paths,
	cfg *config.AppConfig,
	channelMgr *tg.ChannelManager,
	blobStore *tg.GotdBlobStore,
	vaultDB *vfs.VaultDB,
	getSrv func() *api.Server,
) *syncer.CloudSync {
	host, _ := os.Hostname()
	if host == "" {
		host = "aerodrive"
	}
	cs := syncer.NewCloudSync(host, func(drive string) {
		if cfg.OfflineMode || blobStore == nil || channelMgr == nil {
			return
		}
		syncCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()

		chID, _ := channelMgr.ActiveChannel(syncCtx)
		if chID == 0 {
			return
		}
		if drive == "vault" && (vaultDB == nil || !vaultDB.IsUnlocked()) {
			return
		}
		srv := getSrv()
		if srv != nil {
			srv.Hub().Broadcast("sync.status", map[string]any{"state": "syncing", "drive": drive})
		}

		var err error
		var lastMsgID int64
		if drive == "vault" {
			raw, rErr := os.ReadFile(paths.VaultDBPath())
			if rErr != nil {
				err = rErr
			} else {
				upCtx := tg.WithUploadMeta(syncCtx, "vault_vfs.vdb", "application/octet-stream")
				_, _, _, _, err = blobStore.CommitVolume(upCtx, "vfs_vault_snapshot", bytes.NewReader(raw))
			}
		} else {
			if srv != nil && srv.NormalDB() != nil {
				ndb := srv.NormalDB().DB()
				var nodeCount int
				_ = ndb.QueryRowContext(syncCtx, `SELECT COUNT(*) FROM nodes WHERE id != 'root'`).Scan(&nodeCount)
				var hasEverSynced string
				_ = ndb.QueryRowContext(syncCtx, `SELECT value FROM meta WHERE key = 'has_ever_synced_non_empty'`).Scan(&hasEverSynced)
				if nodeCount == 0 && hasEverSynced != "1" {
					log.Printf("aerodrive: sync: skipping empty normal VFS upload on fresh device")
					srv.Hub().Broadcast("sync.status", map[string]any{"state": "synced", "drive": drive})
					return
				}
				if nodeCount > 0 {
					_, _ = ndb.ExecContext(syncCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('has_ever_synced_non_empty', '1')`)
				}
				_, _ = ndb.ExecContext(syncCtx, "PRAGMA wal_checkpoint(TRUNCATE);")
			}
			raw, rErr := os.ReadFile(paths.NormalDBPath())
			if rErr != nil {
				err = rErr
			} else if enc, zErr := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault)); zErr != nil {
				err = zErr
			} else {
				compressed := enc.EncodeAll(raw, make([]byte, 0, len(raw)/2))
				_ = enc.Close()
				upCtx := tg.WithUploadMeta(syncCtx, "normal_vfs.db.zst", "application/zstd")
				var newMsgID int64
				_, _, _, newMsgID, err = blobStore.CommitVolume(upCtx, "vfs_snapshot", bytes.NewReader(compressed))
				lastMsgID = newMsgID
				if err == nil && newMsgID > 0 && srv != nil && srv.NormalDB() != nil {
					var vfsTopicRaw string
					_ = srv.NormalDB().DB().QueryRowContext(syncCtx, `SELECT value FROM meta WHERE key = ?`, tg.MetaTopicVFSID).Scan(&vfsTopicRaw)
					if vfsTopicID, pErr := strconv.Atoi(strings.TrimSpace(vfsTopicRaw)); pErr == nil && vfsTopicID > 0 {
						_, _ = blobStore.PruneRemoteVFSSnapshots(syncCtx, chID, vfsTopicID, 3)
					} else {
						pruneOldVFSSnapshots(syncCtx, srv.NormalDB().DB(), blobStore, drive, chID, newMsgID)
					}
				}
			}
		}

		if err != nil {
			log.Printf("aerodrive: vfs snapshot sync (%s) failed: %v", drive, err)
			if srv != nil {
				srv.Hub().Broadcast("sync.status", map[string]any{"state": "error", "drive": drive, "error": err.Error(), "last_sync_at": time.Now().Unix(), "vfs_msg_id": lastMsgID})
			}
			return
		}
		if srv != nil {
			srv.Hub().Broadcast("sync.status", map[string]any{"state": "synced", "drive": drive, "error": "", "last_sync_at": time.Now().Unix(), "vfs_msg_id": lastMsgID})
		}
	}, func(eventType string, payload any) {
		if srv := getSrv(); srv != nil {
			srv.Hub().Broadcast(eventType, payload)
		}
	})
	cs.SetDebounce(3*time.Second, 15*time.Second)
	return cs
}

func pruneOldVFSSnapshots(ctx context.Context, db *sql.DB, blobStore *tg.GotdBlobStore, drive string, chID, newMsgID int64) {
	if db == nil || blobStore == nil || newMsgID <= 0 {
		return
	}
	key := "vfs_normal_snapshot_msg_ids"
	if drive == "vault" {
		key = "vfs_vault_snapshot_msg_ids"
	}
	var raw string
	_ = db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&raw)
	var ids []int
	seen := make(map[int]bool)
	for _, part := range strings.Split(raw, ",") {
		if id, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if n := int(newMsgID); !seen[n] {
		ids = append(ids, n)
	}
	const keepCount = 3
	if len(ids) > keepCount {
		toDelete := ids[:len(ids)-keepCount]
		ids = ids[len(ids)-keepCount:]
		_ = blobStore.DeleteMessages(ctx, chID, toDelete)
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, strconv.Itoa(id))
	}
	_, _ = db.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`, key, strings.Join(parts, ","))
}
