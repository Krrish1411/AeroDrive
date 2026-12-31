package tg

import (
	"strings"
	"testing"
)

func TestOpsEventNormalRoundTrip(t *testing.T) {
	in := OpsEvent{
		Op:          "rename",
		Drive:       "normal",
		NodeID:      "folder-1",
		NewName:     "Trips_2026",
		NewParentID: "root",
		Timestamp:   1700000000,
	}
	encoded, err := EncodeOpsEvent(in, nil)
	if err != nil {
		t.Fatalf("EncodeOpsEvent: %v", err)
	}
	if !strings.HasPrefix(encoded, NormalOpsEventPrefix) {
		t.Fatalf("expected prefix %q, got %q", NormalOpsEventPrefix, encoded)
	}
	got, ok, err := DecodeOpsEvent(encoded, nil)
	if err != nil || !ok {
		t.Fatalf("DecodeOpsEvent: ok=%v err=%v", ok, err)
	}
	if got.Version != 1 || got.Op != in.Op || got.NodeID != in.NodeID || got.NewName != in.NewName || got.NewParentID != in.NewParentID {
		t.Fatalf("mismatch: got=%+v want=%+v", got, in)
	}
}

func TestOpsEventVaultZeroPlaintext(t *testing.T) {
	key := make([]byte, 32)
	wrongKey := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 10)
		wrongKey[i] = byte(i + 99)
	}
	in := OpsEvent{
		Op:          "move",
		Drive:       "vault",
		NodeID:      "v-node-7",
		NewName:     "PassportScan_2026.pdf",
		NewParentID: "vault_root",
	}
	encoded, err := EncodeOpsEvent(in, key)
	if err != nil {
		t.Fatalf("EncodeOpsEvent vault: %v", err)
	}
	if !strings.HasPrefix(encoded, VaultOpsEventPrefix) {
		t.Fatalf("expected prefix %q, got %q", VaultOpsEventPrefix, encoded)
	}
	if strings.Contains(encoded, "PassportScan_2026.pdf") || strings.Contains(encoded, "vault_root") {
		t.Fatalf("SECURITY VIOLATION: vault ops event leaked plaintext: %s", encoded)
	}

	got, ok, err := DecodeOpsEvent(encoded, key)
	if err != nil || !ok {
		t.Fatalf("DecodeOpsEvent vault: ok=%v err=%v", ok, err)
	}
	if got.Op != in.Op || got.NodeID != in.NodeID || got.NewName != in.NewName {
		t.Fatalf("vault ops mismatch: got=%+v want=%+v", got, in)
	}

	if _, ok, err := DecodeOpsEvent(encoded, wrongKey); !ok || err == nil {
		t.Fatalf("expected wrong key to fail, got ok=%v err=%v", ok, err)
	}
}

func TestOpsEventMkdirTreeRoundTrip(t *testing.T) {
	in := OpsEvent{
		Op:    "mkdir_tree",
		Drive: "normal",
		Tree: []OpsFolderNode{
			{ID: "d0", ParentID: "root", Name: "Stress"},
			{ID: "d1", ParentID: "d0", Name: "Level1"},
			{ID: "d2", ParentID: "d1", Name: "Level2"},
			{ID: "d3", ParentID: "d2", Name: "Level3"},
		},
		Timestamp: 1700001234,
	}
	encoded, err := EncodeOpsEvent(in, nil)
	if err != nil {
		t.Fatalf("EncodeOpsEvent mkdir_tree: %v", err)
	}
	if len(encoded) > 1024 {
		t.Fatalf("expected compact mkdir_tree <= 1024 chars, got %d", len(encoded))
	}
	got, ok, err := DecodeOpsEvent(encoded, nil)
	if err != nil || !ok {
		t.Fatalf("DecodeOpsEvent mkdir_tree: ok=%v err=%v", ok, err)
	}
	if got.Op != "mkdir_tree" || len(got.Tree) != 4 || got.Tree[3].ID != "d3" || got.Tree[3].ParentID != "d2" {
		t.Fatalf("unexpected decoded mkdir_tree: %+v", got)
	}
}
