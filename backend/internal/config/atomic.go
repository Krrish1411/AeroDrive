package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AtomicWriteFile writes data durably to target via temp file in the same directory:
// create temp -> chmod -> write -> f.Sync() -> close -> rename -> parent dir fsync.
func AtomicWriteFile(target string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("atomicWrite: mkdir %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, ".aero-atomic-*")
	if err != nil {
		return fmt.Errorf("atomicWrite: create tmp: %w", err)
	}
	tmp := f.Name()
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("atomicWrite: chmod tmp: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("atomicWrite: write tmp: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("atomicWrite: sync tmp: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("atomicWrite: close tmp: %w", err)
	}
	if prev, rErr := os.ReadFile(target); rErr == nil && len(prev) > 0 {
		shouldBackup := true
		if strings.HasSuffix(strings.ToLower(target), ".json") && !json.Valid(prev) {
			shouldBackup = false
		}
		if shouldBackup {
			_ = writeAtomicNoBak(target+".bak", prev, 0o600)
		}
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("atomicWrite: rename: %w", err)
	}
	if df, dErr := os.Open(dir); dErr == nil {
		_ = df.Sync()
		_ = df.Close()
	}
	return nil
}

func writeAtomicNoBak(target string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(target)
	f, err := os.CreateTemp(dir, ".aero-bak-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ReadFileWithBackupFallback reads path and falls back to path+".bak" if the primary file is missing or empty.
func ReadFileWithBackupFallback(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err == nil && len(raw) > 0 {
		return raw, nil
	}
	if bak, bErr := os.ReadFile(path + ".bak"); bErr == nil && len(bak) > 0 {
		return bak, nil
	}
	return raw, err
}
