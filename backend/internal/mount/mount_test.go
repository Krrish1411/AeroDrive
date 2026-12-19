package mount

import (
	"errors"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestIdleFreeingLRUCacheEvictsToZeroMB(t *testing.T) {
	c := NewIdleFreeingLRUCache(16, 40*time.Millisecond, 20*time.Millisecond)
	defer c.Close()

	c.Put("chunk-1", make([]byte, 512*1024), true)
	c.Put("chunk-2", make([]byte, 512*1024), false)
	if c.UsedBytes() != 1024*1024 {
		t.Fatalf("expected 1 MB used, got %d", c.UsedBytes())
	}

	time.Sleep(110 * time.Millisecond)
	if c.UsedBytes() != 0 {
		t.Fatalf("expected cache to auto-free back to 0 MB when idle, got %d", c.UsedBytes())
	}
}

func TestAdapterInPlaceEditCapAndEveryTimeWarning(t *testing.T) {
	var events []string
	adapter := NewAdapter(25, true, func(ev string, _ any) {
		events = append(events, ev)
	})

	// Vault hidden while locked.
	if got := adapter.RootEntries(false); len(got) != 1 || got[0] != NormalMountDir {
		t.Fatalf("vault dir must be hidden when locked: %v", got)
	}
	if got := adapter.RootEntries(true); len(got) != 2 {
		t.Fatalf("expected both drives when vault unlocked: %v", got)
	}

	// 25 MB allowed -> emits mount.edit_warning EVERY TIME.
	okNode := vfs.Node{ID: "n1", Name: "deck.pptx", SizeBytes: 25 * 1024 * 1024}
	if err := adapter.CheckInPlaceEdit(okNode); err != nil {
		t.Fatalf("25 MB file should be editable: %v", err)
	}
	if err := adapter.CheckInPlaceEdit(okNode); err != nil {
		t.Fatalf("second 25 MB edit should be editable: %v", err)
	}
	if len(events) != 2 || events[0] != "mount.edit_warning" || events[1] != "mount.edit_warning" {
		t.Fatalf("expected 2 mount.edit_warning events, got %v", events)
	}

	// 26 MB blocked -> ErrInPlaceCapExceeded + mount.edit_blocked.
	bigNode := vfs.Node{ID: "n2", Name: "video.mp4", SizeBytes: 26 * 1024 * 1024}
	if err := adapter.CheckInPlaceEdit(bigNode); !errors.Is(err, ErrInPlaceCapExceeded) {
		t.Fatalf("expected ErrInPlaceCapExceeded for 26 MB file, got %v", err)
	}
	if events[len(events)-1] != "mount.edit_blocked" {
		t.Fatalf("expected mount.edit_blocked, got %v", events)
	}

	// Disabling warning suppresses mount.edit_warning.
	adapter.SetPolicy(25, false)
	events = nil
	if err := adapter.CheckInPlaceEdit(okNode); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("expected no warning when disabled, got %v", events)
	}
}
