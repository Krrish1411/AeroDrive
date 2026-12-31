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
