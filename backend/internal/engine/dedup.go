package engine

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
	"github.com/zeebo/blake3"
)

const emptyFileBlake3Hex = "af1349b9f5f9a1a6a0404dea36dcc9499bcb25c9adc112b7cc9a93cae41f3262"

// ComputeBLAKE3Stream hashes r in 512 KB streaming chunks with zero temp files.
func ComputeBLAKE3Stream(r io.Reader) (string, int64, error) {
	h := blake3.New()
	buf := make([]byte, ChunkSize)
	defer clear(buf)

	var total int64
	for {
		n, err := r.Read(buf)
		if n > 0 {
			_, _ = h.Write(buf[:n])
			total += int64(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", total, fmt.Errorf("engine.dedup.blake3: read: %w", err)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), total, nil
}

// CheckAndLinkIndividualDedup checks ONLY kind='individual' blobs inside db (never cross-drive,
// never zip_volume). On hit, it increments ref_count and inserts a new node row referencing blob_id.
func CheckAndLinkIndividualDedup(
	ctx context.Context,
	db *sql.DB,
	parentID, name, mimeType, category, blake3Hash string,
) (nodeID string, hit bool, err error) {
	nodeID, _, hit, err = CheckAndLinkIndividualDedupWithSource(ctx, db, parentID, name, mimeType, category, blake3Hash)
	return nodeID, hit, err
}

// CheckAndLinkIndividualDedupWithSource behaves like CheckAndLinkIndividualDedup and also copies
// thumbnail metadata from an existing node sharing blob_id, returning that source node ID for cache copy.
func CheckAndLinkIndividualDedupWithSource(
	ctx context.Context,
	db *sql.DB,
	parentID, name, mimeType, category, blake3Hash string,
) (nodeID string, sourceNodeID string, hit bool, err error) {
	if blake3Hash == "" || blake3Hash == emptyFileBlake3Hex {
		return "", "", false, nil
	}
	if category == "" {
		category = "other"
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", false, fmt.Errorf("engine.dedup: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var blobID string
	var sizeBytes int64
	err = tx.QueryRowContext(ctx, `
SELECT b.id, b.size_bytes FROM blobs b
WHERE b.kind = 'individual'
  AND b.blake3_hash = ?
  AND b.channel_id != 0
  AND b.message_id > 0
  AND b.size_bytes > 0
  AND b.ref_count > 0
  AND EXISTS (SELECT 1 FROM nodes n WHERE n.blob_id = b.id AND n.is_trashed = 0)
LIMIT 1`, blake3Hash).Scan(&blobID, &sizeBytes)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", "", false, nil
		}
		return "", "", false, fmt.Errorf("engine.dedup: lookup: %w", err)
	}

	var srcThumbBlob sql.NullString
	var srcThumbOff, srcThumbSize int64
	if tErr := tx.QueryRowContext(ctx, `
SELECT id, thumb_blob_id, thumb_offset, thumb_size FROM nodes
WHERE blob_id = ? AND (thumb_blob_id IS NOT NULL OR thumb_size > 0) LIMIT 1`,
		blobID).Scan(&sourceNodeID, &srcThumbBlob, &srcThumbOff, &srcThumbSize); tErr != nil && !errors.Is(tErr, sql.ErrNoRows) {
		return "", "", false, fmt.Errorf("engine.dedup: lookup thumb: %w", tErr)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ref_count + 1 WHERE id = ?`, blobID); err != nil {
		return "", "", false, fmt.Errorf("engine.dedup: inc ref_count: %w", err)
	}

	newID := uuid.NewString()
	now := time.Now().Unix()
	var p any
	if parentID != "" {
		p = parentID
	}
	if uName, uErr := vfs.UniqueChildNameTx(ctx, tx, parentID, name, false); uErr != nil {
		return "", "", false, fmt.Errorf("engine.dedup: unique name: %w", uErr)
	} else {
		name = uName
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (
    id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id,
    thumb_blob_id, thumb_offset, thumb_size, is_trashed, created_at, updated_at
) VALUES (?, ?, ?, 'file', ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		newID, p, name, mimeType, category, sizeBytes, blobID, srcThumbBlob, srcThumbOff, srcThumbSize, now, now); err != nil {
		return "", "", false, fmt.Errorf("engine.dedup: insert node: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return "", "", false, fmt.Errorf("engine.dedup: commit: %w", err)
	}
	return newID, sourceNodeID, true, nil
}
