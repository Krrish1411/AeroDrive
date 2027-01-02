package vfs

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

func TestR03_VaultDBPersistRaceWithLockUnlock(t *testing.T) {
	ctx := context.Background()
	vdbPath := filepath.Join(t.TempDir(), "vault_vfs.vdb")
	v := NewVaultDB(vdbPath)

	mk := make([]byte, vaultKeySize)
	for i := range mk {
		mk[i] = byte(i + 1)
	}
	if err := v.Unlock(ctx, mk); err != nil {
		t.Fatalf("initial unlock: %v", err)
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})

	// Goroutine 1: repeatedly persist
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				err := v.Persist(ctx, mk)
				if err != nil && !errors.Is(err, ErrVaultLocked) {
					t.Errorf("unexpected persist error: %v", err)
					return
				}
			}
		}
	}()

	// Goroutine 2: repeatedly lock/unlock
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 15; i++ {
			if err := v.Lock(); err != nil {
				t.Errorf("lock %d: %v", i, err)
				return
			}
			if err := v.Unlock(ctx, mk); err != nil {
				t.Errorf("unlock %d: %v", i, err)
				return
			}
		}
		close(stop)
	}()

	wg.Wait()
	_ = v.Lock()
}
