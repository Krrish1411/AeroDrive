package vfs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

const (
	NormalRootID         = "root"
	NormalRootName       = "Normal Drive"
	VaultRootID          = "vault_root"
	VaultRootName        = "Encrypted Vault"
	CurrentSchemaVersion = 2
	MinReaderVersion     = 2
)

var (
	ErrVaultLocked      = errors.New("ERR_VAULT_LOCKED")
	ErrVaultCorrupted   = errors.New("ERR_VAULT_CORRUPTED")
	ErrSnapshotTooLarge = errors.New("ERR_SNAPSHOT_TOO_LARGE")
	ErrNodeNotFound     = errors.New("ERR_NODE_NOT_FOUND")
	ErrVFSVersionTooNew = errors.New("ERR_VFS_VERSION_TOO_NEW")
)

const schemaDDL = `
CREATE TABLE IF NOT EXISTS meta (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS blobs (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    channel_id INTEGER NOT NULL,
    topic_id INTEGER NOT NULL,
    message_id INTEGER NOT NULL,
    size_bytes INTEGER NOT NULL,
    blake3_hash TEXT,
    ref_count INTEGER NOT NULL DEFAULT 1,
    dead_bytes INTEGER NOT NULL DEFAULT 0,
    is_encrypted INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_blobs_dedup
    ON blobs(blake3_hash) WHERE kind = 'individual' AND blake3_hash IS NOT NULL;

CREATE TABLE IF NOT EXISTS nodes (
    id TEXT PRIMARY KEY,
    parent_id TEXT,
    name TEXT NOT NULL,
    node_type TEXT NOT NULL,
    mime_type TEXT NOT NULL DEFAULT 'application/octet-stream',
    category TEXT NOT NULL DEFAULT 'other',
    size_bytes INTEGER NOT NULL DEFAULT 0,
    blob_id TEXT REFERENCES blobs(id),
    zip_offset INTEGER NOT NULL DEFAULT 0,
    zip_comp_size INTEGER NOT NULL DEFAULT 0,
    zip_comp_method INTEGER NOT NULL DEFAULT 0,
    part_index INTEGER NOT NULL DEFAULT 0,
    part_group_id TEXT,
    thumb_blob_id TEXT REFERENCES blobs(id),
    thumb_offset INTEGER NOT NULL DEFAULT 0,
    thumb_size INTEGER NOT NULL DEFAULT 0,
    color TEXT NOT NULL DEFAULT '',
    playback_pos_sec INTEGER NOT NULL DEFAULT 0,
    ext_json TEXT NOT NULL DEFAULT '{}',
    rev INTEGER NOT NULL DEFAULT 1,
    updated_by_device TEXT NOT NULL DEFAULT '',
    is_trashed INTEGER NOT NULL DEFAULT 0,
    trashed_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_nodes_parent_active ON nodes(parent_id, is_trashed, name);
CREATE INDEX IF NOT EXISTS idx_nodes_category ON nodes(category, is_trashed, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_nodes_trashed ON nodes(is_trashed, trashed_at);
CREATE INDEX IF NOT EXISTS idx_nodes_part_group ON nodes(part_group_id, part_index);

CREATE TABLE IF NOT EXISTS node_props (
    node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    namespace TEXT NOT NULL,
    key TEXT NOT NULL,
    value_json TEXT NOT NULL DEFAULT '{}',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (node_id, namespace, key)
);
CREATE INDEX IF NOT EXISTS idx_node_props_ns_key ON node_props(namespace, key);

CREATE TABLE IF NOT EXISTS transfer_jobs (
    id TEXT PRIMARY KEY,
    direction TEXT NOT NULL CHECK(direction IN ('upload','download','repack')),
    drive TEXT NOT NULL CHECK(drive IN ('normal','vault')),
    node_id TEXT,
    display_name TEXT NOT NULL,
    dest_path TEXT,
    total_bytes INTEGER NOT NULL,
    done_bytes INTEGER NOT NULL DEFAULT 0,
    flushed_bytes INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL CHECK(status IN ('queued','running','paused','completed','failed','cancelled')),
    error_msg TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS sync_deltas (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    op TEXT NOT NULL,
    table_name TEXT NOT NULL,
    row_id TEXT NOT NULL,
    payload_json TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    uploaded INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS sync_folders (
    id TEXT PRIMARY KEY,
    local_path TEXT NOT NULL UNIQUE,
    remote_folder_id TEXT NOT NULL,
    drive TEXT NOT NULL CHECK(drive IN ('normal','vault')),
    enabled INTEGER NOT NULL DEFAULT 1,
    last_scan_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS pending_tg_deletes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    channel_id INTEGER NOT NULL,
    message_id INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    UNIQUE(channel_id, message_id)
);
`

// ApplySchema runs version-guarded, idempotent DDL migrations on db.
func ApplySchema(ctx context.Context, db *sql.DB) error {
	return applySchemaVersioned(ctx, db)
}

// SeedRootNode inserts the top-level drive folder node if absent.
func SeedRootNode(ctx context.Context, db *sql.DB, rootID, rootName string) error {
	now := time.Now().Unix()
	const q = `
INSERT OR IGNORE INTO nodes (
    id, parent_id, name, node_type, mime_type, category, size_bytes,
    is_trashed, created_at, updated_at
) VALUES (?, NULL, ?, 'folder', 'inode/directory', 'other', 0, 0, ?, ?)`
	if _, err := db.ExecContext(ctx, q, rootID, rootName, now, now); err != nil {
		return fmt.Errorf("vfs.seedRootNode: %w", err)
	}
	return nil
}
