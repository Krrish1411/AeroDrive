package main

import (
	"bytes"
	"context"
	"log"
	"os"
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
		srv := getSrv()
		if srv != nil {
			srv.Hub().Broadcast("sync.status", map[string]any{"state": "syncing", "drive": drive})
		}

		var err error
		if drive == "vault" {
			if vaultDB == nil || !vaultDB.IsUnlocked() {
				return
			}
			raw, rErr := os.ReadFile(paths.VaultDBPath())
			if rErr != nil {
				err = rErr
			} else {
				upCtx := tg.WithUploadMeta(syncCtx, "vault_vfs.vdb", "application/octet-stream")
				_, _, _, _, err = blobStore.CommitVolume(upCtx, "vfs_vault_snapshot", bytes.NewReader(raw))
			}
		} else {
			raw, rErr := os.ReadFile(paths.NormalDBPath())
			if rErr != nil {
				err = rErr
			} else if enc, zErr := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault)); zErr != nil {
				err = zErr
			} else {
				compressed := enc.EncodeAll(raw, make([]byte, 0, len(raw)/2))
				_ = enc.Close()
				upCtx := tg.WithUploadMeta(syncCtx, "normal_vfs.db.zst", "application/zstd")
				_, _, _, _, err = blobStore.CommitVolume(upCtx, "vfs_snapshot", bytes.NewReader(compressed))
			}
		}

		if err != nil {
			log.Printf("aerodrive: vfs snapshot sync (%s) failed: %v", drive, err)
			if srv != nil {
				srv.Hub().Broadcast("sync.status", map[string]any{"state": "error", "drive": drive, "error": err.Error()})
			}
			return
		}
		if srv != nil {
			srv.Hub().Broadcast("sync.status", map[string]any{"state": "synced", "drive": drive})
		}
	}, func(eventType string, payload any) {
		if srv := getSrv(); srv != nil {
			srv.Hub().Broadcast(eventType, payload)
		}
	})
	cs.SetDebounce(3*time.Second, 15*time.Second)
	return cs
}
