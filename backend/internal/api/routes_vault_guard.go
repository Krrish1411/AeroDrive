package api

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
)

const (
	vaultLockoutFileName = "vault_lockout.json"
	maxVaultLockoutSec   = 300
)

type vaultLockoutState struct {
	FailCount    int   `json:"fail_count"`
	LockoutUntil int64 `json:"lockout_until"`
}

var (
	vaultKdfMu        sync.Mutex
	vaultFailMu       sync.Mutex
	vaultFailCount    int
	vaultLockoutUntil time.Time
	vaultLockoutPath  string
)

func setVaultLockoutDataDir(dataDir string) {
	if dataDir == "" {
		return
	}
	vaultFailMu.Lock()
	defer vaultFailMu.Unlock()
	p := filepath.Join(dataDir, vaultLockoutFileName)
	if vaultLockoutPath == p {
		return
	}
	vaultLockoutPath = p
	vaultFailCount = 0
	vaultLockoutUntil = time.Time{}
	raw, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var st vaultLockoutState
	if json.Unmarshal(raw, &st) == nil {
		vaultFailCount = st.FailCount
		if st.LockoutUntil > 0 {
			remaining := time.Until(time.Unix(st.LockoutUntil, 0))
			maxDur := maxVaultLockoutSec * time.Second
			if remaining > maxDur {
				remaining = maxDur
			}
			if remaining > 0 {
				vaultLockoutUntil = time.Now().Add(remaining)
			}
		}
	}
}

func persistVaultLockoutLocked() {
	if vaultLockoutPath == "" {
		return
	}
	var untilUnix int64
	if !vaultLockoutUntil.IsZero() {
		untilUnix = vaultLockoutUntil.Unix()
	}
	raw, err := json.Marshal(vaultLockoutState{
		FailCount:    vaultFailCount,
		LockoutUntil: untilUnix,
	})
	if err != nil {
		return
	}
	_ = config.AtomicWriteFile(vaultLockoutPath, raw, 0o600)
}

func resetVaultRateLimit() {
	vaultFailMu.Lock()
	vaultFailCount = 0
	vaultLockoutUntil = time.Time{}
	persistVaultLockoutLocked()
	vaultFailMu.Unlock()
}

func recordVaultFailure() {
	vaultFailMu.Lock()
	vaultFailCount++
	if vaultFailCount > 3 {
		shift := vaultFailCount - 3
		delaySec := math.Min(float64(maxVaultLockoutSec), float64(int(1)<<min(shift, 9)))
		vaultLockoutUntil = time.Now().Add(time.Duration(delaySec) * time.Second)
	}
	persistVaultLockoutLocked()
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
	return config.AtomicWriteFile(target, data, perm)
}
