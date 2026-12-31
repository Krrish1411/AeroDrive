package vfs

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

func shortFolderHashID(drive, relPath string) string {
	sum := sha256.Sum256([]byte(drive + ":" + relPath))
	return "dir_" + hex.EncodeToString(sum[:6])
}

// RebuiltMessage represents one decoded Telegram document ready for VFS reconstruction.
type RebuiltMessage struct {
	MsgID       int64
	ChannelID   int64
	TopicID     int64
	FileName    string
	MimeType    string
	SizeBytes   int64
	CreatedAt   int64
	BlobKind    string // "individual", "zip_volume", "vault_volume"
	IsEncrypted bool
	NodeID      string
	ParentID    string
	ParentPath  string
	NodeType    string // "file", "zip_folder"
	PartIdx     int
	PartTot     int
	PartGrp     string
	ZipManifest *ZipManifest
}

// RebuiltOp represents one decoded append-only OpsEvent from #Normal-VFS-Backups or #Vault-VFS-Backups.
type RebuiltOp struct {
	Op          string // "rename", "move", "delete"
	NodeID      string
	NewName     string
	NewParentID string
	Timestamp   int64
}

// RebuildReport summarizes a Zero-VFS Telegram rebuild run.
type RebuildReport struct {
	Drive            string `json:"drive"`
	ScannedMessages  int    `json:"scanned_messages"`
	RebuiltBlobs     int    `json:"rebuilt_blobs"`
	RebuiltNodes     int    `json:"rebuilt_nodes"`
	AppliedOpsEvents int    `json:"applied_ops_events"`
	SkippedUntagged  int    `json:"skipped_untagged"`
}

// ApplyTelegramRebuild atomically clears and reconstructs a Drive's VFS tables from decoded Telegram messages and ops events.
func ApplyTelegramRebuild(ctx context.Context, db *sql.DB, drive string, msgs []RebuiltMessage, ops []RebuiltOp) (RebuildReport, error) {
	if db == nil {
		return RebuildReport{}, fmt.Errorf("vfs.applyTelegramRebuild: nil db")
	}
	rootID, rootName := NormalRootID, NormalRootName
	if drive == "vault" {
		rootID, rootName = VaultRootID, VaultRootName
	} else {
		drive = "normal"
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return RebuildReport{}, fmt.Errorf("vfs.applyTelegramRebuild: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, stmt := range []string{`DELETE FROM node_props`, `DELETE FROM nodes`, `DELETE FROM blobs`, `DELETE FROM sync_deltas`} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return RebuildReport{}, fmt.Errorf("vfs.applyTelegramRebuild: %s: %w", stmt, err)
		}
	}

	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
VALUES (?, NULL, ?, 'folder', 'inode/directory', 'other', 0, 0, ?, ?)`,
		rootID, rootName, now, now); err != nil {
		return RebuildReport{}, fmt.Errorf("vfs.applyTelegramRebuild: seed root: %w", err)
	}

	report := RebuildReport{Drive: drive}
	existingNodes := map[string]bool{rootID: true}
	referencedParents := make(map[string]bool)

	sortedMsgs := make([]RebuiltMessage, len(msgs))
	copy(sortedMsgs, msgs)
	sort.Slice(sortedMsgs, func(i, j int) bool { return sortedMsgs[i].MsgID < sortedMsgs[j].MsgID })

	for _, m := range sortedMsgs {
		ts := m.CreatedAt
		if ts <= 0 {
			ts = now
		}
		blobID := fmt.Sprintf("%d:%d", m.ChannelID, m.MsgID)
		kind := m.BlobKind
		if kind == "" {
			if drive == "vault" {
				kind = "vault_volume"
			} else {
				kind = "individual"
			}
		}
		encFlag := 0
		if m.IsEncrypted || drive == "vault" {
			encFlag = 1
		}
		if _, err := tx.ExecContext(ctx, `
INSERT OR REPLACE INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, NULL, 1, 0, ?, ?)`,
			blobID, kind, m.ChannelID, m.TopicID, m.MsgID, m.SizeBytes, encFlag, ts); err != nil {
			return RebuildReport{}, fmt.Errorf("vfs.applyTelegramRebuild: insert blob %s: %w", blobID, err)
		}
		report.RebuiltBlobs++

		parentID := strings.TrimSpace(m.ParentID)
		if parentID == "" {
			parentID = rootID
		}
		nodeID := strings.TrimSpace(m.NodeID)
		if nodeID == "" {
			nodeID = "tg_" + strconv.FormatInt(m.MsgID, 10)
		}
		nodeType := strings.TrimSpace(m.NodeType)
		if nodeType == "" {
			nodeType = "file"
		}
		name := strings.TrimSpace(m.FileName)
		if name == "" {
			name = nodeID
		}
		mime := strings.TrimSpace(m.MimeType)
		if mime == "" {
			mime = "application/octet-stream"
		}
		cat := inferRebuildCategory(name, mime)
		if nodeType == "zip_folder" {
			cat = "other"
		}
		if _, err := tx.ExecContext(ctx, `
INSERT OR REPLACE INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, part_index, part_group_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), 0, ?, ?)`,
			nodeID, parentID, name, nodeType, mime, cat, m.SizeBytes, blobID, m.PartIdx, m.PartGrp, ts, ts); err != nil {
			return RebuildReport{}, fmt.Errorf("vfs.applyTelegramRebuild: insert node %s: %w", nodeID, err)
		}
		existingNodes[nodeID] = true
		referencedParents[parentID] = true
		report.RebuiltNodes++

		if m.ZipManifest != nil {
			added, err := applyZipManifestEntries(ctx, tx, nodeID, blobID, *m.ZipManifest, existingNodes, ts)
			if err != nil {
				return RebuildReport{}, err
			}
			report.RebuiltNodes += added
		}
	}

	// Replay ops events chronologically (first collect folder names/parents from mkdir/rename/move).
	sortedOps := make([]RebuiltOp, len(ops))
	copy(sortedOps, ops)
	sort.Slice(sortedOps, func(i, j int) bool { return sortedOps[i].Timestamp < sortedOps[j].Timestamp })
	folderNames := make(map[string]string)
	folderParents := make(map[string]string)
	for _, op := range sortedOps {
		if (op.Op == "mkdir" || op.Op == "rename") && op.NodeID != "" && strings.TrimSpace(op.NewName) != "" {
			folderNames[op.NodeID] = strings.TrimSpace(op.NewName)
		}
		if (op.Op == "mkdir" || op.Op == "move") && op.NodeID != "" && strings.TrimSpace(op.NewParentID) != "" {
			folderParents[op.NodeID] = strings.TrimSpace(op.NewParentID)
		}
	}
	for _, m := range sortedMsgs {
		if m.ParentID == "" || m.ParentID == rootID || strings.TrimSpace(m.ParentPath) == "" {
			continue
		}
		clean := strings.Trim(strings.ReplaceAll(m.ParentPath, "\\", "/"), "/")
		if clean == "" {
			continue
		}
		segs := strings.Split(clean, "/")
		if _, exists := folderNames[m.ParentID]; !exists {
			if leaf := strings.TrimSpace(segs[len(segs)-1]); leaf != "" && leaf != "." {
				folderNames[m.ParentID] = leaf
			}
		}
		if len(segs) == 1 && folderParents[m.ParentID] == "" {
			folderParents[m.ParentID] = rootID
			continue
		}
		if len(segs) > 1 && folderParents[m.ParentID] == "" {
			curParent, acc := rootID, ""
			for _, seg := range segs[:len(segs)-1] {
				if seg = strings.TrimSpace(seg); seg == "" || seg == "." || seg == ".." {
					continue
				}
				if acc == "" { acc = seg } else { acc += "/" + seg }
				sortedIDs := make([]string, 0, len(folderNames))
				for id := range folderNames { sortedIDs = append(sortedIDs, id) }
				sort.Strings(sortedIDs)
				var synthID string
				for _, id := range sortedIDs {
					if folderNames[id] == seg && (folderParents[id] == curParent || (curParent == rootID && folderParents[id] == "")) {
						synthID = id; break
					}
				}
				if synthID == "" { synthID = shortFolderHashID(drive, acc) }
				if _, ok := folderNames[synthID]; !ok { folderNames[synthID] = seg }
				if folderParents[synthID] == "" { folderParents[synthID] = curParent }
				referencedParents[synthID] = true
				curParent = synthID
			}
			folderParents[m.ParentID] = curParent
		}
	}

	// Synthesize missing parent folders using real names from mkdir/rename/ParentPath before shortID fallback.
	for pid := range referencedParents {
		if existingNodes[pid] || pid == "" {
			continue
		}
		fName := folderNames[pid]
		if fName == "" {
			shortID := pid
			if len(shortID) > 8 {
				shortID = shortID[:8]
			}
			fName = "Folder_" + shortID
		}
		fParent := folderParents[pid]
		if fParent == "" || fParent == pid {
			fParent = rootID
		}
		if _, err := tx.ExecContext(ctx, `
INSERT OR IGNORE INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'folder', 'inode/directory', 'other', 0, 0, ?, ?)`,
			pid, fParent, fName, now, now); err != nil {
			return RebuildReport{}, fmt.Errorf("vfs.applyTelegramRebuild: synth folder %s: %w", pid, err)
		}
		existingNodes[pid] = true
		report.RebuiltNodes++
	}

	for _, op := range sortedOps {
		ts := op.Timestamp
		if ts <= 0 {
			ts = now
		}
		switch op.Op {
		case "mkdir":
			if op.NodeID != "" && strings.TrimSpace(op.NewName) != "" {
				parent := strings.TrimSpace(op.NewParentID)
				if parent == "" {
					parent = rootID
				}
				if _, err := tx.ExecContext(ctx, `
INSERT OR IGNORE INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'folder', 'inode/directory', 'other', 0, 0, ?, ?)`,
					op.NodeID, parent, strings.TrimSpace(op.NewName), ts, ts); err == nil {
					report.AppliedOpsEvents++
				}
			}
		case "rename":
			if op.NewName != "" {
				if _, err := tx.ExecContext(ctx, `UPDATE nodes SET name = ?, updated_at = ? WHERE id = ?`, op.NewName, ts, op.NodeID); err == nil {
					report.AppliedOpsEvents++
				}
			}
		case "move":
			if op.NewParentID != "" {
				if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, name = COALESCE(NULLIF(?, ''), name), updated_at = ? WHERE id = ?`, op.NewParentID, op.NewName, ts, op.NodeID); err == nil {
					report.AppliedOpsEvents++
				}
			}
		case "delete":
			if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, op.NodeID); err == nil {
				report.AppliedOpsEvents++
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return RebuildReport{}, fmt.Errorf("vfs.applyTelegramRebuild: commit: %w", err)
	}
	_, _ = RepairOrphanAndCycleNodes(ctx, db)
	_ = AllowExplicitBulkDrop(ctx, db, 2*time.Minute)
	_ = RecordLastSyncedNodeCount(ctx, db, report.RebuiltNodes)
	return report, nil
}
