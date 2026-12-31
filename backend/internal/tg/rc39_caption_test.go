package tg

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestEncodeNormalCaptionLongPathRemainsDecodable(t *testing.T) {
	longParent := strings.Repeat("VeryLongFolderSegmentName/", 40) + "LeafDir"
	longName := strings.Repeat("report_final_version_", 12) + ".pdf"
	capStr := EncodeNormalCaption(CaptionMeta{
		NodeID:     "n-long-123",
		ParentID:   "p-long-456",
		ParentPath: longParent,
		Name:       longName,
		NodeType:   "file",
		MimeType:   "application/pdf",
		Size:       123456,
	})

	if n := utf8.RuneCountInString(capStr); n > MaxTelegramCaptionRunes {
		t.Fatalf("encoded caption exceeded %d runes: got %d", MaxTelegramCaptionRunes, n)
	}
	dec, ok := DecodeNormalCaption(capStr)
	if !ok {
		t.Fatalf("expected long caption to remain valid decodable base64url ADv1|, got %q", capStr)
	}
	if dec.NodeID != "n-long-123" || dec.ParentID != "p-long-456" {
		t.Fatalf("decoded identity mismatch: %+v", dec)
	}
}
