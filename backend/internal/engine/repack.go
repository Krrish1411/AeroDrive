package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// RepackResult summarizes space reclaimed and old Telegram message queued for deletion.
type RepackResult struct {
	OldBlobID      string              `json:"old_blob_id"`
	NewBlobID      string              `json:"new_blob_id"`
	OldSizeBytes   int64               `json:"old_size_bytes"`
	NewSizeBytes   int64               `json:"new_size_bytes"`
	ReclaimedBytes int64               `json:"reclaimed_bytes"`
	ActiveEntries  int                 `json:"active_entries"`
	OldTelegramRef vfs.TelegramBlobRef `json:"old_telegram_ref"`
}

// VolumeCommitFunc uploads the compacted volume stream and returns its permanent Telegram ref.
type VolumeCommitFunc func(ctx context.Context, kind string, r io.Reader) (newBlobID string, chID, topicID, msgID int64, err error)

// ListRepackCandidates returns zip_volume/vault_volume blobs with dead bytes meeting thresholdPct.
// When thresholdPct <= 0, all blobs with dead_bytes > 0 are returned with folder_name and active_files.
func ListRepackCandidates(ctx context.Context, db *sql.DB, thresholdPct int) ([]vfs.RepackCandidate, error) {
	rows, err := db.QueryContext(ctx, `
SELECT b.id, b.size_bytes, b.dead_bytes,
       COALESCE((SELECT n.name FROM nodes n WHERE n.blob_id = b.id AND n.node_type = 'zip_folder' LIMIT 1), ''),
       (SELECT COUNT(1) FROM nodes n WHERE n.blob_id = b.id AND n.node_type = 'zip_entry' AND n.is_trashed = 0)
FROM blobs b
WHERE b.kind IN ('zip_volume','vault_volume')
  AND b.size_bytes > 0
  AND b.dead_bytes > 0
  AND (? <= 0 OR (CAST(b.dead_bytes AS REAL) * 100.0 / b.size_bytes) >= ?)
ORDER BY (CAST(b.dead_bytes AS REAL) * 100.0 / b.size_bytes) DESC`, thresholdPct, thresholdPct)
	if err != nil {
		return nil, fmt.Errorf("engine.repack.list: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]vfs.RepackCandidate, 0)
	for rows.Next() {
		var c vfs.RepackCandidate
		if err := rows.Scan(&c.BlobID, &c.SizeBytes, &c.DeadBytes, &c.FolderName, &c.ActiveFiles); err != nil {
			return nil, fmt.Errorf("engine.repack.list: scan: %w", err)
		}
		c.DeadPct = float64(c.DeadBytes) * 100.0 / float64(c.SizeBytes)
		out = append(out, c)
	}
	return out, rows.Err()
}

type repackEntryItem struct {
	node      vfs.Node
	ctx       context.Context
	fetcher   BlobRangeFetcher
	masterKey []byte
}

func (r *repackEntryItem) Name() string            { return r.node.Name }
func (r *repackEntryItem) RelPath() string         { return r.node.ID + "/" + r.node.Name }
func (r *repackEntryItem) Size() int64             { return r.node.SizeBytes }
func (r *repackEntryItem) ClientThumbWebP() []byte { return nil }
func (r *repackEntryItem) Open() (io.ReadCloser, error) {
	return &chunkedNodeReader{
		ctx:       r.ctx,
		node:      r.node,
		fetcher:   r.fetcher,
		masterKey: r.masterKey,
	}, nil
}

// chunkedNodeReader streams a node in bounded 512 KB reads without loading the whole file into RAM.
type chunkedNodeReader struct {
	ctx       context.Context
	node      vfs.Node
	fetcher   BlobRangeFetcher
	masterKey []byte
	offset    int64
	buf       []byte
	pos       int
}

func (c *chunkedNodeReader) Read(p []byte) (int, error) {
	if c.pos < len(c.buf) {
		n := copy(p, c.buf[c.pos:])
		c.pos += n
		if c.pos == len(c.buf) && len(c.masterKey) > 0 {
			clear(c.buf)
			c.buf = nil
			c.pos = 0
		}
		return n, nil
	}
	if c.offset >= c.node.SizeBytes {
		return 0, io.EOF
	}
	want := int64(ChunkSize)
	if rem := c.node.SizeBytes - c.offset; rem < want {
		want = rem
	}
	data, err := ReadNodeRange(c.ctx, c.node, c.fetcher, c.masterKey, c.offset, want)
	if err != nil {
		return 0, err
	}
	if len(data) == 0 {
		return 0, io.EOF
	}
	c.offset += int64(len(data))
	c.buf = data
	c.pos = 0
	n := copy(p, c.buf)
	c.pos = n
	if c.pos == len(c.buf) && len(c.masterKey) > 0 {
		clear(c.buf)
		c.buf = nil
		c.pos = 0
	}
	return n, nil
}

func (c *chunkedNodeReader) Close() error {
	if len(c.masterKey) > 0 && len(c.buf) > 0 {
		clear(c.buf)
	}
	c.buf = nil
	c.pos = 0
	return nil
}

// RepackVolume streams only active (non-trashed) entries from oldBlobID into a fresh compact volume,
// re-encrypts via ADVC v2 when is_encrypted == 1, atomically re-points VFS nodes by ordered index,
// deletes the old blob row, and returns its Telegram ref for cleanup.
func RepackVolume(
	ctx context.Context,
	db *sql.DB,
	oldBlobID string,
	fetcher BlobRangeFetcher,
	masterKey []byte,
	commitVol VolumeCommitFunc,
	opts ...RepackOptions,
) (RepackResult, error) {
	opt := resolveRepackOpts(opts)
	var oldRef vfs.TelegramBlobRef
	var oldSize, isEncrypted int64
	err := db.QueryRowContext(ctx, `
SELECT id, kind, channel_id, topic_id, message_id, size_bytes, is_encrypted
FROM blobs WHERE id = ?`, oldBlobID).Scan(&oldRef.BlobID, &oldRef.Kind, &oldRef.ChannelID, &oldRef.TopicID, &oldRef.MessageID, &oldSize, &isEncrypted)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RepackResult{}, fmt.Errorf("engine.repack: blob %s not found", oldBlobID)
		}
		return RepackResult{}, fmt.Errorf("engine.repack: load blob: %w", err)
	}
	if isEncrypted == 1 && len(masterKey) != crypto.VaultKeySize {
		return RepackResult{}, fmt.Errorf("engine.repack: %w", crypto.ErrVaultLocked)
	}
	if !opt.PurgeTrashed {
		var trashedCount int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ? AND is_trashed = 1`, oldBlobID).Scan(&trashedCount); err == nil && trashedCount > 0 {
			return RepackResult{}, ErrRepackHasTrashedEntries
		}
	}

	rows, err := db.QueryContext(ctx, `
SELECT id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id,
       zip_offset, zip_comp_size, zip_comp_method, part_index, part_group_id,
       thumb_blob_id, playback_pos_sec, is_trashed, trashed_at, created_at, updated_at
FROM nodes
WHERE blob_id = ? AND is_trashed = 0 AND node_type = 'zip_entry'
ORDER BY zip_offset ASC`, oldBlobID)
	if err != nil {
		return RepackResult{}, fmt.Errorf("engine.repack: query active entries: %w", err)
	}
	var items []UploadItem
	var activeNodeIDs []string
	for rows.Next() {
		var (
			n                                        vfs.Node
			parentID, blobID, partGroup, thumbBlob   sql.NullString
			isTrashed                                int64
			trashedAt                                sql.NullInt64
		)
		if err := rows.Scan(&n.ID, &parentID, &n.Name, &n.NodeType, &n.MimeType, &n.Category, &n.SizeBytes, &blobID,
			&n.ZipOffset, &n.ZipCompSize, &n.ZipCompMethod, &n.PartIndex, &partGroup,
			&thumbBlob, &n.PlaybackPosSec, &isTrashed, &trashedAt, &n.CreatedAt, &n.UpdatedAt); err != nil {
			_ = rows.Close()
			return RepackResult{}, fmt.Errorf("engine.repack: scan node: %w", err)
		}
		if blobID.Valid {
			v := blobID.String
			n.BlobID = &v
		}
		items = append(items, &repackEntryItem{node: n, ctx: ctx, fetcher: fetcher, masterKey: masterKey})
		activeNodeIDs = append(activeNodeIDs, n.ID)
	}
	_ = rows.Close()
	if len(items) == 0 {
		return RepackResult{}, fmt.Errorf("engine.repack: no active entries remain in %s", oldBlobID)
	}

	vols, err := streamRepackVolumes(ctx, items, oldRef.Kind, int(isEncrypted), masterKey, commitVol, nil)
	committed := false
	defer func() {
		if !committed && opt.Rollback != nil && len(vols) > 0 {
			opt.Rollback(context.Background(), volumeTelegramRefs(vols, oldRef.Kind))
		}
	}()
	if err != nil {
		return RepackResult{}, err
	}
	totalEntries := 0
	var totalBlobSize int64
	for _, v := range vols {
		totalEntries += len(v.Entries)
		totalBlobSize += v.BlobSize
	}
	if totalEntries != len(activeNodeIDs) {
		return RepackResult{}, fmt.Errorf("engine.repack: entry count mismatch (%d vs %d)", totalEntries, len(activeNodeIDs))
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return RepackResult{}, fmt.Errorf("engine.repack: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().Unix()
	for _, v := range vols {
		refCnt := max(1, len(v.Entries))
		if _, err := tx.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
			v.BlobID, oldRef.Kind, v.ChannelID, v.TopicID, v.MessageID, v.BlobSize, refCnt, isEncrypted, now); err != nil {
			return RepackResult{}, fmt.Errorf("engine.repack: insert new blob: %w", err)
		}
		for i, e := range v.Entries {
			nodeID := activeNodeIDs[v.StartIndex+i]
			if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET blob_id = ?, zip_offset = ?, zip_comp_size = ?, zip_comp_method = ?, updated_at = ?
WHERE id = ?`, v.BlobID, e.DataOffset, e.CompSize, e.Method, now, nodeID); err != nil {
				return RepackResult{}, fmt.Errorf("engine.repack: update node %s: %w", nodeID, err)
			}
		}
	}
	newBlobID, blobSize := vols[0].BlobID, totalBlobSize

	if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET blob_id = ?, size_bytes = ?, updated_at = ?
WHERE blob_id = ? AND node_type = 'zip_folder'`, newBlobID, blobSize, now, oldBlobID); err != nil {
		return RepackResult{}, fmt.Errorf("engine.repack: update zip_folder: %w", err)
	}
	if opt.PurgeTrashed {
		if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE blob_id = ? AND node_type = 'zip_entry' AND is_trashed = 1`, oldBlobID); err != nil {
			return RepackResult{}, fmt.Errorf("engine.repack: delete trashed entries: %w", err)
		}
	} else {
		var trashedMid int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ? AND is_trashed = 1`, oldBlobID).Scan(&trashedMid); err != nil || trashedMid > 0 {
			if err != nil { return RepackResult{}, fmt.Errorf("engine.repack: recheck trashed: %w", err) }
			return RepackResult{}, ErrRepackHasTrashedEntries
		}
	}
	var refsLeft int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ?`, oldBlobID).Scan(&refsLeft); err != nil {
		return RepackResult{}, fmt.Errorf("engine.repack: check remaining refs: %w", err)
	}
	if refsLeft > 0 {
		return RepackResult{}, fmt.Errorf("engine.repack: %d nodes still reference blob %s", refsLeft, oldBlobID)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, oldBlobID); err != nil {
		return RepackResult{}, fmt.Errorf("engine.repack: delete old blob: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return RepackResult{}, fmt.Errorf("engine.repack: commit tx: %w", err)
	}
	committed = true

	reclaimed := oldSize - blobSize
	if reclaimed < 0 {
		reclaimed = 0
	}
	return RepackResult{
		OldBlobID:      oldBlobID,
		NewBlobID:      newBlobID,
		OldSizeBytes:   oldSize,
		NewSizeBytes:   blobSize,
		ReclaimedBytes: reclaimed,
		ActiveEntries:  totalEntries,
		OldTelegramRef: oldRef,
	}, nil
}
