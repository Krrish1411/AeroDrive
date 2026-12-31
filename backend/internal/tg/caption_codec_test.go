package tg

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalCaptionCodecRoundTrip(t *testing.T) {
	in := CaptionMeta{
		NodeID:   "node-123",
		ParentID: "folder-456",
		Name:     "Holiday.mp4",
		Path:     "/Photos/2026/Goa/Holiday.mp4",
		NodeType: "file",
		MimeType: "video/mp4",
		Size:     1048576,
		PartIdx:  1,
		PartTot:  3,
		PartGrp:  "grp-789",
	}
	encoded := EncodeNormalCaption(in)
	if utf8.RuneCountInString(encoded) > MaxTelegramCaptionRunes {
		t.Fatalf("caption exceeded %d runes: %d", MaxTelegramCaptionRunes, utf8.RuneCountInString(encoded))
	}
	got, ok := DecodeNormalCaption(encoded)
	if !ok {
		t.Fatalf("DecodeNormalCaption failed for %q", encoded)
	}
	if got.Version != 1 || got.NodeID != in.NodeID || got.ParentID != in.ParentID || got.Name != in.Name ||
		got.NodeType != in.NodeType || got.MimeType != in.MimeType || got.Size != in.Size ||
		got.PartIdx != in.PartIdx || got.PartTot != in.PartTot || got.PartGrp != in.PartGrp {
		t.Fatalf("round-trip mismatch:\n got=%+v\nwant=%+v", got, in)
	}
}

func TestNormalCaptionDeepPathClampedTo1024(t *testing.T) {
	deepPath := "/" + strings.Repeat("VeryLongFolderName/", 80) + "Report.pdf"
	if len(deepPath) < 1500 {
		t.Fatalf("expected deepPath >= 1500 chars, got %d", len(deepPath))
	}
	encoded := EncodeNormalCaption(CaptionMeta{
		NodeID:   "n-deep",
		ParentID: "p-deep",
		Name:     "Report.pdf",
		Path:     deepPath,
		NodeType: "file",
		MimeType: "application/pdf",
		Size:     4200,
	})
	if n := utf8.RuneCountInString(encoded); n > MaxTelegramCaptionRunes {
		t.Fatalf("deep caption exceeded 1024 runes: %d", n)
	}
	got, ok := DecodeNormalCaption(encoded)
	if !ok || got.NodeID != "n-deep" || got.ParentID != "p-deep" || got.Name != "Report.pdf" {
		t.Fatalf("deep caption decode failed: ok=%v got=%+v", ok, got)
	}
}

func TestVaultCaptionCodecZeroPlaintextAndRoundTrip(t *testing.T) {
	key := make([]byte, 32)
	wrongKey := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
		wrongKey[i] = byte(255 - i)
	}
	in := CaptionMeta{
		NodeID:   "vnode-1",
		ParentID: "vault_root",
		Name:     "SecretTax2026.pdf",
		Path:     "/Finance/Taxes/SecretTax2026.pdf",
		NodeType: "file",
		MimeType: "application/pdf",
		Size:     99999,
	}
	encoded, err := EncodeVaultCaption(in, key)
	if err != nil {
		t.Fatalf("EncodeVaultCaption: %v", err)
	}
	if !strings.HasPrefix(encoded, VaultCaptionPrefix) {
		t.Fatalf("expected prefix %q, got %q", VaultCaptionPrefix, encoded)
	}
	if utf8.RuneCountInString(encoded) > MaxTelegramCaptionRunes {
		t.Fatalf("vault caption exceeded 1024 runes: %d", utf8.RuneCountInString(encoded))
	}
	if strings.Contains(encoded, "SecretTax2026.pdf") || strings.Contains(encoded, "Finance") || strings.Contains(encoded, "application/pdf") {
		t.Fatalf("SECURITY VIOLATION: vault caption leaked plaintext: %s", encoded)
	}

	got, ok, err := DecodeVaultCaption(encoded, key)
	if err != nil || !ok {
		t.Fatalf("DecodeVaultCaption failed: ok=%v err=%v", ok, err)
	}
	if got.NodeID != in.NodeID || got.ParentID != in.ParentID || got.Name != in.Name || got.MimeType != in.MimeType {
		t.Fatalf("vault round-trip mismatch: got=%+v want=%+v", got, in)
	}

	if _, ok, err := DecodeVaultCaption(encoded, wrongKey); !ok || err == nil {
		t.Fatalf("expected wrong key to fail decryption, got ok=%v err=%v", ok, err)
	}
}

func TestCaptionKeepsLeafSegmentOnUltraDeepPath(t *testing.T) {
	deepDir := "/" + strings.Repeat("NestedFolderAlphaBeta/", 50) + "ExactLeaf2026"
	if len(deepDir) < 1024 {
		t.Fatalf("expected >1024 char deepDir, got %d", len(deepDir))
	}
	encoded := EncodeNormalCaption(CaptionMeta{
		NodeID:   "node-ultra",
		ParentID: "pid-leaf",
		Name:     "final_report.pdf",
		Path:     deepDir + "/final_report.pdf",
		NodeType: "file",
		MimeType: "application/pdf",
		Size:     12345,
	})
	if n := utf8.RuneCountInString(encoded); n > MaxTelegramCaptionRunes {
		t.Fatalf("caption exceeded 1024 runes: %d", n)
	}
	got, ok := DecodeNormalCaption(encoded)
	if !ok {
		t.Fatalf("DecodeNormalCaption failed")
	}
	if !strings.HasSuffix(got.ParentPath, "ExactLeaf2026") {
		t.Fatalf("expected leaf folder preserved in ParentPath, got %q", got.ParentPath)
	}
}
