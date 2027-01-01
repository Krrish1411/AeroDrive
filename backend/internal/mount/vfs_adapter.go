package mount

import (
	"errors"
	"fmt"
	"sync"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const (
	NormalMountDir = "Normal Drive"
	VaultMountDir  = "Encrypted Vault"
	DefaultCapMB   = 25
)

var ErrInPlaceCapExceeded = errors.New("ERR_INPLACE_SIZE_EXCEEDED")

// Status describes native mount capability and current state for GET /api/v1/mount/status.
type Status struct {
	Available   bool   `json:"available"`
	Mounted     bool   `json:"mounted"`
	MountPoint  string `json:"mount_point,omitempty"`
	Driver      string `json:"driver,omitempty"`
	Reason      string `json:"reason,omitempty"`
	DownloadURL string `json:"download_url,omitempty"`
}

// Adapter enforces AeroDrive's hybrid mount rules (Vault visibility, 25 MB in-place edit cap,
// and mandatory every-time bandwidth warning unless disabled in Settings).
type Adapter struct {
	mu          sync.RWMutex
	capMB       int
	showWarning bool
	emit        func(eventType string, payload any)
}

// NewAdapter constructs a mount rules adapter.
func NewAdapter(capMB int, showWarning bool, emit func(eventType string, payload any)) *Adapter {
	if capMB < 10 || capMB > 50 {
		capMB = DefaultCapMB
	}
	return &Adapter{
		capMB:       capMB,
		showWarning: showWarning,
		emit:        emit,
	}
}

// CapMB returns the current in-place edit cap in MB.
func (a *Adapter) CapMB() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.capMB
}

// SetPolicy updates the in-place edit cap (10–50 MB) and warning flag at runtime.
func (a *Adapter) SetPolicy(capMB int, showWarning bool) {
	if capMB < 10 {
		capMB = 10
	} else if capMB > 50 {
		capMB = 50
	}
	a.mu.Lock()
	a.capMB = capMB
	a.showWarning = showWarning
	a.mu.Unlock()
}

// RootEntries returns top-level virtual mount folders.
// Encrypted Vault is hidden whenever vaultUnlocked is false.
func (a *Adapter) RootEntries(vaultUnlocked bool) []string {
	if vaultUnlocked {
		return []string{NormalMountDir, VaultMountDir}
	}
	return []string{NormalMountDir}
}

// CheckInPlaceEdit verifies whether node may be opened O_RDWR on the mounted drive.
// Files over capMB are blocked with ErrInPlaceCapExceeded + WS mount.edit_blocked.
// Allowed files emit WS mount.edit_warning EVERY TIME unless showWarning == false.
func (a *Adapter) CheckInPlaceEdit(node vfs.Node) error {
	a.mu.RLock()
	capMB := a.capMB
	showWarn := a.showWarning
	emit := a.emit
	a.mu.RUnlock()

	maxBytes := int64(capMB) * 1024 * 1024
	if node.SizeBytes > maxBytes {
		if emit != nil {
			emit("mount.edit_blocked", map[string]any{
				"node_id":    node.ID,
				"filename":   node.Name,
				"size_bytes": node.SizeBytes,
				"cap_mb":     capMB,
				"message":    fmt.Sprintf("Files over %d MB are read-only on mounted drive. Copy locally to edit.", capMB),
			})
		}
		return fmt.Errorf("mount.edit %s: %w", node.Name, ErrInPlaceCapExceeded)
	}

	if showWarn && emit != nil {
		emit("mount.edit_warning", map[string]any{
			"node_id":    node.ID,
			"filename":   node.Name,
			"size_bytes": node.SizeBytes,
			"message":    "Re-uploading edited file (uses full file bandwidth). You can disable this notice in Settings.",
		})
	}
	return nil
}
