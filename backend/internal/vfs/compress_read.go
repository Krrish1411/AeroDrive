package vfs

import (
	"context"
	"database/sql"
)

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

	nRows, err := db.QueryContext(ctx, `SELECT id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, part_index, part_group_id, thumb_blob_id, thumb_offset, thumb_size, COALESCE(color, ''), playback_pos_sec, is_trashed, trashed_at, COALESCE(ext_json, '{}'), COALESCE(rev, 1), COALESCE(updated_by_device, ''), COALESCE(synced_at, 0), created_at, updated_at FROM nodes`)
	if err != nil {
		return snap, err
	}
	for nRows.Next() {
		var n nodeRow
		if err := nRows.Scan(&n.ID, &n.ParentID, &n.Name, &n.NodeType, &n.MimeType, &n.Category, &n.SizeBytes, &n.BlobID, &n.ZipOffset, &n.ZipCompSize, &n.ZipCompMethod, &n.PartIndex, &n.PartGroupID, &n.ThumbBlobID, &n.ThumbOffset, &n.ThumbSize, &n.Color, &n.PlaybackPosSec, &n.IsTrashed, &n.TrashedAt, &n.ExtJSON, &n.Rev, &n.UpdatedByDevice, &n.SyncedAt, &n.CreatedAt, &n.UpdatedAt); err != nil {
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
