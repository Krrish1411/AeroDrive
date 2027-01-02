package vfs

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"sort"
	"strings"
)

func shortFolderHashID(drive, relPath string) string {
	sum := sha256.Sum256([]byte(drive + ":" + relPath))
	return "dir_" + hex.EncodeToString(sum[:6])
}

func reconstructFoldersAndReplayOps(
	ctx context.Context,
	tx *sql.Tx,
	drive, rootID string,
	sortedMsgs []RebuiltMessage,
	ops []RebuiltOp,
	existingNodes map[string]bool,
	referencedParents map[string]bool,
	report *RebuildReport,
	now int64,
) error {
	sortedOps := make([]RebuiltOp, len(ops))
	copy(sortedOps, ops)
	sort.Slice(sortedOps, func(i, j int) bool {
		if sortedOps[i].Timestamp != sortedOps[j].Timestamp {
			return sortedOps[i].Timestamp < sortedOps[j].Timestamp
		}
		return sortedOps[i].MsgID < sortedOps[j].MsgID
	})

	folderNames := make(map[string]string)
	folderParents := make(map[string]string)
	mkdirNodes := make([]RebuiltOp, 0)
	for _, op := range sortedOps {
		if (op.Op == "mkdir" || op.Op == "rename") && op.NodeID != "" && strings.TrimSpace(op.NewName) != "" {
			folderNames[op.NodeID] = strings.TrimSpace(op.NewName)
		}
		if (op.Op == "mkdir" || op.Op == "move") && op.NodeID != "" && strings.TrimSpace(op.NewParentID) != "" {
			folderParents[op.NodeID] = strings.TrimSpace(op.NewParentID)
		}
		if op.Op == "mkdir" && op.NodeID != "" && strings.TrimSpace(op.NewName) != "" {
			mkdirNodes = append(mkdirNodes, op)
		}
	}

	// Seed all mkdir folders FIRST so deep >1024-char trees keep exact UUIDs, parents, and names.
	for _, op := range mkdirNodes {
		parent := folderParents[op.NodeID]
		if parent == "" {
			parent = rootID
		}
		name := folderNames[op.NodeID]
		ts := op.Timestamp
		if ts <= 0 {
			ts = now
		}
		if _, err := tx.ExecContext(ctx, `
INSERT OR IGNORE INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'folder', 'inode/directory', 'other', 0, 0, ?, ?)`,
			op.NodeID, parent, name, ts, ts); err != nil {
			return fmt.Errorf("vfs.applyTelegramRebuild: seed mkdir %s: %w", op.NodeID, err)
		}
		existingNodes[op.NodeID] = true
		referencedParents[parent] = true
		report.RebuiltNodes++
	}

	// Transitively mark every ancestor referenced by folderParents (cycle-guarded).
	queue := make([]string, 0, len(referencedParents))
	for pid := range referencedParents {
		queue = append(queue, pid)
	}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		cur := folderParents[pid]
		for depth := 0; depth < 32 && cur != "" && cur != rootID; depth++ {
			if referencedParents[cur] {
				break
			}
			referencedParents[cur] = true
			queue = append(queue, cur)
			cur = folderParents[cur]
		}
	}

	// Conditional ParentPath fallback ONLY when the folder was not already seeded or linked by mkdir/move ops.
	for _, m := range sortedMsgs {
		if m.ParentID == "" || m.ParentID == rootID || strings.TrimSpace(m.ParentPath) == "" {
			continue
		}
		if existingNodes[m.ParentID] || folderParents[m.ParentID] != "" {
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
		if len(segs) == 1 {
			folderParents[m.ParentID] = rootID
			continue
		}
		curParent, acc := rootID, ""
		for _, seg := range segs[:len(segs)-1] {
			if seg = strings.TrimSpace(seg); seg == "" || seg == "." || seg == ".." {
				continue
			}
			if acc == "" {
				acc = seg
			} else {
				acc += "/" + seg
			}
			sortedIDs := make([]string, 0, len(folderNames))
			for id := range folderNames {
				sortedIDs = append(sortedIDs, id)
			}
			sort.Strings(sortedIDs)
			var synthID string
			for _, id := range sortedIDs {
				if folderNames[id] == seg && (folderParents[id] == curParent || (curParent == rootID && folderParents[id] == "")) {
					synthID = id
					break
				}
			}
			if synthID == "" {
				synthID = shortFolderHashID(drive, acc)
			}
			if _, ok := folderNames[synthID]; !ok {
				folderNames[synthID] = seg
			}
			if folderParents[synthID] == "" {
				folderParents[synthID] = curParent
			}
			referencedParents[synthID] = true
			curParent = synthID
		}
		folderParents[m.ParentID] = curParent
	}

	// Synthesize any remaining missing parent folders using real names before shortID fallback.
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
			return fmt.Errorf("vfs.applyTelegramRebuild: synth folder %s: %w", pid, err)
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
				report.AppliedOpsEvents++
			}
		case "rename":
			if op.NewName != "" {
				res, err := tx.ExecContext(ctx, `UPDATE nodes SET name = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ?`, op.NewName, ts, op.NodeID)
				if err != nil {
					log.Printf("vfs.rebuild: rename op failed for %s: %v", op.NodeID, err)
					return fmt.Errorf("vfs.applyTelegramRebuild: rename op %s: %w", op.NodeID, err)
				}
				if aff, rErr := res.RowsAffected(); rErr == nil && aff > 0 {
					report.AppliedOpsEvents++
				}
			}
		case "move":
			if op.NewParentID != "" {
				res, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, name = COALESCE(NULLIF(?, ''), name), updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ?`, op.NewParentID, op.NewName, ts, op.NodeID)
				if err != nil {
					log.Printf("vfs.rebuild: move op failed for %s: %v", op.NodeID, err)
					return fmt.Errorf("vfs.applyTelegramRebuild: move op %s: %w", op.NodeID, err)
				}
				aff, rErr := res.RowsAffected()
				if rErr == nil && aff > 0 {
					var partGrp sql.NullString
					if qErr := tx.QueryRowContext(ctx, `SELECT part_group_id FROM nodes WHERE id = ? AND node_type != 'file_part'`, op.NodeID).Scan(&partGrp); qErr == nil && partGrp.Valid && partGrp.String != "" {
						if _, pErr := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE part_group_id = ? AND node_type = 'file_part'`, op.NewParentID, ts, partGrp.String); pErr != nil {
							log.Printf("vfs.rebuild: move file_parts failed for %s: %v", partGrp.String, pErr)
							return fmt.Errorf("vfs.applyTelegramRebuild: move file_parts %s: %w", partGrp.String, pErr)
						}
					}
					report.AppliedOpsEvents++
				}
			}
		case "delete":
			deleted, err := deleteNodeCascadeTx(ctx, tx, op.NodeID)
			if err != nil {
				log.Printf("vfs.rebuild: delete op failed for %s: %v", op.NodeID, err)
				return fmt.Errorf("vfs.applyTelegramRebuild: delete op %s: %w", op.NodeID, err)
			}
			if deleted > 0 {
				report.AppliedOpsEvents++
			}
		}
	}
	return nil
}

func deleteNodeCascadeTx(ctx context.Context, tx *sql.Tx, rootNodeID string) (int64, error) {
	if rootNodeID == "" {
		return 0, nil
	}
	queue := []string{rootNodeID}
	seen := map[string]bool{rootNodeID: true}
	toDelete := []string{}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		toDelete = append(toDelete, cur)

		var nodeType string
		var partGrp sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT node_type, part_group_id FROM nodes WHERE id = ?`, cur).Scan(&nodeType, &partGrp); err == nil && nodeType != "file_part" && partGrp.Valid && partGrp.String != "" {
			pRows, pErr := tx.QueryContext(ctx, `SELECT id FROM nodes WHERE part_group_id = ? AND node_type = 'file_part'`, partGrp.String)
			if pErr == nil {
				for pRows.Next() {
					var pid string
					if pRows.Scan(&pid) == nil && !seen[pid] {
						seen[pid] = true
						toDelete = append(toDelete, pid)
					}
				}
				_ = pRows.Close()
			}
		}
		cRows, cErr := tx.QueryContext(ctx, `SELECT id FROM nodes WHERE parent_id = ?`, cur)
		if cErr == nil {
			for cRows.Next() {
				var cid string
				if cRows.Scan(&cid) == nil && !seen[cid] {
					seen[cid] = true
					queue = append(queue, cid)
				}
			}
			_ = cRows.Close()
		}
	}
	var totalDeleted int64
	for _, id := range toDelete {
		res, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id)
		if err != nil {
			return totalDeleted, err
		}
		if aff, rErr := res.RowsAffected(); rErr == nil {
			totalDeleted += aff
		}
	}
	return totalDeleted, nil
}
