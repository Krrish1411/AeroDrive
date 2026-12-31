package api

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var (
	vaultKdfMu        sync.Mutex
	vaultFailMu       sync.Mutex
	vaultFailCount    int
	vaultLockoutUntil time.Time
)

func resetVaultRateLimit() {
	vaultFailMu.Lock()
	vaultFailCount = 0
	vaultLockoutUntil = time.Time{}
	vaultFailMu.Unlock()
}

func recordVaultFailure() {
	vaultFailMu.Lock()
	vaultFailCount++
	if vaultFailCount > 3 {
		shift := vaultFailCount - 3
		delay := time.Duration(math.Min(float64(30), float64(int(1)<<min(shift, 5)))) * time.Second
		vaultLockoutUntil = time.Now().Add(delay)
	}
	vaultFailMu.Unlock()
}

func checkVaultRateLimit() (retryAfterSec int, blocked bool) {
	vaultFailMu.Lock()
	rem := time.Until(vaultLockoutUntil)
	vaultFailMu.Unlock()
	if rem > 0 {
		secs := int(math.Ceil(rem.Seconds()))
		if secs < 1 {
			secs = 1
		}
		return secs, true
	}
	return 0, false
}

func atomicWriteFileDurable(target string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".aero-atomic-*")
	if err != nil {
		return fmt.Errorf("create tmp: %w", err)
	}
	tmp := f.Name()
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("chmod tmp: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("write tmp: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("sync tmp: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("close tmp: %w", err)
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename: %w", err)
	}
	if df, dErr := os.Open(dir); dErr == nil {
		_ = df.Sync()
		_ = df.Close()
	}
	return nil
}
