//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func buildFuseDisplayPath(ctx context.Context, db *sql.DB, parentID, name string) string {
	cleanName := strings.TrimSpace(name)
	if db == nil || parentID == "" || parentID == vfs.NormalRootID || parentID == vfs.VaultRootID {
		return "/" + cleanName
	}
	parts := make([]string, 0, 12)
	cur := parentID
	seen := make(map[string]bool, 12)
	for depth := 0; depth < 24 && cur != "" && cur != vfs.NormalRootID && cur != vfs.VaultRootID; depth++ {
		if seen[cur] {
			break
		}
		seen[cur] = true
		var pName string
		var nextParent sql.NullString
		if err := db.QueryRowContext(ctx, `SELECT name, parent_id FROM nodes WHERE id = ?`, cur).Scan(&pName, &nextParent); err != nil {
			break
		}
		if trimmed := strings.TrimSpace(pName); trimmed != "" {
			parts = append(parts, trimmed)
		}
		if !nextParent.Valid {
			break
		}
		cur = nextParent.String
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	if len(parts) == 0 {
		return "/" + cleanName
	}
	return "/" + strings.Join(parts, "/") + "/" + cleanName
}

func buildFuseUploadContext(ctx context.Context, db *sql.DB, drive, nodeID, parentID, name, mimeType string, size int64) (context.Context, string) {
	tgName, tgMime := cleanFuseTelegramMeta(name, mimeType)
	upCtx := tg.WithUploadMeta(ctx, tgName, tgMime)
	if drive != "vault" {
		upCtx = tg.WithUploadCaption(upCtx, tg.EncodeNormalCaption(tg.CaptionMeta{
			NodeID: nodeID, ParentID: parentID, Name: tgName,
			Path: buildFuseDisplayPath(ctx, db, parentID, tgName),
			NodeType: "file", MimeType: tgMime, Size: size,
		}))
	}
	return upCtx, tgName
}

func cleanFuseTelegramMeta(name, mimeType string) (string, string) {
	if strings.HasPrefix(name, ".") {
		clean := strings.TrimPrefix(name, ".")
		lower := strings.ToLower(clean)
		if idx := strings.Index(lower, ".pdf."); idx > 0 {
			return clean[:idx+4], "application/pdf"
		}
	}
	return name, mimeType
}

func commitFuseDedupInPlace(
	ctx context.Context,
	db *sql.DB,
	nodeID, parentID, name, mimeType, cat, hashHex string,
) (int64, bool, error) {
	var blobID string
	var sizeBytes int64
	if err := db.QueryRowContext(ctx, `
SELECT id, size_bytes FROM blobs WHERE kind = 'individual' AND blake3_hash = ? LIMIT 1`, hashHex).
		Scan(&blobID, &sizeBytes); err != nil {
		if err == sql.ErrNoRows {
			return 0, false, nil
		}
		return 0, false, err
	}

	var tBlob sql.NullString
	var tOff, tSize int64
	_ = db.QueryRowContext(ctx, `
SELECT thumb_blob_id, thumb_offset, thumb_size FROM nodes
WHERE blob_id = ? AND node_type != 'zip_entry' AND thumb_blob_id IS NOT NULL AND thumb_size > 0 LIMIT 1`, blobID).
		Scan(&tBlob, &tOff, &tSize)

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var prevBlob sql.NullString
	_ = tx.QueryRowContext(ctx, `SELECT blob_id FROM nodes WHERE id = ?`, nodeID).Scan(&prevBlob)
	if !prevBlob.Valid || prevBlob.String != blobID {
		if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ref_count + 1 WHERE id = ?`, blobID); err != nil {
			return 0, false, err
		}
	}

	now := time.Now().Unix()
	var tBlobVal any
	if tBlob.Valid && tBlob.String != "" && tSize > 0 {
		tBlobVal = tBlob.String
	}
	if _, err := tx.ExecContext(ctx, `
INSERT OR REPLACE INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, thumb_blob_id, thumb_offset, thumb_size, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		nodeID, parentID, name, mimeType, cat, sizeBytes, blobID, tBlobVal, tOff, tSize, now, now); err != nil {
		return 0, false, err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM nodes WHERE parent_id = ? AND name = ? AND node_type = 'file' AND is_trashed = 0 AND id != ?`,
		parentID, name, nodeID); err != nil {
		return 0, false, err
	}
	if err := tx.Commit(); err != nil {
		return 0, false, err
	}
	return sizeBytes, true, nil
}

type fusePendingDelete struct {
	chID  int64
	msgID int64
}

func upsertFuseUploadedNode(
	ctx context.Context,
	db *sql.DB,
	nodeID, parentID, name, mimeType, cat, blobID, kind string,
	chID, topicID, msgID, size int64,
	hashVal any,
	isEnc int,
	now int64,
) ([]fusePendingDelete, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	superseded := make(map[string]struct{})
	var oldSelf sql.NullString
	if tx.QueryRowContext(ctx, `SELECT blob_id FROM nodes WHERE id = ?`, nodeID).Scan(&oldSelf) == nil && oldSelf.Valid && oldSelf.String != "" && oldSelf.String != blobID {
		superseded[oldSelf.String] = struct{}{}
	}
	if sRows, sErr := tx.QueryContext(ctx, `
SELECT COALESCE(blob_id, '') FROM nodes WHERE parent_id = ? AND name = ? AND node_type = 'file' AND is_trashed = 0 AND id != ?`,
		parentID, name, nodeID); sErr == nil {
		for sRows.Next() {
			var bid string
			if sRows.Scan(&bid) == nil && bid != "" && bid != blobID {
				superseded[bid] = struct{}{}
			}
		}
		_ = sRows.Close()
	}

	if _, err := tx.ExecContext(ctx, `
INSERT OR IGNORE INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 1, 0, ?, ?)`,
		blobID, kind, chID, topicID, msgID, size, hashVal, isEnc, now); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
INSERT OR REPLACE INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', ?, ?, ?, ?, 0, ?, ?)`,
		nodeID, parentID, name, mimeType, cat, size, blobID, now, now); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM nodes WHERE parent_id = ? AND name = ? AND node_type = 'file' AND is_trashed = 0 AND id != ?`,
		parentID, name, nodeID); err != nil {
		return nil, err
	}
	var orphans []fusePendingDelete
	for oldID := range superseded {
		var refs int
		if tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ?`, oldID).Scan(&refs) != nil {
			continue
		}
		if refs <= 0 {
			var och, omsg int64
			if tx.QueryRowContext(ctx, `SELECT channel_id, message_id FROM blobs WHERE id = ?`, oldID).Scan(&och, &omsg) == nil && och != 0 && omsg > 0 {
				orphans = append(orphans, fusePendingDelete{chID: och, msgID: omsg})
			}
			_, _ = tx.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, oldID)
		} else {
			_, _ = tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ? WHERE id = ?`, refs, oldID)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return orphans, nil
}
