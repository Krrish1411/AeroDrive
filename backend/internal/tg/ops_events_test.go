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
