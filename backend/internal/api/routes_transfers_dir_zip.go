package api

import (
	"archive/zip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) startLocalDirZipUpload(
	drive, parentID, dirPath, folderName string,
	db *sql.DB, vaultMK []byte, filePaths []string, emptyDirs []string,
) string {
	zipNodeID := uuid.NewString()
	cleanName := strings.TrimSpace(folderName)
	cleanName = strings.TrimSuffix(cleanName, ".zip")
	cleanName = strings.TrimSuffix(cleanName, ".ZIP")
	if cleanName == "" {
		cleanName = fmt.Sprintf("Folder_%s", time.Now().Format("20060102_150405"))
	}
	if uName, uErr := vfs.UniqueChildName(s.baseCtx, db, parentID, cleanName, true); uErr == nil {
		cleanName = uName
	}
	go s.runLocalDirZipUpload(zipNodeID, drive, parentID, dirPath, cleanName, db, vaultMK, filePaths, emptyDirs)
	return zipNodeID
}

func (s *Server) runLocalDirZipUpload(
	zipNodeID, drive, parentID, dirPath, bundleName string,
	db *sql.DB, vaultMK []byte, filePaths []string, emptyDirs []string,
) {
	defer clear(vaultMK)
	jobID := uuid.NewString()
	ctx, cancel := context.WithCancel(s.baseCtx)
	s.registerDriveTransferCancel(jobID, drive, cancel)
	defer func() {
		cancel()
		s.unregisterTransferCancel(jobID)
	}()

	broadcast := func(phase, status string, done, total, speed int64, errMsg string) {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		payload := map[string]any{
			"job_id": jobID, "name": bundleName, "drive": drive,
			"direction": "upload", "bytes_done": done, "bytes_total": total,
			"speed_bps": speed, "ram_used_bytes": ms.HeapAlloc,
			"parts_done": 0, "parts_total": 1, "phase": phase, "status": status,
		}
		if status == "completed" {
			payload["parts_done"] = 1
		}
		if errMsg != "" {
			payload["error_msg"] = errMsg
		}
		s.hub.Broadcast("transfer.progress", payload)
	}
	fail := func(total int64, reason string) {
		log.Printf("aerodrive: local dir zip %s failed: %s", bundleName, reason)
		broadcast("failed", "failed", 0, total, 0, reason)
	}

	tmpZip, err := os.CreateTemp("", "aerodrive-dirzip-*.zip")
	if err != nil {
		fail(0, "create temp zip: "+err.Error())
		return
	}
	tmpZipPath := tmpZip.Name()
	_ = os.Chmod(tmpZipPath, 0o600)
	defer func() {
		_ = tmpZip.Close()
		_ = os.Remove(tmpZipPath)
	}()

	broadcast("packing", "running", 0, 0, 0, "")
	zw := zip.NewWriter(tmpZip)
	var totalRawSize int64
	writtenFiles := 0
	relToPath := make(map[string]string, len(filePaths))
	var manifestEntries []zipEntryMeta
	for _, fp := range filePaths {
		if ctx.Err() != nil {
			fail(totalRawSize, "cancelled")
			return
		}
		fi, statErr := os.Stat(fp)
		if statErr != nil || fi.IsDir() {
			continue
		}
		rel, relErr := filepath.Rel(dirPath, fp)
		if relErr != nil || strings.HasPrefix(rel, "..") {
			rel = filepath.Base(fp)
		}
		rel = filepath.ToSlash(rel)
		relToPath[rel] = fp
		hdr := &zip.FileHeader{Name: rel, Method: zip.Store, Modified: fi.ModTime()}
		fw, cErr := zw.CreateHeader(hdr)
		if cErr != nil {
			fail(totalRawSize, "zip entry header: "+cErr.Error())
			return
		}
		f, oErr := os.Open(fp)
		if oErr != nil {
			continue
		}
		n, cpErr := io.Copy(fw, f)
		_ = f.Close()
		if cpErr != nil {
			fail(totalRawSize, "zip write: "+cpErr.Error())
			return
		}
		totalRawSize += n
		manifestEntries = append(manifestEntries, zipEntryMeta{name: rel, size: n})
		writtenFiles++
	}
	if writtenFiles == 0 && len(emptyDirs) == 0 {
		fail(0, "no readable files in selected folder")
		return
	}
	if writtenFiles == 0 {
		_ = zw.Close()
		if err := commitLocalDirZipTx(ctx, db, localDirZipCommit{
			zipNodeID: zipNodeID, parentID: parentID, bundleName: bundleName,
			isEnc: 0, emptyDirs: emptyDirs,
		}); err != nil {
			fail(0, "database commit: "+err.Error())
			return
		}
		if drive == "vault" {
			s.persistVaultIfUnlocked(ctx)
		}
		s.markDriveDirty(drive)
		broadcast("completed", "completed", 0, 0, 0, "")
		s.hub.Broadcast("drive.refresh", map[string]any{"drive": drive})
		return
	}
	writeZipBundleManifest(zw, zipNodeID, parentID, bundleName, manifestEntries, emptyDirs)
	if err := zw.Close(); err != nil {
		fail(totalRawSize, "zip close: "+err.Error())
		return
	}

	zipStat, err := tmpZip.Stat()
	if err != nil {
		fail(totalRawSize, "zip stat: "+err.Error())
		return
	}
	zipFileSize := zipStat.Size()
	zr, err := zip.NewReader(tmpZip, zipFileSize)
	if err != nil {
		fail(zipFileSize, "zip read offsets: "+err.Error())
		return
	}
	entries := make([]zipEntryMeta, 0, len(zr.File))
	for _, zf := range zr.File {
		if zf.Name == vfs.ZipManifestEntryName {
			continue
		}
		off, oErr := zf.DataOffset()
		if oErr != nil {
			fail(zipFileSize, "zip offset: "+oErr.Error())
			return
		}
		entries = append(entries, zipEntryMeta{
			nodeID: uuid.NewString(),
			name:   zf.Name,
			size:   int64(zf.CompressedSize64),
			offset: off,
			method: zf.Method,
		})
	}

	if _, err := tmpZip.Seek(0, io.SeekStart); err != nil {
		fail(zipFileSize, "zip seek: "+err.Error())
		return
	}

	blobKind := "zip_volume"
	isEnc := 0
	counter := &countingReader{
		r:          tmpZip,
		waitPaused: s.pauseWaitFunc(ctx, jobID, bundleName, drive, "upload", zipFileSize),
		onTick: func(done, speedBps int64) {
			broadcast("uploading", "running", done, zipFileSize, speedBps, "")
		},
	}
	var uploadSrc io.Reader = counter
	if drive == "vault" {
		blobKind = "vault_volume"
		isEnc = 1
		encReader, encErr := crypto.NewADVCEncryptReader(counter, vaultMK)
		if encErr != nil {
			fail(zipFileSize, "vault encrypt: "+encErr.Error())
			return
		}
		uploadSrc = encReader
	}

	broadcast("uploading", "running", 0, zipFileSize, 0, "")
	upCtx := tg.WithUploadMeta(ctx, bundleName+".zip", "application/zip")
	upCtx = attachNodeUploadCaption(upCtx, db, drive, vaultMK, tg.CaptionMeta{
		NodeID: zipNodeID, ParentID: parentID, Name: bundleName, NodeType: "zip_folder", MimeType: "application/zip", Size: totalRawSize,
	})
	blobID, chatID, topicID, msgID, upErr := s.commitVol(upCtx, blobKind, uploadSrc)
	if upErr != nil {
		fail(zipFileSize, "telegram upload: "+upErr.Error())
		return
	}

	if err := commitLocalDirZipTx(ctx, db, localDirZipCommit{
		zipNodeID: zipNodeID, parentID: parentID, bundleName: bundleName,
		blobID: blobID, blobKind: blobKind, chatID: chatID, topicID: topicID,
		msgID: msgID, zipBytes: zipFileSize, totalSize: totalRawSize,
		isEnc: isEnc, entries: entries, emptyDirs: emptyDirs,
	}); err != nil {
		fail(zipFileSize, "database commit: "+err.Error())
		return
	}

	if drive == "vault" {
		s.persistVaultIfUnlocked(ctx)
	}
	s.generateAndStoreZipThumbs(drive, entries, relToPath)
	s.markDriveDirty(drive)
	broadcast("completed", "completed", zipFileSize, zipFileSize, 0, "")
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": drive})
}

type localDirZipCommit struct {
	zipNodeID, parentID, bundleName string
	blobID, blobKind                string
	chatID, topicID, msgID          int64
	zipBytes, totalSize             int64
	isEnc                           int
	entries                         []zipEntryMeta
	emptyDirs                       []string
}

func commitLocalDirZipTx(ctx context.Context, db *sql.DB, c localDirZipCommit) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().Unix()
	var nullableBlob sql.NullString
	if c.blobID != "" {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, NULL, 1, 0, ?, ?)`,
			c.blobID, c.blobKind, c.chatID, c.topicID, c.msgID, c.zipBytes, c.isEnc, now); err != nil {
			return fmt.Errorf("insert blob: %w", err)
		}
		nullableBlob = sql.NullString{String: c.blobID, Valid: true}
	}
	nodeType := "zip_folder"
	mimeType := "application/zip"
	if c.blobID == "" {
		nodeType = "folder"
		mimeType = "inode/directory"
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, 'other', ?, ?, 0, ?, ?)`,
		c.zipNodeID, c.parentID, c.bundleName, nodeType, mimeType, c.totalSize, nullableBlob, now, now); err != nil {
		return fmt.Errorf("insert zip_folder: %w", err)
	}
	if err := insertNestedZipEntries(ctx, tx, c.zipNodeID, nullableBlob, c.entries, now); err != nil {
		return fmt.Errorf("insert nested zip entries: %w", err)
	}
	if err := insertEmptySubfolders(ctx, tx, c.zipNodeID, c.emptyDirs, now); err != nil {
		return fmt.Errorf("insert empty subfolders: %w", err)
	}
	return tx.Commit()
}
