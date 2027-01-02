package thumbs

import (
	"bytes"
	"testing"
	"time"
)

func TestThumbCacheHashKeyAndDynamicLRUEviction(t *testing.T) {
	dir := t.TempDir()
	c := NewThumbCache(dir, 1024, 1024)

	payload1 := append([]byte("RIFF\x88\x01\x00\x00WEBP"), bytes.Repeat([]byte("A"), 388)...)
	payload2 := bytes.Repeat([]byte("B"), 400)
	payload3 := bytes.Repeat([]byte("C"), 400)

	// Two different logical nodes sharing the same BLAKE3 content key hit the same cache entry.
	keyA := "h_deadbeef01"
	c.PutByKey(keyA, payload1, "image/webp")
	got, mimeType, hit := c.GetByKey(keyA)
	if !hit || !bytes.Equal(got, payload1) || mimeType != "image/webp" {
		t.Fatalf("expected hash-key hit for %s, hit=%v mime=%s len=%d", keyA, hit, mimeType, len(got))
	}
	if used := c.DiskUsedBytes(); used != 400 {
		t.Fatalf("expected DiskUsedBytes=400, got %d", used)
	}

	time.Sleep(5 * time.Millisecond)
	c.PutByKey("h_second02", payload2, "image/webp")
	time.Sleep(5 * time.Millisecond)
	// Touch keyA so h_second02 becomes LRU tail.
	if _, _, ok := c.GetByKey(keyA); !ok {
		t.Fatalf("expected keyA still cached")
	}

	// Lower cap so only 1 entry (<= 500 B) fits -> h_second02 evicted, keyA kept.
	c.SetMaxDiskBytes(500)
	if used := c.DiskUsedBytes(); used > 500 {
		t.Fatalf("expected DiskUsedBytes <= 500 after SetMaxDiskBytes, got %d", used)
	}
	if _, _, ok := c.GetByKey("h_second02"); ok {
		t.Fatalf("expected LRU entry h_second02 to be evicted")
	}
	if _, _, ok := c.GetByKey(keyA); !ok {
		t.Fatalf("expected recently-used entry %s to remain cached", keyA)
	}

	// Inserting payload3 should evict keyA to stay <= 500 B.
	c.PutByKey("h_third03", payload3, "image/webp")
	if used := c.DiskUsedBytes(); used > 500 {
		t.Fatalf("expected DiskUsedBytes <= 500 after insert, got %d", used)
	}
	if _, _, ok := c.GetByKey("h_third03"); !ok {
		t.Fatalf("expected newest entry h_third03 cached")
	}
}
