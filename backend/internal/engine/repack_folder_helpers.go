package engine

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type folderDescendant struct {
	node      vfs.Node
	oldBlobID string
	blobKind  string
}

func collectActiveDescendants(ctx context.Context, db *sql.DB, rootFolderID string) ([]folderDescendant, error) {
	rows, err := db.QueryContext(ctx, `
WITH RECURSIVE tree(id) AS (
  SELECT ?
  UNION ALL
  SELECT n.id FROM nodes n JOIN tree t ON n.parent_id = t.id WHERE n.is_trashed = 0
)
SELECT n.id, n.parent_id, n.name, n.node_type, n.mime_type, n.category, n.size_bytes, n.blob_id,
       n.zip_offset, n.zip_comp_size, n.zip_comp_method, n.part_index, n.part_group_id,
       n.thumb_blob_id, n.playback_pos_sec, n.is_trashed, n.trashed_at, n.created_at, n.updated_at,
       COALESCE(b.kind, '')
FROM nodes n
JOIN tree t ON n.parent_id = t.id
LEFT JOIN blobs b ON b.id = n.blob_id
WHERE n.is_trashed = 0 AND n.node_type IN ('zip_entry', 'file') AND COALESCE(n.part_group_id, '') = ''
ORDER BY n.node_type ASC, n.zip_offset ASC, n.name ASC`, rootFolderID)
	if err != nil {
		return nil, fmt.Errorf("engine.repackFolder: query descendants: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []folderDescendant
	for rows.Next() {
		var (
			n                                      vfs.Node
			parentID, blobID, partGroup, thumbBlob sql.NullString
			isTrashed                              int64
			trashedAt                              sql.NullInt64
			blobKind                               string
		)
		if err := rows.Scan(&n.ID, &parentID, &n.Name, &n.NodeType, &n.MimeType, &n.Category, &n.SizeBytes, &blobID,
			&n.ZipOffset, &n.ZipCompSize, &n.ZipCompMethod, &n.PartIndex, &partGroup,
			&thumbBlob, &n.PlaybackPosSec, &isTrashed, &trashedAt, &n.CreatedAt, &n.UpdatedAt, &blobKind); err != nil {
			return nil, fmt.Errorf("engine.repackFolder: scan descendant: %w", err)
		}
		if !blobID.Valid || blobID.String == "" {
			continue
		}
		v := blobID.String
		n.BlobID = &v
		out = append(out, folderDescendant{node: n, oldBlobID: v, blobKind: blobKind})
	}
	return out, rows.Err()
}

func hasActiveMultiPartDescendant(ctx context.Context, db *sql.DB, rootFolderID string) (bool, error) {
	var cnt int
	err := db.QueryRowContext(ctx, `
WITH RECURSIVE tree(id) AS (
  SELECT ?
  UNION ALL
  SELECT n.id FROM nodes n JOIN tree t ON n.parent_id = t.id WHERE n.is_trashed = 0
)
SELECT COUNT(1) FROM nodes n
JOIN tree t ON n.parent_id = t.id
WHERE n.is_trashed = 0 AND n.node_type = 'file' AND COALESCE(n.part_group_id, '') != ''`, rootFolderID).Scan(&cnt)
	if err != nil {
		return false, fmt.Errorf("engine.repackFolder: check multipart descendants: %w", err)
	}
	return cnt > 0, nil
}

type progressReader struct {
	r      io.Reader
	done   int64
	start  time.Time
	last   time.Time
	onTick func(done, speedBps int64)
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if n > 0 {
		p.done += int64(n)
		if p.onTick != nil && (time.Since(p.last) >= 250*time.Millisecond || err == io.EOF) {
			elapsed := time.Since(p.start).Seconds()
			var speed int64
			if elapsed > 0.05 {
				speed = int64(float64(p.done) / elapsed)
			}
			p.last = time.Now()
			p.onTick(p.done, speed)
		}
	}
	return n, err
}
