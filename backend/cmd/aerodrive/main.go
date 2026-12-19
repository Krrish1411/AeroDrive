package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"runtime/debug"
	"sync"
	"syscall"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/api"
	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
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

	secretStore := secrets.NewStore(paths.DataDir)
	storeMu := &sync.Mutex{}
	authMgr := tg.NewAuthManager(secretStore, storeMu, nil)
	limiter := tg.NewWorkerLimiter(nil)
	pool := tg.NewWorkerPool(cfg.TransferMode, limiter)
	botMgr := tg.NewBotManager(secretStore, storeMu, pool, nil)
	qrMgr := tg.NewQRLoginManager(authMgr, nil)

	srv, err = api.NewServer(api.Deps{
		Version:     appVersion,
		Token:       token,
		Paths:       paths,
		Config:      cfg,
		NormalDB:    normalDB,
		VaultDB:     vaultDB,
		VaultHolder: vaultHolder,
		VaultKeyFn:  vaultHolder.CopyKey,
		Secrets:     secretStore,
		ThumbCache:  thumbCache,
		AuthMgr:     authMgr,
		QRMgr:       qrMgr,
		BotMgr:      botMgr,
	})
	if err != nil {
		return fmt.Errorf("main.run: new server: %w", err)
	}

	addr, err := srv.Start(*port)
	if err != nil {
		return fmt.Errorf("main.run: start server: %w", err)
	}

	fmt.Printf("AERODRIVE_READY url=http://%s token=%s version=%s\n", addr.String(), token, appVersion)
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
