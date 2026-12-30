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
	pidPath := filepath.Join(dataDir, "engine.pid")
	myPID := os.Getpid()

	if raw, err := os.ReadFile(pidPath); err == nil {
		if oldPID, parseErr := strconv.Atoi(strings.TrimSpace(string(raw))); parseErr == nil && oldPID > 0 && oldPID != myPID {
			terminateOldInstance(oldPID)
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				if !isInstanceAlive(oldPID) {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
		}
	}

	tmpPath := fmt.Sprintf("%s.tmp.%d", pidPath, myPID)
	payload := []byte(strconv.Itoa(myPID) + "\n")
	if err := os.WriteFile(tmpPath, payload, 0o600); err == nil {
		_ = os.Rename(tmpPath, pidPath)
	}

	return func() {
		raw, err := os.ReadFile(pidPath)
		if err != nil {
			return
		}
		if curPID, parseErr := strconv.Atoi(strings.TrimSpace(string(raw))); parseErr == nil && curPID == myPID {
			_ = os.Remove(pidPath)
		}
	}
}
