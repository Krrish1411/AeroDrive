package vfs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRebuildQuarantinesIncompleteMultipartGroup(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b04_mp.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	// Missing part 1 of a 3-part group ("grp-bad").
	msgs := []RebuiltMessage{
		{MsgID: 1, ChannelID: 100, TopicID: 2, FileName: "movie.mkv", SizeBytes: 1000, NodeID: "m0", ParentID: NormalRootID, NodeType: "file", PartIdx: 0, PartTot: 3, PartGrp: "grp-bad"},
		{MsgID: 2, ChannelID: 100, TopicID: 2, FileName: "movie.mkv", SizeBytes: 1000, NodeID: "m2", ParentID: NormalRootID, NodeType: "file", PartIdx: 2, PartTot: 3, PartGrp: "grp-bad"},
		{MsgID: 3, ChannelID: 100, TopicID: 2, FileName: "ok.txt", SizeBytes: 50, NodeID: "ok-1", ParentID: NormalRootID, NodeType: "file"},
	}
	rep, err := ApplyTelegramRebuild(ctx, ndb.DB(), "normal", msgs, nil)
	if err != nil {
		t.Fatalf("ApplyTelegramRebuild: %v", err)
	}
	if len(rep.IncompleteGroups) != 1 || rep.IncompleteGroups[0] != "grp-bad" {
		t.Fatalf("expected grp-bad quarantined, got %+v", rep.IncompleteGroups)
	}
	var cnt int
	_ = ndb.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE part_group_id = 'grp-bad'`).Scan(&cnt)
	if cnt != 0 {
		t.Fatalf("expected 0 committed nodes for incomplete group, got %d", cnt)
	}
}

func TestRebuildSuddenDropRollsBackLocalTables(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b04_drop.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	db := ndb.DB()
	for i := 0; i < 12; i++ {
		id := fmt.Sprintf("keep-%d", i)
		if _, err := db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at) VALUES (?, ?, ?, 'file', 'text/plain', 'doc', 10, 0, 1, 1)`, id, NormalRootID, id+".txt"); err != nil {
			t.Fatalf("seed node: %v", err)
		}
	}
	if err := RecordLastSyncedNodeCount(ctx, db, 12); err != nil {
		t.Fatalf("RecordLastSyncedNodeCount: %v", err)
	}

	// Partial scan with only 1 message must fail with ErrVFSSuddenDrop and preserve local rows.
	_, err = ApplyTelegramRebuild(ctx, db, "normal", []RebuiltMessage{
		{MsgID: 1, ChannelID: 100, TopicID: 2, FileName: "only.txt", SizeBytes: 10, NodeID: "only", ParentID: NormalRootID, NodeType: "file"},
	}, nil)
	if !errors.Is(err, ErrVFSSuddenDrop) {
		t.Fatalf("expected ErrVFSSuddenDrop, got %v", err)
	}
	var cnt int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id LIKE 'keep-%'`).Scan(&cnt)
	if cnt != 12 {
		t.Fatalf("expected all 12 local nodes preserved after rollback, got %d", cnt)
	}

	// Empty scan must also fail immediately with ErrVFSSuddenDrop.
	if _, err := ApplyTelegramRebuild(ctx, db, "normal", nil, nil); !errors.Is(err, ErrVFSSuddenDrop) {
		t.Fatalf("expected ErrVFSSuddenDrop on empty scan, got %v", err)
	}
}

func TestGetStorageStatsZipDedupAndDeadBytesCap(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b04_stats.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()
	db := ndb.DB()

	// Blob size 1000 with inflated dead_bytes 2500 -> capped at 1000.
	if _, err := db.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b1', 'zip_volume', 1, 2, 10, 1000, 2, 2500, 0, 1)`); err != nil {
		t.Fatalf("insert blob: %v", err)
	}
	for _, id := range []string{"ze1", "ze2"} {
		if _, err := db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, is_trashed, created_at, updated_at) VALUES (?, ?, ?, 'zip_entry', 'image/jpeg', 'photo', 400, 'b1', 128, 0, 1, 1)`, id, NormalRootID, id+".jpg"); err != nil {
			t.Fatalf("insert zip_entry: %v", err)
		}
	}
	stats, err := GetStorageStats(ctx, db)
	if err != nil {
		t.Fatalf("GetStorageStats: %v", err)
	}
	if stats.DeadBytes != 1000 {
		t.Fatalf("expected DeadBytes capped at 1000, got %d", stats.DeadBytes)
	}
	if stats.DedupSavedBytes != 400 || stats.ActualBytes != 400 {
		t.Fatalf("expected zip dedup saved=400 actual=400, got saved=%d actual=%d", stats.DedupSavedBytes, stats.ActualBytes)
	}
}

func TestVaultUnlockMissingPrimaryCorruptBackupFailsClosed(t *testing.T) {
	ctx := context.Background()
	vdbPath := filepath.Join(t.TempDir(), "vault_vfs.vdb")
	if err := os.WriteFile(vdbPath+".bak", []byte("corrupted-backup-bytes"), 0o600); err != nil {
		t.Fatalf("write corrupt bak: %v", err)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 7)
	}
	vdb := NewVaultDB(vdbPath)
	err := vdb.Unlock(ctx, key)
	if err == nil {
		_ = vdb.Lock()
		t.Fatalf("expected Unlock to fail when .vdb missing and .bak corrupt")
	}
	if vdb.IsUnlocked() {
		t.Fatalf("expected vault to remain locked after failed unlock")
	}
}

func TestVaultUnlockDoesNotBlockStatusCheck(t *testing.T) {
	ctx := context.Background()
	vdbPath := filepath.Join(t.TempDir(), "vault_vfs.vdb")
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 3)
	}
	vdb := NewVaultDB(vdbPath)
	if err := vdb.Unlock(ctx, key); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	if err := vdb.Persist(ctx, key); err != nil {
		t.Fatalf("Persist: %v", err)
	}
	if err := vdb.Lock(); err != nil {
		t.Fatalf("Lock: %v", err)
	}
	if err := vdb.Unlock(ctx, key); err != nil {
		t.Fatalf("re-Unlock: %v", err)
	}
	defer vdb.Lock()
	if !vdb.IsUnlocked() {
		t.Fatalf("expected IsUnlocked true")
	}
}

func TestRestoreSnapshotRejectsMalformedAndNewSchemaVersions(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b04_snap.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	badMin, _ := json.Marshal(snapshotPayload{Meta: []metaRow{{Key: "min_reader_version", Value: "3-beta"}}})
	if err := RestoreSnapshot(ctx, ndb.DB(), badMin); !errors.Is(err, ErrVFSVersionTooNew) {
		t.Fatalf("expected ErrVFSVersionTooNew for malformed min_reader_version, got %v", err)
	}
	tooNewSch, _ := json.Marshal(snapshotPayload{Meta: []metaRow{{Key: "schema_version", Value: "99"}}})
	if err := RestoreSnapshot(ctx, ndb.DB(), tooNewSch); !errors.Is(err, ErrVFSVersionTooNew) {
		t.Fatalf("expected ErrVFSVersionTooNew for schema_version=99, got %v", err)
	}
}

func TestFilenameSanitizeAndUniqueLongExtCap(t *testing.T) {
	// Control characters stripped.
	got, err := SanitizeNodeName("report\nfinal\x07.pdf")
	if err != nil || got != "reportfinal.pdf" {
		t.Fatalf("expected reportfinal.pdf, got %q err=%v", got, err)
	}
	// Long UTF-8 name capped <= MaxFilenameBytes.
	longEmoji := strings.Repeat("🚀", 75) + ".txt"
	gotLong, err := SanitizeNodeName(longEmoji)
	if err != nil || len(gotLong) > MaxFilenameBytes {
		t.Fatalf("expected capped name <= %d bytes, got len=%d err=%v", MaxFilenameBytes, len(gotLong), err)
	}

	// Long extension collision stays <= MaxFilenameBytes.
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b04_uniq.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()
	longExtName := "a." + strings.Repeat("x", 214)
	if _, err := ndb.DB().ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at) VALUES ('n1', ?, ?, 'file', 'application/octet-stream', 'other', 1, 0, 1, 1)`, NormalRootID, longExtName); err != nil {
		t.Fatalf("insert: %v", err)
	}
	cand, err := UniqueChildName(ctx, ndb.DB(), NormalRootID, longExtName, false)
	if err != nil {
		t.Fatalf("UniqueChildName: %v", err)
	}
	if len(cand) > MaxFilenameBytes {
		t.Fatalf("expected collision candidate <= %d bytes, got %d (%q)", MaxFilenameBytes, len(cand), cand)
	}
}

func TestRebuildDeterministicZipFolderAndOpsCounting(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b04_zip.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	msgs := []RebuiltMessage{{
		MsgID: 1, ChannelID: 1, TopicID: 2, FileName: "Archive", SizeBytes: 100, NodeID: "zip-1", ParentID: NormalRootID, NodeType: "zip_folder", CreatedAt: 500,
		ZipManifest: &ZipManifest{
			FolderID: "zip-1",
			Entries:  []ZipManifestEntry{{NodeID: "ze-1", RelPath: "docs/invoices/a.pdf", Size: 50}},
		},
	}}
	// Include a no-op rename on missing node and a rename with older timestamp.
	ops := []RebuiltOp{
		{Op: "rename", NodeID: "missing-id", NewName: "ghost", Timestamp: 600},
		{Op: "rename", NodeID: "zip-1", NewName: "Archive_New", Timestamp: 100},
	}
	rep, err := ApplyTelegramRebuild(ctx, ndb.DB(), "normal", msgs, ops)
	if err != nil {
		t.Fatalf("ApplyTelegramRebuild: %v", err)
	}
	if rep.AppliedOpsEvents != 1 {
		t.Fatalf("expected only 1 applied op (no-op skipped), got %d", rep.AppliedOpsEvents)
	}
	var updatedAt int64
	_ = ndb.DB().QueryRowContext(ctx, `SELECT updated_at FROM nodes WHERE id = 'zip-1'`).Scan(&updatedAt)
	if updatedAt <= 500 {
		t.Fatalf("expected monotonic updated_at > 500, got %d", updatedAt)
	}
	wantDirID := shortFolderHashID("zip-1", "docs/invoices")
	var dirName string
	if err := ndb.DB().QueryRowContext(ctx, `SELECT name FROM nodes WHERE id = ?`, wantDirID).Scan(&dirName); err != nil || dirName != "invoices" {
		t.Fatalf("expected deterministic zip subfolder %s named invoices, got %q err=%v", wantDirID, dirName, err)
	}
}

func TestSelectSnapshotsToDeleteAlwaysKeepsOne(t *testing.T) {
	entries := []SnapshotEntry{
		{MsgID: 1, Tier: "daily", CreatedAt: time.Unix(0, 0)},
		{MsgID: 2, Tier: "daily", CreatedAt: time.Unix(100, 0)},
	}
	keep, del := SelectSnapshotsToDelete(entries, RetentionPolicy{KeepDaily: 0, KeepWeekly: 0, KeepManual: 0, KeepLatest: 0})
	if len(keep) != 1 || keep[0].MsgID != 2 || len(del) != 1 || del[0] != 1 {
		t.Fatalf("expected newest snapshot MsgID=2 retained, got keep=%+v del=%+v", keep, del)
	}
}
