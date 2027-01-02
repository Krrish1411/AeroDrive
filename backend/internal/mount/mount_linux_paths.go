//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var forbiddenMountRoots = map[string]bool{
	"/":    true,
	"/tmp": true,
	"/etc": true,
	"/var": true,
	"/usr": true,
}

func validateSafeMountPoint(raw string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("mount.linux: home dir: %w", err)
	}
	homeAbs, err := filepath.Abs(home)
	if err != nil {
		return "", fmt.Errorf("mount.linux: abs home: %w", err)
	}
	homeReal, err := filepath.EvalSymlinks(homeAbs)
	if err != nil {
		homeReal = filepath.Clean(homeAbs)
	}
	if strings.TrimSpace(raw) == "" {
		return filepath.Join(homeReal, "AeroDrive"), nil
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", fmt.Errorf("mount.linux: abs mount point: %w", err)
	}
	abs = filepath.Clean(abs)
	if forbiddenMountRoots[abs] || abs == homeAbs || abs == homeReal {
		return "", fmt.Errorf("mount.linux: unsafe mount point %q", abs)
	}
	if info, lErr := os.Lstat(abs); lErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("mount.linux: symlink mount point rejected %q", abs)
	}
	var resolved string
	if r, rErr := filepath.EvalSymlinks(abs); rErr == nil {
		resolved = r
	} else {
		parentReal, pErr := filepath.EvalSymlinks(filepath.Dir(abs))
		if pErr != nil {
			parentReal = filepath.Clean(filepath.Dir(abs))
		}
		resolved = filepath.Join(parentReal, filepath.Base(abs))
	}
	prefix := homeReal + string(filepath.Separator)
	if !strings.HasPrefix(resolved, prefix) {
		return "", fmt.Errorf("mount.linux: mount point must be inside %s", homeReal)
	}
	return resolved, nil
}

func unescapeMountField(s string) string {
	r := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	return r.Replace(s)
}

// SetSyncFoldersProvider registers a getter returning active PC Sync local folder paths.
func (m *Manager) SetSyncFoldersProvider(fn func() []string) {
	if m == nil { return }
	m.mu.Lock()
	m.syncFoldersProvider = fn
	m.mu.Unlock()
}

func (m *Manager) checkMountSyncOverlap(mountPoint string) error {
	m.mu.Lock()
	fn := m.syncFoldersProvider
	m.mu.Unlock()
	if fn == nil { return nil }
	mpReal, err := filepath.EvalSymlinks(mountPoint)
	if err != nil { mpReal = filepath.Clean(mountPoint) }
	sep := string(filepath.Separator)
	for _, raw := range fn() {
		if strings.TrimSpace(raw) == "" { continue }
		exReal, eErr := filepath.EvalSymlinks(raw)
		if eErr != nil { exReal = filepath.Clean(raw) }
		if mpReal == exReal || strings.HasPrefix(mpReal, exReal+sep) || strings.HasPrefix(exReal, mpReal+sep) {
			return fmt.Errorf("ERR_FUSE_MOUNT_OVERLAP: mount point %s overlaps PC Sync folder %s", mountPoint, raw)
		}
	}
	return nil
}

// SetCacheLimitMB dynamically updates the mount LRU cache limit in MB.
func (m *Manager) SetCacheLimitMB(mb int) {
	if m != nil && m.cache != nil {
		m.cache.SetMaxMB(mb)
	}
}

func isPathMountedInProcMounts(mountPoint string) bool {
	return isAeroDriveMountInProcMounts(mountPoint)
}

func isAeroDriveMountInProcMounts(mountPoint string) bool {
	raw, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return false
	}
	target := filepath.Clean(mountPoint)
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		if filepath.Clean(unescapeMountField(fields[1])) == target && fields[2] == "fuse.aerodrive" {
			return true
		}
	}
	return false
}
