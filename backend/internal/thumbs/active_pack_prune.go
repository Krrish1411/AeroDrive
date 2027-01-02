package thumbs

import (
	"bytes"
	"encoding/json"
	"os"
)

// RemoveNodes strips any entries belonging to nodeIDs from the active rolling pack
// and returns a contiguously compacted buffer with recalculated offsets.
func (m *ActivePackManager) RemoveNodes(
	drive string,
	nodeIDs map[string]bool,
) (packData []byte, prevMsgID int64, entries []ActivePackEntry, changed bool, empty bool, err error) {
	if len(nodeIDs) == 0 {
		return nil, 0, nil, false, false, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	rawState, rErr := os.ReadFile(m.statePath(drive))
	if rErr != nil {
		return nil, 0, nil, false, false, nil
	}
	var st ActivePackState
	if err = json.Unmarshal(rawState, &st); err != nil {
		return nil, 0, nil, false, false, nil
	}
	prevMsgID = st.MsgID
	existing, pErr := os.ReadFile(m.packPath(drive))
	if pErr != nil {
		return nil, prevMsgID, st.Entries, false, false, pErr
	}

	var buf bytes.Buffer
	kept := make([]ActivePackEntry, 0, len(st.Entries))
	for _, e := range st.Entries {
		if nodeIDs[e.NodeID] {
			changed = true
			continue
		}
		if e.Size <= 0 || !validRange(e.Offset, e.Size, int64(len(existing))) {
			changed = true
			continue
		}
		newOff := int64(buf.Len())
		buf.Write(existing[e.Offset : e.Offset+e.Size])
		kept = append(kept, ActivePackEntry{
			NodeID: e.NodeID,
			Offset: newOff,
			Size:   e.Size,
		})
	}
	if !changed {
		return nil, prevMsgID, st.Entries, false, len(st.Entries) == 0, nil
	}
	return buf.Bytes(), prevMsgID, kept, true, len(kept) == 0, nil
}
