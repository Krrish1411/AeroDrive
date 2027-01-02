package vfs

import (
	"context"
	"database/sql"
	"fmt"
)

// StorageStats aggregates logical size, deduplication savings, trash usage, and repackable dead bytes.
type StorageStats struct {
	TotalBytes       int64            `json:"total_bytes"`
	ActualBytes      int64            `json:"actual_bytes"`
	TotalFiles       int              `json:"total_files"`
	TotalFolders     int              `json:"total_folders"`
	TrashBytes       int64            `json:"trash_bytes"`
	DeadBytes        int64            `json:"dead_bytes"`
	DedupSavedBytes  int64            `json:"dedup_saved_bytes"`
	ByCategory       map[string]int64 `json:"by_category"`
	CountsByCategory map[string]int   `json:"counts_by_category"`
}

// GetStorageStats computes storage utilization across active files, trash, dedup, and volumes.
func GetStorageStats(ctx context.Context, db *sql.DB) (StorageStats, error) {
	stats := StorageStats{
		ByCategory: map[string]int64{
			"photo": 0, "video": 0, "doc": 0, "archive": 0, "audio": 0, "other": 0,
		},
		CountsByCategory: map[string]int{
			"photo": 0, "video": 0, "doc": 0, "archive": 0, "audio": 0, "other": 0,
		},
	}

	rows, err := db.QueryContext(ctx, `
SELECT category, COUNT(*), COALESCE(SUM(size_bytes), 0)
FROM nodes
WHERE is_trashed = 0 AND node_type IN ('file','zip_entry')
GROUP BY category`)
	if err != nil {
		return stats, fmt.Errorf("vfs.getStorageStats: categories: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var cat string
		var cnt int
		var sz int64
		if err := rows.Scan(&cat, &cnt, &sz); err != nil {
			return stats, fmt.Errorf("vfs.getStorageStats: scan category: %w", err)
		}
		stats.ByCategory[cat] = sz
		stats.CountsByCategory[cat] = cnt
		stats.TotalFiles += cnt
		stats.TotalBytes += sz
	}
	if err := rows.Err(); err != nil {
		return stats, fmt.Errorf("vfs.getStorageStats: rows: %w", err)
	}

	if err := db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM nodes WHERE is_trashed = 0 AND node_type IN ('folder','zip_folder') AND id NOT IN (?, ?)`, NormalRootID, VaultRootID).
		Scan(&stats.TotalFolders); err != nil {
		return stats, fmt.Errorf("vfs.getStorageStats: folders: %w", err)
	}

	if err := db.QueryRowContext(ctx, `
SELECT COALESCE(SUM(size_bytes), 0) FROM nodes WHERE is_trashed = 1 AND node_type IN ('file','zip_entry')`).
		Scan(&stats.TrashBytes); err != nil {
		return stats, fmt.Errorf("vfs.getStorageStats: trash: %w", err)
	}

	if err := db.QueryRowContext(ctx, `SELECT COALESCE(SUM(CASE WHEN size_bytes > 0 AND dead_bytes > size_bytes THEN size_bytes ELSE dead_bytes END), 0) FROM blobs`).
		Scan(&stats.DeadBytes); err != nil {
		return stats, fmt.Errorf("vfs.getStorageStats: dead bytes: %w", err)
	}

	if err := db.QueryRowContext(ctx, `
SELECT COALESCE(SUM((cnt - 1) * size_bytes), 0)
FROM (
    SELECT b.size_bytes, COUNT(n.id) AS cnt
    FROM nodes n
    JOIN blobs b ON b.id = n.blob_id
    WHERE n.is_trashed = 0
      AND n.node_type = 'file'
      AND b.kind = 'individual'
    GROUP BY b.id
    HAVING COUNT(n.id) > 1
)`).
		Scan(&stats.DedupSavedBytes); err != nil {
		return stats, fmt.Errorf("vfs.getStorageStats: dedup saved: %w", err)
	}

	var zipDedupSaved int64
	if err := db.QueryRowContext(ctx, `
SELECT COALESCE(SUM((cnt - 1) * size_bytes), 0)
FROM (
    SELECT MAX(n.size_bytes) AS size_bytes, COUNT(n.id) AS cnt
    FROM nodes n
    WHERE n.is_trashed = 0
      AND n.node_type = 'zip_entry'
      AND n.blob_id IS NOT NULL
      AND n.blob_id != ''
    GROUP BY n.blob_id, n.zip_offset
    HAVING COUNT(n.id) > 1
)`).
		Scan(&zipDedupSaved); err != nil {
		return stats, fmt.Errorf("vfs.getStorageStats: zip dedup saved: %w", err)
	}
	stats.DedupSavedBytes += zipDedupSaved

	stats.ActualBytes = stats.TotalBytes - stats.DedupSavedBytes
	if stats.ActualBytes < 0 {
		stats.ActualBytes = 0
	}

	return stats, nil
}
