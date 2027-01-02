package vfs

import (
	"context"
	"database/sql"
	"fmt"
)

// RebuiltMessage represents one decoded Telegram document ready for VFS reconstruction.
type RebuiltMessage struct {
	MsgID           int64
	ChannelID       int64
	TopicID         int64
	FileName        string
	MimeType        string
	SizeBytes       int64
	CipherSizeBytes int64
	CreatedAt       int64
	BlobKind        string // "individual", "zip_volume", "vault_volume"
	IsEncrypted     bool
	NodeID          string
	ParentID        string
	ParentPath      string
	NodeType        string // "file", "zip_folder"
	PartIdx         int
	PartTot         int
	PartGrp         string
	ZipManifest     *ZipManifest
}

// RebuiltOp represents one decoded append-only OpsEvent from #Normal-VFS-Backups or #Vault-VFS-Backups.
type RebuiltOp struct {
	Op          string // "rename", "move", "delete"
	NodeID      string
	NewName     string
	NewParentID string
	Timestamp   int64
	MsgID       int64
}

// RebuildReport summarizes a Zero-VFS Telegram rebuild run.
type RebuildReport struct {
	Drive            string   `json:"drive"`
	ScannedMessages  int      `json:"scanned_messages"`
	RebuiltBlobs     int      `json:"rebuilt_blobs"`
	RebuiltNodes     int      `json:"rebuilt_nodes"`
	AppliedOpsEvents int      `json:"applied_ops_events"`
	SkippedUntagged  int      `json:"skipped_untagged"`
	IncompleteGroups []string `json:"incomplete_groups,omitempty"`
}

func reconcileRebuiltBlobsTx(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `
UPDATE blobs
SET ref_count = (SELECT COUNT(*) FROM nodes WHERE nodes.blob_id = blobs.id)
WHERE kind NOT IN ('thumb_pack', 'vault_thumb_pack')`); err != nil {
		return fmt.Errorf("vfs.applyTelegramRebuild: recompute blob ref_count: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM blobs
WHERE kind NOT IN ('thumb_pack', 'vault_thumb_pack')
  AND ref_count = 0`); err != nil {
		return fmt.Errorf("vfs.applyTelegramRebuild: prune orphan blobs: %w", err)
	}
	return nil
}
