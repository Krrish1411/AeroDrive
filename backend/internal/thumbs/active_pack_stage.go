package thumbs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"

	"github.com/krrish1411/aerodrive/backend/internal/config"
)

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
// Existing NodeIDs have their entry offset/size updated to the new thumbnail bytes.
func (m *ActivePackManager) StageAppendBatch(drive string, items []ActivePackItem) (packData []byte, prevMsgID int64, frozen bool, entries []ActivePackEntry, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	st, existing := m.loadValidatedStateLocked(drive)
	prevMsgID = st.MsgID

	var buf bytes.Buffer
	buf.Write(existing)
	entries = append([]ActivePackEntry(nil), st.Entries...)
	existingIdx := make(map[string]int, len(entries))
	for i, e := range entries {
		existingIdx[e.NodeID] = i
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
		if len(item.Thumb) == 0 || item.NodeID == "" || latestIdx[item.NodeID] != i {
			continue
		}
		_, exists := existingIdx[item.NodeID]
		if added > 0 && ((!exists && len(entries) >= ActivePackMaxItems) || buf.Len()+len(item.Thumb) > ActivePackMaxBytes) {
			break
		}
		entry := ActivePackEntry{
			NodeID: item.NodeID,
			Offset: int64(buf.Len()),
			Size:   int64(len(item.Thumb)),
		}
		buf.Write(item.Thumb)
		if exists {
			entries[existingIdx[item.NodeID]] = entry
		} else {
			existingIdx[item.NodeID] = len(entries)
			entries = append(entries, entry)
		}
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
	return m.commitUploadedLocked(drive, blobID, msgID, packData, entries, frozen, 0, false)
}

// CommitUploadedWithGen atomically persists the staged pack only if the on-disk generation matches expectedGen.
// Returns ErrPackGenerationMismatch if another flush or RemoveNodes updated the pack in the meantime.
func (m *ActivePackManager) CommitUploadedWithGen(drive, blobID string, msgID int64, packData []byte, entries []ActivePackEntry, frozen bool, expectedGen uint64) error {
	return m.commitUploadedLocked(drive, blobID, msgID, packData, entries, frozen, expectedGen, true)
}

func (m *ActivePackManager) commitUploadedLocked(drive, blobID string, msgID int64, packData []byte, entries []ActivePackEntry, frozen bool, expectedGen uint64, checkGen bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var cur ActivePackState
	if raw, rErr := os.ReadFile(m.statePath(drive)); rErr == nil {
		_ = json.Unmarshal(raw, &cur)
	}
	if checkGen && cur.Generation != expectedGen {
		return ErrPackGenerationMismatch
	}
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
	rawState, err := json.Marshal(ActivePackState{
		MsgID:      msgID,
		BlobID:     blobID,
		Generation: cur.Generation + 1,
		Entries:    entries,
	})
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
	var cur ActivePackState
	if raw, rErr := os.ReadFile(m.statePath(drive)); rErr == nil {
		_ = json.Unmarshal(raw, &cur)
	}
	if err := config.AtomicWriteFile(m.packPath(drive), data, 0o600); err != nil {
		return fmt.Errorf("thumbs.activePack: hydrate pack: %w", err)
	}
	raw, err := json.Marshal(ActivePackState{
		MsgID:      msgID,
		BlobID:     blobID,
		Generation: cur.Generation + 1,
		Entries:    entries,
	})
	if err != nil {
		return err
	}
	return config.AtomicWriteFile(m.statePath(drive), raw, 0o600)
}
