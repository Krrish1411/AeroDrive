package thumbs

import (
	"bytes"
	"testing"
)

func TestStageAppendBatchCombinesAndReplacesEntries(t *testing.T) {
	mgr := NewActivePackManager(t.TempDir())
	existing := []byte("OLD0")
	if err := mgr.Hydrate("normal", "100:1", 1, existing, []ActivePackEntry{
		{NodeID: "n0", Offset: 0, Size: int64(len(existing))},
	}); err != nil {
		t.Fatalf("Hydrate: %v", err)
	}

	items := []ActivePackItem{
		{NodeID: "n1", Thumb: []byte("AAA")},
		{NodeID: "n2", Thumb: []byte("BBBB")},
		{NodeID: "n1", Thumb: []byte("CCCCC")}, // replaces earlier n1 entry
	}
	packData, prevMsgID, frozen, entries, err := mgr.StageAppendBatch("normal", items)
	if err != nil {
		t.Fatalf("StageAppendBatch: %v", err)
	}
	if prevMsgID != 1 {
		t.Fatalf("expected prevMsgID=1, got %d", prevMsgID)
	}
	if frozen {
		t.Fatalf("expected small batch not frozen")
	}
	want := []byte("OLD0AAABBBBCCCCC")
	if !bytes.Equal(packData, want) {
		t.Fatalf("packData mismatch: got %q want %q", packData, want)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 unique entries (n0,n1,n2), got %d: %+v", len(entries), entries)
	}
	for _, e := range entries {
		slice := packData[e.Offset : e.Offset+e.Size]
		switch e.NodeID {
		case "n0":
			if string(slice) != "OLD0" {
				t.Fatalf("n0 slice mismatch: %q", slice)
			}
		case "n1":
			if string(slice) != "CCCCC" {
				t.Fatalf("n1 slice mismatch: %q", slice)
			}
		case "n2":
			if string(slice) != "BBBB" {
				t.Fatalf("n2 slice mismatch: %q", slice)
			}
		}
	}
}

func TestRemoveNodesPartialAndFullPrune(t *testing.T) {
	mgr := NewActivePackManager(t.TempDir())
	data := []byte("AAABBBBCC")
	if err := mgr.Hydrate("normal", "100:5", 5, data, []ActivePackEntry{
		{NodeID: "a", Offset: 0, Size: 3},
		{NodeID: "b", Offset: 3, Size: 4},
		{NodeID: "c", Offset: 7, Size: 2},
	}); err != nil {
		t.Fatalf("Hydrate: %v", err)
	}

	// Partial prune: remove "b".
	compacted, prevMsgID, entries, changed, empty, err := mgr.RemoveNodes("normal", map[string]bool{"b": true})
	if err != nil || !changed || empty || prevMsgID != 5 {
		t.Fatalf("unexpected partial prune: changed=%t empty=%t prev=%d err=%v", changed, empty, prevMsgID, err)
	}
	if string(compacted) != "AAACC" || len(entries) != 2 || entries[1].Offset != 3 || entries[1].Size != 2 {
		t.Fatalf("bad compacted pack: %q entries=%+v", compacted, entries)
	}
	if err := mgr.CommitUploaded("normal", "100:6", 6, compacted, entries, false); err != nil {
		t.Fatalf("CommitUploaded: %v", err)
	}

	// Full prune: remove remaining "a" and "c".
	_, prevMsgID2, entries2, changed2, empty2, err := mgr.RemoveNodes("normal", map[string]bool{"a": true, "c": true})
	if err != nil || !changed2 || !empty2 || prevMsgID2 != 6 || len(entries2) != 0 {
		t.Fatalf("expected full empty prune, got changed=%t empty=%t prev=%d entries=%+v err=%v", changed2, empty2, prevMsgID2, entries2, err)
	}
}
