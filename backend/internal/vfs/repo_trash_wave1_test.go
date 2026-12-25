package vfs

import (
	"context"
	"path/filepath"
	"testing"
)

// TestRestoreChildFromTrashedFolderSurvivesEmptyTrash verifies Finding #5:
// restoring a file out of a trashed folder reparents it to root so Empty Trash
// never deletes the restored file along with its old trashed parent folder.
func TestRestoreChildFromTrashedFolderSurvivesEmptyTrash(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "normal.db")
	ndb, err := OpenNormalDB(ctx, dbPath)
	if err != nil {
		t.Fatalf("open normal db: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	folder, err := CreateFolder(ctx, ndb.DB(), "folder-1", NormalRootID, "Docs")
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	if _, err := ndb.DB().ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
VALUES ('file-1', ?, 'important.txt', 'file', 'text/plain', 'doc', 128, 0, 1000, 1000)`, folder.ID); err != nil {
		t.Fatalf("insert file: %v", err)
	}

	if _, err := MoveToTrash(ctx, ndb.DB(), []string{folder.ID}); err != nil {
		t.Fatalf("trash folder: %v", err)
	}
	// Restore ONLY the file while the folder stays in Trash.
	if _, err := RestoreFromTrash(ctx, ndb.DB(), []string{"file-1"}); err != nil {
		t.Fatalf("restore file: %v", err)
	}

	var parentID string
	var isTrashed int
	if err := ndb.DB().QueryRowContext(ctx, `SELECT parent_id, is_trashed FROM nodes WHERE id = 'file-1'`).Scan(&parentID, &isTrashed); err != nil {
		t.Fatalf("query restored file: %v", err)
	}
	if isTrashed != 0 || parentID != NormalRootID {
		t.Fatalf("expected restored file at root (is_trashed=0, parent_id=%s), got is_trashed=%d parent_id=%s", NormalRootID, isTrashed, parentID)
	}

	// Now Empty Trash by permanently deleting the trashed folder.
	if _, err := PermanentDelete(ctx, ndb.DB(), []string{folder.ID}, 30); err != nil {
		t.Fatalf("permanent delete folder: %v", err)
	}

	var count int
	if err := ndb.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = 'file-1' AND is_trashed = 0`).Scan(&count); err != nil {
		t.Fatalf("verify survival: %v", err)
	}
	if count != 1 {
		t.Fatalf("Finding #5 regression: restored file was deleted when emptying trash!")
	}
}
