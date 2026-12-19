package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"runtime/debug"

	"github.com/krrish1411/aerodrive/backend/internal/config"
)

const appVersion = "0.1.0-alpha"

func main() {
	if err := run(); err != nil {
		log.Printf("aerodrive: %v", err)
		os.Exit(1)
	}
}

func run() error {
	dataDir := flag.String("data-dir", "", "Override application data directory")
	ramCapMB := flag.Int("ram-cap-mb", 0, "Override RAM budget limit in MB (32..2048)")
	safeGPU := flag.Bool("safe-gpu", false, "Enable safe GPU fallback mode for desktop shell")
	offline := flag.Bool("offline", false, "Start in offline read-only mode")
	flag.Parse()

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

	log.Printf(
		"AeroDrive %s initialized (data_dir=%s ram_cap_mb=%d mode=%s offline=%t)",
		appVersion,
		cfg.DataDir,
		cfg.RAMCapMB,
		cfg.TransferMode,
		cfg.OfflineMode,
	)
	return nil
}
