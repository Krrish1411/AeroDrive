package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
)

// TransferMode selects the MTProto upload/download worker strategy.
type TransferMode string

const (
	ModeSingleUser TransferMode = "single_user"
	ModeHybridBot  TransferMode = "hybrid_bot"
)

const (
	DefaultDesktopRAMCapMB = 256
	DefaultAndroidRAMCapMB = 64
	MinRAMCapMB            = 32
	MaxRAMCapMB            = 2048

	DefaultSingleWorkers = 4
	MaxSingleWorkers     = 6
	DefaultHybridWorkers = 10
	MaxHybridWorkers     = 20

	DefaultSplitSizeBytes int64 = 1_900_000_000
	MaxSplitSizeBytes     int64 = 1_950_000_000

	DefaultRepackDeadPct = 30
	MinRepackDeadPct     = 5
	MaxRepackDeadPct     = 90

	DefaultVaultAutoLockMinutes = 2

	DefaultMountInPlaceCapMB = 25
	MinMountInPlaceCapMB     = 10
	MaxMountInPlaceCapMB     = 50

	DefaultMountLRUCacheMB = 64

	DefaultLocalCacheCapMB = 64
	MinLocalCacheCapMB     = 16
	MaxLocalCacheCapMB     = 512

	ThemeDark         = "dark"
	ThemeLight        = "light"
	ThemeHighContrast = "high-contrast"

	filePerm = os.FileMode(0o600)
)

// AppConfig defines persisted non-secret runtime preferences and safety caps.
type AppConfig struct {
	DataDir                string       `json:"data_dir"`
	RAMCapMB               int          `json:"ram_cap_mb"`                // 256 desktop, 64 android
	TransferMode           TransferMode `json:"transfer_mode"`             // single_user | hybrid_bot
	MaxWorkers             int          `json:"max_workers"`               // 4-6 single, 8-12 hybrid
	SplitSizeBytes         int64        `json:"split_size_bytes"`          // default 1_900_000_000
	RepackDeadThresholdPct int          `json:"repack_dead_threshold_pct"` // default 30
	VaultAutoLockMinutes   int          `json:"vault_auto_lock_minutes"`   // 0=instant, default 2
	VaultLockOnBlur        bool         `json:"vault_lock_on_blur"`        // default true
	MountInPlaceCapMB      int          `json:"mount_in_place_cap_mb"`     // default 25 (10..50)
	ShowMountEditWarning   bool         `json:"show_mount_edit_warning"`   // default true (every time until disabled)
	MountLRUCacheMB        int               `json:"mount_lru_cache_mb"`        // default 64 (0MB when idle)
	LocalCacheCapMB        int               `json:"local_cache_cap_mb"`        // default 64 (16..512 MB Normal thumb disk LRU)
	SafeGPUFallback        bool              `json:"safe_gpu_fallback"`         // default false
	Theme                  string            `json:"theme"`                     // dark | light | high-contrast
	AccentColor            string            `json:"accent_color"`              // preset or #RRGGBB hex
	DefaultView            string            `json:"default_view"`              // grid | list
	OfflineMode            bool              `json:"offline_mode"`              // default false
	MinimizeToTrayOnClose  bool              `json:"minimize_to_tray_on_close"` // default true on desktop
	AutoMountOnStartup     bool              `json:"auto_mount_on_startup"`     // default false
	LaunchOnSystemStartup  bool              `json:"launch_on_system_startup"`  // default false
	CustomShortcuts        map[string]string `json:"custom_shortcuts,omitempty"`
}

// DefaultConfig returns safe platform-aware defaults for AeroDrive.
func DefaultConfig(dataDir string) AppConfig {
	ramCap := DefaultDesktopRAMCapMB
	if runtime.GOOS == "android" {
		ramCap = DefaultAndroidRAMCapMB
	}
	return AppConfig{
		DataDir:                dataDir,
		RAMCapMB:               ramCap,
		TransferMode:           ModeSingleUser,
		MaxWorkers:             DefaultSingleWorkers,
		SplitSizeBytes:         DefaultSplitSizeBytes,
		RepackDeadThresholdPct: DefaultRepackDeadPct,
		VaultAutoLockMinutes:   DefaultVaultAutoLockMinutes,
		VaultLockOnBlur:        true,
		MountInPlaceCapMB:      DefaultMountInPlaceCapMB,
		ShowMountEditWarning:   true,
		MountLRUCacheMB:        DefaultMountLRUCacheMB,
		LocalCacheCapMB:        DefaultLocalCacheCapMB,
		SafeGPUFallback:        false,
		Theme:                  ThemeDark,
		AccentColor:            "cyan",
		DefaultView:            "grid",
		OfflineMode:            false,
		MinimizeToTrayOnClose:  runtime.GOOS != "android",
		AutoMountOnStartup:     false,
		LaunchOnSystemStartup:  false,
	}
}

// Sanitize clamps every numeric and enum field to safe operating bounds.
func (c *AppConfig) Sanitize() {
	if c.RAMCapMB < MinRAMCapMB {
		c.RAMCapMB = MinRAMCapMB
	} else if c.RAMCapMB > MaxRAMCapMB {
		c.RAMCapMB = MaxRAMCapMB
	}

	switch c.TransferMode {
	case ModeSingleUser:
		if c.MaxWorkers <= 0 {
			c.MaxWorkers = DefaultSingleWorkers
		} else if c.MaxWorkers > MaxSingleWorkers {
			c.MaxWorkers = MaxSingleWorkers
		}
	case ModeHybridBot:
		if c.MaxWorkers <= 0 {
			c.MaxWorkers = DefaultHybridWorkers
		} else if c.MaxWorkers > MaxHybridWorkers {
			c.MaxWorkers = MaxHybridWorkers
		}
	default:
		c.TransferMode = ModeSingleUser
		c.MaxWorkers = DefaultSingleWorkers
	}

	if c.SplitSizeBytes <= 0 {
		c.SplitSizeBytes = DefaultSplitSizeBytes
	} else if c.SplitSizeBytes > MaxSplitSizeBytes {
		c.SplitSizeBytes = MaxSplitSizeBytes
	}

	if c.RepackDeadThresholdPct <= 0 {
		c.RepackDeadThresholdPct = DefaultRepackDeadPct
	} else if c.RepackDeadThresholdPct < MinRepackDeadPct {
		c.RepackDeadThresholdPct = MinRepackDeadPct
	} else if c.RepackDeadThresholdPct > MaxRepackDeadPct {
		c.RepackDeadThresholdPct = MaxRepackDeadPct
	}

	if c.VaultAutoLockMinutes < 0 {
		c.VaultAutoLockMinutes = 0
	}

	if c.MountInPlaceCapMB <= 0 {
		c.MountInPlaceCapMB = DefaultMountInPlaceCapMB
	} else if c.MountInPlaceCapMB < MinMountInPlaceCapMB {
		c.MountInPlaceCapMB = MinMountInPlaceCapMB
	} else if c.MountInPlaceCapMB > MaxMountInPlaceCapMB {
		c.MountInPlaceCapMB = MaxMountInPlaceCapMB
	}

	if c.MountLRUCacheMB < 0 {
		c.MountLRUCacheMB = 0
	}

	if c.LocalCacheCapMB <= 0 {
		c.LocalCacheCapMB = DefaultLocalCacheCapMB
	} else if c.LocalCacheCapMB < MinLocalCacheCapMB {
		c.LocalCacheCapMB = MinLocalCacheCapMB
	} else if c.LocalCacheCapMB > MaxLocalCacheCapMB {
		c.LocalCacheCapMB = MaxLocalCacheCapMB
	}

	switch c.Theme {
	case ThemeDark, ThemeLight, ThemeHighContrast:
	default:
		c.Theme = ThemeDark
	}
	switch c.AccentColor {
	case "cyan", "indigo", "emerald", "violet", "rose", "amber", "blue", "slate":
	default:
		if isValidHexColor(c.AccentColor) {
			c.AccentColor = strings.ToLower(c.AccentColor)
		} else {
			c.AccentColor = "cyan"
		}
	}
	if c.DefaultView != "list" {
		c.DefaultView = "grid"
	}
}

func isValidHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		ch := s[i]
		isHex := (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

// Load reads config.json from paths, returning sanitized defaults if absent.
func Load(paths Paths) (AppConfig, error) {
	cfg := DefaultConfig(paths.DataDir)
	data, err := os.ReadFile(paths.ConfigFile())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return AppConfig{}, fmt.Errorf("config.load: read %s: %w", paths.ConfigFile(), err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return AppConfig{}, fmt.Errorf("config.load: decode json: %w", err)
	}
	cfg.DataDir = paths.DataDir
	cfg.Sanitize()
	return cfg, nil
}

// Save sanitizes cfg and writes config.json atomically with 0600 permissions.
func Save(paths Paths, cfg AppConfig) error {
	if err := ensureSecureDir(paths.DataDir); err != nil {
		return err
	}
	cfg.DataDir = paths.DataDir
	cfg.Sanitize()

	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("config.save: encode json: %w", err)
	}
	encoded = append(encoded, '\n')

	target := paths.ConfigFile()
	tmp := target + ".tmp"

	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, filePerm)
	if err != nil {
		return fmt.Errorf("config.save: open tmp: %w", err)
	}
	if _, err := f.Write(encoded); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("config.save: write tmp: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("config.save: sync tmp: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("config.save: close tmp: %w", err)
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("config.save: rename: %w", err)
	}
	if err := os.Chmod(target, filePerm); err != nil {
		return fmt.Errorf("config.save: chmod: %w", err)
	}
	return nil
}
