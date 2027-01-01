package vfs

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"time"
)

// ZipManifestEntryName is the hidden metadata file embedded inside every AeroDrive zip_volume bundle.
const ZipManifestEntryName = ".aerodrive_manifest.json"

// ZipManifest describes the folder identity and internal file entries of a seekable ZIP bundle.
type ZipManifest struct {
	Version    int                `json:"v"`
	FolderID   string             `json:"folder_id"`
	ParentID   string             `json:"parent_id"`
	FolderName string             `json:"folder_name"`
	CreatedAt  int64              `json:"created_at"`
	Entries    []ZipManifestEntry `json:"entries"`
	EmptyDirs  []string           `json:"empty_dirs,omitempty"`
}

// ZipManifestEntry records one file inside a ZIP bundle.
type ZipManifestEntry struct {
	NodeID   string `json:"id"`
	RelPath  string `json:"rel_path"`
	Size     int64  `json:"size"`
	MimeType string `json:"mime,omitempty"`
	Offset   int64  `json:"offset,omitempty"`
	CompSize int64  `json:"comp_size,omitempty"`
	Method   uint16 `json:"method,omitempty"`
}

// WriteZipManifestEntry appends ZipManifestEntryName to zw.
func WriteZipManifestEntry(zw *zip.Writer, m ZipManifest) error {
	if zw == nil {
		return fmt.Errorf("vfs.writeZipManifest: nil zip writer")
	}
	if m.Version == 0 {
		m.Version = 1
	}
	if m.CreatedAt == 0 {
		m.CreatedAt = time.Now().Unix()
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("vfs.writeZipManifest: marshal: %w", err)
	}
	hdr := &zip.FileHeader{Name: ZipManifestEntryName, Method: zip.Deflate, Modified: time.Unix(m.CreatedAt, 0)}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return fmt.Errorf("vfs.writeZipManifest: create entry: %w", err)
	}
	if _, err := w.Write(raw); err != nil {
		return fmt.Errorf("vfs.writeZipManifest: write entry: %w", err)
	}
	return nil
}

// ParseZipManifest decodes a ZipManifest JSON payload.
func ParseZipManifest(raw []byte) (ZipManifest, error) {
	var m ZipManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return ZipManifest{}, fmt.Errorf("vfs.parseZipManifest: %w", err)
	}
	return m, nil
}
