package pcsync

import (
	"archive/zip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type repackEntryMeta struct {
	nodeID    string
	oldBlobID string
	name      string
	size      int64
	offset    int64
	method    uint16
}

// CommittedBundle holds Telegram placement metadata for a committed zip_volume blob.
type CommittedBundle struct {
	BlobID    string
	ChannelID int64
	TopicID   int64
	MessageID int64
	SizeBytes int64
}

// RepackFolderToBundle consolidates >=2 individual files directly under remoteFolderID
// into a single seekable zip_volume blob, updates those nodes to zip_entry in one atomic
// SQLite transaction, decrements old individual blob ref_counts, and deletes orphaned blobs.
func RepackFolderToBundle(
	ctx context.Context,
	db *sql.DB,
	remoteFolderID string,
	fetcher engine.BlobRangeFetcher,
	commitFn func(ctx context.Context, filename string, r io.Reader) (CommittedBundle, error),
	deleteFn func(ctx context.Context, refs []vfs.TelegramBlobRef),
	emit func(ev string, payload any),
) (int, error) {
	if db == nil || fetcher == nil || commitFn == nil {
		return 0, fmt.Errorf("pcsync.repack: missing dependencies")
	}
	if remoteFolderID == "" || remoteFolderID == vfs.NormalRootID || remoteFolderID == vfs.VaultRootID {
		return 0, fmt.Errorf("pcsync.repack: refusing to bulk-repack drive root")
	}

	rows, err := db.QueryContext(ctx, `
SELECT n.id, n.name, n.size_bytes, n.blob_id, n.category
FROM nodes n
JOIN blobs b ON b.id = n.blob_id
WHERE n.parent_id = ? AND n.node_type = 'file' AND n.is_trashed = 0 AND b.kind = 'individual' AND (n.part_group_id IS NULL OR n.part_group_id = '')
ORDER BY n.name ASC`, remoteFolderID)
	if err != nil {
		return 0, fmt.Errorf("pcsync.repack: query files: %w", err)
	}
	type srcItem struct {
		node     vfs.Node
		category string
	}
	var sources []srcItem
	var totalBytes int64
	for rows.Next() {
		var id, name, blobID, cat string
		var size int64
		if scanErr := rows.Scan(&id, &name, &size, &blobID, &cat); scanErr != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("pcsync.repack: scan: %w", scanErr)
		}
		bCopy := blobID
		sources = append(sources, srcItem{
			node: vfs.Node{
				ID:        id,
				Name:      name,
				NodeType:  "file",
				SizeBytes: size,
				BlobID:    &bCopy,
			},
			category: cat,
		})
		totalBytes += size
	}
	_ = rows.Close()
	if len(sources) < 2 {
		return 0, nil
	}

	jobID := "repack-" + remoteFolderID
	bundleName := fmt.Sprintf("PCSync_Bundle_%s.zip", time.Now().Format("20060102_150405"))
	if emit != nil {
		emit("transfer.progress", map[string]any{
			"job_id": jobID, "name": bundleName, "drive": "normal",
			"direction": "repack", "bytes_done": 0, "bytes_total": totalBytes,
			"parts_done": 0, "parts_total": len(sources), "phase": "packing", "status": "running",
		})
	}

	tmpFile, err := os.CreateTemp("", "aerodrive-pcsync-repack-*.zip")
	if err != nil {
		return 0, fmt.Errorf("pcsync.repack: temp zip: %w", err)
	}
	tmpPath := tmpFile.Name()
	_ = os.Chmod(tmpPath, 0o600)
	defer func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}()

	zw := zip.NewWriter(tmpFile)
	metas := make([]repackEntryMeta, 0, len(sources))
	var packed int64
	startedAt := time.Now()
	lastEmit := time.Time{}
	for idx, src := range sources {
		method := uint16(zip.Deflate)
		if src.category == "photo" || src.category == "video" || src.category == "audio" || src.category == "archive" {
			method = zip.Store
		}
		cleanName := filepath.Base(src.node.Name)
		hdr := &zip.FileHeader{Name: cleanName, Method: method, Modified: time.Now()}
		fw, cErr := zw.CreateHeader(hdr)
		if cErr != nil {
			return 0, fmt.Errorf("pcsync.repack: zip create %s: %w", cleanName, cErr)
		}
		var off int64
		rem := src.node.SizeBytes
		for rem > 0 {
			cl := min(int64(engine.ChunkSize), rem)
			chunk, rErr := engine.ReadNodeRange(ctx, src.node, fetcher, nil, off, cl)
			if rErr != nil || len(chunk) == 0 {
				if rErr != nil {
					return 0, fmt.Errorf("pcsync.repack: read %s: %w", cleanName, rErr)
				}
				return 0, fmt.Errorf("pcsync.repack: empty chunk for %s", cleanName)
			}
			if _, wErr := fw.Write(chunk); wErr != nil {
				return 0, fmt.Errorf("pcsync.repack: write %s: %w", cleanName, wErr)
			}
			n := int64(len(chunk))
			off += n
			rem -= n
			packed += n
		}
		metas = append(metas, repackEntryMeta{
			nodeID:    src.node.ID,
			oldBlobID: *src.node.BlobID,
			name:      cleanName,
			size:      src.node.SizeBytes,
			method:    method,
		})
		if emit != nil && (idx == len(sources)-1 || time.Since(lastEmit) >= 250*time.Millisecond) {
			elapsed := time.Since(startedAt).Seconds()
			var speed int64
			if elapsed > 0.05 {
				speed = int64(float64(packed) / elapsed)
			}
			lastEmit = time.Now()
			emit("transfer.progress", map[string]any{
				"job_id": jobID, "name": bundleName, "drive": "normal",
				"direction": "repack", "bytes_done": packed, "bytes_total": totalBytes,
				"speed_bps": speed,
				"parts_done": idx + 1, "parts_total": len(sources), "phase": "packing", "status": "running",
			})
		}
	}
	if err := zw.Close(); err != nil {
		return 0, fmt.Errorf("pcsync.repack: zip close: %w", err)
	}
	st, err := tmpFile.Stat()
	if err != nil {
		return 0, fmt.Errorf("pcsync.repack: stat zip: %w", err)
	}
	zr, err := zip.NewReader(tmpFile, st.Size())
	if err != nil {
		return 0, fmt.Errorf("pcsync.repack: zip reader: %w", err)
	}
	for i, zf := range zr.File {
		off, oErr := zf.DataOffset()
		if oErr != nil {
			return 0, fmt.Errorf("pcsync.repack: zip offset: %w", oErr)
		}
		metas[i].offset = off
		metas[i].size = int64(zf.CompressedSize64)
		metas[i].method = zf.Method
	}

	if _, err := tmpFile.Seek(0, io.SeekStart); err != nil {
		return 0, fmt.Errorf("pcsync.repack: seek zip: %w", err)
	}
	committed, err := commitFn(ctx, bundleName, tmpFile)
	if err != nil {
		return 0, fmt.Errorf("pcsync.repack: commit bundle: %w", err)
	}
	if committed.BlobID == "" {
		committed.BlobID = uuid.NewString()
	}
	if committed.SizeBytes <= 0 {
		committed.SizeBytes = st.Size()
	}

	committedTx := false
	defer func() {
		if !committedTx && deleteFn != nil && committed.ChannelID != 0 && committed.MessageID > 0 {
			deleteFn(context.Background(), []vfs.TelegramBlobRef{{ChannelID: committed.ChannelID, MessageID: committed.MessageID}})
		}
	}()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("pcsync.repack: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, 'zip_volume', ?, ?, ?, ?, NULL, ?, 0, 0, ?)`,
		committed.BlobID, committed.ChannelID, committed.TopicID, committed.MessageID, committed.SizeBytes, len(metas), now); err != nil {
		return 0, fmt.Errorf("pcsync.repack: insert zip blob: %w", err)
	}
	oldCounts := make(map[string]int)
	for _, m := range metas {
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET node_type = 'zip_entry', blob_id = ?, zip_offset = ?, zip_comp_size = ?, zip_comp_method = ?, updated_at = ?
WHERE id = ?`, committed.BlobID, m.offset, m.size, int(m.method), now, m.nodeID); err != nil {
			return 0, fmt.Errorf("pcsync.repack: update node %s: %w", m.nodeID, err)
		}
		oldCounts[m.oldBlobID]++
	}
	var toDelete []vfs.TelegramBlobRef
	for oldID, dec := range oldCounts {
		if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ref_count - ? WHERE id = ?`, dec, oldID); err != nil {
			return 0, fmt.Errorf("pcsync.repack: decrement ref_count %s: %w", oldID, err)
		}
		var left int
		var chID, msgID int64
		if qErr := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ?`, oldID).Scan(&left); qErr == nil && left == 0 {
			if sErr := tx.QueryRowContext(ctx, `SELECT channel_id, message_id FROM blobs WHERE id = ?`, oldID).Scan(&chID, &msgID); sErr == nil {
				if _, dErr := tx.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, oldID); dErr == nil && chID != 0 && msgID > 0 {
					toDelete = append(toDelete, vfs.TelegramBlobRef{ChannelID: chID, MessageID: msgID})
				}
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("pcsync.repack: commit tx: %w", err)
	}
	committedTx = true

	if deleteFn != nil && len(toDelete) > 0 {
		deleteFn(ctx, toDelete)
	}
	if emit != nil {
		emit("drive.refresh", map[string]any{"drive": "normal", "parent_id": remoteFolderID})
		emit("transfer.progress", map[string]any{
			"job_id": jobID, "name": bundleName, "drive": "normal",
			"direction": "repack", "bytes_done": totalBytes, "bytes_total": totalBytes,
			"parts_done": len(metas), "parts_total": len(metas), "phase": "completed", "status": "completed",
		})
	}
	return len(metas), nil
}
