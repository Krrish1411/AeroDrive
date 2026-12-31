package vfs

import (
	"context"
	"database/sql"
	"fmt"
)

// ListNodeParts returns all ordered logical parts belonging to partGroupID (part_index ASC).
func ListNodeParts(ctx context.Context, db *sql.DB, partGroupID string) ([]Node, error) {
	if db == nil || partGroupID == "" {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, "SELECT "+nodeSelectCols+" FROM nodes WHERE part_group_id = ? ORDER BY part_index ASC", partGroupID)
	if err != nil {
		return nil, fmt.Errorf("vfs.listNodeParts: query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var parts []Node
	for rows.Next() {
		n, sErr := scanNode(rows)
		if sErr != nil {
			return nil, fmt.Errorf("vfs.listNodeParts: scan: %w", sErr)
		}
		parts = append(parts, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("vfs.listNodeParts: rows: %w", err)
	}
	return parts, nil
}
