package main

import (
	"context"
	"fmt"
	"log"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type appDatabases struct {
	normalDB *vfs.NormalDB
	localDB  *vfs.LocalDB
	vaultDB  *vfs.VaultDB
}

func openAppDatabases(ctx context.Context, paths config.Paths) (*appDatabases, error) {
	normalDB, err := vfs.OpenNormalDB(ctx, paths.NormalDBPath())
	if err != nil {
		return nil, fmt.Errorf("main.run: open normal db: %w", err)
	}
	if repaired, rErr := vfs.RepairOrphanAndCycleNodes(ctx, normalDB.DB()); rErr == nil && repaired > 0 {
		log.Printf("aerodrive: repaired %d orphan/cycle nodes on startup", repaired)
	}

	localDB, err := vfs.OpenLocalDB(ctx, paths.LocalDBPath())
	if err != nil {
		_ = normalDB.Close()
		return nil, fmt.Errorf("main.run: open local db: %w", err)
	}

	vaultDB := vfs.NewVaultDB(paths.VaultDBPath())
	return &appDatabases{
		normalDB: normalDB,
		localDB:  localDB,
		vaultDB:  vaultDB,
	}, nil
}

func (d *appDatabases) Close() {
	if d == nil {
		return
	}
	if d.vaultDB != nil {
		_ = d.vaultDB.Lock()
	}
	if d.localDB != nil {
		if err := d.localDB.Close(); err != nil {
			log.Printf("aerodrive: close local db: %v", err)
		}
	}
	if d.normalDB != nil {
		if err := d.normalDB.Close(); err != nil {
			log.Printf("aerodrive: close normal db: %v", err)
		}
	}
}
