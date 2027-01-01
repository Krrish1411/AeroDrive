package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/api"
	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/syncer"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

func startBackgroundJobs(
	ctx context.Context,
	cfg *config.AppConfig,
	normalDB *sql.DB,
	channelMgr *tg.ChannelManager,
	blobStore *tg.GotdBlobStore,
	userClient *tg.UserClient,
	cloudSync *syncer.CloudSync,
	srv *api.Server,
	syncPullFn func(context.Context) (tg.VFSPullResult, error),
) {
	if activeChID, _ := channelMgr.ActiveChannel(ctx); activeChID > 0 && !cfg.OfflineMode {
		if userClient != nil {
			userClient.Start(ctx)
		}
		go func() {
			bootCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			_, _ = syncPullFn(bootCtx)
			// Finding #3/#4: If local unsent changes were pending before previous exit, push them now.
			if readMetaInt64(bootCtx, normalDB, "dirty_normal") == 1 {
				cloudSync.FlushNow("normal")
			}
			if readMetaInt64(bootCtx, normalDB, "dirty_vault") == 1 {
				cloudSync.FlushNow("vault")
			}
			// Finding #7: Run 30-day trash auto-purge and drain pending Telegram message deletes with independent contexts.
			purgeCtx, purgeCancel := context.WithTimeout(ctx, 30*time.Second)
			srv.PurgeExpiredTrashAll(purgeCtx)
			purgeCancel()
			drainCtx, drainCancel := context.WithTimeout(ctx, 30*time.Second)
			srv.DrainPendingTelegramDeletes(drainCtx)
			drainCancel()
		}()
	}
	// Periodic 6-hour 30-day trash auto-purge (Finding #7).
	go func() {
		purgeTicker := time.NewTicker(6 * time.Hour)
		defer purgeTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-purgeTicker.C:
				pCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
				srv.PurgeExpiredTrashAll(pCtx)
				cancel()
			}
		}
	}()
	startAutoSyncWatcher(ctx, srv.IsOffline, normalDB, channelMgr, blobStore, userClient, syncPullFn, func(tCtx context.Context) {
		dCtx, cancel := context.WithTimeout(tCtx, 15*time.Second)
		defer cancel()
		srv.DrainPendingTelegramDeletes(dCtx)
	})
}

func detectUIDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	for _, c := range []string{
		filepath.Join(dir, "dist"),
		filepath.Join(dir, "..", "share", "aerodrive", "dist"),
	} {
		if info, statErr := os.Stat(filepath.Join(c, "index.html")); statErr == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}
