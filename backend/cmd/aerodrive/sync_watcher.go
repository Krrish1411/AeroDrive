package main

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"sync"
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

// startAutoSyncWatcher listens for real-time VFS channel messages via userClient
// and falls back to polling #VFS-Index-Backups message headers every 60s (0 file bytes).
func startAutoSyncWatcher(
	ctx context.Context,
	cfg *config.AppConfig,
	db *sql.DB,
	channelMgr *tg.ChannelManager,
	blobStore *tg.GotdBlobStore,
	userClient *tg.UserClient,
	pullFn func(context.Context) (tg.VFSPullResult, error),
	onTickExtra func(context.Context),
) {
	if userClient != nil {
		var debounceMu sync.Mutex
		var debounceTimer *time.Timer
		userClient.SetVFSUpdateHandler(func(channelID, msgID int64, fileName string) {
			if cfg.OfflineMode || channelMgr == nil || db == nil || pullFn == nil {
				return
			}
			activeCh, _ := channelMgr.ActiveChannel(ctx)
			if activeCh <= 0 || activeCh != channelID {
				return
			}
			if fileName == "normal_vfs.db.zst" {
				if msgID <= readMetaInt64(ctx, db, "last_pulled_normal_msg_id") {
					return
				}
			} else if fileName == "vault_vfs.vdb" {
				if msgID <= readMetaInt64(ctx, db, "last_pulled_vault_msg_id") {
					return
				}
			}
			debounceMu.Lock()
			if debounceTimer != nil {
				debounceTimer.Stop()
			}
			debounceTimer = time.AfterFunc(400*time.Millisecond, func() {
				pullCtx, pCancel := context.WithTimeout(ctx, 25*time.Second)
				defer pCancel()
				_, _ = pullFn(pullCtx)
			})
			debounceMu.Unlock()
		})
	}

	go func() {
		ticker := time.NewTicker(15 * time.Second)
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
					vCtx, vCancel := context.WithTimeout(ctx, 12*time.Second)
					exists, _, _, reason := channelMgr.VerifyActiveChannel(vCtx)
					vCancel()
					if !exists && reason == "channel_missing" && pullFn != nil {
						pCtx, pCancel := context.WithTimeout(ctx, 15*time.Second)
						_, _ = pullFn(pCtx)
						pCancel()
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
