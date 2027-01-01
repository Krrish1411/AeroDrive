package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func claimSingleEngineInstance(dataDir string) func() {
	lockPath := filepath.Join(dataDir, "engine.lock")
	pidPath := filepath.Join(dataDir, "engine.pid")
	myPID := os.Getpid()

	releaseLock, locked := tryAcquireInstanceLock(lockPath)
	if !locked {
		if raw, err := os.ReadFile(pidPath); err == nil {
			if oldPID, parseErr := strconv.Atoi(strings.TrimSpace(string(raw))); parseErr == nil && oldPID > 0 && oldPID != myPID {
				if isAeroDriveProcess(oldPID) {
					terminateOldInstance(oldPID)
				}
				deadline := time.Now().Add(5 * time.Second)
				for time.Now().Before(deadline) {
					releaseLock, locked = tryAcquireInstanceLock(lockPath)
					if locked {
						break
					}
					if !isInstanceAlive(oldPID) {
						time.Sleep(50 * time.Millisecond)
						releaseLock, locked = tryAcquireInstanceLock(lockPath)
						if locked {
							break
						}
					}
					time.Sleep(100 * time.Millisecond)
				}
			}
		}
	}

	tmpPath := fmt.Sprintf("%s.tmp.%d", pidPath, myPID)
	payload := []byte(strconv.Itoa(myPID) + "\n")
	if err := os.WriteFile(tmpPath, payload, 0o600); err == nil {
		_ = os.Rename(tmpPath, pidPath)
	}

	return func() {
		if raw, err := os.ReadFile(pidPath); err == nil {
			if curPID, parseErr := strconv.Atoi(strings.TrimSpace(string(raw))); parseErr == nil && curPID == myPID {
				_ = os.Remove(pidPath)
			}
		}
		if releaseLock != nil {
			releaseLock()
		}
	}
}
