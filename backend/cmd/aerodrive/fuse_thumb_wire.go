package main

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"strings"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/api"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const maxFuseThumbSrcBytes = 25 * 1024 * 1024

func makeFuseThumbHook(
	ctx context.Context,
	normalDB *vfs.NormalDB,
	vaultDB *vfs.VaultDB,
	vaultHolder *crypto.VaultKeyHolder,
	vaultEpochFn func() uint64,
	blobStore *tg.GotdBlobStore,
	thumbCache *thumbs.ThumbCache,
	thumbSyncer *tg.ThumbSyncer,
	getSrv func() *api.Server,
) func(drive, nodeID string) {
	return func(drive, nodeID string) {
		tCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		broadcast := func() {
			if s := getSrv(); s != nil {
				s.Hub().Broadcast("drive.refresh", map[string]any{"drive": drive, "node_id": nodeID, "reason": "fuse_thumb", "updated_at": time.Now().Unix()})
			}
		}
		defer broadcast()

		var db *sql.DB
		var masterKey []byte
		var startEpoch uint64
		if drive == "vault" {
			if vaultDB == nil || vaultHolder == nil || !vaultDB.IsUnlocked() {
				return
			}
			if vaultEpochFn != nil {
				startEpoch = vaultEpochFn()
			}
			var err error
			db, err = vaultDB.DB()
			if err != nil {
				return
			}
			mk, err := vaultHolder.CopyKey()
			if err != nil {
				return
			}
			masterKey = mk
			defer clear(masterKey)
		} else if normalDB != nil {
			db = normalDB.DB()
		}
		if db == nil || blobStore == nil {
			return
		}

		node, err := vfs.GetNode(tCtx, db, nodeID)
		if err != nil || node.BlobID == nil || node.SizeBytes <= 0 || node.SizeBytes > maxFuseThumbSrcBytes {
			return
		}
		isPdf := node.MimeType == "application/pdf" || strings.HasSuffix(strings.ToLower(node.Name), ".pdf")
		isImg := node.Category == "photo" || strings.HasPrefix(node.MimeType, "image/")
		if !isPdf && !isImg {
			return
		}

		var buf bytes.Buffer
		if drive == "vault" {
			defer func() { clear(buf.Bytes()) }()
		}
		for off := int64(0); off < node.SizeBytes; {
			cl := min(int64(engine.ChunkSize), node.SizeBytes-off)
			chunk, rErr := engine.ReadNodeRange(tCtx, node, blobStore, masterKey, off, cl)
			if rErr != nil || len(chunk) == 0 {
				return
			}
			buf.Write(chunk)
			if drive == "vault" {
				clear(chunk)
			}
			off += int64(len(chunk))
		}

		var thumb []byte
		if isPdf && drive == "vault" {
			thumb, _ = thumbs.ExtractPdfThumbPdftoppmRAM(tCtx, buf.Bytes())
		} else if isPdf {
			tf, fErr := os.CreateTemp("", "aerodrive-fuse-thumb-*.pdf")
			if fErr != nil {
				return
			}
			tmpPath := tf.Name()
			_ = os.Chmod(tmpPath, 0o600)
			defer func() { _ = os.Remove(tmpPath) }()
			_, wErr := tf.Write(buf.Bytes())
			_ = tf.Close()
			if wErr != nil {
				return
			}
			thumb, _ = thumbs.ExtractPdfThumbPdftoppm(tCtx, tmpPath)
		} else {
			thumb, _ = thumbs.GenerateThumbnailRAM(bytes.NewReader(buf.Bytes()))
		}
		if drive == "vault" {
			clear(buf.Bytes())
		}
		if len(thumb) == 0 {
			return
		}
		if drive == "vault" {
			defer clear(thumb)
			if (vaultEpochFn != nil && vaultEpochFn() != startEpoch) || vaultHolder == nil || !vaultHolder.IsUnlocked() || vaultDB == nil || !vaultDB.IsUnlocked() {
				return
			}
			if thumbCache != nil {
				thumbCache.Put(drive, nodeID, append([]byte(nil), thumb...))
			}
			if (vaultEpochFn != nil && vaultEpochFn() != startEpoch) || !vaultHolder.IsUnlocked() || !vaultDB.IsUnlocked() {
				if thumbCache != nil {
					thumbCache.WipeVaultCache()
				}
				return
			}
			// Keep thumb_size = 0 for unsynced Vault thumbs generated via FUSE hook so rebuild/sync never assumes a remote blob exists.
			_, _ = db.ExecContext(tCtx, `UPDATE nodes SET thumb_blob_id = NULL, thumb_offset = 0, thumb_size = 0, updated_at = ? WHERE id = ?`, time.Now().Unix(), nodeID)
			broadcast()
			return
		}
		if thumbCache != nil {
			thumbCache.Put(drive, nodeID, append([]byte(nil), thumb...))
		}
		_, _ = db.ExecContext(tCtx, `UPDATE nodes SET thumb_blob_id = NULL, thumb_offset = 0, thumb_size = ?, updated_at = ? WHERE id = ?`, len(thumb), time.Now().Unix(), nodeID)
		if thumbSyncer != nil {
			thumbSyncer.SyncThumbnail(tCtx, drive, nodeID, thumb)
		}
		broadcast()
	}
}
