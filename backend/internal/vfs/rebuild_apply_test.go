package vfs

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

func TestApplyTelegramRebuildNormalAndOps(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "rebuild.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	msgs := []RebuiltMessage{
		{
			MsgID: 10, ChannelID: 999, TopicID: 2,
			FileName: "Notes.txt", MimeType: "text/plain", SizeBytes: 128,
			CreatedAt: 1000, BlobKind: "individual",
			NodeID: "n-1", ParentID: NormalRootID, NodeType: "file",
		},
		{
			MsgID: 11, ChannelID: 999, TopicID: 2,
			FileName: "Goa_2026", MimeType: "application/zip", SizeBytes: 4096,
			CreatedAt: 1005, BlobKind: "zip_volume",
			NodeID: "zip-1", ParentID: NormalRootID, NodeType: "zip_folder",
			ZipManifest: &ZipManifest{
				FolderID:   "zip-1",
				ParentID:   NormalRootID,
				FolderName: "Goa_2026",
				Entries: []ZipManifestEntry{
					{NodeID: "ze-1", RelPath: "beach.jpg", Size: 2048, MimeType: "image/jpeg"},
					{NodeID: "ze-2", RelPath: "docs/itinerary.pdf", Size: 1024, MimeType: "application/pdf"},
				},
			},
		},
		{
			MsgID: 12, ChannelID: 999, TopicID: 2,
			FileName: "extra_selfie.jpg", MimeType: "image/jpeg", SizeBytes: 512,
			CreatedAt: 1010, BlobKind: "individual",
			NodeID: "n-inside-zip", ParentID: "zip-1", NodeType: "file",
		},
	}

	ops := []RebuiltOp{
		{Op: "rename", NodeID: "zip-1", NewName: "Goa_Trip_2026", Timestamp: 2000},
		{Op: "move", NodeID: "n-1", NewParentID: "zip-1", Timestamp: 2001},
	}

	rep, err := ApplyTelegramRebuild(ctx, ndb.DB(), "normal", msgs, ops)
	if err != nil {
		t.Fatalf("ApplyTelegramRebuild: %v", err)
	}
	if rep.RebuiltBlobs != 3 || rep.AppliedOpsEvents != 2 {
		t.Fatalf("unexpected report: %+v", rep)
	}

	var zipName string
	if err := ndb.DB().QueryRowContext(ctx, `SELECT name FROM nodes WHERE id = 'zip-1'`).Scan(&zipName); err != nil {
		t.Fatalf("query zip-1: %v", err)
	}
	if zipName != "Goa_Trip_2026" {
		t.Fatalf("expected renamed zip_folder Goa_Trip_2026, got %q", zipName)
	}

	var n1Parent string
	if err := ndb.DB().QueryRowContext(ctx, `SELECT parent_id FROM nodes WHERE id = 'n-1'`).Scan(&n1Parent); err != nil {
		t.Fatalf("query n-1: %v", err)
	}
	if n1Parent != "zip-1" {
		t.Fatalf("expected n-1 moved into zip-1, got %q", n1Parent)
	}

	var insideParent string
	if err := ndb.DB().QueryRowContext(ctx, `SELECT parent_id FROM nodes WHERE id = 'n-inside-zip'`).Scan(&insideParent); err != nil {
		t.Fatalf("query n-inside-zip: %v", err)
	}
	if insideParent != "zip-1" {
		t.Fatalf("expected n-inside-zip inside zip-1, got %q", insideParent)
	}
}

func TestApplyTelegramRebuildVaultMemory(t *testing.T) {
	ctx := context.Background()
	vdb := NewVaultDB(filepath.Join(t.TempDir(), "vault.vdb"))
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	if err := vdb.Unlock(ctx, key); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	defer vdb.Lock()
	db, err := vdb.DB()
	if err != nil {
		t.Fatalf("vdb.DB: %v", err)
	}

	rep, err := ApplyTelegramRebuild(ctx, db, "vault", []RebuiltMessage{
		{
			MsgID: 20, ChannelID: 888, TopicID: 3,
			FileName: "Secret.pdf", MimeType: "application/pdf", SizeBytes: 256,
			CreatedAt: 1000, BlobKind: "vault_volume", IsEncrypted: true,
			NodeID: "vn-1", ParentID: VaultRootID, NodeType: "file",
		},
	}, nil)
	if err != nil {
		t.Fatalf("ApplyTelegramRebuild vault: %v", err)
	}
	if rep.RebuiltBlobs != 1 || rep.RebuiltNodes != 1 {
		t.Fatalf("unexpected vault rebuild report: %+v", rep)
	}
	var rootName string
	if err := db.QueryRowContext(ctx, `SELECT name FROM nodes WHERE id = ?`, VaultRootID).Scan(&rootName); err != nil {
		t.Fatalf("expected vault_root in memory db: %v", err)
	}
}

func TestApplyTelegramRebuildNestedParentPathChain(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "nested.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	_, err = ApplyTelegramRebuild(ctx, ndb.DB(), "normal", []RebuiltMessage{
		{
			MsgID: 30, ChannelID: 777, TopicID: 2,
			FileName: "img.jpg", MimeType: "image/jpeg", SizeBytes: 1024,
			CreatedAt: 1000, BlobKind: "individual",
			NodeID: "f-deep", ParentID: "p-raw", ParentPath: "/01_Media/02_Photos/03_Raw", NodeType: "file",
		},
	}, nil)
	if err != nil {
		t.Fatalf("ApplyTelegramRebuild: %v", err)
	}

	// Verify exact chain: root -> 01_Media -> 02_Photos -> 03_Raw -> img.jpg
	var p3Name, p3Parent, p2Name, p2Parent, p1Name, p1Parent string
	if err := ndb.DB().QueryRowContext(ctx, `SELECT name, parent_id FROM nodes WHERE id = 'p-raw'`).Scan(&p3Name, &p3Parent); err != nil {
		t.Fatalf("query p-raw: %v", err)
	}
	if err := ndb.DB().QueryRowContext(ctx, `SELECT name, parent_id FROM nodes WHERE id = ?`, p3Parent).Scan(&p2Name, &p2Parent); err != nil {
		t.Fatalf("query p2: %v", err)
	}
	if err := ndb.DB().QueryRowContext(ctx, `SELECT name, parent_id FROM nodes WHERE id = ?`, p2Parent).Scan(&p1Name, &p1Parent); err != nil {
		t.Fatalf("query p1: %v", err)
	}
	if p1Name != "01_Media" || p1Parent != NormalRootID || p2Name != "02_Photos" || p3Name != "03_Raw" {
		t.Fatalf("unexpected folder chain: %s (%s) -> %s -> %s", p1Name, p1Parent, p2Name, p3Name)
	}
}

func TestApplyTelegramRebuildDeterministicWithSiblingFolders(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "det.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	_, err = ApplyTelegramRebuild(ctx, ndb.DB(), "normal", []RebuiltMessage{
		{
			MsgID: 41, ChannelID: 555, TopicID: 2,
			FileName: "contract.pdf", MimeType: "application/pdf", SizeBytes: 2048,
			CreatedAt: 1000, BlobKind: "individual",
			NodeID: "file-a", ParentID: "folder-one", ParentPath: "/Finance", NodeType: "file",
		},
		{
			MsgID: 42, ChannelID: 555, TopicID: 2,
			FileName: "receipt.pdf", MimeType: "application/pdf", SizeBytes: 1024,
			CreatedAt: 1001, BlobKind: "individual",
			NodeID: "file-b", ParentID: "folder-sub", ParentPath: "/Finance/2026", NodeType: "file",
		},
	}, []RebuiltOp{
		{Op: "mkdir", NodeID: "folder-one", NewName: "Finance", NewParentID: NormalRootID, Timestamp: 900},
		{Op: "mkdir", NodeID: "folder-sub", NewName: "2026", NewParentID: "folder-one", Timestamp: 901},
	})
	if err != nil {
		t.Fatalf("ApplyTelegramRebuild: %v", err)
	}

	var pA, pB string
	_ = ndb.DB().QueryRowContext(ctx, `SELECT parent_id FROM nodes WHERE id = 'file-a'`).Scan(&pA)
	_ = ndb.DB().QueryRowContext(ctx, `SELECT parent_id FROM nodes WHERE id = 'file-b'`).Scan(&pB)
	if pA != "folder-one" || pB != "folder-sub" {
		t.Fatalf("expected deterministic placement (folder-one, folder-sub), got (%q, %q)", pA, pB)
	}
}

func TestApplyTelegramRebuildDeep12LevelWithMkdirOps(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "deep12.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	ops := make([]RebuiltOp, 0, 13)
	parent := NormalRootID
	for i := 0; i <= 12; i++ {
		id := fmt.Sprintf("lvl-%02d", i)
		name := fmt.Sprintf("L%02d_Ultra_Deep_Segment_%s", i, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
		ops = append(ops, RebuiltOp{Op: "mkdir", NodeID: id, NewName: name, NewParentID: parent, Timestamp: int64(100 + i)})
		parent = id
	}
	// Leaf file whose caption ParentPath was clamped to only the rightmost 2 segments.
	msgs := []RebuiltMessage{{
		MsgID: 99, ChannelID: 555, TopicID: 2,
		FileName: "deep_leaf.pdf", MimeType: "application/pdf", SizeBytes: 4096,
		CreatedAt: 500, BlobKind: "individual",
		NodeID: "leaf-1", ParentID: "lvl-12", ParentPath: "/L11_Ultra_Deep_Segment/L12_Ultra_Deep_Segment", NodeType: "file",
	}}
	if _, err := ApplyTelegramRebuild(ctx, ndb.DB(), "normal", msgs, ops); err != nil {
		t.Fatalf("ApplyTelegramRebuild: %v", err)
	}

	var leafParent string
	if err := ndb.DB().QueryRowContext(ctx, `SELECT parent_id FROM nodes WHERE id = 'leaf-1'`).Scan(&leafParent); err != nil || leafParent != "lvl-12" {
		t.Fatalf("expected leaf-1 parent lvl-12, got %q (err=%v)", leafParent, err)
	}
	var l11Parent string
	if err := ndb.DB().QueryRowContext(ctx, `SELECT parent_id FROM nodes WHERE id = 'lvl-11'`).Scan(&l11Parent); err != nil || l11Parent != "lvl-10" {
		t.Fatalf("expected lvl-11 parent lvl-10 (not root), got %q (err=%v)", l11Parent, err)
	}
	var rootChildren int
	_ = ndb.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE parent_id = ?`, NormalRootID).Scan(&rootChildren)
	if rootChildren != 1 {
		t.Fatalf("expected exactly 1 top-level folder under root, got %d", rootChildren)
	}
}

func TestApplyTelegramRebuildRenamedFolderNoFallbackPlaceholder(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "renamed_fuse.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	ops := []RebuiltOp{
		{Op: "mkdir", NodeID: "dir-rc32", NewName: "RC32_Original", NewParentID: NormalRootID, Timestamp: 100},
		{Op: "rename", NodeID: "dir-rc32", NewName: "RC32_Renamed_Final", Timestamp: 200},
	}
	msgs := []RebuiltMessage{{
		MsgID: 120, ChannelID: 555, TopicID: 2,
		FileName: "RC32_Editable_Report.pdf", MimeType: "application/pdf", SizeBytes: 2048,
		CreatedAt: 300, BlobKind: "individual",
		NodeID: "pdf-1", ParentID: "dir-rc32", ParentPath: "", NodeType: "file",
	}}
	if _, err := ApplyTelegramRebuild(ctx, ndb.DB(), "normal", msgs, ops); err != nil {
		t.Fatalf("ApplyTelegramRebuild: %v", err)
	}

	var name string
	if err := ndb.DB().QueryRowContext(ctx, `SELECT name FROM nodes WHERE id = 'dir-rc32'`).Scan(&name); err != nil || name != "RC32_Renamed_Final" {
		t.Fatalf("expected folder name RC32_Renamed_Final, got %q (err=%v)", name, err)
	}
	var placeholders int
	_ = ndb.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE name LIKE 'Folder_%'`).Scan(&placeholders)
	if placeholders != 0 {
		t.Fatalf("expected 0 Folder_* placeholder nodes, got %d", placeholders)
	}
}
