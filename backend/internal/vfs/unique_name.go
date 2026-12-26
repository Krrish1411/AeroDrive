package vfs

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
)

type queryRower interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// UniqueChildName returns a case-insensitively unique sibling name under parentID
// following Google Drive conventions ("photo.jpg" -> "photo (2).jpg", "Docs" -> "Docs (2)").
func UniqueChildName(ctx context.Context, db *sql.DB, parentID, desiredName string, isFolder bool) (string, error) {
	return uniqueChildNameQ(ctx, db, parentID, desiredName, isFolder, "")
}

// UniqueChildNameExcluding behaves like UniqueChildName while ignoring excludeNodeID
// (used when renaming or moving an existing node inside its own parent).
func UniqueChildNameExcluding(ctx context.Context, db *sql.DB, parentID, desiredName string, isFolder bool, excludeNodeID string) (string, error) {
	return uniqueChildNameQ(ctx, db, parentID, desiredName, isFolder, excludeNodeID)
}

// UniqueChildNameTx is the transaction-scoped variant of UniqueChildName.
func UniqueChildNameTx(ctx context.Context, tx *sql.Tx, parentID, desiredName string, isFolder bool) (string, error) {
	return uniqueChildNameQ(ctx, tx, parentID, desiredName, isFolder, "")
}

func uniqueChildNameQ(ctx context.Context, q queryRower, parentID, desiredName string, isFolder bool, excludeID string) (string, error) {
	trimmed := strings.TrimSpace(desiredName)
	if trimmed == "" {
		return "", fmt.Errorf("vfs.uniqueChildName: empty name")
	}
	var (
		rows *sql.Rows
		err  error
	)
	if excludeID != "" {
		rows, err = q.QueryContext(ctx, `SELECT name FROM nodes WHERE parent_id = ? AND is_trashed = 0 AND id != ?`, parentID, excludeID)
	} else {
		rows, err = q.QueryContext(ctx, `SELECT name FROM nodes WHERE parent_id = ? AND is_trashed = 0`, parentID)
	}
	if err != nil {
		return "", fmt.Errorf("vfs.uniqueChildName: query siblings: %w", err)
	}
	defer func() { _ = rows.Close() }()

	taken := make(map[string]struct{})
	for rows.Next() {
		var existing string
		if err := rows.Scan(&existing); err != nil {
			return "", fmt.Errorf("vfs.uniqueChildName: scan: %w", err)
		}
		taken[strings.ToLower(existing)] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("vfs.uniqueChildName: rows: %w", err)
	}

	if _, exists := taken[strings.ToLower(trimmed)]; !exists {
		return trimmed, nil
	}

	base, ext := trimmed, ""
	if !isFolder {
		if e := filepath.Ext(trimmed); e != "" && e != trimmed {
			ext = e
			base = strings.TrimSuffix(trimmed, e)
		}
	}
	for n := 2; n < 10000; n++ {
		candidate := fmt.Sprintf("%s (%d)%s", base, n, ext)
		if _, exists := taken[strings.ToLower(candidate)]; !exists {
			return candidate, nil
		}
	}
	return fmt.Sprintf("%s (%d)%s", base, 10000, ext), nil
}
