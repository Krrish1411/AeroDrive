package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"mime"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zeebo/blake3"

	"github.com/krrish1411/aerodrive/backend/internal/api"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/pcsync"
	"github.com/krrish1411/aerodrive/backend/internal/syncer"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func inferPCSyncCategory(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".avif":
		return "photo"
	case ".mp4", ".mkv", ".mov", ".webm", ".avi":
		return "video"
	case ".mp3", ".flac", ".wav", ".m4a", ".ogg", ".opus":
		return "audio"
	case ".zip", ".tar", ".gz", ".7z", ".rar", ".zst":
		return "archive"
	case ".pdf", ".doc", ".docx", ".txt", ".md", ".csv", ".xlsx", ".json":
		return "doc"
	default:
		return "other"
	}
}

func newPCSyncUploader(
	normalDB *vfs.NormalDB,
	localDB *vfs.LocalDB,
	blobStore *tg.GotdBlobStore,
	cloudSync *syncer.CloudSync,
	getSrv func() *api.Server,
) *pcsync.SyncUploader {
	db := normalDB.DB()
	notify := func(ev string, payload any) {
		if srv := getSrv(); srv != nil {
			srv.Hub().Broadcast(ev, payload)
		}
	}
	uploadFn := func(ctx context.Context, folder pcsync.SyncFolder, filePath, relPath string, size int64) (string, bool, error) {
		if srv := getSrv(); srv != nil && srv.IsOffline() {
			return "", false, fmt.Errorf("offline read-only mode")
		}
		if folder.Drive == "vault" {
			return "", false, fmt.Errorf("vault auto-sync requires manual unlock")
		}
		parentID := folder.RemoteFolderID
		if parentID == "" {
			parentID = vfs.NormalRootID
		}
		relDir := filepath.Dir(filepath.ToSlash(relPath))
		if relDir != "." && relDir != "" && relDir != "/" {
			for _, seg := range strings.Split(strings.TrimPrefix(relDir, "/"), "/") {
				if seg == "" || seg == "." || seg == ".." {
					continue
				}
				var existingSub string
				qErr := db.QueryRowContext(ctx, `
SELECT id FROM nodes WHERE parent_id = ? AND name = ? AND node_type = 'folder' AND is_trashed = 0 LIMIT 1`,
					parentID, seg).Scan(&existingSub)
				if qErr == nil && existingSub != "" {
					parentID = existingSub
				} else if created, cErr := vfs.CreateFolder(ctx, db, uuid.NewString(), parentID, seg); cErr == nil {
					parentID = created.ID
				}
			}
		}
		fileName := filepath.Base(relPath)
		var existingNodeID, existingBlobID string
		_ = db.QueryRowContext(ctx, `
SELECT id, COALESCE(blob_id, '') FROM nodes WHERE parent_id = ? AND name = ? AND node_type = 'file' AND is_trashed = 0 LIMIT 1`,
			parentID, fileName).Scan(&existingNodeID, &existingBlobID)
		mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(fileName)))
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		cat := inferPCSyncCategory(fileName)

		hf, err := openNoFollow(filePath)
		if err != nil {
			return "", false, err
		}
		h := blake3.New()
		_, cpErr := io.Copy(h, hf)
		_ = hf.Close()
		if cpErr != nil {
			return "", false, cpErr
		}
		hashHex := hex.EncodeToString(h.Sum(nil))
		if nodeID, hit, dErr := engine.CheckAndLinkIndividualDedup(ctx, db, parentID, fileName, mimeType, cat, hashHex); dErr == nil && hit {
			if cloudSync != nil {
				cloudSync.MarkDirty("normal")
			}
			notify("transfer.progress", map[string]any{
				"job_id": "pcsync-" + nodeID, "name": fileName, "drive": "normal",
				"direction": "upload", "bytes_done": size, "bytes_total": size,
				"parts_done": 1, "parts_total": 1, "phase": "deduped", "status": "deduped",
			})
			return nodeID, true, nil
		}

		jobID := "pcsync-" + uuid.NewString()
		partsTotal := max(1, int((size+pcSyncPartSize-1)/pcSyncPartSize))
		notify("transfer.progress", map[string]any{"job_id": jobID, "name": fileName, "drive": "normal", "direction": "upload", "bytes_done": 0, "bytes_total": size, "parts_done": 0, "parts_total": partsTotal, "phase": "uploading", "status": "running"})
		f, err := openNoFollow(filePath)
		if err != nil {
			return "", false, err
		}
		defer func() { _ = f.Close() }()

		onProgress := func(done int64) {
			notify("transfer.progress", map[string]any{"job_id": jobID, "name": fileName, "drive": "normal", "direction": "upload", "bytes_done": done, "bytes_total": size, "parts_done": 0, "parts_total": partsTotal, "phase": "uploading", "status": "running"})
		}
		if size > pcSyncPartSize {
			nodeID, mpErr := uploadAndCommitPCSyncMultipart(ctx, db, localDB.DB(), blobStore, f, parentID, fileName, mimeType, cat, existingNodeID, existingBlobID, size, onProgress)
			if mpErr != nil { notify("transfer.progress", map[string]any{"job_id": jobID, "name": fileName, "drive": "normal", "direction": "upload", "bytes_done": 0, "bytes_total": size, "phase": "failed", "status": "failed", "error": mpErr.Error()}); return "", false, mpErr }
			if cloudSync != nil { cloudSync.MarkDirty("normal") }
			notify("transfer.progress", map[string]any{"job_id": jobID, "name": fileName, "drive": "normal", "direction": "upload", "bytes_done": size, "bytes_total": size, "parts_done": partsTotal, "parts_total": partsTotal, "phase": "completed", "status": "completed"})
			notify("drive.refresh", map[string]any{"drive": "normal", "parent_id": parentID})
			return nodeID, false, nil
		}
		blobID, chatID, topicID, msgID, upErr := uploadPCSyncFileWithProgress(ctx, blobStore, f, fileName, mimeType, size, onProgress)
		if upErr != nil {
			notify("transfer.progress", map[string]any{
				"job_id": jobID, "name": fileName, "drive": "normal",
				"direction": "upload", "bytes_done": 0, "bytes_total": size,
				"phase": "failed", "status": "failed", "error": upErr.Error(),
			})
			return "", false, upErr
		}

		committedTx := false
		defer func() {
			if !committedTx && chatID != 0 && msgID > 0 { rollbackTelegramUpload(blobStore, localDB.DB(), chatID, msgID) }
		}()
		now := time.Now().Unix()
		nodeID := uuid.NewString()
		if existingNodeID != "" { nodeID = existingNodeID }
		tx, txErr := db.BeginTx(ctx, nil)
		if txErr != nil { return "", false, txErr }
		defer func() { _ = tx.Rollback() }()
		if _, bErr := tx.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at) VALUES (?, 'individual', ?, ?, ?, ?, ?, 1, 0, 0, ?)`, blobID, chatID, topicID, msgID, size, hashHex, now); bErr != nil { return "", false, bErr }
		if existingNodeID != "" {
			if _, nErr := tx.ExecContext(ctx, `UPDATE nodes SET blob_id = ?, size_bytes = ?, mime_type = ?, category = ?, updated_at = ? WHERE id = ?`, blobID, size, mimeType, cat, now, existingNodeID); nErr != nil { return "", false, nErr }
			if existingBlobID != "" && existingBlobID != blobID {
				_, _ = tx.ExecContext(ctx, `UPDATE blobs SET ref_count = (SELECT COUNT(*) FROM nodes WHERE blob_id = ?) WHERE id = ?`, existingBlobID, existingBlobID)
			}
		} else {
			if _, nErr := tx.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES (?, ?, ?, 'file', ?, ?, ?, ?, 0, ?, ?)`, nodeID, parentID, fileName, mimeType, cat, size, blobID, now, now); nErr != nil { return "", false, nErr }
		}
		if err := tx.Commit(); err != nil { return "", false, err }
		committedTx = true
		if existingBlobID != "" && existingBlobID != blobID { enqueueOrphanOrSupersededBlob(ctx, db, localDB.DB(), existingBlobID) }
		if cloudSync != nil {
			cloudSync.MarkDirty("normal")
		}
		notify("transfer.progress", map[string]any{
			"job_id": jobID, "name": fileName, "drive": "normal",
			"direction": "upload", "bytes_done": size, "bytes_total": size,
			"parts_done": 1, "parts_total": 1, "phase": "completed", "status": "completed",
		})
		notify("drive.refresh", map[string]any{"drive": "normal", "parent_id": parentID})
		return nodeID, false, nil
	}
	return pcsync.NewSyncUploader(localDB.DB(), uploadFn, notify)
}

func makePCSyncDirHandler(
	normalDB *vfs.NormalDB,
	cloudSync *syncer.CloudSync,
	getSrv func() *api.Server,
) func(folder pcsync.SyncFolder, dirPath string) {
	db := normalDB.DB()
	return func(folder pcsync.SyncFolder, dirPath string) {
		if folder.Drive == "vault" {
			return
		}
		if srv := getSrv(); srv != nil && srv.IsOffline() {
			return
		}
		rel, err := filepath.Rel(folder.LocalPath, dirPath)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return
		}
		parentID := folder.RemoteFolderID
		if parentID == "" {
			parentID = vfs.NormalRootID
		}
		ctx := context.Background()
		createdAny := false
		for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
			if seg == "" || seg == "." || seg == ".." {
				continue
			}
			var existing string
			if qErr := db.QueryRowContext(ctx, `
SELECT id FROM nodes WHERE parent_id = ? AND name = ? AND node_type = 'folder' AND is_trashed = 0 LIMIT 1`,
				parentID, seg).Scan(&existing); qErr == nil && existing != "" {
				parentID = existing
				continue
			}
			if f, cErr := vfs.CreateFolder(ctx, db, uuid.NewString(), parentID, seg); cErr == nil {
				parentID = f.ID
				createdAny = true
			}
		}
		if createdAny {
			if cloudSync != nil {
				cloudSync.MarkDirty("normal")
			}
			if srv := getSrv(); srv != nil {
				srv.Hub().Broadcast("drive.refresh", map[string]any{"drive": "normal"})
			}
		}
	}
}

func makePCSyncRemoveHandler(
	normalDB *vfs.NormalDB,
	localDB *vfs.LocalDB,
	cloudSync *syncer.CloudSync,
	getSrv func() *api.Server,
) func(folder pcsync.SyncFolder, removedPath string) {
	db := normalDB.DB()
	return func(folder pcsync.SyncFolder, removedPath string) {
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
		ctx := context.Background()
		var targetID string
		for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
			if seg == "" || seg == "." || seg == ".." {
				return
			}
			var id string
			if qErr := db.QueryRowContext(ctx, `
SELECT id FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 LIMIT 1`,
				parentID, seg).Scan(&id); qErr != nil || id == "" {
				return
			}
			targetID = id
			parentID = id
		}
		if targetID == "" {
			return
		}
		if _, err := vfs.MoveToTrash(ctx, db, []string{targetID}); err != nil {
			log.Printf("pcsync: failed to move deleted item to trash (%s): %v", rel, err)
			return
		}
		if localDB != nil && localDB.DB() != nil {
			_, _ = localDB.DB().ExecContext(ctx, `DELETE FROM sync_folder_files WHERE folder_id = ? AND rel_path = ?`, folder.ID, filepath.ToSlash(rel))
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
