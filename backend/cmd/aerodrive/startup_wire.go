package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/api"
	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/syncer"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func backupAndResetMissingChannel(ctx context.Context, db *sql.DB, dbPath string) error {
	if err := vfs.CheckpointWALTruncate(ctx, db); err != nil {
		return fmt.Errorf("checkpoint before missing-channel backup: %w", err)
	}
	if rawDB, bErr := os.ReadFile(dbPath); bErr != nil {
		return fmt.Errorf("read db before missing-channel backup: %w", bErr)
	} else if len(rawDB) > 0 {
		bakPath := fmt.Sprintf("%s.bak.%d", dbPath, time.Now().Unix())
		if wErr := config.AtomicWriteFile(bakPath, rawDB, 0o600); wErr != nil {
			return fmt.Errorf("write missing-channel backup %s: %w", bakPath, wErr)
		}
	}
	if err := vfs.ResetNormalDriveData(ctx, db); err != nil {
		return fmt.Errorf("reset normal drive data: %w", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM meta WHERE key LIKE 'storage_channel_%' OR key LIKE 'topic_%' OR key LIKE 'last_pulled_%' OR key = 'has_ever_synced_non_empty'`); err != nil {
		return fmt.Errorf("clear channel meta: %w", err)
	}
	return nil
}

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
		// Initial sync pull + dirty flush + trash purge + pending delete drain
		// are executed once via StartNetMonitor's immediate online check (singleflight).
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
