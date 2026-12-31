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

// TestPermanentDeleteVaultIndividualFileDeletesTelegramBlob verifies RC32-11:
// permanently deleting an individual file in Vault decrements its vault_volume blob
// ref_count, deletes the blobs row, and queues its Telegram message for deletion.
func TestPermanentDeleteVaultIndividualFileDeletesTelegramBlob(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "vault_test.db")
	ndb, err := OpenNormalDB(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	db := ndb.DB()
	if _, err := db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
VALUES (?, NULL, 'Vault', 'folder', 'inode/directory', 'other', 0, 0, 1000, 1000)`, VaultRootID); err != nil {
		t.Fatalf("insert vault root: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at)
VALUES ('vb-1', 'vault_volume', 9001, 3, 777, 2048, 1, 0, 1, 1000)`); err != nil {
		t.Fatalf("insert vault blob: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, trashed_at, created_at, updated_at)
VALUES ('vn-1', ?, 'secret.bin', 'file', 'application/octet-stream', 'other', 2048, 'vb-1', 1, 1000, 1000, 1000)`, VaultRootID); err != nil {
		t.Fatalf("insert trashed vault node: %v", err)
	}

	res, err := PermanentDelete(ctx, db, []string{"vn-1"}, 30)
	if err != nil {
		t.Fatalf("PermanentDelete: %v", err)
	}
	if res.DeletedNodes != 1 {
		t.Fatalf("expected DeletedNodes=1, got %d", res.DeletedNodes)
	}
	if len(res.TelegramBlobsToDelete) != 1 || res.TelegramBlobsToDelete[0].ChannelID != 9001 || res.TelegramBlobsToDelete[0].MessageID != 777 {
		t.Fatalf("expected Telegram blob (9001, 777) queued for delete, got %+v", res.TelegramBlobsToDelete)
	}
	var blobCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM blobs WHERE id = 'vb-1'`).Scan(&blobCount); err != nil {
		t.Fatalf("count blobs: %v", err)
	}
	if blobCount != 0 {
		t.Fatalf("expected blobs row 'vb-1' to be deleted, got count=%d", blobCount)
	}
}
