package vfs

import (
	"testing"
	"time"
)

func TestSelectSnapshotsToDeleteGFS(t *testing.T) {
	base := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	var entries []SnapshotEntry
	id := 1
	// 35 snapshots spanning 40 days (daily + several extra hours on the latest days).
	for day := 0; day < 35; day++ {
		ts := base.Add(-time.Duration(day) * 24 * time.Hour)
		if day > 20 {
			ts = base.Add(-time.Duration(day+5) * 24 * time.Hour)
		}
		entries = append(entries, SnapshotEntry{
			MsgID:     id,
			Drive:     "normal",
			FileName:  "normal_vfs.db.zst",
			CreatedAt: ts,
		})
		id++
	}

	keep, del := SelectSnapshotsToDelete(entries, DefaultRetentionPolicy())
	if len(del) == 0 {
		t.Fatalf("expected excess snapshots to be deleted")
	}
	if len(keep)+len(del) != len(entries) {
		t.Fatalf("partition mismatch: keep=%d del=%d total=%d", len(keep), len(del), len(entries))
	}
	// Max retained with 3 latest + 7 daily + 4 weekly = 14.
	if len(keep) > 14 {
		t.Fatalf("expected at most 14 kept snapshots (3+7+4), got %d", len(keep))
	}
	if len(keep) < 10 {
		t.Fatalf("expected at least 10 kept snapshots across GFS tiers, got %d", len(keep))
	}
}

func TestPinnedAndMilestoneSnapshotsNeverDeleted(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	old := now.Add(-365 * 24 * time.Hour)
	entries := []SnapshotEntry{
		{MsgID: 101, Drive: "normal", FileName: "normal_vfs.db.zst", CreatedAt: now},
		{MsgID: 102, Drive: "normal", FileName: "normal_vfs.db.zst", CreatedAt: now.Add(-time.Minute)},
		{MsgID: 103, Drive: "normal", FileName: "normal_vfs.db.zst", CreatedAt: now.Add(-2 * time.Minute)},
		{MsgID: 104, Drive: "normal", FileName: "normal_vfs.db.zst", CreatedAt: now.Add(-3 * time.Minute)},
		{MsgID: 1, Drive: "normal", FileName: "pinned_normal_vfs.db.zst", CreatedAt: old},
		{MsgID: 2, Drive: "normal", FileName: "milestone_v2_normal_vfs.db.zst", CreatedAt: old.Add(-time.Hour)},
		{MsgID: 3, Drive: "normal", FileName: "normal_vfs.db.zst", Caption: "Backup [MILESTONE]", CreatedAt: old.Add(-2 * time.Hour)},
	}

	keep, del := SelectSnapshotsToDelete(entries, RetentionPolicy{KeepLatest: 3})
	keptIDs := make(map[int]bool, len(keep))
	for _, k := range keep {
		keptIDs[k.MsgID] = true
	}
	for _, pinnedID := range []int{1, 2, 3} {
		if !keptIDs[pinnedID] {
			t.Fatalf("pinned/milestone snapshot %d must NEVER be deleted", pinnedID)
		}
	}
	if len(del) != 1 || del[0] != 104 {
		t.Fatalf("expected only msg 104 deleted, got %v", del)
	}
}

func TestMonthlyAndYearlyBucketsOptional(t *testing.T) {
	base := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	entries := []SnapshotEntry{
		{MsgID: 10, Drive: "normal", FileName: "normal_vfs.db.zst", CreatedAt: base},
		{MsgID: 9, Drive: "normal", FileName: "normal_vfs.db.zst", CreatedAt: base.AddDate(0, -1, 0)},
		{MsgID: 8, Drive: "normal", FileName: "normal_vfs.db.zst", CreatedAt: base.AddDate(0, -2, 0)},
		{MsgID: 7, Drive: "normal", FileName: "normal_vfs.db.zst", CreatedAt: base.AddDate(-1, 0, 0)},
		{MsgID: 6, Drive: "normal", FileName: "normal_vfs.db.zst", CreatedAt: base.AddDate(-2, 0, 0)},
	}

	keep, del := SelectSnapshotsToDelete(entries, RetentionPolicy{
		KeepLatest:  1,
		KeepMonthly: 2,
		KeepYearly:  1,
	})
	if len(keep) != 4 || len(del) != 1 || del[0] != 6 {
		t.Fatalf("expected keep=4 and del=[6], got keep=%d del=%v", len(keep), del)
	}
}

func TestSnapshotNamingAndManualIsolation(t *testing.T) {
	ts := time.Date(2026, 12, 31, 10, 30, 0, 0, time.UTC)
	nDaily := FormatSnapshotFilename("normal", "daily", ts)
	nWeekly := FormatSnapshotFilename("normal", "weekly", ts)
	nManual := FormatSnapshotFilename("normal", "manual", ts)
	vDaily := FormatSnapshotFilename("vault", "daily", ts)
	vManual := FormatSnapshotFilename("vault", "manual", ts)

	if drv, tier, ok := ClassifySnapshotFilename(nDaily); !ok || drv != "normal" || tier != "daily" {
		t.Fatalf("unexpected classify for %q: %s %s %v", nDaily, drv, tier, ok)
	}
	if drv, tier, ok := ClassifySnapshotFilename(nWeekly); !ok || drv != "normal" || tier != "weekly" {
		t.Fatalf("unexpected classify for %q: %s %s %v", nWeekly, drv, tier, ok)
	}
	if drv, tier, ok := ClassifySnapshotFilename(nManual); !ok || drv != "normal" || tier != "manual" {
		t.Fatalf("unexpected classify for %q: %s %s %v", nManual, drv, tier, ok)
	}
	if drv, tier, ok := ClassifySnapshotFilename(vDaily); !ok || drv != "vault" || tier != "daily" {
		t.Fatalf("unexpected classify for %q: %s %s %v", vDaily, drv, tier, ok)
	}
	if drv, tier, ok := ClassifySnapshotFilename(vManual); !ok || drv != "vault" || tier != "manual" {
		t.Fatalf("unexpected classify for %q: %s %s %v", vManual, drv, tier, ok)
	}
	if _, _, ok := ClassifySnapshotFilename("vault_header.json"); ok {
		t.Fatalf("vault_header.json must never be classified as a prunable snapshot")
	}

	// 10 daily snapshots across 10 days + 6 manual snapshots must prune independently.
	var entries []SnapshotEntry
	id := 1
	for d := 0; d < 10; d++ {
		day := ts.Add(-time.Duration(d) * 24 * time.Hour)
		entries = append(entries, SnapshotEntry{MsgID: id, Drive: "normal", Tier: "daily", FileName: FormatSnapshotFilename("normal", "daily", day), CreatedAt: day})
		id++
	}
	for m := 0; m < 6; m++ {
		mt := ts.Add(-time.Duration(m+30) * 24 * time.Hour)
		entries = append(entries, SnapshotEntry{MsgID: id, Drive: "normal", Tier: "manual", FileName: FormatSnapshotFilename("normal", "manual", mt), CreatedAt: mt})
		id++
	}
	keep, del := SelectSnapshotsToDelete(entries, DefaultRetentionPolicy())
	if len(keep) != 12 || len(del) != 4 {
		t.Fatalf("expected 7 daily + 5 manual kept (12) and 4 deleted, got keep=%d del=%d", len(keep), len(del))
	}
}
