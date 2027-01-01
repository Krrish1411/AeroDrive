package api

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestDuplicateConflictingLocalNodeCopiesNodeAndProps(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal_vfs.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	if _, err := db.ExecContext(ctx,
		`INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, created_at)
		 VALUES ('blob-1', 'individual', 100, 1, 42, 2048, 1, ?)`, now); err != nil {
		t.Fatalf("insert blob: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, created_at, updated_at)
		 VALUES ('node-1', 'root', 'report.pdf', 'file', 'application/pdf', 'documents', 2048, 'blob-1', ?, ?)`, now, now); err != nil {
		t.Fatalf("insert file node: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO node_props (node_id, namespace, key, value_json, created_at, updated_at)
		 VALUES ('node-1', 'app', 'tag', '{"v":"final"}', ?, ?)`, now, now); err != nil {
		t.Fatalf("insert node_props: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO nodes (id, parent_id, name, node_type, created_at, updated_at)
		 VALUES ('folder-1', 'root', 'Docs', 'folder', ?, ?)`, now, now); err != nil {
		t.Fatalf("insert folder node: %v", err)
	}

	if err := duplicateConflictingLocalNode(ctx, db, "node-1"); err != nil {
		t.Fatalf("duplicateConflictingLocalNode(file): %v", err)
	}
	if err := duplicateConflictingLocalNode(ctx, db, "folder-1"); err != nil {
		t.Fatalf("duplicateConflictingLocalNode(folder): %v", err)
	}

	var copyID, nodeType, mimeType, category, blobID string
	var sizeBytes int64
	if err := db.QueryRowContext(ctx,
		`SELECT id, node_type, mime_type, category, size_bytes, blob_id FROM nodes WHERE id != 'node-1' AND parent_id = 'root' AND node_type = 'file'`,
	).Scan(&copyID, &nodeType, &mimeType, &category, &sizeBytes, &blobID); err != nil {
		t.Fatalf("query copied node: %v", err)
	}
	if nodeType != "file" || mimeType != "application/pdf" || category != "documents" || sizeBytes != 2048 || blobID != "blob-1" {
		t.Fatalf("unexpected copied fields: %s %s %s %d %s", nodeType, mimeType, category, sizeBytes, blobID)
	}

	var refCount int
	if err := db.QueryRowContext(ctx, `SELECT ref_count FROM blobs WHERE id = 'blob-1'`).Scan(&refCount); err != nil {
		t.Fatalf("query ref_count: %v", err)
	}
	if refCount != 2 {
		t.Fatalf("expected ref_count=2, got %d", refCount)
	}

	var valJSON string
	if err := db.QueryRowContext(ctx,
		`SELECT value_json FROM node_props WHERE node_id = ? AND namespace = 'app' AND key = 'tag'`, copyID,
	).Scan(&valJSON); err != nil {
		t.Fatalf("query copied node_props: %v", err)
	}
	if valJSON != `{"v":"final"}` {
		t.Fatalf("expected value_json %q, got %q", `{"v":"final"}`, valJSON)
	}

	var folderCopies int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id != 'root' AND node_type = 'folder'`).Scan(&folderCopies); err != nil {
		t.Fatalf("count folders: %v", err)
	}
	if folderCopies != 1 {
		t.Fatalf("expected 1 folder (no duplicate), got %d", folderCopies)
	}
}
