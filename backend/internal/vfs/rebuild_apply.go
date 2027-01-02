package vfs

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// RebuiltMessage represents one decoded Telegram document ready for VFS reconstruction.
type RebuiltMessage struct {
	MsgID       int64
	ChannelID   int64
	TopicID     int64
	FileName        string
	MimeType        string
	SizeBytes       int64
	CipherSizeBytes int64
	CreatedAt       int64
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

	prevSynced := int(readMetaInt64(ctx, db, MetaLastSyncedNodeCount))
	if prevSynced >= SuddenDropMinNodes && len(msgs) == 0 {
		return RebuildReport{}, fmt.Errorf("%w: empty rebuild scan against %d synced nodes", ErrVFSSuddenDrop, prevSynced)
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

	partGroups := make(map[string][]RebuiltMessage)
	singleMsgs := make([]RebuiltMessage, 0, len(sortedMsgs))
	for _, m := range sortedMsgs {
		grp := strings.TrimSpace(m.PartGrp)
		if m.PartTot > 1 && grp != "" {
			partGroups[grp] = append(partGroups[grp], m)
			continue
		}
		singleMsgs = append(singleMsgs, m)
	}

	insertBlob := func(m RebuiltMessage, ts int64) (string, error) {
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
			return "", fmt.Errorf("vfs.applyTelegramRebuild: insert blob %s: %w", blobID, err)
		}
		report.RebuiltBlobs++
		return blobID, nil
	}

	for grp, rawParts := range partGroups {
		sort.Slice(rawParts, func(i, j int) bool {
			if rawParts[i].PartIdx != rawParts[j].PartIdx {
				return rawParts[i].PartIdx < rawParts[j].PartIdx
			}
			return rawParts[i].MsgID > rawParts[j].MsgID
		})
		parts := make([]RebuiltMessage, 0, len(rawParts))
		seenIdx := make(map[int]bool, len(rawParts))
		for _, p := range rawParts {
			if seenIdx[p.PartIdx] {
				continue
			}
			seenIdx[p.PartIdx] = true
			parts = append(parts, p)
		}
		if len(parts) == 0 || parts[0].PartTot <= 1 || len(parts) != parts[0].PartTot || !isContiguousParts(parts, parts[0].PartTot) {
			report.IncompleteGroups = append(report.IncompleteGroups, grp)
			continue
		}
		var totalPlain int64
		for _, p := range parts {
			totalPlain += p.SizeBytes
		}
		p0 := parts[0]
		ts0 := p0.CreatedAt
		if ts0 <= 0 {
			ts0 = now
		}
		parentID := strings.TrimSpace(p0.ParentID)
		if parentID == "" {
			parentID = rootID
		}
		primaryID := strings.TrimSpace(p0.NodeID)
		if primaryID == "" {
			primaryID = "tg_" + strconv.FormatInt(p0.MsgID, 10)
		}
		name := strings.TrimSpace(p0.FileName)
		if name == "" {
			name = primaryID
		}
		mime := strings.TrimSpace(p0.MimeType)
		if mime == "" {
			mime = "application/octet-stream"
		}
		cat := inferRebuildCategory(name, mime)
		for idx, p := range parts {
			pts := p.CreatedAt
			if pts <= 0 {
				pts = now
			}
			blobID, bErr := insertBlob(p, pts)
			if bErr != nil {
				return RebuildReport{}, bErr
			}
			if idx == 0 {
				if _, err := tx.ExecContext(ctx, `
INSERT OR REPLACE INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_comp_size, part_index, part_group_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', ?, ?, ?, ?, ?, 0, ?, 0, ?, ?)`,
					primaryID, parentID, name, mime, cat, totalPlain, blobID, p.SizeBytes, grp, ts0, ts0); err != nil {
					return RebuildReport{}, fmt.Errorf("vfs.applyTelegramRebuild: insert primary part %s: %w", primaryID, err)
				}
				existingNodes[primaryID] = true
				referencedParents[parentID] = true
				report.RebuiltNodes++
			} else {
				partNodeID := strings.TrimSpace(p.NodeID)
				if partNodeID == "" || partNodeID == primaryID {
					partNodeID = fmt.Sprintf("%s_part_%d", primaryID, idx)
				}
				if _, err := tx.ExecContext(ctx, `
INSERT OR REPLACE INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, part_index, part_group_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file_part', ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
					partNodeID, parentID, name, mime, cat, p.SizeBytes, blobID, idx, grp, pts, pts); err != nil {
					return RebuildReport{}, fmt.Errorf("vfs.applyTelegramRebuild: insert file_part %s: %w", partNodeID, err)
				}
				existingNodes[partNodeID] = true
			}
		}
	}

	for _, m := range singleMsgs {
		ts := m.CreatedAt
		if ts <= 0 {
			ts = now
		}
		blobID, bErr := insertBlob(m, ts)
		if bErr != nil {
			return RebuildReport{}, bErr
		}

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

	if err := reconstructFoldersAndReplayOps(ctx, tx, drive, rootID, sortedMsgs, ops, existingNodes, referencedParents, &report, now); err != nil {
		return RebuildReport{}, err
	}
	if _, err := repairOrphanAndCycleNodesTx(ctx, tx); err != nil {
		return RebuildReport{}, fmt.Errorf("vfs.applyTelegramRebuild: repair orphans: %w", err)
	}

	var actualNodes int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id NOT IN ('root', 'vault_root')`).Scan(&actualNodes); err != nil {
		return RebuildReport{}, fmt.Errorf("vfs.applyTelegramRebuild: count actual nodes: %w", err)
	}
	report.RebuiltNodes = actualNodes

	if prevSynced >= SuddenDropMinNodes && actualNodes < prevSynced {
		if float64(prevSynced-actualNodes)/float64(prevSynced) > SuddenDropMaxRatio {
			return RebuildReport{}, fmt.Errorf("%w: rebuild dropped nodes from %d to %d", ErrVFSSuddenDrop, prevSynced, actualNodes)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`, MetaLastSyncedNodeCount, strconv.Itoa(actualNodes)); err != nil {
		return RebuildReport{}, fmt.Errorf("vfs.applyTelegramRebuild: record node count: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return RebuildReport{}, fmt.Errorf("vfs.applyTelegramRebuild: commit: %w", err)
	}
	sort.Strings(report.IncompleteGroups)
	return report, nil
}
