package api

import (
	"encoding/json"
	"log"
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

type vaultLockoutGuard struct {
	kdfMu        sync.Mutex
	mu           sync.Mutex
	failCount    int
	lockoutUntil time.Time
	path         string
}

var defaultVaultGuard = &vaultLockoutGuard{}

func (g *vaultLockoutGuard) setDataDir(dataDir string) {
	if dataDir == "" {
		return
	}
	p := filepath.Join(dataDir, vaultLockoutFileName)
	g.mu.Lock()
	if g.path == p {
		g.mu.Unlock()
		return
	}
	g.path = p
	g.failCount = 0
	g.lockoutUntil = time.Time{}
	g.mu.Unlock()

	raw, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var st vaultLockoutState
	if json.Unmarshal(raw, &st) == nil {
		g.mu.Lock()
		if g.path == p {
			g.failCount = st.FailCount
			if st.LockoutUntil > 0 {
				remaining := time.Until(time.Unix(st.LockoutUntil, 0))
				maxDur := maxVaultLockoutSec * time.Second
				if remaining > maxDur {
					remaining = maxDur
				}
				if remaining > 0 {
					g.lockoutUntil = time.Now().Add(remaining)
				}
			}
		}
		g.mu.Unlock()
	}
}

func (g *vaultLockoutGuard) writeSnapshot(path string, st vaultLockoutState) {
	if path == "" {
		return
	}
	raw, err := json.Marshal(st)
	if err != nil {
		log.Printf("aerodrive: vault lockout marshal failed: %v", err)
		return
	}
	if err := config.AtomicWriteFile(path, raw, 0o600); err != nil {
		log.Printf("aerodrive: vault lockout write failed (%s): %v", path, err)
	}
}

func (g *vaultLockoutGuard) reset() {
	g.mu.Lock()
	g.failCount = 0
	g.lockoutUntil = time.Time{}
	p := g.path
	g.mu.Unlock()
	g.writeSnapshot(p, vaultLockoutState{})
}

func (g *vaultLockoutGuard) recordFailure() {
	g.mu.Lock()
	g.failCount++
	if g.failCount > 3 {
		shift := g.failCount - 3
		delaySec := math.Min(float64(maxVaultLockoutSec), float64(int(1)<<min(shift, 9)))
		g.lockoutUntil = time.Now().Add(time.Duration(delaySec) * time.Second)
	}
	var untilUnix int64
	if !g.lockoutUntil.IsZero() {
		untilUnix = g.lockoutUntil.Unix()
	}
	snap := vaultLockoutState{FailCount: g.failCount, LockoutUntil: untilUnix}
	p := g.path
	g.mu.Unlock()
	g.writeSnapshot(p, snap)
}

func (g *vaultLockoutGuard) check() (retryAfterSec int, blocked bool) {
	g.mu.Lock()
	rem := time.Until(g.lockoutUntil)
	g.mu.Unlock()
	if rem > 0 {
		secs := int(math.Ceil(rem.Seconds()))
		if secs < 1 {
			secs = 1
		}
		return secs, true
	}
	return 0, false
}

func setVaultLockoutDataDir(dataDir string) { defaultVaultGuard.setDataDir(dataDir) }
func resetVaultRateLimit()                 { defaultVaultGuard.reset() }
func recordVaultFailure()                  { defaultVaultGuard.recordFailure() }
func checkVaultRateLimit() (int, bool)     { return defaultVaultGuard.check() }

func atomicWriteFileDurable(target string, data []byte, perm os.FileMode) error {
	return config.AtomicWriteFile(target, data, perm)
}
