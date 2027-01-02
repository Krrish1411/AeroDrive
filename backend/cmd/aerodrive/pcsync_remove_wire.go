package main

import (
	"context"
	"log"
	"path/filepath"
	"strings"

	"github.com/krrish1411/aerodrive/backend/internal/api"
	"github.com/krrish1411/aerodrive/backend/internal/pcsync"
	"github.com/krrish1411/aerodrive/backend/internal/syncer"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func makePCSyncRemoveHandler(
	parentCtx context.Context,
	normalDB *vfs.NormalDB,
	localDB *vfs.LocalDB,
	cloudSync *syncer.CloudSync,
	getSrv func() *api.Server,
) func(folder pcsync.SyncFolder, removedPath string) {
	db := normalDB.DB()
	return func(folder pcsync.SyncFolder, removedPath string) {
		if parentCtx.Err() != nil {
			return
		}
		if folder.Drive == "vault" {
			return
		}
		if srv := getSrv(); srv != nil && srv.IsOffline() {
			return
		}
		rel, err := filepath.Rel(folder.LocalPath, removedPath)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return
		}
		parentID := folder.RemoteFolderID
		if parentID == "" {
			parentID = vfs.NormalRootID
		}
		var targetID string
		for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
			if seg == "" || seg == "." || seg == ".." {
				return
			}
			var id string
			if qErr := db.QueryRowContext(parentCtx, `
SELECT id FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 LIMIT 1`,
				parentID, seg).Scan(&id); qErr != nil || id == "" {
				return
			}
			targetID = id
			parentID = id
		}
		if targetID == "" || parentCtx.Err() != nil {
			return
		}
		if _, err := vfs.MoveToTrash(parentCtx, db, []string{targetID}); err != nil {
			log.Printf("pcsync: failed to move deleted item to trash (%s): %v", rel, err)
			return
		}
		if localDB != nil && localDB.DB() != nil {
			slashRel := filepath.ToSlash(rel)
			escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(slashRel)
			_, _ = localDB.DB().ExecContext(parentCtx, `DELETE FROM sync_folder_files WHERE folder_id = ? AND (rel_path = ? OR rel_path LIKE ? ESCAPE '\')`, folder.ID, slashRel, escaped+"/%")
		}
		if cloudSync != nil {
			cloudSync.MarkDirty("normal")
		}
		if srv := getSrv(); srv != nil {
			srv.Hub().Broadcast("drive.refresh", map[string]any{"drive": "normal"})
		}
		log.Printf("pcsync: moved locally deleted item to trash: %s", filepath.ToSlash(rel))
	}
}
