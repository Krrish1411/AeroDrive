//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadSafeGPUConfigUsesCanonicalAeroDriveDir(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)

	// Legacy lowercase directory must NOT be read.
	legacyDir := filepath.Join(cfgHome, "aerodrive")
	if err := os.MkdirAll(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "config.json"), []byte(`{"safe_gpu_fallback":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if readSafeGPUConfig() {
		t.Fatalf("expected legacy lowercase aerodrive/config.json to be ignored")
	}

	// Canonical AeroDrive directory MUST be read.
	canonDir := filepath.Join(cfgHome, "AeroDrive")
	if err := os.MkdirAll(canonDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(canonDir, "config.json"), []byte(`{"safe_gpu_fallback":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !readSafeGPUConfig() {
		t.Fatalf("expected canonical AeroDrive/config.json with safe_gpu_fallback=true to return true")
	}
}
