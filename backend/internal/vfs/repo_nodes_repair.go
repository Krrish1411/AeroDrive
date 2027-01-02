package vfs

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

func RepairOrphanAndCycleNodes(ctx context.Context, db *sql.DB) (int, error) {
	if db == nil {
		return 0, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("vfs.repairOrphans: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rootID := resolveDriveRootID(ctx, tx)

	rows, err := tx.QueryContext(ctx, `SELECT id, parent_id, part_group_id, node_type FROM nodes`)
	if err != nil {
		return 0, fmt.Errorf("vfs.repairOrphans: query: %w", err)
	}
	type repairMeta struct {
		parentID  string
		partGroup string
		nodeType  string
	}
	metaOf := make(map[string]repairMeta)
	for rows.Next() {
		var id, nodeType string
		var pid, grp sql.NullString
		if err := rows.Scan(&id, &pid, &grp, &nodeType); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("vfs.repairOrphans: scan: %w", err)
		}
		metaOf[id] = repairMeta{parentID: pid.String, partGroup: grp.String, nodeType: nodeType}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("vfs.repairOrphans: rows: %w", err)
	}
	_ = rows.Close()

	repaired := 0
	now := time.Now().Unix()
	for id, meta := range metaOf {
		if id == NormalRootID || id == VaultRootID {
			continue
		}
		pid := meta.parentID
		broken := pid == "" || pid == id
		if !broken {
			if _, ok := metaOf[pid]; !ok {
				broken = true
			}
		}
		if !broken {
			seen := map[string]bool{id: true}
			cur := pid
			for cur != "" && cur != NormalRootID && cur != VaultRootID {
				if seen[cur] {
					broken = true
					break
				}
				seen[cur] = true
				next, ok := metaOf[cur]
				if !ok {
					broken = true
					break
				}
				cur = next.parentID
			}
		}
		if broken {
			if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ?`, rootID, now, id); err != nil {
				return 0, fmt.Errorf("vfs.repairOrphans: reparent %s: %w", id, err)
			}
			meta.parentID = rootID
			metaOf[id] = meta
			if meta.partGroup != "" && meta.nodeType != "file_part" {
				if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE part_group_id = ? AND node_type = 'file_part'`, rootID, now, meta.partGroup); err != nil {
					return 0, fmt.Errorf("vfs.repairOrphans: reparent file_part siblings %s: %w", meta.partGroup, err)
				}
			}
			repaired++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("vfs.repairOrphans: commit: %w", err)
	}
	return repaired, nil
}
