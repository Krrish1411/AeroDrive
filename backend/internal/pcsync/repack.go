package pcsync

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const maxRepackVolumeBytes int64 = 1880 * 1024 * 1024

type repackSrcItem struct {
	node     vfs.Node
	category string
}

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
// into seekable zip_volume bundles capped at 1.88 GB each, updating nodes atomically per batch.
func RepackFolderToBundle(
	ctx context.Context,
	db *sql.DB,
	remoteFolderID string,
	fetcher engine.BlobRangeFetcher,
	commitFn func(ctx context.Context, filename string, r io.Reader) (CommittedBundle, error),
	deleteFn func(ctx context.Context, refs []vfs.TelegramBlobRef),
	emit func(ev string, payload any),
	spoolDir ...string,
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
	var sources []repackSrcItem
	for rows.Next() {
		var id, name, blobID, cat string
		var size int64
		if scanErr := rows.Scan(&id, &name, &size, &blobID, &cat); scanErr != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("pcsync.repack: scan: %w", scanErr)
		}
		if size > maxRepackVolumeBytes {
			continue
		}
		bCopy := blobID
		sources = append(sources, repackSrcItem{
			node:     vfs.Node{ID: id, Name: name, NodeType: "file", SizeBytes: size, BlobID: &bCopy},
			category: cat,
		})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("pcsync.repack: rows: %w", err)
	}
	_ = rows.Close()
	if len(sources) < 2 {
		return 0, nil
	}

	var batches [][]repackSrcItem
	var cur []repackSrcItem
	var curBytes int64
	var packedTotalBytes int64
	for _, s := range sources {
		if len(cur) > 0 && curBytes+s.node.SizeBytes > maxRepackVolumeBytes {
			if len(cur) >= 2 {
				batches = append(batches, cur)
				packedTotalBytes += curBytes
			}
			cur = nil
			curBytes = 0
		}
		cur = append(cur, s)
		curBytes += s.node.SizeBytes
	}
	if len(cur) >= 2 {
		batches = append(batches, cur)
		packedTotalBytes += curBytes
	}
	if len(batches) == 0 {
		return 0, nil
	}

	jobID := "repack-" + remoteFolderID
	ts := time.Now().Format("20060102_150405")
	totalPacked := 0
	lastBundleName := fmt.Sprintf("PCSync_Bundle_%s.zip", ts)
	for bIdx, batch := range batches {
		bundleName := fmt.Sprintf("PCSync_Bundle_%s.zip", ts)
		if len(batches) > 1 {
			bundleName = fmt.Sprintf("PCSync_Bundle_%s_part%d.zip", ts, bIdx+1)
		}
		lastBundleName = bundleName
		packedCount, bErr := packAndCommitPCSyncBatch(ctx, db, remoteFolderID, jobID, bundleName, batch, packedTotalBytes, fetcher, commitFn, deleteFn, emit, spoolDir...)
		if bErr != nil {
			return totalPacked, bErr
		}
		totalPacked += packedCount
	}
	if emit != nil {
		emit("transfer.progress", map[string]any{
			"job_id": jobID, "name": lastBundleName, "drive": "normal",
			"direction": "repack", "bytes_done": packedTotalBytes, "bytes_total": packedTotalBytes,
			"parts_done": totalPacked, "parts_total": totalPacked, "phase": "completed", "status": "completed",
		})
	}
	return totalPacked, nil
}
