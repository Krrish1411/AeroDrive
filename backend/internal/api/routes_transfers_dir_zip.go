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
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) startLocalDirZipUpload(
	drive, parentID, dirPath, folderName string,
	db *sql.DB, vaultMK []byte, startVaultEpoch uint64, filePaths []string, emptyDirs []string,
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
	go s.runLocalDirZipUpload(zipNodeID, drive, parentID, dirPath, cleanName, db, vaultMK, startVaultEpoch, filePaths, emptyDirs)
	return zipNodeID
}

func (s *Server) runLocalDirZipUpload(
	zipNodeID, drive, parentID, dirPath, bundleName string,
	db *sql.DB, vaultMK []byte, startVaultEpoch uint64, filePaths []string, emptyDirs []string,
) {
	defer clear(vaultMK)
	vaultGuard := func() bool {
		return drive != "vault" || (s.vaultHolder != nil && s.vaultHolder.IsUnlocked() && s.VaultEpoch() == startVaultEpoch)
	}
	jobID := uuid.NewString()
	ctx, cancel := context.WithCancel(s.baseCtx)
	s.registerDriveTransferCancel(jobID, drive, cancel)
	defer func() {
		cancel()
		s.unregisterTransferCancel(jobID)
	}()

	broadcast := func(phase, status string, done, total, speed int64, errMsg string) {
		payload := map[string]any{
			"job_id": jobID, "name": bundleName, "drive": drive,
			"direction": "upload", "bytes_done": done, "bytes_total": total,
			"speed_bps": speed, "ram_used_bytes": cachedHeapAllocBytes(),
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
		logName := bundleName
		if drive == "vault" {
			logName = "<vault-item>"
		}
		log.Printf("aerodrive: local dir zip %s failed: %s", logName, reason)
		broadcast("failed", "failed", 0, total, 0, reason)
	}

	s.cfgMu.RLock()
	ramCap := s.cfg.RAMCapMB
	s.cfgMu.RUnlock()
	if drive == "vault" {
		capMB := ramCap
		if capMB < 32 {
			capMB = 32
		}
		if capMB > 128 {
			capMB = 128
		}
		var estTotal int64
		for _, fp := range filePaths {
			if fi, stErr := os.Stat(fp); stErr == nil && !fi.IsDir() {
				estTotal += fi.Size()
			}
		}
		if estTotal > int64(capMB)<<20 {
			fail(estTotal, fmt.Sprintf("vault ZIP bundle exceeds RAM budget (%d MB); upload individual files instead", capMB))
			return
		}
	}
	spool, err := newZipSpoolTarget(drive, "aerodrive-dirzip-*.zip", ramCap, s.paths.DataDir)
	if err != nil {
		fail(0, "create temp zip: "+err.Error())
		return
	}
	defer spool.closeFn()

	broadcast("packing", "running", 0, 0, 0, "")
	cw := &zipCountingWriter{w: spool.writer}
	zw := zip.NewWriter(cw)
	var totalRawSize int64
	writtenFiles := 0
	skippedFiles := 0
	seenZipPaths := map[string]int{strings.ToLower(vfs.ZipManifestEntryName): 1}
	relToPath := make(map[string]string, len(filePaths))
	var manifestEntries []zipEntryMeta
	const maxZipRawBytes = int64(1880) << 20
	for _, fp := range filePaths {
		if ctx.Err() != nil {
			broadcast("cancelled", "cancelled", 0, totalRawSize, 0, "cancelled")
			return
		}
		fi, statErr := os.Lstat(fp)
		if statErr != nil || fi.IsDir() || !fi.Mode().IsRegular() {
			skippedFiles++
			continue
		}
		rel, relErr := filepath.Rel(dirPath, fp)
		if relErr != nil || strings.HasPrefix(rel, "..") {
			rel = filepath.Base(fp)
		}
		rel = sanitizeZipRelPath(filepath.ToSlash(rel))
		if rel == "" {
			clean, sErr := vfs.SanitizeNodeName(filepath.Base(fp))
			if sErr != nil {
				skippedFiles++
				continue
			}
			rel = clean
		}
		rel = dedupZipEntryPath(seenZipPaths, rel)
		relToPath[rel] = fp
		f, oErr := os.Open(fp)
		if oErr != nil {
			logLabel := fp
			if drive == "vault" {
				logLabel = "<vault-item>"
			}
			log.Printf("aerodrive: local dir zip skipping unreadable file %s: %v", logLabel, oErr)
			skippedFiles++
			continue
		}
		remaining := maxZipRawBytes - totalRawSize
		if remaining < 0 || fi.Size() > remaining {
			_ = f.Close()
			fail(totalRawSize, "folder exceeds 1.88 GiB ZIP limit; upload individual files instead")
			return
		}
		hdr := &zip.FileHeader{Name: rel, Method: zip.Store, Modified: fi.ModTime()}
		fw, dataOff, cErr := createZipHeaderWithOffset(zw, cw, hdr)
		if cErr != nil {
			_ = f.Close()
			fail(totalRawSize, "zip entry header: "+cErr.Error())
			return
		}
		n, cpErr := io.Copy(fw, ctxCancelReader{ctx: ctx, r: io.LimitReader(f, remaining+1)})
		_ = f.Close()
		if totalRawSize+n > maxZipRawBytes {
			fail(totalRawSize, "folder exceeds 1.88 GiB ZIP limit; upload individual files instead")
			return
		}
		if cpErr != nil {
			fail(totalRawSize, "zip write: "+cpErr.Error())
			return
		}
		totalRawSize += n
		manifestEntries = append(manifestEntries, zipEntryMeta{nodeID: uuid.NewString(), name: rel, size: n, offset: dataOff, method: hdr.Method})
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
			isEnc: 0, emptyDirs: emptyDirs, vaultGuard: vaultGuard,
		}); err != nil {
			fail(0, "database commit: "+err.Error())
			return
		}
		if drive == "vault" {
			if pErr := s.persistVaultIfUnlocked(ctx); pErr != nil { fail(0, "VAULT_PERSIST_FAILED: "+pErr.Error()); return }
		}
		s.markDriveDirty(drive)
		broadcast("completed", "completed", 0, 0, 0, "")
		s.hub.Broadcast("drive.refresh", map[string]any{"drive": drive})
		return
	}
	if err := writeZipBundleManifest(zw, zipNodeID, parentID, bundleName, manifestEntries, emptyDirs); err != nil {
		fail(totalRawSize, "zip manifest: "+err.Error())
		return
	}
	if err := zw.Close(); err != nil {
		fail(totalRawSize, "zip close: "+err.Error())
		return
	}

	entries, zipFileSize, seekR, err := readSpoolZipEntries(spool, vfs.ZipManifestEntryName, manifestEntries)
	if err != nil {
		fail(zipFileSize, "zip read offsets: "+err.Error())
		return
	}
	effectiveZipSize := zipFileSize
	if drive == "vault" {
		effectiveZipSize = crypto.EncryptedSize(zipFileSize)
	}
	if effectiveZipSize > splitPartBytes {
		fail(zipFileSize, "folder exceeds 1.88 GiB ZIP limit; upload individual files instead")
		return
	}

	blobKind := "zip_volume"
	isEnc := 0
	counter := &countingReader{
		r:          seekR,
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
	cancelled := s.abortIfCancelledWithOrphanCleanup(ctx, chatID, msgID)
	if upErr != nil || cancelled {
		if chatID != 0 && msgID > 0 && !cancelled {
			s.deleteTelegramBlobs(context.Background(), []vfs.TelegramBlobRef{{ChannelID: chatID, MessageID: msgID}})
		}
		if ctx.Err() != nil || cancelled {
			broadcast("cancelled", "cancelled", 0, zipFileSize, 0, "cancelled")
			return
		}
		fail(zipFileSize, "telegram upload: "+upErr.Error())
		return
	}
	if blobID == "" || chatID == 0 || msgID <= 0 {
		fail(zipFileSize, "TELEGRAM_UPLOAD_INCOMPLETE: Telegram did not confirm uploaded ZIP message")
		return
	}

	if err := commitLocalDirZipTx(ctx, db, localDirZipCommit{
		zipNodeID: zipNodeID, parentID: parentID, bundleName: bundleName,
		blobID: blobID, blobKind: blobKind, chatID: chatID, topicID: topicID,
		msgID: msgID, zipBytes: zipFileSize, totalSize: totalRawSize,
		isEnc: isEnc, entries: entries, emptyDirs: emptyDirs, vaultGuard: vaultGuard,
	}); err != nil {
		if chatID != 0 && msgID > 0 {
			s.deleteTelegramBlobs(context.Background(), []vfs.TelegramBlobRef{{ChannelID: chatID, MessageID: msgID}})
		}
		fail(zipFileSize, "database commit: "+err.Error())
		return
	}

	if drive == "vault" {
		if pErr := s.persistVaultIfUnlocked(ctx); pErr != nil { fail(zipFileSize, "VAULT_PERSIST_FAILED: "+pErr.Error()); return }
	}
	s.generateAndStoreZipThumbs(drive, entries, relToPath)
	s.markDriveDirty(drive)
	donePayload := map[string]any{
		"job_id": jobID, "name": bundleName, "drive": drive,
		"direction": "upload", "bytes_done": zipFileSize, "bytes_total": zipFileSize,
		"parts_done": 1, "parts_total": 1, "phase": "completed", "status": "completed",
	}
	if skippedFiles > 0 {
		donePayload["skipped_files"] = skippedFiles
	}
	s.hub.Broadcast("transfer.progress", donePayload)
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": drive})
}
