package vfs

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestRebuildMoveAndDeletePreservesMovedMultipartFile(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "rebuild_mp.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	msgs := []RebuiltMessage{
		{MsgID: 10, ChannelID: 1, TopicID: 2, FileName: "big.mkv", MimeType: "video/x-matroska", SizeBytes: 1000, CreatedAt: 100, NodeID: "mp-0", ParentID: "dir-old", PartIdx: 0, PartTot: 2, PartGrp: "grp-1"},
		{MsgID: 11, ChannelID: 1, TopicID: 2, FileName: "big.mkv", MimeType: "video/x-matroska", SizeBytes: 500, CreatedAt: 101, NodeID: "mp-1", ParentID: "dir-old", PartIdx: 1, PartTot: 2, PartGrp: "grp-1"},
	}
	ops := []RebuiltOp{
		{Op: "mkdir", NodeID: "dir-old", NewName: "Old", NewParentID: NormalRootID, Timestamp: 90, MsgID: 1},
		{Op: "mkdir", NodeID: "dir-new", NewName: "New", NewParentID: NormalRootID, Timestamp: 91, MsgID: 2},
		{Op: "move", NodeID: "mp-0", NewParentID: "dir-new", Timestamp: 110, MsgID: 12},
		{Op: "delete", NodeID: "dir-old", Timestamp: 120, MsgID: 13},
	}

	if _, err := ApplyTelegramRebuild(ctx, ndb.DB(), "normal", msgs, ops); err != nil {
		t.Fatalf("ApplyTelegramRebuild: %v", err)
	}
	var count int
	if err := ndb.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id IN ('mp-0', 'mp-1') AND parent_id = 'dir-new'`).Scan(&count); err != nil {
		t.Fatalf("query: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected moved primary + file_part sibling to survive old folder delete under dir-new, got %d", count)
	}
}

func TestRebuildDeduplicatesDuplicatePartIdx(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "rebuild_dedup.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	msgs := []RebuiltMessage{
		{MsgID: 10, ChannelID: 1, TopicID: 2, FileName: "vid.mp4", MimeType: "video/mp4", SizeBytes: 1000, CreatedAt: 100, NodeID: "mp-0", ParentID: NormalRootID, PartIdx: 0, PartTot: 2, PartGrp: "grp-dup"},
		{MsgID: 11, ChannelID: 1, TopicID: 2, FileName: "vid.mp4", MimeType: "video/mp4", SizeBytes: 1000, CreatedAt: 105, NodeID: "mp-0", ParentID: NormalRootID, PartIdx: 0, PartTot: 2, PartGrp: "grp-dup"},
		{MsgID: 12, ChannelID: 1, TopicID: 2, FileName: "vid.mp4", MimeType: "video/mp4", SizeBytes: 500, CreatedAt: 110, NodeID: "mp-1", ParentID: NormalRootID, PartIdx: 1, PartTot: 2, PartGrp: "grp-dup"},
	}

	if _, err := ApplyTelegramRebuild(ctx, ndb.DB(), "normal", msgs, nil); err != nil {
		t.Fatalf("ApplyTelegramRebuild: %v", err)
	}
	var size int64
	if err := ndb.DB().QueryRowContext(ctx, `SELECT size_bytes FROM nodes WHERE id = 'mp-0'`).Scan(&size); err != nil {
		t.Fatalf("query size: %v", err)
	}
	if size != 1500 {
		t.Fatalf("expected deduplicated totalPlain=1500, got %d", size)
	}
}

func TestRebuildDoesNotGrantBulkDropBypass(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "rebuild_gate.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	if err := RecordLastSyncedNodeCount(ctx, ndb.DB(), 20); err != nil {
		t.Fatalf("RecordLastSyncedNodeCount: %v", err)
	}
	msgs := []RebuiltMessage{
		{MsgID: 1, ChannelID: 1, TopicID: 2, FileName: "only.txt", MimeType: "text/plain", SizeBytes: 10, CreatedAt: 100, NodeID: "n1", ParentID: NormalRootID},
	}
	if _, err := ApplyTelegramRebuild(ctx, ndb.DB(), "normal", msgs, nil); !errors.Is(err, ErrVFSSuddenDrop) {
		t.Fatalf("expected ErrVFSSuddenDrop on sharp drop rebuild, got %v", err)
	}
	if allow := readMetaInt64(ctx, ndb.DB(), MetaAllowBulkDropUntil); allow > time.Now().Unix() {
		t.Fatalf("expected rebuild NOT to grant AllowExplicitBulkDrop, got allowUntil=%d", allow)
	}
	if prev := readMetaInt64(ctx, ndb.DB(), MetaLastSyncedNodeCount); prev != 20 {
		t.Fatalf("expected sharp drop NOT to overwrite last_synced_node_count=20, got %d", prev)
	}
}
