package api

import (
	"context"
	"database/sql"
	"strings"

	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func buildUploadDisplayPath(ctx context.Context, db *sql.DB, parentID, name string) string {
	cleanName := strings.TrimSpace(name)
	if db == nil || parentID == "" || parentID == vfs.NormalRootID || parentID == vfs.VaultRootID {
		return "/" + cleanName
	}
	parts := make([]string, 0, 8)
	cur := parentID
	seen := make(map[string]bool, 8)
	for depth := 0; depth < 16 && cur != "" && cur != vfs.NormalRootID && cur != vfs.VaultRootID; depth++ {
		if seen[cur] {
			break
		}
		seen[cur] = true
		var pName string
		var nextParent sql.NullString
		err := db.QueryRowContext(ctx, `SELECT name, parent_id FROM nodes WHERE id = ?`, cur).Scan(&pName, &nextParent)
		if err != nil {
			break
		}
		if trimmed := strings.TrimSpace(pName); trimmed != "" {
			parts = append(parts, trimmed)
		}
		if !nextParent.Valid {
			break
		}
		cur = nextParent.String
	}
	// Reverse folder segments into top-down path order.
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	if len(parts) == 0 {
		return "/" + cleanName
	}
	return "/" + strings.Join(parts, "/") + "/" + cleanName
}

func attachNodeUploadCaption(ctx context.Context, db *sql.DB, drive string, vaultMK []byte, meta tg.CaptionMeta) context.Context {
	if drive == "vault" {
		if len(vaultMK) == 32 {
			if capStr, err := tg.EncodeVaultCaption(meta, vaultMK); err == nil && capStr != "" {
				return tg.WithUploadCaption(ctx, capStr)
			}
		}
		return ctx
	}
	meta.Path = buildUploadDisplayPath(ctx, db, meta.ParentID, meta.Name)
	capStr := tg.EncodeNormalCaption(meta)
	if capStr == "" {
		return ctx
	}
	return tg.WithUploadCaption(ctx, capStr)
}
