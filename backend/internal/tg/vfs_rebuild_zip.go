package tg

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type blobReaderAt struct {
	ctx     context.Context
	blobID  string
	fetcher func(ctx context.Context, blobID string, off, ln int64) ([]byte, error)
	vaultMK []byte
}

func (r *blobReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	var data []byte
	var err error
	if len(r.vaultMK) == crypto.VaultKeySize {
		data, err = crypto.DecryptRange(r.ctx, func(cCtx context.Context, cOff, cLen int64) ([]byte, error) {
			return r.fetcher(cCtx, r.blobID, cOff, cLen)
		}, r.vaultMK, off, int64(len(p)))
	} else {
		data, err = r.fetcher(r.ctx, r.blobID, off, int64(len(p)))
	}
	if err != nil {
		return 0, err
	}
	defer clear(data)
	n := copy(p, data)
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (b *GotdBlobStore) populateRebuiltZipManifests(ctx context.Context, drive string, msgs []vfs.RebuiltMessage, vaultMK []byte) {
	for i := range msgs {
		m := &msgs[i]
		if m.NodeType != "zip_folder" || m.ZipManifest != nil || m.SizeBytes <= 0 || m.ChannelID <= 0 || m.MsgID <= 0 {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		size := m.SizeBytes
		if drive == "vault" {
			cipherSize := m.CipherSizeBytes
			if cipherSize <= 0 {
				cipherSize = m.SizeBytes
			}
			size = advcPlainSizeFromCipher(cipherSize)
			if size <= 0 {
				continue
			}
		}
		blobID := fmt.Sprintf("%d:%d", m.ChannelID, m.MsgID)
		ra := &blobReaderAt{ctx: ctx, blobID: blobID, fetcher: b.FetchBlobRange, vaultMK: vaultMK}
		zr, err := zip.NewReader(ra, size)
		if err != nil {
			continue
		}
		var manifest *vfs.ZipManifest
		var fallbackEntries []vfs.ZipManifestEntry
		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(f.Name, "\\", "/")), "/")
			if clean == "" || clean == "." {
				continue
			}
			if clean == vfs.ZipManifestEntryName {
				rc, oErr := f.Open()
				if oErr != nil {
					continue
				}
				raw, rErr := io.ReadAll(io.LimitReader(rc, 2*1024*1024))
				_ = rc.Close()
				if rErr == nil {
					if parsed, pErr := vfs.ParseZipManifest(raw); pErr == nil {
						manifest = &parsed
					}
					clear(raw)
				}
				continue
			}
			off, _ := f.DataOffset()
			fallbackEntries = append(fallbackEntries, vfs.ZipManifestEntry{
				NodeID:   fmt.Sprintf("%s:%d", m.NodeID, len(fallbackEntries)),
				RelPath:  clean,
				Size:     int64(f.UncompressedSize64),
				Offset:   off,
				CompSize: int64(f.CompressedSize64),
				Method:   f.Method,
			})
		}
		if manifest != nil {
			m.ZipManifest = manifest
		} else if len(fallbackEntries) > 0 {
			m.ZipManifest = &vfs.ZipManifest{
				Version:    1,
				FolderID:   m.NodeID,
				ParentID:   m.ParentID,
				FolderName: m.FileName,
				CreatedAt:  m.CreatedAt,
				Entries:    fallbackEntries,
			}
		}
	}
}
