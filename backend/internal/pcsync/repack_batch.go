package pcsync

import (
	"archive/zip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func packAndCommitPCSyncBatch(
	ctx context.Context,
	db *sql.DB,
	remoteFolderID, jobID, bundleName string,
	sources []repackSrcItem,
	totalBytes int64,
	fetcher engine.BlobRangeFetcher,
	commitFn func(ctx context.Context, filename string, r io.Reader) (CommittedBundle, error),
	deleteFn func(ctx context.Context, refs []vfs.TelegramBlobRef),
	emit func(ev string, payload any),
	spoolDir ...string,
) (int, error) {
	if emit != nil {
		emit("transfer.progress", map[string]any{
			"job_id": jobID, "name": bundleName, "drive": "normal",
			"direction": "repack", "bytes_done": 0, "bytes_total": totalBytes,
			"parts_done": 0, "parts_total": len(sources), "phase": "packing", "status": "running",
		})
	}
	succeeded := false
	defer func() {
		if !succeeded && emit != nil {
			emit("transfer.progress", map[string]any{
				"job_id": jobID, "name": bundleName, "drive": "normal",
				"direction": "repack", "bytes_done": 0, "bytes_total": totalBytes,
				"phase": "failed", "status": "failed",
			})
		}
	}()

	tmpBase := ""
	if len(spoolDir) > 0 && spoolDir[0] != "" {
		tmpBase = spoolDir[0]
		if err := os.MkdirAll(tmpBase, 0o700); err != nil {
			return 0, fmt.Errorf("pcsync.repack: spool dir: %w", err)
		}
	}
	tmpFile, err := os.CreateTemp(tmpBase, "aerodrive-pcsync-repack-*.zip")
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
	seenZipNames := make(map[string]int)
	var packed int64
	startedAt := time.Now()
	lastEmit := time.Time{}
	for idx, src := range sources {
		method := uint16(zip.Deflate)
		if src.category == "photo" || src.category == "video" || src.category == "audio" || src.category == "archive" {
			method = zip.Store
		}
		cleanName := dedupPCSyncZipName(filepath.Base(src.node.Name), seenZipNames)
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
	if len(zr.File) != len(metas) {
		return 0, fmt.Errorf("pcsync.repack: zip entry count mismatch (%d vs %d)", len(zr.File), len(metas))
	}
	for i, zf := range zr.File {
		if zf.Name != metas[i].name {
			return 0, fmt.Errorf("pcsync.repack: zip entry name mismatch at %d (%q vs %q)", i, zf.Name, metas[i].name)
		}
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
		res, err := tx.ExecContext(ctx, `
UPDATE nodes SET node_type = 'zip_entry', blob_id = ?, zip_offset = ?, zip_comp_size = ?, zip_comp_method = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?)
WHERE id = ? AND is_trashed = 0 AND blob_id = ?`, committed.BlobID, m.offset, m.size, int(m.method), now, m.nodeID, m.oldBlobID)
		if err != nil {
			return 0, fmt.Errorf("pcsync.repack: update node %s: %w", m.nodeID, err)
		}
		affected, aErr := res.RowsAffected()
		if aErr != nil {
			return 0, fmt.Errorf("pcsync.repack: rows affected %s: %w", m.nodeID, aErr)
		}
		if affected != 1 {
			return 0, fmt.Errorf("pcsync.repack: node %s modified or trashed during repack", m.nodeID)
		}
		oldCounts[m.oldBlobID]++
	}
	var toDelete []vfs.TelegramBlobRef
	for oldID, dec := range oldCounts {
		if _, err := tx.ExecContext(ctx, `UPDATE blobs SET ref_count = ref_count - ? WHERE id = ?`, dec, oldID); err != nil {
			return 0, fmt.Errorf("pcsync.repack: decrement ref_count %s: %w", oldID, err)
		}
		var left int
		if qErr := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ?`, oldID).Scan(&left); qErr != nil {
			return 0, fmt.Errorf("pcsync.repack: count refs %s: %w", oldID, qErr)
		}
		if left == 0 {
			var chID, msgID int64
			if sErr := tx.QueryRowContext(ctx, `SELECT channel_id, message_id FROM blobs WHERE id = ?`, oldID).Scan(&chID, &msgID); sErr != nil {
				return 0, fmt.Errorf("pcsync.repack: load old blob %s: %w", oldID, sErr)
			}
			if _, tErr := tx.ExecContext(ctx, `UPDATE nodes SET thumb_blob_id = NULL WHERE thumb_blob_id = ?`, oldID); tErr != nil {
				return 0, fmt.Errorf("pcsync.repack: clear thumb refs %s: %w", oldID, tErr)
			}
			if _, dErr := tx.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, oldID); dErr != nil {
				return 0, fmt.Errorf("pcsync.repack: delete old blob %s: %w", oldID, dErr)
			}
			if chID != 0 && msgID > 0 {
				toDelete = append(toDelete, vfs.TelegramBlobRef{ChannelID: chID, MessageID: msgID})
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("pcsync.repack: commit tx: %w", err)
	}
	committedTx = true
	succeeded = true
	if deleteFn != nil && len(toDelete) > 0 {
		deleteFn(ctx, toDelete)
	}
	if emit != nil {
		emit("drive.refresh", map[string]any{"drive": "normal", "parent_id": remoteFolderID})
		emit("transfer.progress", map[string]any{
			"job_id": jobID, "name": bundleName, "drive": "normal",
			"direction": "repack", "bytes_done": packed, "bytes_total": totalBytes,
			"parts_done": len(metas), "parts_total": len(metas), "phase": "packing", "status": "running",
		})
	}
	return len(metas), nil
}

func dedupPCSyncZipName(name string, seen map[string]int) string {
	key := strings.ToLower(name)
	n := seen[key]
	if n == 0 {
		seen[key] = 1
		return name
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for k := n + 1; ; k++ {
		cand := fmt.Sprintf("%s (%d)%s", stem, k, ext)
		if ck := strings.ToLower(cand); seen[ck] == 0 {
			seen[key] = k
			seen[ck] = 1
			return cand
		}
	}
}

var _ = log.Printf
