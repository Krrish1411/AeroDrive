package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	DefaultIdleDebounce      = 10 * time.Second
	DefaultActiveCheckpoint  = 30 * time.Second
	DefaultRetryInitial      = 30 * time.Second
	DefaultRetryMax          = 5 * time.Minute
	SnapshotCompactionDeltas = 20
	KeepSafetySnapshots      = 3
)

var ErrConflictNotFound = errors.New("ERR_CONFLICT_NOT_FOUND")

// CloudSync tracks dirty drives, dual debounce/checkpoint timers, Zstd delta encoding,
// and unresolved multi-device conflicts.
type CloudSync struct {
	mu               sync.Mutex
	deviceID         string
	idleDebounce     time.Duration
	activeCheckpoint time.Duration
	dirtySince       map[string]time.Time
	idleTimers       map[string]*time.Timer
	retryAttempts    map[string]int
	conflicts        map[string]Conflict
	onMarkDirty      func(drive string)
	onFlush          func(drive string) error
	onManualFlush    func(drive string) error
	emit             func(eventType string, payload any)
}

// NewCloudSync constructs a CloudSync coordinator with 10s idle debounce / 30s active checkpoint.
func NewCloudSync(deviceID string, onFlush func(drive string) error, emit func(eventType string, payload any)) *CloudSync {
	return &CloudSync{
		deviceID:         deviceID,
		idleDebounce:     DefaultIdleDebounce,
		activeCheckpoint: DefaultActiveCheckpoint,
		dirtySince:       make(map[string]time.Time),
		idleTimers:       make(map[string]*time.Timer),
		retryAttempts:    make(map[string]int),
		conflicts:        make(map[string]Conflict),
		onFlush:          onFlush,
		emit:             emit,
	}
}

// SetOnMarkDirty registers a callback invoked on every MarkDirty to persist dirty flags to SQLite.
func (c *CloudSync) SetOnMarkDirty(fn func(drive string)) {
	c.mu.Lock()
	c.onMarkDirty = fn
	c.mu.Unlock()
}

// MarkDirty persists dirty state (if configured) and schedules a debounced flush capped by active checkpoint.
func (c *CloudSync) MarkDirty(drive string) {
	if drive == "" {
		drive = "normal"
	}
	c.mu.Lock()
	onDirty := c.onMarkDirty
	c.mu.Unlock()
	if onDirty != nil {
		onDirty(drive)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	since, already := c.dirtySince[drive]
	if !already {
		c.dirtySince[drive] = now
		since = now
	}

	delay := c.idleDebounce
	if elapsed := now.Sub(since); elapsed+delay > c.activeCheckpoint {
		rem := c.activeCheckpoint - elapsed
		if rem < 0 {
			rem = 0
		}
		delay = rem
	}

	if t := c.idleTimers[drive]; t != nil {
		t.Stop()
	}
	c.idleTimers[drive] = time.AfterFunc(delay, func() {
		c.runFlushWithRetry(drive)
	})
}

func (c *CloudSync) runFlushWithRetry(drive string) {
	c.mu.Lock()
	delete(c.idleTimers, drive)
	fn := c.onFlush
	c.mu.Unlock()
	if fn == nil {
		c.mu.Lock()
		delete(c.dirtySince, drive)
		delete(c.retryAttempts, drive)
		c.mu.Unlock()
		return
	}
	if err := fn(drive); err != nil {
		if strings.Contains(err.Error(), "ERR_VFS_SUDDEN_DROP") {
			return
		}
		c.scheduleRetry(drive)
		return
	}
	c.mu.Lock()
	delete(c.dirtySince, drive)
	delete(c.retryAttempts, drive)
	c.mu.Unlock()
}

func (c *CloudSync) scheduleRetry(drive string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, pending := c.idleTimers[drive]; pending {
		return
	}
	attempt := c.retryAttempts[drive]
	c.retryAttempts[drive] = attempt + 1
	delay := DefaultRetryInitial << min(attempt, 4)
	if delay > DefaultRetryMax {
		delay = DefaultRetryMax
	}
	c.idleTimers[drive] = time.AfterFunc(delay, func() {
		c.runFlushWithRetry(drive)
	})
}

// SetDebounce overrides the default idle debounce and active checkpoint durations.
func (c *CloudSync) SetDebounce(idle, max time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if idle > 0 {
		c.idleDebounce = idle
	}
	if max > 0 {
		c.activeCheckpoint = max
	}
}

// SetManualFlushHandler registers the callback used by FlushManual to upload manual-tier snapshots.
func (c *CloudSync) SetManualFlushHandler(fn func(drive string) error) {
	c.mu.Lock()
	c.onManualFlush = fn
	c.mu.Unlock()
}

// FlushManual cancels any pending debounce timer for drive and triggers a manual-tier snapshot upload.
func (c *CloudSync) FlushManual(drive string) {
	c.mu.Lock()
	if t := c.idleTimers[drive]; t != nil {
		t.Stop()
		delete(c.idleTimers, drive)
	}
	delete(c.dirtySince, drive)
	fn := c.onManualFlush
	if fn == nil {
		fn = c.onFlush
	}
	c.mu.Unlock()
	if fn != nil {
		if err := fn(drive); err != nil {
			c.scheduleRetry(drive)
		} else {
			c.mu.Lock()
			delete(c.retryAttempts, drive)
			c.mu.Unlock()
		}
	}
}

// FlushNow cancels any pending debounce timer for drive and invokes onFlush immediately.
func (c *CloudSync) FlushNow(drive string) error {
	c.mu.Lock()
	if t := c.idleTimers[drive]; t != nil {
		t.Stop()
		delete(c.idleTimers, drive)
	}
	delete(c.dirtySince, drive)
	fn := c.onFlush
	c.mu.Unlock()
	if fn != nil {
		if err := fn(drive); err != nil {
			c.scheduleRetry(drive)
			return err
		}
		c.mu.Lock()
		delete(c.retryAttempts, drive)
		c.mu.Unlock()
	}
	return nil
}

// Stop flushes any pending dirty drives synchronously and cancels timers on shutdown.
func (c *CloudSync) Stop() {
	c.mu.Lock()
	pending := make([]string, 0, len(c.dirtySince))
	for drive, t := range c.idleTimers {
		t.Stop()
		delete(c.idleTimers, drive)
	}
	for drive := range c.dirtySince {
		pending = append(pending, drive)
		delete(c.dirtySince, drive)
	}
	fn := c.onFlush
	c.mu.Unlock()

	if fn != nil {
		for _, drive := range pending {
			_ = fn(drive)
		}
	}
}

// AddConflicts stores newly detected conflicts and emits sync.conflict WS events.
func (c *CloudSync) AddConflicts(list []Conflict) {
	c.mu.Lock()
	for _, cf := range list {
		c.conflicts[cf.ID] = cf
	}
	c.mu.Unlock()

	if c.emit != nil {
		for _, cf := range list {
			c.emit("sync.conflict", cf)
		}
	}
}

// ListConflicts returns all unresolved conflicts.
func (c *CloudSync) ListConflicts() []Conflict {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Conflict, 0, len(c.conflicts))
	for _, cf := range c.conflicts {
		out = append(out, cf)
	}
	return out
}

// Resolve marks and removes a conflict after validating choice.
func (c *CloudSync) Resolve(id, choice string) (Conflict, error) {
	if err := ValidateResolution(choice); err != nil {
		return Conflict{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cf, ok := c.conflicts[id]
	if !ok {
		return Conflict{}, ErrConflictNotFound
	}
	cf.Resolution = choice
	delete(c.conflicts, id)
	return cf, nil
}

// EncodeDeltasZstd serializes and Zstd-compresses a delta batch purely in RAM.
func EncodeDeltasZstd(_ context.Context, deltas []DeltaEntry) ([]byte, error) {
	raw, err := json.Marshal(deltas)
	if err != nil {
		return nil, fmt.Errorf("syncer.encodeDeltas: marshal: %w", err)
	}
	defer clear(raw)

	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		return nil, fmt.Errorf("syncer.encodeDeltas: zstd init: %w", err)
	}
	defer func() { _ = enc.Close() }()
	return enc.EncodeAll(raw, make([]byte, 0, len(raw)/2)), nil
}

// DeviceID returns the device identifier used in AD_SYNC captions.
func (c *CloudSync) DeviceID() string {
	return c.deviceID
}
