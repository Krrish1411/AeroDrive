package main

import (
	"bytes"
	"context"
	"database/sql"
	"log"
	"os"
	"path/filepath"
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
	_ *vfs.VaultDB,
	getSrv func() *api.Server,
	getThumbSyncer func() *tg.ThumbSyncer,
) *syncer.CloudSync {
	host, _ := os.Hostname()
	if host == "" {
		host = "aerodrive"
	}
	doFlush := func(drive, tier string) {
		srvCheck := getSrv()
		isOffline := cfg.OfflineMode
		if srvCheck != nil {
			isOffline = srvCheck.IsOffline()
		}
		if isOffline || blobStore == nil || channelMgr == nil {
			return
		}
		syncCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()

		chID, _ := channelMgr.ActiveChannel(syncCtx)
		if chID == 0 {
			return
		}
		if drive == "vault" {
			if _, stErr := os.Stat(paths.VaultDBPath()); stErr != nil {
				return
			}
		}
		srv := getSrv()
		if srv != nil {
			srv.Hub().Broadcast("sync.status", map[string]any{"state": "syncing", "drive": drive})
		}

		var err error
		var lastMsgID int64
		var ndb *sql.DB
		if srv != nil && srv.NormalDB() != nil {
			ndb = srv.NormalDB().DB()
		}
		genKey := "dirty_" + drive + "_gen"
		dirtyKey := "dirty_" + drive
		var startGen string
		if ndb != nil {
			_ = ndb.QueryRowContext(syncCtx, `SELECT value FROM meta WHERE key = ?`, genKey).Scan(&startGen)
		}
		nowUTC := time.Now().UTC()
		if tier == "" {
			tier = "daily"
		}
		snapName := vfs.FormatSnapshotFilename(drive, tier, nowUTC)

		if drive == "vault" {
			vhPath := filepath.Join(paths.DataDir, "vault_header.json")
			if vhRaw, vhErr := os.ReadFile(vhPath); vhErr == nil && len(vhRaw) > 0 {
				var uploadedHdr string
				if ndb != nil {
					_ = ndb.QueryRowContext(syncCtx, `SELECT value FROM meta WHERE key = 'last_pulled_vault_header_msg_id'`).Scan(&uploadedHdr)
				}
				if uploadedHdr == "" {
					hCtx := tg.WithUploadMeta(syncCtx, "vault_header.json", "application/json")
					if _, _, _, hMsgID, hErr := blobStore.CommitVolume(hCtx, "vfs_vault_snapshot", bytes.NewReader(vhRaw)); hErr == nil && hMsgID > 0 && ndb != nil {
						_, _ = ndb.ExecContext(syncCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_vault_header_msg_id', ?)`, strconv.FormatInt(hMsgID, 10))
					}
				}
			}
			raw, rErr := os.ReadFile(paths.VaultDBPath())
			if rErr != nil {
				err = rErr
			} else {
				upCtx := tg.WithUploadMeta(syncCtx, snapName, "application/octet-stream")
				var newVaultMsgID int64
				_, _, _, newVaultMsgID, err = blobStore.CommitVolume(upCtx, "vfs_vault_snapshot", bytes.NewReader(raw))
				lastMsgID = newVaultMsgID
				if err == nil && newVaultMsgID > 0 && ndb != nil {
					_, _ = ndb.ExecContext(syncCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_vault_msg_id', ?)`, strconv.FormatInt(newVaultMsgID, 10))
					maybeUploadWeeklySnapshot(syncCtx, ndb, blobStore, drive, nowUTC, raw)
					pruneRemoteSnapshotsBestEffort(syncCtx, ndb, blobStore, drive, chID, newVaultMsgID)
				}
			}
		} else {
			var gateReport vfs.IntegrityReport
			if ndb != nil {
				var nodeCount int
				_ = ndb.QueryRowContext(syncCtx, `SELECT COUNT(*) FROM nodes WHERE id != 'root'`).Scan(&nodeCount)
				var hasEverSynced string
				_ = ndb.QueryRowContext(syncCtx, `SELECT value FROM meta WHERE key = 'has_ever_synced_non_empty'`).Scan(&hasEverSynced)
				if nodeCount == 0 && hasEverSynced != "1" {
					log.Printf("aerodrive: sync: skipping empty normal VFS upload on fresh device")
					srv.Hub().Broadcast("sync.status", map[string]any{"state": "synced", "drive": drive})
					return
				}
				var gateErr error
				gateReport, gateErr = vfs.CheckPreUploadIntegrity(syncCtx, ndb)
				if gateErr != nil {
					log.Printf("aerodrive: sync: BLOCKED normal VFS upload by integrity gate (%s): %v", gateReport.BlockedReason, gateErr)
					srv.Hub().Broadcast("vfs.integrity_blocked", map[string]any{
						"drive": drive, "reason": gateReport.BlockedReason, "error": gateErr.Error(),
						"current_nodes": gateReport.CurrentNodes, "last_synced_nodes": gateReport.LastSyncedNodes,
					})
					srv.Hub().Broadcast("sync.status", map[string]any{"state": "error", "drive": drive, "error": gateErr.Error()})
					return
				}
				if nodeCount > 0 {
					_, _ = ndb.ExecContext(syncCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('has_ever_synced_non_empty', '1')`)
				}
				_, _ = ndb.ExecContext(syncCtx, `INSERT INTO meta (key, value) VALUES ('last_push_ts', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, strconv.FormatInt(time.Now().Unix(), 10))
				if getThumbSyncer != nil {
					if ts := getThumbSyncer(); ts != nil {
						ts.FlushNow(syncCtx)
					}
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
				upCtx := tg.WithUploadMeta(syncCtx, snapName, "application/zstd")
				var newMsgID int64
				_, _, _, newMsgID, err = blobStore.CommitVolume(upCtx, "vfs_snapshot", bytes.NewReader(compressed))
				lastMsgID = newMsgID
				if err == nil && newMsgID > 0 && ndb != nil {
					_ = vfs.RecordLastSyncedNodeCount(syncCtx, ndb, gateReport.CurrentNodes)
					_, _ = ndb.ExecContext(syncCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_normal_msg_id', ?)`, strconv.FormatInt(newMsgID, 10))
					maybeUploadWeeklySnapshot(syncCtx, ndb, blobStore, drive, nowUTC, compressed)
					pruneRemoteSnapshotsBestEffort(syncCtx, ndb, blobStore, drive, chID, newMsgID)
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
		if ndb != nil {
			var curGen string
			_ = ndb.QueryRowContext(syncCtx, `SELECT value FROM meta WHERE key = ?`, genKey).Scan(&curGen)
			if curGen == startGen {
				_, _ = ndb.ExecContext(syncCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, '0')`, dirtyKey)
			}
		}
		if srv != nil {
			srv.Hub().Broadcast("sync.status", map[string]any{"state": "synced", "drive": drive, "error": "", "last_sync_at": time.Now().Unix(), "vfs_msg_id": lastMsgID})
		}
	}

	cs := syncer.NewCloudSync(host, func(drive string) {
		doFlush(drive, "daily")
	}, func(eventType string, payload any) {
		if srv := getSrv(); srv != nil {
			srv.Hub().Broadcast(eventType, payload)
		}
	})
	cs.SetManualFlushHandler(func(drive string) {
		doFlush(drive, "manual")
	})
	cs.SetDebounce(3*time.Second, 15*time.Second)
	return cs
}

func maybeUploadWeeklySnapshot(ctx context.Context, db *sql.DB, blobStore *tg.GotdBlobStore, drive string, now time.Time, payload []byte) {
	if db == nil || blobStore == nil || len(payload) == 0 {
		return
	}
	yr, wk := now.UTC().ISOWeek()
	weekKey := strconv.Itoa(yr) + "-W" + strconv.Itoa(wk)
	metaKey := "last_weekly_snapshot_" + drive
	var lastWeek string
	_ = db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, metaKey).Scan(&lastWeek)
	if lastWeek == weekKey {
		return
	}
	weeklyName := vfs.FormatSnapshotFilename(drive, "weekly", now)
	kind := "vfs_snapshot"
	mime := "application/zstd"
	if drive == "vault" {
		kind = "vfs_vault_snapshot"
		mime = "application/octet-stream"
	}
	upCtx := tg.WithUploadMeta(ctx, weeklyName, mime)
	if _, _, _, msgID, err := blobStore.CommitVolume(upCtx, kind, bytes.NewReader(payload)); err == nil && msgID > 0 {
		_, _ = db.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`, metaKey, weekKey)
	}
}

func pruneRemoteSnapshotsBestEffort(ctx context.Context, db *sql.DB, blobStore *tg.GotdBlobStore, drive string, chID, newMsgID int64) {
	if db == nil || blobStore == nil || newMsgID <= 0 {
		return
	}
	topicKey := tg.MetaTopicNormalVFSID
	if drive == "vault" {
		topicKey = tg.MetaTopicVaultVFSID
	}
	var vfsTopicRaw string
	_ = db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, topicKey).Scan(&vfsTopicRaw)
	if vfsTopicID, pErr := strconv.Atoi(strings.TrimSpace(vfsTopicRaw)); pErr == nil && vfsTopicID > 0 {
		_, _ = blobStore.PruneRemoteVFSSnapshots(ctx, chID, vfsTopicID, drive)
		return
	}
}
