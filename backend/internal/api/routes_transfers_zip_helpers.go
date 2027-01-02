package api

import (
	"archive/zip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const (
	maxZipEntries     = 50000
	maxZipFolderDepth = 32
)

var errZipTooManyEntries = errors.New("ZIP archive exceeds maximum entry limit")

func readZipStatAndOffsets(tmpZip *os.File) ([]zipEntryMeta, int64, error) {
	zipStat, err := tmpZip.Stat()
	if err != nil {
		return nil, 0, err
	}
	zipFileSize := zipStat.Size()
	if zipFileSize == 0 {
		return nil, 0, nil
	}
	zr, err := zip.NewReader(tmpZip, zipFileSize)
	if err != nil {
		return nil, 0, err
	}
	if len(zr.File) > maxZipEntries {
		return nil, 0, fmt.Errorf("%w (%d > %d)", errZipTooManyEntries, len(zr.File), maxZipEntries)
	}
	entries := make([]zipEntryMeta, 0, len(zr.File))
	for _, zf := range zr.File {
		if zf.Name == vfs.ZipManifestEntryName {
			continue
		}
		off, oErr := zf.DataOffset()
		if oErr != nil {
			return nil, 0, oErr
		}
		entries = append(entries, zipEntryMeta{
			name:   zf.Name,
			size:   int64(zf.CompressedSize64),
			offset: off,
			method: zf.Method,
		})
	}
	return entries, zipFileSize, nil
}

type zipEntryMeta struct {
	nodeID string
	name   string
	size   int64
	offset int64
	method uint16
}

func writeZipBundleManifest(zw *zip.Writer, folderID, parentID, folderName string, entries []zipEntryMeta, emptyDirs []string) error {
	mEntries := make([]vfs.ZipManifestEntry, 0, len(entries))
	for _, e := range entries {
		mEntries = append(mEntries, vfs.ZipManifestEntry{
			NodeID:   e.nodeID,
			RelPath:  e.name,
			Size:     e.size,
			MimeType: inferMimeType(path.Base(e.name)),
			Offset:   e.offset,
			CompSize: e.size,
			Method:   e.method,
		})
	}
	if err := vfs.WriteZipManifestEntry(zw, vfs.ZipManifest{
		FolderID:   folderID,
		ParentID:   parentID,
		FolderName: folderName,
		Entries:    mEntries,
		EmptyDirs:  emptyDirs,
	}); err != nil {
		return err
	}
	return zw.Flush()
}

func (s *Server) emitZipStatus(jobID, name, drive, status string) {
	s.hub.Broadcast("transfer.progress", map[string]any{
		"job_id": jobID, "name": name, "drive": drive,
		"direction": "upload", "phase": status, "status": status,
	})
}

func sanitizeZipRelPath(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if r == '\\' {
			r = '/'
		}
		b.WriteRune(r)
	}
	s := strings.TrimPrefix(b.String(), "/")
	parts := strings.Split(s, "/")
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			continue
		}
		if safe, err := vfs.SanitizeNodeName(p); err == nil && safe != "" && safe != "." && safe != ".." {
			clean = append(clean, safe)
		}
	}
	if len(clean) > maxZipFolderDepth {
		clean = append(clean[:maxZipFolderDepth-1], clean[len(clean)-1])
	}
	return strings.Join(clean, "/")
}

func insertNestedZipEntries(
	ctx context.Context,
	tx *sql.Tx,
	zipFolderID string,
	nullableBlob sql.NullString,
	entries []zipEntryMeta,
	now int64,
) error {
	dirCache := map[string]string{"": zipFolderID}
	ensureDir := func(relDir string) (string, error) {
		if id, ok := dirCache[relDir]; ok {
			return id, nil
		}
		segs := strings.Split(relDir, "/")
		curParent := zipFolderID
		acc := ""
		for _, seg := range segs {
			if seg == "" {
				continue
			}
			if acc == "" {
				acc = seg
			} else {
				acc = acc + "/" + seg
			}
			if cached, ok := dirCache[acc]; ok {
				curParent = cached
				continue
			}
			dirName := seg
			if u, uErr := vfs.UniqueChildNameTx(ctx, tx, curParent, seg, true); uErr == nil {
				dirName = u
			}
			newDirID := uuid.NewString()
			if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'folder', 'inode/directory', 'other', 0, NULL, 0, ?, ?)`,
				newDirID, curParent, dirName, now, now); err != nil {
				return "", err
			}
			dirCache[acc] = newDirID
			curParent = newDirID
		}
		return curParent, nil
	}

	for _, e := range entries {
		cleanRel := sanitizeZipRelPath(e.name)
		if cleanRel == "" {
			continue
		}
		dirPart := path.Dir(cleanRel)
		baseName := path.Base(cleanRel)
		parentID := zipFolderID
		if dirPart != "." && dirPart != "" {
			var err error
			parentID, err = ensureDir(dirPart)
			if err != nil {
				return err
			}
		}
		if u, uErr := vfs.UniqueChildNameTx(ctx, tx, parentID, baseName, false); uErr == nil {
			baseName = u
		}
		entryID := e.nodeID
		if entryID == "" {
			entryID = uuid.NewString()
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'zip_entry', ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
			entryID, parentID, baseName, inferMimeType(baseName), inferCategory(baseName), e.size, nullableBlob, e.offset, e.size, int(e.method), now, now); err != nil {
			return err
		}
	}
	return nil
}

type ctxCancelReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxCancelReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func insertEmptySubfolders(ctx context.Context, tx *sql.Tx, rootFolderID string, emptyDirs []string, now int64) error {
	for _, rel := range emptyDirs {
		clean := sanitizeZipRelPath(rel)
		if clean == "" {
			continue
		}
		curParent := rootFolderID
		for _, seg := range strings.Split(clean, "/") {
			if seg == "" {
				continue
			}
			var existing string
			if err := tx.QueryRowContext(ctx, `
SELECT id FROM nodes WHERE parent_id = ? AND LOWER(name) = LOWER(?) AND node_type = 'folder' AND is_trashed = 0 LIMIT 1`,
				curParent, seg).Scan(&existing); err == nil && existing != "" {
				curParent = existing
				continue
			}
			newDirID := uuid.NewString()
			if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'folder', 'inode/directory', 'other', 0, NULL, 0, ?, ?)`,
				newDirID, curParent, seg, now, now); err != nil {
				return err
			}
			curParent = newDirID
		}
	}
	return nil
}
