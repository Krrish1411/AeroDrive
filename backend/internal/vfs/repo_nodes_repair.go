package vfs

import (
	"context"
	"database/sql"
	"time"
)

func RepairOrphanAndCycleNodes(ctx context.Context, db *sql.DB) (int, error) {
	if db == nil {
		return 0, nil
	}
	rootID := NormalRootID
	var hasVaultRoot int
	if db.QueryRowContext(ctx, `SELECT 1 FROM nodes WHERE id = ? LIMIT 1`, VaultRootID).Scan(&hasVaultRoot) == nil && hasVaultRoot == 1 {
		rootID = VaultRootID
	}

	rows, err := db.QueryContext(ctx, `SELECT id, parent_id FROM nodes`)
	if err != nil {
		return 0, err
	}
	parentOf := make(map[string]string)
	for rows.Next() {
		var id string
		var pid sql.NullString
		if rows.Scan(&id, &pid) == nil {
			parentOf[id] = pid.String
		}
	}
	_ = rows.Close()

	repaired := 0
	now := time.Now().Unix()
	for id, pid := range parentOf {
		if id == NormalRootID || id == VaultRootID {
			continue
		}
		broken := pid == "" || pid == id
		if !broken {
			if _, ok := parentOf[pid]; !ok {
				broken = true
			}
		}
		if !broken {
			// Cycle detection walk
			seen := map[string]bool{id: true}
			cur := pid
			for cur != "" && cur != NormalRootID && cur != VaultRootID {
				if seen[cur] {
					broken = true
					break
				}
				seen[cur] = true
				next, ok := parentOf[cur]
				if !ok {
					broken = true
					break
				}
				cur = next
			}
		}
		if broken {
			if _, err := db.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, updated_at = ? WHERE id = ?`, rootID, now, id); err == nil {
				parentOf[id] = rootID
				repaired++
			}
		}
	}
	return repaired, nil
}
