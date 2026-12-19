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
	"github.com/zeebo/blake3"
)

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
	if blake3Hash == "" {
		return "", false, nil
	}
	if category == "" {
		category = "other"
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, fmt.Errorf("engine.dedup: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var blobID string
	var sizeBytes int64
	err = tx.QueryRowContext(ctx, `
SELECT id, size_bytes FROM blobs
WHERE kind = 'individual' AND blake3_hash = ?`, blake3Hash).Scan(&blobID, &sizeBytes)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("engine.dedup: lookup: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ref_count + 1 WHERE id = ?`, blobID); err != nil {
		return "", false, fmt.Errorf("engine.dedup: inc ref_count: %w", err)
	}

	newID := uuid.NewString()
	now := time.Now().Unix()
	var p any
	if parentID != "" {
		p = parentID
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (
    id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id,
    is_trashed, created_at, updated_at
) VALUES (?, ?, ?, 'file', ?, ?, ?, ?, 0, ?, ?)`,
		newID, p, name, mimeType, category, sizeBytes, blobID, now, now); err != nil {
		return "", false, fmt.Errorf("engine.dedup: insert node: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return "", false, fmt.Errorf("engine.dedup: commit: %w", err)
	}
	return newID, true, nil
}
