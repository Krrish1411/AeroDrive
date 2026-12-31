package thumbs

import (
	"bytes"
	"testing"
)

func TestAppendAndStripPackFooterRoundTrip(t *testing.T) {
	payload := append([]byte("WEBP_A"), []byte("WEBP_BBBB")...)
	entries := []ActivePackEntry{
		{NodeID: "n1", Offset: 0, Size: 6},
		{NodeID: "n2", Offset: 6, Size: 9},
	}

	framed := AppendPackFooter(payload, entries)
	if len(framed) <= len(payload) {
		t.Fatalf("expected framed pack to grow with footer, got %d <= %d", len(framed), len(payload))
	}

	gotPayload, gotEntries, ok := StripPackFooter(framed)
	if !ok {
		t.Fatalf("expected StripPackFooter ok=true")
	}
	if !bytes.Equal(gotPayload, payload) {
		t.Fatalf("payload mismatch: got %q, want %q", gotPayload, payload)
	}
	if len(gotEntries) != 2 || gotEntries[0] != entries[0] || gotEntries[1] != entries[1] {
		t.Fatalf("entries mismatch: got %+v, want %+v", gotEntries, entries)
	}
}

func TestStripPackFooterLegacyAndMalformed(t *testing.T) {
	legacy := []byte("RAW_LEGACY_WEBP_BYTES")
	got, entries, ok := StripPackFooter(legacy)
	if ok || len(entries) != 0 || !bytes.Equal(got, legacy) {
		t.Fatalf("legacy pack should pass through untouched: ok=%v entries=%v", ok, entries)
	}

	badMagic := []byte("DATA1234BADX")
	got, entries, ok = StripPackFooter(badMagic)
	if ok || len(entries) != 0 || !bytes.Equal(got, badMagic) {
		t.Fatalf("bad magic should return false cleanly")
	}

	oob := AppendPackFooter([]byte("SHORT"), []ActivePackEntry{
		{NodeID: "n-bad", Offset: 0, Size: 999},
	})
	got, entries, ok = StripPackFooter(oob)
	if ok || len(entries) != 0 || !bytes.Equal(got, []byte("SHORT")) {
		t.Fatalf("out-of-bounds entry should be filtered out safely: ok=%v entries=%v got=%q", ok, entries, got)
	}
}
