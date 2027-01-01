package tg

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
)

func (b *GotdBlobStore) FetchBlobRange(ctx context.Context, blobID string, offset, length int64) ([]byte, error) {
	if offset < 0 || length <= 0 {
		return nil, fmt.Errorf("tg.gotd.fetchBlobRange: invalid range offset=%d length=%d", offset, length)
	}
	chatID, msgID, err := parseBlobRef(blobID)
	if err != nil {
		return nil, fmt.Errorf("tg.gotd.fetchBlobRange: %w", err)
	}
	apiID, apiHash, err := b.sessionCreds()
	if err != nil {
		return nil, fmt.Errorf("tg.gotd.fetchBlobRange: %w", err)
	}

	out := make([]byte, 0, length)
	wantLen := length
	runFetch := func(runCtx context.Context, client *telegram.Client) error {
		doc, dErr := resolveMessageDocumentWithMeta(runCtx, client.API(), b.metaDB, chatID, int(msgID))
		if dErr != nil {
			return dErr
		}
		loc := &tg.InputDocumentFileLocation{
			ID:            doc.ID,
			AccessHash:    doc.AccessHash,
			FileReference: doc.FileReference,
		}
		end := offset + length
		if doc.Size > 0 && end > doc.Size {
			end = doc.Size
		}
		wantLen = max(int64(0), end-offset)
		if wantLen == 0 {
			return nil
		}
		aligned := (offset / gotdChunkAlign) * gotdChunkAlign
		for cur := aligned; cur < end; cur += gotdChunkAlign {
			res, fErr := uploadGetFileWithMigrate(runCtx, client, loc, cur, int(gotdChunkAlign))
			if fErr != nil && strings.Contains(fErr.Error(), "FILE_REFERENCE_EXPIRED") {
				invalidateCachedDocument(chatID, int(msgID))
				if freshDoc, rErr := resolveMessageDocumentWithMeta(runCtx, client.API(), b.metaDB, chatID, int(msgID)); rErr == nil {
					loc.FileReference = freshDoc.FileReference
					res, fErr = uploadGetFileWithMigrate(runCtx, client, loc, cur, int(gotdChunkAlign))
				}
			}
			if fErr != nil {
				return fErr
			}
			uf, ok := res.(*tg.UploadFile)
			if !ok || len(uf.Bytes) == 0 {
				break
			}
			sStart := max(int64(0), offset-cur)
			sEnd := min(int64(len(uf.Bytes)), end-cur)
			if sStart < sEnd {
				out = append(out, uf.Bytes[sStart:sEnd]...)
			}
			if int64(len(uf.Bytes)) < gotdChunkAlign {
				break
			}
		}
		return nil
	}
	var runErr error
	if b.userClient != nil {
		runErr = b.userClient.Run(ctx, runFetch)
	} else {
		client := b.newClient(apiID, apiHash)
		runErr = client.Run(ctx, func(runCtx context.Context) error { return runFetch(runCtx, client) })
	}
	if runErr != nil {
		return nil, fmt.Errorf("tg.gotd.fetchBlobRange: %w", runErr)
	}
	if int64(len(out)) != wantLen {
		return nil, fmt.Errorf("tg.gotd.fetchBlobRange: short read (got %d, want %d): %w", len(out), wantLen, io.ErrUnexpectedEOF)
	}
	return out, nil
}

// CommitVolume streams an archive/vault volume into Telegram storage and returns its permanent IDs.
