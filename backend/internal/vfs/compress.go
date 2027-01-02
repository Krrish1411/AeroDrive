package vfs

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// MaxDecompressedSnapshotBytes caps Zstd snapshot inflation to 128 MB against zip bombs.
const MaxDecompressedSnapshotBytes = 128 << 20

type metaRow struct {
	Key   string `json:"k"`
	Value string `json:"v"`
}

type blobRow struct {
	ID          string         `json:"id"`
	Kind        string         `json:"kind"`
	ChannelID   int64          `json:"cid"`
	TopicID     int64          `json:"tid"`
	MessageID   int64          `json:"mid"`
	SizeBytes   int64          `json:"sz"`
	Blake3Hash  sql.NullString `json:"b3"`
	RefCount    int64          `json:"rc"`
	DeadBytes   int64          `json:"db"`
	IsEncrypted int64          `json:"enc"`
	CreatedAt   int64          `json:"ca"`
}

type nodeRow struct {
	ID             string         `json:"id"`
	ParentID       sql.NullString `json:"pid"`
	Name           string         `json:"n"`
	NodeType       string         `json:"t"`
	MimeType       string         `json:"m"`
	Category       string         `json:"c"`
	SizeBytes      int64          `json:"sz"`
	BlobID         sql.NullString `json:"bid"`
	ZipOffset      int64          `json:"zo"`
	ZipCompSize    int64          `json:"zcs"`
	ZipCompMethod  int64          `json:"zcm"`
	PartIndex      int64          `json:"pi"`
	PartGroupID    sql.NullString `json:"pg"`
	ThumbBlobID    sql.NullString `json:"tbid"`
	ThumbOffset    int64          `json:"to"`
	ThumbSize      int64          `json:"ts"`
	Color           string         `json:"col,omitempty"`
	PlaybackPosSec  int64          `json:"pp"`
	IsTrashed       int64          `json:"tr"`
	TrashedAt       sql.NullInt64  `json:"ta"`
	ExtJSON         string         `json:"ej,omitempty"`
	Rev             int64          `json:"rv,omitempty"`
	UpdatedByDevice string         `json:"ud,omitempty"`
	CreatedAt       int64          `json:"ca"`
	UpdatedAt       int64          `json:"ua"`
}

type nodePropRow struct {
	NodeID    string `json:"nid"`
	Namespace string `json:"ns"`
	Key       string `json:"k"`
	ValueJSON string `json:"v"`
	CreatedAt int64  `json:"ca"`
	UpdatedAt int64  `json:"ua"`
}

type snapshotPayload struct {
	Meta      []metaRow     `json:"meta"`
	Blobs     []blobRow     `json:"blobs"`
	Nodes     []nodeRow     `json:"nodes"`
	NodeProps []nodePropRow `json:"node_props,omitempty"`
}

// CompressSnapshot serializes src entirely in RAM and compresses it with Zstd (zero SSD temp files).
func CompressSnapshot(ctx context.Context, src *sql.DB) ([]byte, error) {
	snap, err := readSnapshot(ctx, src)
	if err != nil {
		return nil, fmt.Errorf("vfs.compressSnapshot: read: %w", err)
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return nil, fmt.Errorf("vfs.compressSnapshot: marshal: %w", err)
	}
	defer clear(raw)

	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		return nil, fmt.Errorf("vfs.compressSnapshot: zstd writer: %w", err)
	}
	defer func() { _ = enc.Close() }()

	return enc.EncodeAll(raw, make([]byte, 0, len(raw)/4)), nil
}

// DecompressSnapshot inflates Zstd snapshot bytes with a 128 MB max-size guard.
func DecompressSnapshot(data []byte) ([]byte, error) {
	dec, err := zstd.NewReader(bytes.NewReader(data), zstd.WithDecoderMaxMemory(MaxDecompressedSnapshotBytes))
	if err != nil {
		return nil, fmt.Errorf("vfs.decompressSnapshot: zstd reader: %w", err)
	}
	defer dec.Close()

	limited := io.LimitReader(dec, MaxDecompressedSnapshotBytes+1)
	out, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("vfs.decompressSnapshot: read: %w", err)
	}
	if len(out) > MaxDecompressedSnapshotBytes {
		clear(out)
		return nil, fmt.Errorf("vfs.decompressSnapshot: %w", ErrSnapshotTooLarge)
	}
	return out, nil
}

// RestoreSnapshot loads serialized snapshot JSON into dst inside a single transaction.
func RestoreSnapshot(ctx context.Context, dst *sql.DB, rawJSON []byte) error {
	var snap snapshotPayload
	if err := json.Unmarshal(rawJSON, &snap); err != nil {
		return fmt.Errorf("vfs.restoreSnapshot: unmarshal: %w", err)
	}
	for _, m := range snap.Meta {
		switch m.Key {
		case "min_reader_version":
			minVer, pErr := strconv.Atoi(strings.TrimSpace(m.Value))
			if pErr != nil {
				return fmt.Errorf("%w: malformed min_reader_version=%q", ErrVFSVersionTooNew, m.Value)
			}
			if minVer > CurrentSchemaVersion {
				return fmt.Errorf("%w: snapshot min_reader_version=%d supported=%d", ErrVFSVersionTooNew, minVer, CurrentSchemaVersion)
			}
		case "schema_version":
			schVer, pErr := strconv.Atoi(strings.TrimSpace(m.Value))
			if pErr != nil {
				return fmt.Errorf("%w: malformed schema_version=%q", ErrVFSVersionTooNew, m.Value)
			}
			if schVer > CurrentSchemaVersion {
				return fmt.Errorf("%w: snapshot schema_version=%d supported=%d", ErrVFSVersionTooNew, schVer, CurrentSchemaVersion)
			}
		}
	}

	tx, err := dst.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("vfs.restoreSnapshot: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, table := range []string{"node_props", "nodes", "blobs", "meta"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return fmt.Errorf("vfs.restoreSnapshot: clear %s: %w", table, err)
		}
	}

	for _, m := range snap.Meta {
		if _, err := tx.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES (?, ?)`, m.Key, m.Value); err != nil {
			return fmt.Errorf("vfs.restoreSnapshot: insert meta: %w", err)
		}
	}
	for _, b := range snap.Blobs {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			b.ID, b.Kind, b.ChannelID, b.TopicID, b.MessageID, b.SizeBytes, b.Blake3Hash, b.RefCount, b.DeadBytes, b.IsEncrypted, b.CreatedAt,
		); err != nil {
			return fmt.Errorf("vfs.restoreSnapshot: insert blob: %w", err)
		}
	}
	for _, n := range snap.Nodes {
		extJSON := n.ExtJSON
		if extJSON == "" {
			extJSON = "{}"
		}
		rev := n.Rev
		if rev <= 0 {
			rev = 1
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (
    id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id,
    zip_offset, zip_comp_size, zip_comp_method, part_index, part_group_id,
    thumb_blob_id, thumb_offset, thumb_size, color, playback_pos_sec, is_trashed, trashed_at,
    ext_json, rev, updated_by_device, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			n.ID, n.ParentID, n.Name, n.NodeType, n.MimeType, n.Category, n.SizeBytes, n.BlobID,
			n.ZipOffset, n.ZipCompSize, n.ZipCompMethod, n.PartIndex, n.PartGroupID,
			n.ThumbBlobID, n.ThumbOffset, n.ThumbSize, n.Color, n.PlaybackPosSec, n.IsTrashed, n.TrashedAt,
			extJSON, rev, n.UpdatedByDevice, n.CreatedAt, n.UpdatedAt,
		); err != nil {
			return fmt.Errorf("vfs.restoreSnapshot: insert node: %w", err)
		}
	}
	for _, p := range snap.NodeProps {
		if _, err := tx.ExecContext(ctx, `INSERT INTO node_props (node_id, namespace, key, value_json, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, p.NodeID, p.Namespace, p.Key, p.ValueJSON, p.CreatedAt, p.UpdatedAt); err != nil {
			return fmt.Errorf("vfs.restoreSnapshot: insert node_prop: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("vfs.restoreSnapshot: commit: %w", err)
	}
	return nil
}

func readSnapshot(ctx context.Context, db *sql.DB) (snapshotPayload, error) {
	var snap snapshotPayload
	rows, err := db.QueryContext(ctx, `SELECT key, value FROM meta ORDER BY key`)
	if err != nil {
		return snap, err
	}
	for rows.Next() {
		var m metaRow
		if err := rows.Scan(&m.Key, &m.Value); err != nil {
			_ = rows.Close()
			return snap, err
		}
		snap.Meta = append(snap.Meta, m)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return snap, err
	}
	_ = rows.Close()

	bRows, err := db.QueryContext(ctx, `SELECT id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at FROM blobs`)
	if err != nil {
		return snap, err
	}
	for bRows.Next() {
		var b blobRow
		if err := bRows.Scan(&b.ID, &b.Kind, &b.ChannelID, &b.TopicID, &b.MessageID, &b.SizeBytes, &b.Blake3Hash, &b.RefCount, &b.DeadBytes, &b.IsEncrypted, &b.CreatedAt); err != nil {
			_ = bRows.Close()
			return snap, err
		}
		snap.Blobs = append(snap.Blobs, b)
	}
	if err := bRows.Err(); err != nil {
		_ = bRows.Close()
		return snap, err
	}
	_ = bRows.Close()

	nRows, err := db.QueryContext(ctx, `SELECT id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, part_index, part_group_id, thumb_blob_id, thumb_offset, thumb_size, COALESCE(color, ''), playback_pos_sec, is_trashed, trashed_at, COALESCE(ext_json, '{}'), COALESCE(rev, 1), COALESCE(updated_by_device, ''), created_at, updated_at FROM nodes`)
	if err != nil {
		return snap, err
	}
	for nRows.Next() {
		var n nodeRow
		if err := nRows.Scan(&n.ID, &n.ParentID, &n.Name, &n.NodeType, &n.MimeType, &n.Category, &n.SizeBytes, &n.BlobID, &n.ZipOffset, &n.ZipCompSize, &n.ZipCompMethod, &n.PartIndex, &n.PartGroupID, &n.ThumbBlobID, &n.ThumbOffset, &n.ThumbSize, &n.Color, &n.PlaybackPosSec, &n.IsTrashed, &n.TrashedAt, &n.ExtJSON, &n.Rev, &n.UpdatedByDevice, &n.CreatedAt, &n.UpdatedAt); err != nil {
			_ = nRows.Close()
			return snap, err
		}
		snap.Nodes = append(snap.Nodes, n)
	}
	if err := nRows.Err(); err != nil {
		_ = nRows.Close()
		return snap, err
	}
	_ = nRows.Close()

	pRows, err := db.QueryContext(ctx, `SELECT node_id, namespace, key, value_json, created_at, updated_at FROM node_props ORDER BY node_id, namespace, key`)
	if err != nil {
		return snap, err
	}
	defer func() { _ = pRows.Close() }()
	for pRows.Next() {
		var p nodePropRow
		if err := pRows.Scan(&p.NodeID, &p.Namespace, &p.Key, &p.ValueJSON, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return snap, err
		}
		snap.NodeProps = append(snap.NodeProps, p)
	}
	return snap, pRows.Err()
}
