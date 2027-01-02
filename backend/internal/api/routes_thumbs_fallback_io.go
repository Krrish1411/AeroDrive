package api

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) generateThumbFallbackBytes(
	fetchCtx context.Context,
	db *sql.DB,
	node vfs.Node,
	drive string,
	isPdf, isVid, lowRAM bool,
	masterKey []byte,
) (thumbBytes []byte, largeSrc bool, callErr, genErr error) {
	if isPdf || isVid {
		if drive == "vault" {
			return nil, false, crypto.ErrVaultLocked, nil
		}
		pattern := "ad-pdf-fb-*.pdf"
		if isVid {
			ext := strings.ToLower(filepath.Ext(node.Name))
			if ext == "" {
				ext = ".mp4"
			}
			pattern = "ad-vid-fb-*" + ext
		}
		tf, fErr := os.CreateTemp("", pattern)
		if fErr != nil {
			return nil, false, fErr, nil
		}
		tmpPath := tf.Name()
		_ = os.Chmod(tmpPath, 0o600)
		defer func() { _ = os.Remove(tmpPath) }()
		var off int64
		for rem := node.SizeBytes; rem > 0 && callErr == nil; {
			if fetchCtx.Err() != nil {
				callErr = fetchCtx.Err()
				break
			}
			chunk, rErr := engine.ReadNodeRangeDB(fetchCtx, db, node, s.blobFetcher, masterKey, off, min(int64(engine.ChunkSize), rem))
			if rErr != nil || len(chunk) == 0 {
				if rErr == nil {
					callErr = io.ErrUnexpectedEOF
				} else {
					callErr = rErr
				}
				break
			}
			if _, wErr := tf.Write(chunk); wErr != nil {
				callErr = wErr
				break
			}
			off += int64(len(chunk))
			rem -= int64(len(chunk))
		}
		_ = tf.Close()
		if callErr == nil {
			if isPdf {
				thumbBytes, genErr = thumbs.ExtractPdfThumbPdftoppm(fetchCtx, tmpPath)
			} else {
				thumbBytes, genErr = thumbs.ExtractVideoThumbFFmpeg(fetchCtx, tmpPath)
			}
			if errors.Is(genErr, context.DeadlineExceeded) || errors.Is(genErr, context.Canceled) {
				callErr = genErr
			}
		}
		return thumbBytes, node.SizeBytes > 3*1024*1024, callErr, genErr
	}

	var buf []byte
	var off int64
	rem := node.SizeBytes
	for rem > 0 && callErr == nil {
		if fetchCtx.Err() != nil {
			callErr = fetchCtx.Err()
			break
		}
		cl := min(int64(engine.ChunkSize), rem)
		chunk, rErr := engine.ReadNodeRangeDB(fetchCtx, db, node, s.blobFetcher, masterKey, off, cl)
		if rErr != nil || len(chunk) == 0 {
			if rErr == nil {
				callErr = io.ErrUnexpectedEOF
			} else {
				callErr = rErr
			}
			break
		}
		buf = append(buf, chunk...)
		if drive == "vault" {
			clear(chunk)
		}
		off += int64(len(chunk))
		rem -= int64(len(chunk))
	}
	largeSrc = len(buf) > 3*1024*1024
	if callErr == nil && len(buf) > 0 {
		maxPixels := int64(thumbs.MaxThumbSourcePixels)
		if lowRAM {
			maxPixels = 16_000_000
		}
		estBytes, _, eErr := thumbs.EstimateImageDecodeBytes(buf)
		if eErr != nil || estBytes <= 0 {
			genErr = eErr
			if genErr == nil {
				genErr = thumbs.ErrThumbTooLarge
			}
		} else if rel, bErr := s.acquireThumbDecodeBudget(fetchCtx, estBytes); bErr == nil {
			thumbBytes, genErr = thumbs.GenerateThumbnailFromBytes(buf, maxPixels)
			rel()
		} else {
			genErr = bErr
		}
		if (genErr != nil || len(thumbBytes) == 0) &&
			!errors.Is(genErr, thumbs.ErrThumbTooLarge) &&
			len(buf) <= 2*1024*1024 && isValidImageMagic(buf) {
			thumbBytes = append([]byte(nil), buf...)
			genErr = nil
		}
	}
	if drive == "vault" {
		clear(buf)
	}
	return thumbBytes, largeSrc, callErr, genErr
}

var (
	ffmpegLookOnce  sync.Once
	ffmpegAvailable bool
	pdfLookOnce     sync.Once
	pdfAvailable    bool
)

func hasFFmpegBinary() bool {
	ffmpegLookOnce.Do(func() {
		_, err := exec.LookPath("ffmpeg")
		ffmpegAvailable = err == nil
	})
	return ffmpegAvailable
}

func hasPdftoppmBinary() bool {
	pdfLookOnce.Do(func() {
		_, err := exec.LookPath("pdftoppm")
		pdfAvailable = err == nil
	})
	return pdfAvailable
}
