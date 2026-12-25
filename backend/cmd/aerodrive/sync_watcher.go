package main

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

func readMetaInt64(ctx context.Context, db *sql.DB, key string) int64 {
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&raw); err != nil {
		return 0
	}
	v, _ := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	return v
}

// startAutoSyncWatcher polls #VFS-Index-Backups message headers every 20s (0 file bytes)
// and triggers pullFn only when a newer remote snapshot msgID appears.
func startAutoSyncWatcher(
	ctx context.Context,
	cfg *config.AppConfig,
	db *sql.DB,
	channelMgr *tg.ChannelManager,
	blobStore *tg.GotdBlobStore,
	pullFn func(context.Context) (tg.VFSPullResult, error),
	onTickExtra func(context.Context),
) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if cfg.OfflineMode || blobStore == nil || channelMgr == nil || db == nil {
					continue
				}
				if chID, _ := channelMgr.ActiveChannel(ctx); chID <= 0 {
					continue
				}
				tickCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
				latestN, latestV, err := blobStore.CheckLatestRemoteVFSMsgIDs(tickCtx)
				cancel()
				if err != nil {
					if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
						continue
					}
					continue
				}
				lastN := readMetaInt64(ctx, db, "last_pulled_normal_msg_id")
				lastV := readMetaInt64(ctx, db, "last_pulled_vault_msg_id")
				if (latestN > 0 && latestN > lastN) || (latestV > 0 && latestV > lastV) {
					pullCtx, pCancel := context.WithTimeout(ctx, 30*time.Second)
					_, _ = pullFn(pullCtx)
					pCancel()
				}
				if onTickExtra != nil {
					onTickExtra(ctx)
				}
			}
		}
	}()
}
