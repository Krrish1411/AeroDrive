package api

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
)

type localDirZipCommit struct {
	zipNodeID, parentID, bundleName string
	blobID, blobKind                string
	chatID, topicID, msgID          int64
	zipBytes, totalSize             int64
	isEnc                           int
	entries                         []zipEntryMeta
	emptyDirs                       []string
	vaultGuard                      func() bool
}

func commitLocalDirZipTx(ctx context.Context, db *sql.DB, c localDirZipCommit) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().Unix()
	var nullableBlob sql.NullString
	if c.blobID != "" {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, NULL, 1, 0, ?, ?)`,
			c.blobID, c.blobKind, c.chatID, c.topicID, c.msgID, c.zipBytes, c.isEnc, now); err != nil {
			return fmt.Errorf("insert blob: %w", err)
		}
		nullableBlob = sql.NullString{String: c.blobID, Valid: true}
	}
	nodeType := "zip_folder"
	mimeType := "application/zip"
	if c.blobID == "" {
		nodeType = "folder"
		mimeType = "inode/directory"
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, 'other', ?, ?, 0, ?, ?)`,
		c.zipNodeID, c.parentID, c.bundleName, nodeType, mimeType, c.totalSize, nullableBlob, now, now); err != nil {
		return fmt.Errorf("insert zip_folder: %w", err)
	}
	if err := insertNestedZipEntries(ctx, tx, c.zipNodeID, nullableBlob, c.entries, now); err != nil {
		return fmt.Errorf("insert nested zip entries: %w", err)
	}
	if err := insertEmptySubfolders(ctx, tx, c.zipNodeID, c.emptyDirs, now); err != nil {
		return fmt.Errorf("insert empty subfolders: %w", err)
	}
	if c.vaultGuard != nil && !c.vaultGuard() {
		return crypto.ErrVaultLocked
	}
	return tx.Commit()
}
