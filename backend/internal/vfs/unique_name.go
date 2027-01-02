package vfs

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const MaxFilenameBytes = 220

// truncateUTF8Name trims name to at most maxBytes on valid UTF-8 rune boundaries while preserving file extension.
func truncateUTF8Name(name string, maxBytes int, isFolder bool) string {
	if maxBytes <= 0 {
		maxBytes = MaxFilenameBytes
	}
	if len(name) <= maxBytes {
		return name
	}
	base, ext := name, ""
	if !isFolder {
		if e := filepath.Ext(name); e != "" && e != name && len(e) < maxBytes-4 {
			ext = e
			base = strings.TrimSuffix(name, e)
		}
	}
	budget := maxBytes - len(ext)
	if budget < 1 {
		budget = maxBytes
		ext = ""
	}
	var b strings.Builder
	b.Grow(budget + len(ext))
	for _, r := range base {
		rl := utf8.RuneLen(r)
		if b.Len()+rl > budget {
			break
		}
		b.WriteRune(r)
	}
	res := strings.TrimSpace(b.String())
	if res == "" {
		res = "file"
	}
	return res + ext
}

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

// UniqueChildNameExcludingTx behaves like UniqueChildNameTx while ignoring excludeNodeID.
func UniqueChildNameExcludingTx(ctx context.Context, tx *sql.Tx, parentID, desiredName string, isFolder bool, excludeNodeID string) (string, error) {
	return uniqueChildNameQ(ctx, tx, parentID, desiredName, isFolder, excludeNodeID)
}

// truncateWithSuffix ensures base + suffix + ext never exceeds maxBytes,
// dropping ext when len(ext)+len(suffix) leaves no room for base.
func truncateWithSuffix(base, ext, suffix string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = MaxFilenameBytes
	}
	if len(ext)+len(suffix) >= maxBytes-1 {
		ext = ""
	}
	baseBudget := maxBytes - len(ext) - len(suffix)
	if baseBudget < 1 {
		return truncateUTF8Name(base+suffix, maxBytes, true)
	}
	return truncateUTF8Name(base, baseBudget, true) + suffix + ext
}

func uniqueChildNameQ(ctx context.Context, q queryRower, parentID, desiredName string, isFolder bool, excludeID string) (string, error) {
	trimmed := truncateUTF8Name(strings.TrimSpace(desiredName), MaxFilenameBytes, isFolder)
	if trimmed == "" {
		return "", fmt.Errorf("vfs.uniqueChildName: empty name")
	}
	var (
		rows *sql.Rows
		err  error
	)
	if excludeID != "" {
		rows, err = q.QueryContext(ctx, `SELECT name FROM nodes WHERE parent_id = ? AND is_trashed = 0 AND node_type != 'file_part' AND id != ?`, parentID, excludeID)
	} else {
		rows, err = q.QueryContext(ctx, `SELECT name FROM nodes WHERE parent_id = ? AND is_trashed = 0 AND node_type != 'file_part'`, parentID)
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
		suffix := fmt.Sprintf(" (%d)", n)
		candidate := truncateWithSuffix(base, ext, suffix, MaxFilenameBytes)
		if _, exists := taken[strings.ToLower(candidate)]; !exists {
			return candidate, nil
		}
	}
	return truncateWithSuffix(base, ext, " (10000)", MaxFilenameBytes), nil
}
