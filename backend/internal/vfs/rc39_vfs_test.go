package vfs

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestSnapshotPreservesV2ColumnsAndNodeProps(t *testing.T) {
	ctx := context.Background()
	src, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "src.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	dst, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "dst.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dst.Close() }()

	now := time.Now().Unix()
	if _, err := src.DB().ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, ext_json, rev, updated_by_device, created_at, updated_at)
VALUES ('n-ext', 'root', 'notes.md', 'file', 'text/markdown', 'doc', 12, 0, '{"starred":true}', 7, 'dev-abc', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := src.DB().ExecContext(ctx, `INSERT INTO node_props (node_id, namespace, key, value_json, created_at, updated_at) VALUES ('n-ext', 'user', 'tag', '"work"', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}

	zstdBytes, err := CompressSnapshot(ctx, src.DB())
	if err != nil {
		t.Fatalf("CompressSnapshot failed: %v", err)
	}
	rawJSON, err := DecompressSnapshot(zstdBytes)
	if err != nil {
		t.Fatalf("DecompressSnapshot failed: %v", err)
	}
	if err := RestoreSnapshot(ctx, dst.DB(), rawJSON); err != nil {
		t.Fatalf("RestoreSnapshot failed: %v", err)
	}

	var extJSON, dev string
	var rev int64
	if err := dst.DB().QueryRowContext(ctx, `SELECT ext_json, rev, updated_by_device FROM nodes WHERE id = 'n-ext'`).Scan(&extJSON, &rev, &dev); err != nil {
		t.Fatal(err)
	}
	if extJSON != `{"starred":true}` || rev != 7 || dev != "dev-abc" {
		t.Fatalf("v2 columns mismatch: ext=%q rev=%d dev=%q", extJSON, rev, dev)
	}
	var propVal string
	if err := dst.DB().QueryRowContext(ctx, `SELECT value_json FROM node_props WHERE node_id = 'n-ext' AND namespace = 'user' AND key = 'tag'`).Scan(&propVal); err != nil {
		t.Fatal(err)
	}
	if propVal != `"work"` {
		t.Fatalf("node_props mismatch: got %q", propVal)
	}
}

func TestRebuildOpsTieBreakerAndCascadeDelete(t *testing.T) {
	ctx := context.Background()
	db, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "rebuild.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	now := time.Now().Unix()
	msgs := []RebuiltMessage{
		{MsgID: 1, ChannelID: 10, TopicID: 2, FileName: "a.txt", MimeType: "text/plain", SizeBytes: 10, CreatedAt: now, BlobKind: "individual", NodeID: "f-child", ParentID: "dir-1", NodeType: "file"},
		{MsgID: 2, ChannelID: 10, TopicID: 2, FileName: "b.txt", MimeType: "text/plain", SizeBytes: 10, CreatedAt: now, BlobKind: "individual", NodeID: "f-surv", ParentID: "root", NodeType: "file"},
	}
	ops := []RebuiltOp{
		{Op: "mkdir", NodeID: "dir-1", NewName: "Docs", NewParentID: "root", Timestamp: 100, MsgID: 10},
		// Same timestamp: MsgID 21 MUST win over MsgID 20.
		{Op: "rename", NodeID: "f-surv", NewName: "second.txt", Timestamp: 200, MsgID: 21},
		{Op: "rename", NodeID: "f-surv", NewName: "first.txt", Timestamp: 200, MsgID: 20},
		// Delete folder -> must cascade delete f-child.
		{Op: "delete", NodeID: "dir-1", Timestamp: 300, MsgID: 30},
	}

	if _, err := ApplyTelegramRebuild(ctx, db.DB(), "normal", msgs, ops); err != nil {
		t.Fatalf("ApplyTelegramRebuild failed: %v", err)
	}
	var childCount int
	_ = db.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id IN ('dir-1', 'f-child')`).Scan(&childCount)
	if childCount != 0 {
		t.Fatalf("expected cascade delete to remove dir-1 and f-child, got %d remaining", childCount)
	}
	var survName string
	if err := db.DB().QueryRowContext(ctx, `SELECT name FROM nodes WHERE id = 'f-surv'`).Scan(&survName); err != nil {
		t.Fatal(err)
	}
	if survName != "second.txt" {
		t.Fatalf("expected MsgID 21 tie-breaker rename 'second.txt', got %q", survName)
	}
}
