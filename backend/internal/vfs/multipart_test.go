package vfs

import (
	"context"
	"path/filepath"
	"testing"
)

func TestMultiPartListDeleteAndRebuild(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "multipart.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	db := ndb.DB()
	const grp = "grp-movie-1"
	const part1Size int64 = 1900
	const part2Size int64 = 1410
	const totalSize = part1Size + part2Size

	msgs := []RebuiltMessage{
		{
			MsgID: 202, ChannelID: 9001, TopicID: 2,
			FileName: "Movie.mkv.part002", MimeType: "video/x-matroska", SizeBytes: part2Size,
			CreatedAt: 1002, BlobKind: "individual",
			NodeID: "n-part-2", ParentID: NormalRootID, NodeType: "file_part",
			PartIdx: 2, PartTot: 2, PartGrp: grp,
		},
		{
			MsgID: 201, ChannelID: 9001, TopicID: 2,
			FileName: "Movie.mkv", MimeType: "video/x-matroska", SizeBytes: part1Size,
			CreatedAt: 1001, BlobKind: "individual",
			NodeID: "n-part-1", ParentID: NormalRootID, NodeType: "file",
			PartIdx: 1, PartTot: 2, PartGrp: grp,
		},
	}

	rep, err := ApplyTelegramRebuild(ctx, db, "normal", msgs, nil)
	if err != nil {
		t.Fatalf("ApplyTelegramRebuild: %v", err)
	}
	if rep.RebuiltBlobs != 2 {
		t.Fatalf("expected 2 rebuilt blobs, got %d", rep.RebuiltBlobs)
	}

	// ListNodes MUST hide file_part and show only the 1 primary node with full size.
	items, total, err := ListNodes(ctx, db, ListOptions{ParentID: NormalRootID})
	if err != nil {
		t.Fatalf("ListNodes: %v", err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("expected 1 visible node, got total=%d len=%d", total, len(items))
	}
	if items[0].ID != "n-part-1" || items[0].SizeBytes != totalSize || items[0].ZipCompSize != part1Size {
		t.Fatalf("unexpected primary node: %+v", items[0])
	}

	// GetStorageStats MUST count the split file once using totalSize.
	stats, err := GetStorageStats(ctx, db)
	if err != nil {
		t.Fatalf("GetStorageStats: %v", err)
	}
	if stats.TotalFiles != 1 || stats.TotalBytes != totalSize {
		t.Fatalf("expected 1 file / %d bytes in stats, got %d / %d", totalSize, stats.TotalFiles, stats.TotalBytes)
	}

	// ListNodeParts MUST return ordered parts (0, 1).
	parts, err := ListNodeParts(ctx, db, grp)
	if err != nil || len(parts) != 2 {
		t.Fatalf("expected 2 parts, got len=%d err=%v", len(parts), err)
	}
	if parts[0].PartIndex != 0 || parts[1].PartIndex != 1 {
		t.Fatalf("parts out of order: %d, %d", parts[0].PartIndex, parts[1].PartIndex)
	}

	// PermanentDelete on primary node MUST delete BOTH part rows and queue BOTH Telegram messages.
	delRes, err := PermanentDelete(ctx, db, []string{"n-part-1"}, 30)
	if err != nil {
		t.Fatalf("PermanentDelete: %v", err)
	}
	if delRes.DeletedNodes != 2 || len(delRes.TelegramBlobsToDelete) != 2 {
		t.Fatalf("expected 2 deleted nodes & 2 TG blobs, got %+v", delRes)
	}
}
