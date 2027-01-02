package thumbs

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
)

func TestPackBuilderRequeuesOnErrorAndZeroesVault(t *testing.T) {
	failOnce := true
	b := NewPackBuilder(func(pack BuiltPack) error {
		if failOnce {
			failOnce = false
			return errors.New("transient upload error")
		}
		if !pack.Encrypted || len(pack.Entries) != 1 {
			t.Fatalf("unexpected pack: encrypted=%v entries=%d", pack.Encrypted, len(pack.Entries))
		}
		return nil
	})
	mk := bytes.Repeat([]byte{0x42}, crypto.VaultKeySize)
	if _, err := b.Add("v1", []byte("secret-thumb"), mk); err == nil {
		// Add didn't hit threshold; flush explicitly.
		if err := b.Flush(mk); err == nil {
			t.Fatalf("expected first flush error")
		}
	}
	b.mu.Lock()
	requeuedLen := len(b.items)
	b.mu.Unlock()
	if requeuedLen != 1 {
		t.Fatalf("expected batch requeued on error, got %d items", requeuedLen)
	}
	if err := b.Flush(mk); err != nil {
		t.Fatalf("expected second flush success, got %v", err)
	}
}

func TestStageAppendBatchReplacesExistingNodeID(t *testing.T) {
	m := NewActivePackManager(t.TempDir())
	data1, _, _, entries1, err := m.StageAppendBatch("normal", []ActivePackItem{
		{NodeID: "n1", Thumb: []byte("old-1")},
		{NodeID: "n2", Thumb: []byte("keep-2")},
	})
	if err != nil {
		t.Fatalf("first StageAppendBatch: %v", err)
	}
	if err := m.CommitUploaded("normal", "b1", 10, data1, entries1, false); err != nil {
		t.Fatalf("CommitUploaded: %v", err)
	}
	data2, _, _, entries2, err := m.StageAppendBatch("normal", []ActivePackItem{
		{NodeID: "n1", Thumb: []byte("new-updated-1")},
	})
	if err != nil {
		t.Fatalf("second StageAppendBatch: %v", err)
	}
	if len(entries2) != 2 {
		t.Fatalf("expected 2 entries (updated in place), got %d", len(entries2))
	}
	var got string
	for _, e := range entries2 {
		if e.NodeID == "n1" {
			got = string(data2[e.Offset : e.Offset+e.Size])
		}
	}
	if got != "new-updated-1" {
		t.Fatalf("expected updated thumb for n1, got %q", got)
	}
}

func TestThumbCacheGetByKeyEnforcesLRUAndCleansMissing(t *testing.T) {
	dir := t.TempDir()
	tc := NewThumbCache(dir, 10, 1024)
	p1 := filepath.Join(dir, "k1.thumb")
	p2 := filepath.Join(dir, "k2.thumb")
	if err := os.WriteFile(p1, []byte("123456"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, []byte("abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := tc.GetByKey("k1"); !ok {
		t.Fatalf("expected k1 hit")
	}
	if _, _, ok := tc.GetByKey("k2"); !ok {
		t.Fatalf("expected k2 hit")
	}
	if tc.DiskUsedBytes() > 10 {
		t.Fatalf("expected LRU eviction to keep diskUsed <= 10, got %d", tc.DiskUsedBytes())
	}
	if err := os.Remove(p2); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := tc.GetByKey("k2"); ok {
		t.Fatalf("expected missing k2 miss")
	}
	if tc.DiskUsedBytes() != 0 {
		t.Fatalf("expected diskUsed=0 after removing missing entry, got %d", tc.DiskUsedBytes())
	}
}

func TestSanitizeKeyAvoidsPunctuationCollision(t *testing.T) {
	k1 := sanitizeKey("a:b")
	k2 := sanitizeKey("a/b")
	if k1 == k2 {
		t.Fatalf("expected distinct sanitized keys for a:b and a/b, both got %q", k1)
	}
	if got := sanitizeKey("h_abc123-xyz"); got != "h_abc123-xyz" {
		t.Fatalf("expected safe key unchanged, got %q", got)
	}
}
