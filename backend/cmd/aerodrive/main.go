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
	"path/filepath"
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

	normalDB, err := vfs.OpenNormalDB(ctx, paths.NormalDBPath())
	if err != nil {
		return fmt.Errorf("main.run: open normal db: %w", err)
	}
	if repaired, rErr := vfs.RepairOrphanAndCycleNodes(ctx, normalDB.DB()); rErr == nil && repaired > 0 {
		log.Printf("aerodrive: repaired %d orphan/cycle nodes on startup", repaired)
	}
	defer func() {
		if err := normalDB.Close(); err != nil {
			log.Printf("aerodrive: close normal db: %v", err)
		}
	}()

	vaultDB := vfs.NewVaultDB(paths.VaultDBPath())
	defer func() { _ = vaultDB.Lock() }()

	token, err := api.GenerateLaunchToken()
	if err != nil {
		return fmt.Errorf("main.run: launch token: %w", err)
	}

	thumbCache := thumbs.NewThumbCache(paths.ThumbCacheDir(), thumbs.DefaultDiskCacheBytes, thumbs.DefaultVaultRAMBytes)
	var srv *api.Server
	vaultHolder := crypto.NewVaultKeyHolder(time.Duration(cfg.VaultAutoLockMinutes)*time.Minute, func(reason string) {
		_ = vaultDB.Lock()
		thumbCache.WipeVaultCache()
		if srv != nil {
			srv.Hub().Broadcast("vault.locked", map[string]any{"reason": reason})
		}
	})

	resolvedUIDir := *uiDir
	if resolvedUIDir == "" {
		resolvedUIDir = detectUIDir()
	}

	secretStore := secrets.NewStore(paths.DataDir)
	storeMu := &sync.Mutex{}
	gotdBackend := tg.NewGotdAuthBackend(secretStore, storeMu)
	authMgr := tg.NewAuthManager(secretStore, storeMu, gotdBackend)
	limiter := tg.NewWorkerLimiter(nil)
	pool := tg.NewWorkerPool(cfg.TransferMode, limiter)
	botMgr := tg.NewBotManager(secretStore, storeMu, pool, nil)
	qrMgr := tg.NewQRLoginManager(authMgr, func(eventType string, payload any) {
		if srv != nil {
			srv.Hub().Broadcast(eventType, payload)
		}
	})

	mountAdapter := mount.NewAdapter(cfg.MountInPlaceCapMB, cfg.ShowMountEditWarning, func(eventType string, payload any) {
		if srv != nil {
			srv.Hub().Broadcast(eventType, payload)
		}
	})
	mountCache := mount.NewIdleFreeingLRUCache(mount.DefaultLRUCacheMB, 0, 0)
	mountMgr := mount.NewManager(normalDB, vaultDB, vaultHolder, mountAdapter, mountCache)
	blobStore := tg.NewGotdBlobStore(secretStore, storeMu, pool, normalDB.DB())
	channelMgr := tg.NewChannelManager(secretStore, storeMu, normalDB.DB())
	userClient := tg.NewUserClient(secretStore, storeMu, func() {
		_ = authMgr.Logout(context.Background())
		if srv != nil {
			srv.Hub().Broadcast("auth.session_expired", map[string]any{"reason": "AUTH_KEY_UNREGISTERED"})
		}
	})
	blobStore.SetUserClient(userClient)
	channelMgr.SetUserClient(userClient)
	mountMgr.SetBlobFetcher(blobStore)

	cloudSync := newCloudSyncWire(ctx, paths, &cfg, channelMgr, blobStore, vaultDB, func() *api.Server { return srv })
	defer cloudSync.Stop()

	packMgr := thumbs.NewActivePackManager(paths.ThumbCacheDir())
	thumbSyncer := tg.NewThumbSyncer(blobStore, normalDB, vaultDB, packMgr, cloudSync)
	syncPullFn := func(pCtx context.Context) (tg.VFSPullResult, error) {
		if srv != nil {
			srv.Hub().Broadcast("sync.status", map[string]any{"state": "pulling"})
		}
		res, pErr := blobStore.PullLatestVFSSnapshots(pCtx, normalDB.DB(), paths.VaultDBPath(), vaultDB.IsUnlocked())
		if res.ChannelMissing {
			if rawDB, bErr := os.ReadFile(paths.NormalDBPath()); bErr == nil && len(rawDB) > 0 {
				bakPath := fmt.Sprintf("%s.bak.%d", paths.NormalDBPath(), time.Now().Unix())
				_ = os.WriteFile(bakPath, rawDB, 0o600)
			}
			_ = vfs.ResetNormalDriveData(pCtx, normalDB.DB())
			_, _ = normalDB.DB().ExecContext(pCtx, `DELETE FROM meta WHERE key LIKE 'storage_channel_%' OR key LIKE 'topic_%' OR key LIKE 'last_pulled_%' OR key = 'has_ever_synced_non_empty'`)
			if srv != nil {
				srv.Hub().Broadcast("storage.channel_missing", map[string]any{"reason": "Telegram storage channel was deleted or is no longer accessible."})
				srv.Hub().Broadcast("sync.status", map[string]any{"state": "error", "error": "Storage channel not found", "last_sync_at": ""})
			}
			return res, pErr
		}
		if srv != nil {
			if pErr != nil {
				srv.Hub().Broadcast("sync.status", map[string]any{"state": "error", "error": pErr.Error()})
			} else {
				srv.Hub().Broadcast("sync.status", map[string]any{
					"state":          "synced",
					"error":          "",
					"last_sync_at":   time.Now().Unix(),
					"vfs_msg_id":     res.NormalMsgID,
					"restored_nodes": res.RestoredNodes,
					"vault_restored": res.VaultRestored,
				})
			}
		}
		return res, pErr
	}

	pcSync, pcErr := pcsync.NewFolderWatcher(normalDB.DB(), 0, func(folder pcsync.SyncFolder, filePath string) {
		if srv != nil {
			srv.Hub().Broadcast("pcsync.file_ready", map[string]any{"folder_id": folder.ID, "path": filePath})
		}
	})
	if pcErr == nil {
		_ = pcSync.LoadAndWatch(ctx)
		pcSync.Start()
	} else {
		log.Printf("aerodrive: pcsync disabled: %v", pcErr)
	}

	srv, err = api.NewServer(api.Deps{
		Version:     appVersion,
		Token:       token,
		UIDir:       resolvedUIDir,
		Paths:       paths,
		Config:      cfg,
		NormalDB:    normalDB,
		VaultDB:     vaultDB,
		VaultHolder: vaultHolder,
		VaultKeyFn:  vaultHolder.CopyKey,
		Secrets:     secretStore,
		ThumbCache:  thumbCache,
		ThumbSync:   thumbSyncer.SyncThumbnail,
		SyncPullFn:  syncPullFn,
		AuthMgr:     authMgr,
		QRMgr:       qrMgr,
		BotMgr:      botMgr,
		BlobFetcher: blobStore,
		CommitVol:      blobStore.CommitVolume,
		DeleteMessages: blobStore.DeleteMessages,
		CloudSync:   cloudSync,
		PCSync:      pcSync,
		MountMgr:    mountMgr,
		ChannelMgr:  channelMgr,
	})
	if err != nil {
		return fmt.Errorf("main.run: new server: %w", err)
	}

	addr, err := srv.Start(*port)
	if err != nil {
		return fmt.Errorf("main.run: start server: %w", err)
	}
	if activeChID, _ := channelMgr.ActiveChannel(ctx); activeChID > 0 && !cfg.OfflineMode {
		go func() {
			bootCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			_, _ = syncPullFn(bootCtx)
			// Finding #3/#4: If local unsent changes were pending before previous exit, push them now.
			if readMetaInt64(bootCtx, normalDB.DB(), "dirty_normal") == 1 {
				cloudSync.FlushNow("normal")
			}
			if readMetaInt64(bootCtx, normalDB.DB(), "dirty_vault") == 1 {
				cloudSync.FlushNow("vault")
			}
			// Finding #7: Run 30-day trash auto-purge and drain pending Telegram message deletes.
			srv.PurgeExpiredTrashAll(bootCtx)
			srv.DrainPendingTelegramDeletes(bootCtx)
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
	startAutoSyncWatcher(ctx, &cfg, normalDB.DB(), channelMgr, blobStore, syncPullFn, func(tCtx context.Context) {
		dCtx, cancel := context.WithTimeout(tCtx, 15*time.Second)
		defer cancel()
		srv.DrainPendingTelegramDeletes(dCtx)
	})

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

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("main.run: shutdown: %w", err)
	}
	return nil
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
