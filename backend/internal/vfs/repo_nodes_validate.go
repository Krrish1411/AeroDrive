package vfs

import (
	"context"
	"database/sql"
	"fmt"
)

// ValidateLiveFolderTarget verifies targetID exists, is not trashed, and is a folder/zip_folder.
func ValidateLiveFolderTarget(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, targetID string) error {
	var nodeType string
	var isTrashed int
	if err := q.QueryRowContext(ctx, `SELECT node_type, is_trashed FROM nodes WHERE id = ?`, targetID).
		Scan(&nodeType, &isTrashed); err != nil {
		return fmt.Errorf("ERR_INVALID_MOVE: target folder not found")
	}
	if isTrashed != 0 {
		return fmt.Errorf("ERR_INVALID_MOVE: cannot move or copy into a trashed folder")
	}
	if nodeType != "folder" && nodeType != "zip_folder" {
		return fmt.Errorf("ERR_INVALID_MOVE: target must be a folder")
	}
	return nil
}
