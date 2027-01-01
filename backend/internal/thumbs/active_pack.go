package thumbs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/krrish1411/aerodrive/backend/internal/config"
)

const (
	// ActivePackMaxItems freezes the rolling .atp pack once it reaches 80 thumbnails.
	ActivePackMaxItems = 80
	// ActivePackMaxBytes freezes the rolling .atp pack once it reaches 1 MiB.
	ActivePackMaxBytes = 1024 * 1024
)

// ActivePackEntry records a thumbnail's byte range inside the active pack file.
type ActivePackEntry struct {
	NodeID string `json:"node_id"`
	Offset int64  `json:"offset"`
	Size   int64  `json:"size"`
}

// ActivePackState stores the active rolling thumbnail pack metadata on local disk.
type ActivePackState struct {
	MsgID   int64             `json:"msg_id"`
	BlobID  string            `json:"blob_id"`
	Entries []ActivePackEntry `json:"entries"`
}

// ActivePackManager manages one rolling open .atp pack per drive so thumbnails
// stay persisted on Telegram even before reaching 80 items.
type ActivePackManager struct {
	mu  sync.Mutex
	dir string
}

// NewActivePackManager creates a rolling pack manager storing state under dir.
func NewActivePackManager(dir string) *ActivePackManager {
	return &ActivePackManager{dir: dir}
}

func (m *ActivePackManager) packPath(drive string) string {
	return filepath.Join(m.dir, "active_pack_"+drive+".atp")
}

func (m *ActivePackManager) loadValidatedStateLocked(drive string) (ActivePackState, []byte) {
	var st ActivePackState
	if raw, rErr := os.ReadFile(m.statePath(drive)); rErr == nil {
		_ = json.Unmarshal(raw, &st)
	}
	existing, _ := os.ReadFile(m.packPath(drive))
	existingLen := int64(len(existing))
	for _, e := range st.Entries {
		if !validRange(e.Offset, e.Size, existingLen) {
			return ActivePackState{}, nil
		}
	}
	return st, existing
}

func (m *ActivePackManager) statePath(drive string) string {
	return filepath.Join(m.dir, "active_pack_"+drive+".json")
}

// Append adds a thumbnail to the rolling active pack and returns the updated pack bytes,
// the previous Telegram message ID (for replacement/delete), and whether the pack is now frozen.
func (m *ActivePackManager) Append(drive, nodeID string, thumb []byte) (packData []byte, prevMsgID int64, frozen bool, entry ActivePackEntry, err error) {
	if len(thumb) == 0 {
		return nil, 0, false, ActivePackEntry{}, fmt.Errorf("thumbs.activePack: empty thumbnail")
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if err = os.MkdirAll(m.dir, 0o700); err != nil {
		return nil, 0, false, ActivePackEntry{}, fmt.Errorf("thumbs.activePack: mkdir: %w", err)
	}

	st, existing := m.loadValidatedStateLocked(drive)
	prevMsgID = st.MsgID

	entry = ActivePackEntry{
		NodeID: nodeID,
		Offset: int64(len(existing)),
		Size:   int64(len(thumb)),
	}
	var buf bytes.Buffer
	buf.Write(existing)
	buf.Write(thumb)
	packData = buf.Bytes()

	st.Entries = append(st.Entries, entry)
	frozen = len(st.Entries) >= ActivePackMaxItems || len(packData) >= ActivePackMaxBytes

	if err = config.AtomicWriteFile(m.packPath(drive), packData, 0o600); err != nil {
		return nil, 0, false, ActivePackEntry{}, fmt.Errorf("thumbs.activePack: write pack: %w", err)
	}
	rawState, _ := json.Marshal(st)
	if err = config.AtomicWriteFile(m.statePath(drive), rawState, 0o600); err != nil {
		return nil, 0, false, ActivePackEntry{}, fmt.Errorf("thumbs.activePack: write state: %w", err)
	}
	return packData, prevMsgID, frozen, entry, nil
}

// MarkUploaded records the new Telegram message/blob ID after uploading the active pack.
// If frozen is true, the active pack files are cleared so the next upload starts a fresh pack.
func (m *ActivePackManager) MarkUploaded(drive, blobID string, msgID int64, frozen bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if frozen {
		_ = os.Remove(m.packPath(drive))
		_ = os.Remove(m.statePath(drive))
		return nil
	}
	var st ActivePackState
	if raw, rErr := os.ReadFile(m.statePath(drive)); rErr == nil {
		_ = json.Unmarshal(raw, &st)
	}
	st.BlobID = blobID
	st.MsgID = msgID
	rawState, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return config.AtomicWriteFile(m.statePath(drive), rawState, 0o600)
}

// CurrentEntries returns a snapshot of all thumbnail entries in the active rolling pack.
func (m *ActivePackManager) CurrentEntries(drive string) []ActivePackEntry {
	m.mu.Lock()
	defer m.mu.Unlock()

	var st ActivePackState
	if raw, err := os.ReadFile(m.statePath(drive)); err == nil {
		_ = json.Unmarshal(raw, &st)
	}
	out := make([]ActivePackEntry, len(st.Entries))
	copy(out, st.Entries)
	return out
}

// CurrentBlobID returns the blob ID of the active un-frozen pack for drive, if any.
func (m *ActivePackManager) CurrentBlobID(drive string) string {
	m.mu.Lock()
	defer m.mu.Unlock()

	var st ActivePackState
	if raw, err := os.ReadFile(m.statePath(drive)); err == nil {
		_ = json.Unmarshal(raw, &st)
	}
	return st.BlobID
}

// Reset clears in-memory/on-disk active rolling pack state for drive so the next
// upload cleanly re-hydrates from the latest cloud pack in SQLite.
func (m *ActivePackManager) Reset(drive string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_ = os.Remove(m.packPath(drive))
	_ = os.Remove(m.statePath(drive))
}

// StageAppend builds the candidate pack buffer in memory without mutating disk state.
// Call CommitUploaded after Telegram upload succeeds to persist atomically.
func (m *ActivePackManager) StageAppend(drive, nodeID string, thumb []byte) (packData []byte, prevMsgID int64, frozen bool, entries []ActivePackEntry, err error) {
	if len(thumb) == 0 {
		return nil, 0, false, nil, fmt.Errorf("thumbs.activePack: empty thumbnail")
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	st, existing := m.loadValidatedStateLocked(drive)
	prevMsgID = st.MsgID

	entry := ActivePackEntry{
		NodeID: nodeID,
		Offset: int64(len(existing)),
		Size:   int64(len(thumb)),
	}
	var buf bytes.Buffer
	buf.Write(existing)
	buf.Write(thumb)
	packData = buf.Bytes()

	entries = append(append([]ActivePackEntry(nil), st.Entries...), entry)
	frozen = len(entries) >= ActivePackMaxItems || len(packData) >= ActivePackMaxBytes
	return packData, prevMsgID, frozen, entries, nil
}

// ActivePackItem is one staged thumbnail awaiting a batched pack upload.
type ActivePackItem struct {
	NodeID string
	Thumb  []byte
}

// StageAppendBatch builds one candidate pack buffer from the existing on-disk pack
// plus all valid items in a single pass without mutating disk state.
func (m *ActivePackManager) StageAppendBatch(drive string, items []ActivePackItem) (packData []byte, prevMsgID int64, frozen bool, entries []ActivePackEntry, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	st, existing := m.loadValidatedStateLocked(drive)
	prevMsgID = st.MsgID

	var buf bytes.Buffer
	buf.Write(existing)
	entries = append([]ActivePackEntry(nil), st.Entries...)
	existingSet := make(map[string]bool, len(entries))
	for _, e := range entries {
		existingSet[e.NodeID] = true
	}
	// Deduplicate within the batch keeping the latest item per NodeID.
	latestIdx := make(map[string]int, len(items))
	for i, item := range items {
		if len(item.Thumb) > 0 && item.NodeID != "" {
			latestIdx[item.NodeID] = i
		}
	}
	added := 0
	for i, item := range items {
		if len(item.Thumb) == 0 || item.NodeID == "" || latestIdx[item.NodeID] != i || existingSet[item.NodeID] {
			continue
		}
		entry := ActivePackEntry{
			NodeID: item.NodeID,
			Offset: int64(buf.Len()),
			Size:   int64(len(item.Thumb)),
		}
		buf.Write(item.Thumb)
		entries = append(entries, entry)
		existingSet[item.NodeID] = true
		added++
	}
	if added == 0 {
		return nil, prevMsgID, false, nil, fmt.Errorf("thumbs.activePack: empty batch")
	}
	packData = buf.Bytes()
	frozen = len(entries) >= ActivePackMaxItems || len(packData) >= ActivePackMaxBytes
	return packData, prevMsgID, frozen, entries, nil
}

// CommitUploaded atomically persists the staged pack and state after upload succeeds.
// If frozen is true, the active pack files are cleared so the next upload starts fresh.
func (m *ActivePackManager) CommitUploaded(drive, blobID string, msgID int64, packData []byte, entries []ActivePackEntry, frozen bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if frozen {
		_ = os.Remove(m.packPath(drive))
		_ = os.Remove(m.statePath(drive))
		return nil
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return fmt.Errorf("thumbs.activePack: mkdir: %w", err)
	}
	if err := config.AtomicWriteFile(m.packPath(drive), packData, 0o600); err != nil {
		return fmt.Errorf("thumbs.activePack: write pack: %w", err)
	}
	rawState, err := json.Marshal(ActivePackState{MsgID: msgID, BlobID: blobID, Entries: entries})
	if err != nil {
		return err
	}
	return config.AtomicWriteFile(m.statePath(drive), rawState, 0o600)
}

// Hydrate seeds the active rolling pack from an existing <1MB Telegram pack
// after app restart or on a second device so thumbnails keep appending to one pack.
func (m *ActivePackManager) Hydrate(drive, blobID string, msgID int64, data []byte, entries []ActivePackEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return fmt.Errorf("thumbs.activePack: mkdir: %w", err)
	}
	if err := config.AtomicWriteFile(m.packPath(drive), data, 0o600); err != nil {
		return fmt.Errorf("thumbs.activePack: hydrate pack: %w", err)
	}
	raw, err := json.Marshal(ActivePackState{MsgID: msgID, BlobID: blobID, Entries: entries})
	if err != nil {
		return err
	}
	return config.AtomicWriteFile(m.statePath(drive), raw, 0o600)
}
