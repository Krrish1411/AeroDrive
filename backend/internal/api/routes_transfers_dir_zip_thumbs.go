package api

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
)

const (
	maxZipThumbEntries = 400
	maxZipThumbSrcSize = 25 * 1024 * 1024
)

func isZipThumbableImage(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp":
		return true
	default:
		return false
	}
}

func (s *Server) generateAndStoreZipThumbs(drive string, entries []zipEntryMeta, relToPath map[string]string) {
	if s.thumbCache == nil {
		return
	}
	startEpoch := s.VaultEpoch()
	count := 0
	for _, e := range entries {
		if count >= maxZipThumbEntries {
			break
		}
		if e.nodeID == "" || !isZipThumbableImage(e.name) {
			continue
		}
		fp, ok := relToPath[e.name]
		if !ok {
			continue
		}
		fi, err := os.Stat(fp)
		if err != nil || fi.Size() <= 0 || fi.Size() > maxZipThumbSrcSize {
			continue
		}
		f, err := os.Open(fp)
		if err != nil {
			continue
		}
		thumbBytes, gErr := thumbs.GenerateThumbnailRAM(f)
		_ = f.Close()
		if gErr != nil || len(thumbBytes) == 0 {
			continue
		}
		if drive == "vault" && (s.VaultEpoch() != startEpoch || s.vaultHolder == nil || !s.vaultHolder.IsUnlocked()) {
			clear(thumbBytes)
			return
		}
		s.thumbCache.Put(drive, e.nodeID, append([]byte(nil), thumbBytes...))
		if s.thumbSync != nil {
			cp := append([]byte(nil), thumbBytes...)
			if drive == "vault" {
				if s.VaultEpoch() == startEpoch && s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
					s.thumbSync(s.baseCtx, drive, e.nodeID, cp)
				}
				clear(cp)
			} else {
				s.thumbSync(s.baseCtx, drive, e.nodeID, cp)
			}
		}
		if drive == "vault" {
			clear(thumbBytes)
		}
		count++
	}
}
