package api

import (
	"archive/zip"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
)

// handleDownloadBatchZip streams requested files/folders directly as application/zip
// over HTTP (zero local disk write), enabling Android MediaStore downloads with zero permission errors.
func (s *Server) handleDownloadBatchZip(w http.ResponseWriter, r *http.Request) {
	if s.blobFetcher == nil {
		writeError(w, http.StatusServiceUnavailable, "DOWNLOAD_NOT_CONFIGURED", "Blob fetcher is not configured.")
		return
	}
	q := r.URL.Query()
	drive := q.Get("drive")
	if drive == "" {
		drive = "normal"
	}
	rawIDs := strings.TrimSpace(q.Get("ids"))
	if rawIDs == "" {
		writeError(w, http.StatusBadRequest, "MISSING_NODES", "ids query parameter is required.")
		return
	}
	nodeIDs := make([]string, 0)
	for _, part := range strings.Split(rawIDs, ",") {
		if id := strings.TrimSpace(part); id != "" {
			nodeIDs = append(nodeIDs, id)
		}
	}
	if len(nodeIDs) == 0 {
		writeError(w, http.StatusBadRequest, "MISSING_NODES", "No valid node IDs supplied.")
		return
	}

	var masterKey []byte
	if drive == "vault" {
		if s.vaultKeyFn == nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		var kErr error
		masterKey, kErr = s.vaultKeyFn()
		if kErr != nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		defer clear(masterKey)
	}

	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		return
	}
	items, _, firstLabel, err := expandDownloadNodes(r.Context(), db, nodeIDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DOWNLOAD_EXPAND_FAILED", err.Error())
		return
	}
	if len(items) == 0 {
		writeError(w, http.StatusBadRequest, "EMPTY_FOLDER", "Selected folder(s) contain no files.")
		return
	}

	zipName := strings.TrimSpace(q.Get("name"))
	if zipName == "" {
		zipName = firstLabel
	}
	if zipName == "" {
		zipName = "AeroDrive_Download"
	}
	if !strings.HasSuffix(strings.ToLower(zipName), ".zip") {
		zipName += ".zip"
	}
	safeName := filepath.Base(zipName)

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(safeName, `"`, "")+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if drive == "vault" {
		w.Header().Set("Cache-Control", "no-store, private")
	}

	zw := zip.NewWriter(w)
	for _, item := range items {
		hdr := &zip.FileHeader{
			Name:     filepath.ToSlash(item.relPath),
			Method:   zipMethodForCategory(item.node.Category),
			Modified: time.Now(),
		}
		fw, cErr := zw.CreateHeader(hdr)
		if cErr != nil {
			_ = zw.Close()
			return
		}
		var off int64
		rem := item.node.SizeBytes
		for rem > 0 {
			cl := min(int64(engine.ChunkSize), rem)
			chunk, rErr := engine.ReadNodeRange(r.Context(), item.node, s.blobFetcher, masterKey, off, cl)
			if rErr != nil || len(chunk) == 0 {
				if rErr == nil {
					rErr = errors.New("empty chunk")
				}
				_ = rErr
				_ = zw.Close()
				return
			}
			_, wErr := fw.Write(chunk)
			n := int64(len(chunk))
			clear(chunk)
			if wErr != nil {
				_ = zw.Close()
				return
			}
			off += n
			rem -= n
		}
	}
	_ = zw.Close()
}
