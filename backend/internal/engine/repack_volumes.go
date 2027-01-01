package engine

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

var ErrRepackHasTrashedEntries = errors.New("ERR_REPACK_HAS_TRASHED: volume still contains trashed files within 30-day recovery window; pass purge_trashed=true to permanently remove them")

type RollbackVolumesFunc func(ctx context.Context, refs []vfs.TelegramBlobRef)

// RepackOptions controls trash-entry purging and Telegram rollback for repack calls.
type RepackOptions struct {
	PurgeTrashed bool
	Rollback     RollbackVolumesFunc
}

func resolveRepackOpts(opts []RepackOptions) RepackOptions {
	if len(opts) > 0 {
		return opts[0]
	}
	return RepackOptions{}
}

type packedRepackVolume struct {
	BlobID     string
	ChannelID  int64
	TopicID    int64
	MessageID  int64
	BlobSize   int64
	Entries    []ZipEntryMeta
	StartIndex int
}

func streamRepackVolumes(
	ctx context.Context,
	items []UploadItem,
	kind string,
	isEncrypted int,
	masterKey []byte,
	commitVol VolumeCommitFunc,
	wrapReader func(io.Reader) io.Reader,
) ([]packedRepackVolume, error) {
	var volumes []packedRepackVolume
	cursor := 0
	err := StreamZipVolumes(ctx, items, DefaultZipVolumeMaxBytes, func(cCtx context.Context, _ int, r io.Reader, finalize func() ([]ZipEntryMeta, int64, error)) error {
		uploadReader := r
		if wrapReader != nil {
			uploadReader = wrapReader(uploadReader)
		}
		if isEncrypted == 1 {
			encReader, encErr := crypto.NewADVCEncryptReader(uploadReader, masterKey)
			if encErr != nil {
				return fmt.Errorf("engine.repack: advc encrypt: %w", encErr)
			}
			uploadReader = encReader
		}
		newBlobID, chID, topicID, msgID, cErr := commitVol(cCtx, kind, uploadReader)
		if cErr != nil {
			return fmt.Errorf("engine.repack: commit volume: %w", cErr)
		}
		if newBlobID == "" {
			newBlobID = uuid.NewString()
		}
		entries, plainSize, fErr := finalize()
		if fErr != nil {
			volumes = append(volumes, packedRepackVolume{BlobID: newBlobID, ChannelID: chID, TopicID: topicID, MessageID: msgID})
			return fErr
		}
		blobSize := plainSize
		if isEncrypted == 1 {
			blobSize = crypto.EncryptedSize(plainSize)
		}
		volumes = append(volumes, packedRepackVolume{
			BlobID: newBlobID, ChannelID: chID, TopicID: topicID, MessageID: msgID,
			BlobSize: blobSize, Entries: entries, StartIndex: cursor,
		})
		cursor += len(entries)
		return nil
	})
	return volumes, err
}

func volumeTelegramRefs(vols []packedRepackVolume, kind string) []vfs.TelegramBlobRef {
	out := make([]vfs.TelegramBlobRef, 0, len(vols))
	for _, v := range vols {
		if v.ChannelID != 0 && v.MessageID > 0 {
			out = append(out, vfs.TelegramBlobRef{
				BlobID: v.BlobID, Kind: kind,
				ChannelID: v.ChannelID, TopicID: v.TopicID, MessageID: v.MessageID,
			})
		}
	}
	return out
}
