package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestResolvePathsOverrideAndPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "custom-aero")
	paths, err := ResolvePaths(dir)
	if err != nil {
		t.Fatalf("ResolvePaths failed: %v", err)
	}
	if paths.DataDir != dir {
		t.Fatalf("expected DataDir %q, got %q", dir, paths.DataDir)
	}

	info, err := os.Stat(paths.DataDir)
	if err != nil {
		t.Fatalf("stat DataDir failed: %v", err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("expected DataDir perm 0700, got %o", info.Mode().Perm())
	}

	thumbInfo, err := os.Stat(paths.ThumbCacheDir())
	if err != nil {
		t.Fatalf("stat ThumbCacheDir failed: %v", err)
	}
	if thumbInfo.Mode().Perm() != 0o700 {
		t.Fatalf("expected ThumbCacheDir perm 0700, got %o", thumbInfo.Mode().Perm())
	}
}

func TestSanitizeClampsBounds(t *testing.T) {
	cfg := AppConfig{
		RAMCapMB:               8,
		TransferMode:           TransferMode("unknown"),
		MaxWorkers:             99,
		SplitSizeBytes:         2_500_000_000,
		RepackDeadThresholdPct: 99,
		VaultAutoLockMinutes:   -5,
		MountInPlaceCapMB:      100,
		MountLRUCacheMB:        -10,
		Theme:                  "neon",
	}
	cfg.Sanitize()

	if cfg.RAMCapMB != MinRAMCapMB {
		t.Fatalf("expected RAMCapMB %d, got %d", MinRAMCapMB, cfg.RAMCapMB)
	}
	if cfg.TransferMode != ModeSingleUser || cfg.MaxWorkers != DefaultSingleWorkers {
		t.Fatalf("unexpected mode/workers: %s/%d", cfg.TransferMode, cfg.MaxWorkers)
	}
	if cfg.SplitSizeBytes != MaxSplitSizeBytes {
		t.Fatalf("expected SplitSizeBytes %d, got %d", MaxSplitSizeBytes, cfg.SplitSizeBytes)
	}
	if cfg.RepackDeadThresholdPct != MaxRepackDeadPct {
		t.Fatalf("expected RepackDeadThresholdPct %d, got %d", MaxRepackDeadPct, cfg.RepackDeadThresholdPct)
	}
	if cfg.VaultAutoLockMinutes != 0 {
		t.Fatalf("expected VaultAutoLockMinutes 0, got %d", cfg.VaultAutoLockMinutes)
	}
	if cfg.MountInPlaceCapMB != MaxMountInPlaceCapMB {
		t.Fatalf("expected MountInPlaceCapMB %d, got %d", MaxMountInPlaceCapMB, cfg.MountInPlaceCapMB)
	}
	if cfg.MountLRUCacheMB != 0 {
		t.Fatalf("expected MountLRUCacheMB 0, got %d", cfg.MountLRUCacheMB)
	}
	if cfg.Theme != ThemeDark {
		t.Fatalf("expected Theme %q, got %q", ThemeDark, cfg.Theme)
	}

	high := AppConfig{
		RAMCapMB:          8192,
		TransferMode:      ModeHybridBot,
		MaxWorkers:        50,
		MountInPlaceCapMB: 3,
		SplitSizeBytes:    -1,
		Theme:             ThemeHighContrast,
	}
	high.Sanitize()

	if high.RAMCapMB != MaxRAMCapMB {
		t.Fatalf("expected RAMCapMB %d, got %d", MaxRAMCapMB, high.RAMCapMB)
	}
	if high.MaxWorkers != MaxHybridWorkers {
		t.Fatalf("expected MaxWorkers %d, got %d", MaxHybridWorkers, high.MaxWorkers)
	}
	if high.MountInPlaceCapMB != MinMountInPlaceCapMB {
		t.Fatalf("expected MountInPlaceCapMB %d, got %d", MinMountInPlaceCapMB, high.MountInPlaceCapMB)
	}
	if high.SplitSizeBytes != DefaultSplitSizeBytes {
		t.Fatalf("expected SplitSizeBytes %d, got %d", DefaultSplitSizeBytes, high.SplitSizeBytes)
	}
	if high.Theme != ThemeHighContrast {
		t.Fatalf("expected Theme %q, got %q", ThemeHighContrast, high.Theme)
	}
}

func TestLoadMissingReturnsDefaults(t *testing.T) {
	paths, err := ResolvePaths(t.TempDir())
	if err != nil {
		t.Fatalf("ResolvePaths failed: %v", err)
	}
	cfg, err := Load(paths)
	if err != nil {
		t.Fatalf("Load missing config failed: %v", err)
	}
	if cfg.RAMCapMB != DefaultDesktopRAMCapMB && cfg.RAMCapMB != DefaultAndroidRAMCapMB {
		t.Fatalf("unexpected default RAMCapMB: %d", cfg.RAMCapMB)
	}
	if !cfg.ShowMountEditWarning || !cfg.VaultLockOnBlur {
		t.Fatalf("expected safety warnings enabled by default")
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	paths, err := ResolvePaths(t.TempDir())
	if err != nil {
		t.Fatalf("ResolvePaths failed: %v", err)
	}
	want := DefaultConfig(paths.DataDir)
	want.RAMCapMB = 128
	want.TransferMode = ModeHybridBot
	want.MaxWorkers = 12
	want.MountInPlaceCapMB = 30
	want.Theme = ThemeLight
	want.OfflineMode = true

	if err := Save(paths, want); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	info, err := os.Stat(paths.ConfigFile())
	if err != nil {
		t.Fatalf("stat config file failed: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected config file perm 0600, got %o", info.Mode().Perm())
	}

	got, err := Load(paths)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round-trip mismatch:\n got: %+v\nwant: %+v", got, want)
	}
}

func TestLoadCorruptJSONReturnsError(t *testing.T) {
	paths, err := ResolvePaths(t.TempDir())
	if err != nil {
		t.Fatalf("ResolvePaths failed: %v", err)
	}
	if err := os.WriteFile(paths.ConfigFile(), []byte("{invalid"), 0o600); err != nil {
		t.Fatalf("write corrupt config failed: %v", err)
	}
	if _, err := Load(paths); err == nil {
		t.Fatalf("expected error on corrupt json, got nil")
	}
}
