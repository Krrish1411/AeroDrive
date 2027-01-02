package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"sync"
	"syscall"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/api"
	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/mount"
	"github.com/krrish1411/aerodrive/backend/internal/pcsync"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const (
	appVersion  = config.AppVersion
	defaultPort = 18420
)

func main() {
	if err := run(); err != nil {
		log.Printf("aerodrive: %v", err)
		os.Exit(1)
	}
}

func run() error {
	dataDir := flag.String("data-dir", "", "Override application data directory")
	port := flag.Int("port", defaultPort, "Loopback HTTP/WS port (0 for random free port)")
	ramCapMB := flag.Int("ram-cap-mb", 0, "Override RAM budget limit in MB (32..2048)")
	safeGPU := flag.Bool("safe-gpu", false, "Enable safe GPU fallback mode for desktop shell")
	offline := flag.Bool("offline", false, "Start in offline read-only mode")
	uiDir := flag.String("ui-dir", "", "Optional directory containing built frontend dist assets")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	paths, err := config.ResolvePaths(*dataDir)
	if err != nil {
		return fmt.Errorf("main.run: resolve paths: %w", err)
	}
	releaseInstance := claimSingleEngineInstance(paths.DataDir)
	defer releaseInstance()

	cfg, err := config.Load(paths)
	if err != nil {
		return fmt.Errorf("main.run: load config: %w", err)
	}

	if *ramCapMB > 0 {
		cfg.RAMCapMB = *ramCapMB
	}
	if *safeGPU {
		cfg.SafeGPUFallback = true
	}
	if *offline {
		cfg.OfflineMode = true
	}
	cfg.Sanitize()

	if err := config.Save(paths, cfg); err != nil {
		return fmt.Errorf("main.run: save config: %w", err)
	}
	debug.SetMemoryLimit(int64(cfg.RAMCapMB) << 20)
	sweepOrphanTempFiles()

	dbs, err := openAppDatabases(ctx, paths)
	if err != nil {
		return err
	}
	defer dbs.Close()
	normalDB := dbs.normalDB
	localDB := dbs.localDB
	vaultDB := dbs.vaultDB

	token, err := api.GenerateLaunchToken()
	if err != nil {
		return fmt.Errorf("main.run: launch token: %w", err)
	}

	thumbCache := thumbs.NewThumbCache(paths.ThumbCacheDir(), int64(cfg.LocalCacheCapMB)<<20, thumbs.DefaultVaultRAMBytes)
	var srv *api.Server
	vaultHolder := crypto.NewVaultKeyHolder(time.Duration(cfg.VaultAutoLockMinutes)*time.Minute, func(reason string) {
		if srv != nil {
			srv.WipeVaultRuntimeState(reason)
			return
		}
		_ = vaultDB.Lock()
		thumbCache.WipeVaultCache()
	})
	wireVaultBeforeLock(vaultHolder, func() *api.Server { return srv })

	resolvedUIDir := *uiDir
	if resolvedUIDir == "" {
		resolvedUIDir = detectUIDir()
	}

	broadcast := func(eventType string, payload any) {
		if srv != nil {
			srv.Hub().Broadcast(eventType, payload)
		}
	}
	secretStore := secrets.NewStore(paths.DataDir)
	storeMu := &sync.Mutex{}
	gotdBackend := tg.NewGotdAuthBackend(secretStore, storeMu)
	authMgr := tg.NewAuthManager(secretStore, storeMu, gotdBackend)
	limiter := tg.NewWorkerLimiter(broadcast)
	tg.SetFloodWaitObserver(func(d time.Duration) { limiter.RecordFloodWait(d) })
	pool := tg.NewWorkerPool(cfg.TransferMode, limiter)
	qrMgr := tg.NewQRLoginManager(authMgr, broadcast)

	mountAdapter := mount.NewAdapter(cfg.MountInPlaceCapMB, cfg.ShowMountEditWarning, broadcast)
	mountCache := mount.NewIdleFreeingLRUCache(cfg.MountLRUCacheMB, 0, 0)
	mountMgr := mount.NewManager(normalDB, vaultDB, vaultHolder, mountAdapter, mountCache)
	mountMgr.SetVaultEpochFn(func() uint64 { if srv != nil { return srv.VaultEpoch() }; return 0 })
	blobStore := tg.NewGotdBlobStore(secretStore, storeMu, pool, normalDB.DB())
	channelMgr := tg.NewChannelManager(secretStore, storeMu, normalDB.DB())
	var userClient *tg.UserClient
	userClient = tg.NewUserClient(secretStore, storeMu, func() {
		handleSessionExpired(vaultHolder, func() *api.Server { return srv }, func() *tg.UserClient { return userClient }, authMgr)
	})
	defer userClient.Close()
	blobStore.SetUserClient(userClient)
	blobStore.SetVaultUnlockedFn(vaultHolder.IsUnlocked)
	channelMgr.SetUserClient(userClient)
	gotdBackend.SetUserClient(userClient)
	botMgr := tg.NewBotManager(secretStore, storeMu, pool, &tg.HTTPBotProvisioner{UserClient: userClient, MetaDB: normalDB.DB(), StorageChannelID: func(c context.Context) int64 { id, _ := channelMgr.ActiveChannel(c); return id }})
	_ = botMgr.HydratePool()
	mountMgr.SetBlobFetcher(blobStore)

	var thumbSyncer *tg.ThumbSyncer
	cloudSync := newCloudSyncWire(ctx, paths, &cfg, channelMgr, blobStore, vaultDB, func() *api.Server { return srv }, func() *tg.ThumbSyncer { return thumbSyncer })
	cloudSync.SetConflictDB(localDB.DB())
	cloudSync.SetOnMarkDirty(func(d string) {
		if err := vfs.MarkDriveDirtyDB(context.Background(), normalDB.DB(), d); err != nil {
			log.Printf("aerodrive: markDriveDirtyDB(%s): %v", d, err)
		}
	})
	defer cloudSync.Stop()

	packMgr := thumbs.NewActivePackManager(paths.ThumbCacheDir())
	thumbSyncer = tg.NewThumbSyncer(blobStore, normalDB, vaultDB, packMgr, cloudSync)
	thumbSyncer.SetVaultKeyFn(vaultHolder.CopyKey)
	thumbSyncer.SetVaultEpochFn(func() uint64 { if srv != nil { return srv.VaultEpoch() }; return 0 })
	thumbSyncer.SetPackInvalidateFn(api.InvalidatePackCache)
	thumbSyncer.SetDeleteQueueFn(func(chID, msgID int64) {
		_, _ = localDB.DB().Exec(`INSERT OR IGNORE INTO pending_tg_deletes (channel_id, message_id, created_at) VALUES (?, ?, ?)`, chID, msgID, time.Now().Unix())
	})
	defer thumbSyncer.Stop()
	syncPullFn := func(pCtx context.Context) (tg.VFSPullResult, error) {
		if srv != nil {
			srv.Hub().Broadcast("sync.status", map[string]any{"state": "pulling"})
		}
		res, pErr := blobStore.PullLatestVFSSnapshots(pCtx, normalDB.DB(), paths.VaultDBPath(), vaultDB.IsUnlocked())
		if len(res.Conflicts) > 0 && cloudSync != nil { cloudSync.AddConflicts(res.Conflicts) }
		if res.ChannelMissing {
			if err := backupAndResetMissingChannel(pCtx, normalDB.DB(), paths.NormalDBPath()); err != nil {
				log.Printf("aerodrive: missing-channel backup/reset aborted: %v", err)
			}
			if srv != nil {
				srv.Hub().Broadcast("storage.channel_missing", map[string]any{"reason": "Telegram storage channel was deleted or is no longer accessible."})
				srv.Hub().Broadcast("sync.status", map[string]any{"state": "error", "error": "Storage channel not found", "last_sync_at": 0})
			}
			return res, pErr
		}
		if srv != nil {
			if pErr != nil {
				srv.Hub().Broadcast("sync.status", map[string]any{"state": "error", "error": pErr.Error()})
			} else {
				pulled := res.NormalMsgID > 0 || res.VaultRestored || res.RestoredNodes > 0
				srv.Hub().Broadcast("sync.status", map[string]any{
					"state":          "synced",
					"error":          "",
					"last_sync_at":   time.Now().Unix(),
					"vfs_msg_id":     res.NormalMsgID,
					"restored_nodes": res.RestoredNodes,
					"vault_restored": res.VaultRestored,
					"pulled":         pulled,
				})
				if pulled {
					srv.Hub().Broadcast("drive.refresh", map[string]any{
						"drive":  "normal",
						"reason": "sync_pull",
					})
					if res.VaultRestored {
						srv.Hub().Broadcast("drive.refresh", map[string]any{
							"drive":  "vault",
							"reason": "sync_pull",
						})
					}
				}
			}
		}
		return res, pErr
	}

	pcUploader := newPCSyncUploader(normalDB, localDB, blobStore, cloudSync, func() *api.Server { return srv })
	defer pcUploader.Close()
	pcSync, pcErr := pcsync.NewFolderWatcher(localDB.DB(), 0, pcUploader.HandleFileReady)
	if pcErr == nil {
		pcSync.SetMountPointProvider(func() string { return mountMgr.Status().MountPoint })
		mountMgr.SetSyncFoldersProvider(func() []string { return pcSync.FolderPaths(ctx) })
		pcSync.SetOnDirReady(makePCSyncDirHandler(normalDB, cloudSync, func() *api.Server { return srv }))
		pcSync.SetOnRemove(makePCSyncRemoveHandler(ctx, normalDB, localDB, cloudSync, func() *api.Server { return srv }))
		pcSync.SetOnFolderRemoved(func(id string) { pcUploader.CancelFolder(id); pcUploader.ClearFolderState(context.Background(), id) })
		pcSync.SetOnRootMissing(func(f pcsync.SyncFolder) { pcUploader.CancelFolder(f.ID); log.Printf("pcsync: watched root missing: %s", f.LocalPath) })
		_ = pcSync.LoadAndWatch(ctx)
		pcSync.Start(); go func() { _, _ = pcSync.ScanNow(ctx) }()
	} else {
		log.Printf("aerodrive: pcsync disabled: %v", pcErr)
	}

	srv, err = api.NewServer(api.Deps{
		Version: appVersion, Token: token, UIDir: resolvedUIDir, Paths: paths, Config: cfg,
		NormalDB: normalDB, LocalDB: localDB, VaultDB: vaultDB, VaultHolder: vaultHolder,
		VaultKeyFn: vaultHolder.CopyKey, Secrets: secretStore, ThumbCache: thumbCache,
		ThumbSync: thumbSyncer.SyncThumbnail, ThumbPrune: thumbSyncer.PruneDeletedThumbnails,
		VaultThumbWipe: thumbSyncer.WipeVaultMemory, VaultThumbFlush: thumbSyncer.FlushVaultNow,
		SyncPullFn: syncPullFn, ListSnapshots: blobStore.ListRemoteSnapshots,
		RestoreSnapshot: func(rCtx context.Context, drive string, msgID int64) (int, error) {
			return blobStore.RestoreRemoteSnapshotByMsgID(rCtx, drive, msgID, normalDB.DB(), paths.VaultDBPath(), vaultDB.IsUnlocked())
		},
		ProbeChannelFiles: blobStore.ProbeChannelHasFiles,
		AuthMgr: authMgr, QRMgr: qrMgr, BotMgr: botMgr, BlobFetcher: blobStore,
		CommitVol: blobStore.CommitVolume, DeleteMessages: blobStore.DeleteMessages,
		PostOpsEvent: blobStore.PostOpsEvent, PostOpsEventWithKey: blobStore.PostOpsEventWithKey, RebuildFromTG: blobStore.RebuildDriveFromTelegram,
		StartTGClient: userClient.Start, ResetTGClient: userClient.Reset, SetTransferMode: pool.SetMode, CloudSync: cloudSync, PCSync: pcSync,
		MountMgr: mountMgr, ChannelMgr: channelMgr,
	})
	if err != nil {
		return fmt.Errorf("main.run: new server: %w", err)
	}
	srv.SetMountPolicyFunc(mountAdapter.SetPolicy)
	srv.SetPCSyncUploader(pcUploader); srv.SetShutdownTrigger(stop)
	mountMgr.SetWriteHooks(mount.WriteHooks{
		CommitVolume:   blobStore.CommitVolume,
		MarkDirty:      func(d string) { cloudSync.MarkDirty(d) },
		PersistVault:   func(pCtx context.Context) { if err := srv.PersistVaultIfUnlocked(pCtx); err != nil { log.Printf("mount: persist vault failed: %v", err) } },
		RefreshUI:      func(d string) { srv.Hub().Broadcast("drive.refresh", map[string]any{"drive": d}) },
		ReportTransfer: func(p map[string]any) { srv.Hub().Broadcast("transfer.progress", p) },
		EnqueueThumb:   makeFuseThumbHook(ctx, normalDB, vaultDB, vaultHolder, func() uint64 { if srv != nil { return srv.VaultEpoch() }; return 0 }, blobStore, thumbCache, thumbSyncer, func() *api.Server { return srv }),
		DeleteMessages: blobStore.DeleteMessages, QueueDelete: func(chID, msgID int64) { _, _ = localDB.DB().Exec(`INSERT OR IGNORE INTO pending_tg_deletes (channel_id, message_id, created_at) VALUES (?, ?, ?)`, chID, msgID, time.Now().Unix()) },
	})

	addr, err := srv.Start(*port)
	if err != nil {
		return fmt.Errorf("main.run: start server: %w", err)
	}
	srv.StartNetMonitor(ctx, 3*time.Second)
	startBackgroundJobs(ctx, &cfg, normalDB.DB(), channelMgr, blobStore, userClient, cloudSync, srv, syncPullFn)
	if cfg.AutoMountOnStartup && mountMgr != nil {
		go func() {
			if mErr := mountMgr.Mount(""); mErr != nil {
				log.Printf("aerodrive: auto-mount on startup skipped: %v", mErr)
			} else {
				log.Printf("aerodrive: auto-mounted drive on startup")
			}
		}()
	}

	tcpAddr, _ := addr.(*net.TCPAddr)
	boundPort := *port
	if tcpAddr != nil {
		boundPort = tcpAddr.Port
	}
	readyLine, _ := json.Marshal(map[string]any{
		"event":   "AERODRIVE_READY",
		"url":     "http://" + addr.String(),
		"port":    boundPort,
		"token":   token,
		"version": config.AppVersion,
	})
	fmt.Println(string(readyLine))
	log.Printf("AeroDrive %s listening on http://%s (ram_cap_mb=%d offline=%t)", appVersion, addr.String(), cfg.RAMCapMB, cfg.OfflineMode)

	<-ctx.Done()
	log.Printf("AeroDrive shutting down gracefully...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("main.run: shutdown: %w", err)
	}
	return nil
}
