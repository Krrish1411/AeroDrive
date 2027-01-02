package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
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
	getThumbSyncer func() *tg.ThumbSyncer,
) *syncer.CloudSync {
	host, _ := os.Hostname()
	if host == "" {
		host = "aerodrive"
	}
	var cs *syncer.CloudSync
	doFlush := func(drive, tier string) error {
		srvCheck := getSrv()
		isOffline := cfg.OfflineMode
		if srvCheck != nil {
			isOffline = srvCheck.IsOffline()
		}
		if isOffline || blobStore == nil || channelMgr == nil {
			return nil
		}
		syncCtx, cancel := context.WithTimeout(ctx, syncTimeoutForContext(ctx))
		defer cancel()

		chID, _ := channelMgr.ActiveChannel(syncCtx)
		if chID == 0 {
			return nil
		}
		if drive == "vault" {
			if _, stErr := os.Stat(paths.VaultDBPath()); stErr != nil {
				return nil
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
			if cErr := preUploadCheckVault(syncCtx, ndb, blobStore); cErr != nil {
				if cs != nil && strings.Contains(cErr.Error(), "ERR_VAULT_REMOTE_CONFLICT") {
					nowTs := time.Now().Unix()
					cs.AddConflicts([]syncer.Conflict{{
						ID:    "vault-remote-conflict",
						Drive: "vault",
						RowID: "vault_vfs.vdb",
						Local: syncer.DeltaEntry{
							Op:          "update",
							RowID:       "vault_vfs.vdb",
							PayloadJSON: "Local encrypted Vault snapshot",
							CreatedAt:   nowTs,
						},
						Remote: syncer.DeltaEntry{
							Op:          "update",
							RowID:       "vault_vfs.vdb",
							PayloadJSON: cErr.Error(),
							CreatedAt:   nowTs,
						},
					}})
				}
				if srv != nil {
					srv.Hub().Broadcast("sync.status", map[string]any{"state": "error", "drive": drive, "error": cErr.Error()})
				}
				return cErr
			}
			lastVaultMsgID := readMetaInt64Ctx(syncCtx, ndb, "last_pulled_vault_msg_id")
			maybeUploadVaultHeader(syncCtx, paths.DataDir, ndb, blobStore, lastVaultMsgID)
			raw, rErr := os.ReadFile(paths.VaultDBPath())
			if rErr != nil {
				err = rErr
			} else {
				upCtx := tg.WithUploadMeta(syncCtx, snapName, "application/octet-stream")
				var newVaultMsgID int64
				_, _, _, newVaultMsgID, err = blobStore.CommitVolume(upCtx, "vfs_vault_snapshot", bytes.NewReader(raw))
				lastMsgID = newVaultMsgID
				if err == nil && newVaultMsgID > 0 && ndb != nil {
					clearRestoreOverride(syncCtx, ndb, "vault")
					execMetaSet(syncCtx, ndb, "last_pulled_vault_msg_id", strconv.FormatInt(newVaultMsgID, 10))
					maybeUploadVaultHeader(syncCtx, paths.DataDir, ndb, blobStore, newVaultMsgID)
					maybeUploadWeeklySnapshot(syncCtx, ndb, blobStore, drive, nowUTC, raw)
					pruneRemoteSnapshotsBestEffort(syncCtx, ndb, blobStore, drive, chID, newVaultMsgID)
				}
			}
		} else {
			var gateReport vfs.IntegrityReport
			if ndb != nil {
				if mErr := preUploadCheckNormal(syncCtx, ndb, blobStore, paths.VaultDBPath(), vaultDB != nil && vaultDB.IsUnlocked()); mErr != nil {
					if srv != nil {
						srv.Hub().Broadcast("sync.status", map[string]any{"state": "error", "drive": drive, "error": mErr.Error()})
					}
					return mErr
				}
				var nodeCount int
				_ = ndb.QueryRowContext(syncCtx, `SELECT COUNT(*) FROM nodes WHERE id != 'root'`).Scan(&nodeCount)
				var hasEverSynced string
				_ = ndb.QueryRowContext(syncCtx, `SELECT value FROM meta WHERE key = 'has_ever_synced_non_empty'`).Scan(&hasEverSynced)
				if nodeCount == 0 && hasEverSynced != "1" {
					log.Printf("aerodrive: sync: skipping empty normal VFS upload on fresh device")
					if srv != nil {
						srv.Hub().Broadcast("sync.status", map[string]any{"state": "synced", "drive": drive})
					}
					return nil
				}
				var gateErr error
				gateReport, gateErr = vfs.CheckPreUploadIntegrity(syncCtx, ndb)
				if gateErr != nil {
					log.Printf("aerodrive: sync: BLOCKED normal VFS upload by integrity gate (%s): %v", gateReport.BlockedReason, gateErr)
					if srv != nil {
						srv.Hub().Broadcast("vfs.integrity_blocked", map[string]any{
							"drive": drive, "reason": gateReport.BlockedReason, "error": gateErr.Error(),
							"current_nodes": gateReport.CurrentNodes, "last_synced_nodes": gateReport.LastSyncedNodes,
						})
						srv.Hub().Broadcast("sync.status", map[string]any{"state": "error", "drive": drive, "error": gateErr.Error()})
					}
					return gateErr
				}
				if nodeCount > 0 {
					execMetaSet(syncCtx, ndb, "has_ever_synced_non_empty", "1")
				}
				pushTS := time.Now().Unix()
				execMetaUpsert(syncCtx, ndb, "last_push_ts", strconv.FormatInt(pushTS, 10))
				_, _ = ndb.ExecContext(syncCtx, `UPDATE nodes SET synced_at = ? WHERE COALESCE(synced_at, 0) = 0 AND COALESCE(updated_at, 0) <= ?`, pushTS, pushTS)
				if getThumbSyncer != nil {
					if ts := getThumbSyncer(); ts != nil {
						ts.FlushNow(syncCtx)
					}
				}
				if cpErr := vfs.CheckpointWALTruncate(syncCtx, ndb); cpErr != nil {
					log.Printf("aerodrive: sync: wal_checkpoint failed: %v", cpErr)
					return fmt.Errorf("wal checkpoint before snapshot upload: %w", cpErr)
				}
			}
			var raw []byte
			var rErr error
			if ndb != nil {
				tmpFile, tfErr := os.CreateTemp(paths.DataDir, "ad-snap-*.db")
				if tfErr != nil {
					rErr = fmt.Errorf("snapshot create temp: %w", tfErr)
				} else {
					tmpPath := tmpFile.Name()
					_ = tmpFile.Close()
					_ = os.Remove(tmpPath)
					defer func() { _ = os.Remove(tmpPath) }()
					if _, vErr := ndb.ExecContext(syncCtx, `VACUUM INTO ?`, tmpPath); vErr != nil {
						rErr = fmt.Errorf("snapshot vacuum into: %w", vErr)
					} else {
						_ = os.Chmod(tmpPath, 0o600)
						raw, rErr = os.ReadFile(tmpPath)
					}
				}
			} else {
				raw, rErr = os.ReadFile(paths.NormalDBPath())
			}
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
					clearRestoreOverride(syncCtx, ndb, "normal")
					if rErr := vfs.RecordLastSyncedNodeCount(syncCtx, ndb, gateReport.CurrentNodes); rErr != nil {
						log.Printf("aerodrive: sync: recordLastSyncedNodeCount failed: %v", rErr)
					}
					execMetaSet(syncCtx, ndb, "last_pulled_normal_msg_id", strconv.FormatInt(newMsgID, 10))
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
			return err
		}
		if ndb != nil {
			if _, err := ndb.ExecContext(syncCtx, `UPDATE meta SET value = '0' WHERE key = ? AND EXISTS (SELECT 1 FROM meta WHERE key = ? AND value = ?)`, dirtyKey, genKey, startGen); err != nil {
				log.Printf("aerodrive: sync: clear %s failed: %v", dirtyKey, err)
			}
		}
		if srv != nil {
			srv.Hub().Broadcast("sync.status", map[string]any{"state": "synced", "drive": drive, "error": "", "last_sync_at": time.Now().Unix(), "vfs_msg_id": lastMsgID})
		}
		return nil
	}

	cs = syncer.NewCloudSync(host, func(drive string) error {
		return doFlush(drive, "daily")
	}, func(eventType string, payload any) {
		if srv := getSrv(); srv != nil {
			srv.Hub().Broadcast(eventType, payload)
		}
	})
	cs.SetManualFlushHandler(func(drive string) error {
		return doFlush(drive, "manual")
	})
	cs.SetDebounce(3*time.Second, 15*time.Second)
	return cs
}

func maybeUploadWeeklySnapshot(ctx context.Context, db *sql.DB, blobStore *tg.GotdBlobStore, drive string, now time.Time, payload []byte) {
	if db == nil || blobStore == nil || len(payload) == 0 {
		return
	}
	yr, wk := now.UTC().ISOWeek()
	weekKey := fmt.Sprintf("%04d-W%02d", yr, wk)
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
		execMetaSet(ctx, db, metaKey, weekKey)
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
