package config

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	appDirName      = "AeroDrive"
	configFileName  = "config.json"
	normalDBName    = "normal_vfs.db"
	localDBName     = "local_state.db"
	vaultDBName     = "vault_vfs.vdb"
	secretsFileName = "secrets.enc"
	thumbCacheName  = "thumbs"
	dirPerm         = os.FileMode(0o700)
)

// Paths holds resolved local filesystem locations for AeroDrive state.
type Paths struct {
	DataDir string
}

// ResolvePaths determines the app data directory (using override when non-empty)
// and ensures the directory and thumbnail cache subdirectory exist with 0700 permissions.
func ResolvePaths(override string) (Paths, error) {
	dir := override
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return Paths{}, fmt.Errorf("config.resolvePaths: user config dir: %w", err)
		}
		dir = filepath.Join(base, appDirName)
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return Paths{}, fmt.Errorf("config.resolvePaths: abs path: %w", err)
	}

	p := Paths{DataDir: absDir}
	if err := ensureSecureDir(p.DataDir); err != nil {
		return Paths{}, err
	}
	if err := ensureSecureDir(p.ThumbCacheDir()); err != nil {
		return Paths{}, err
	}
	return p, nil
}

// ConfigFile returns the path to the JSON configuration file.
func (p Paths) ConfigFile() string {
	return filepath.Join(p.DataDir, configFileName)
}

// NormalDBPath returns the path to the on-disk normal SQLite WAL database.
func (p Paths) NormalDBPath() string {
	return filepath.Join(p.DataDir, normalDBName)
}

// LocalDBPath returns the path to the device-local SQLite state database (never synced to Telegram).
func (p Paths) LocalDBPath() string {
	return filepath.Join(p.DataDir, localDBName)
}

// VaultDBPath returns the path to the encrypted Vault VFS blob (.vdb).
func (p Paths) VaultDBPath() string {
	return filepath.Join(p.DataDir, vaultDBName)
}

// SecretsPath returns the path to the OS-encrypted secrets envelope.
func (p Paths) SecretsPath() string {
	return filepath.Join(p.DataDir, secretsFileName)
}

// ThumbCacheDir returns the directory used for cached thumbnail WebP files.
func (p Paths) ThumbCacheDir() string {
	return filepath.Join(p.DataDir, thumbCacheName)
}

func ensureSecureDir(dir string) error {
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return fmt.Errorf("config.ensureSecureDir: mkdir %s: %w", dir, err)
	}
	if err := os.Chmod(dir, dirPerm); err != nil {
		return fmt.Errorf("config.ensureSecureDir: chmod %s: %w", dir, err)
	}
	return nil
}
