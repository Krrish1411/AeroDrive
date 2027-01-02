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

// groupRepackEntriesByOffset deduplicates zip_entry nodes sharing the same zip_offset
// (created by copying entries within a volume) so each payload is streamed once.
func groupRepackEntriesByOffset(nodes []vfs.Node) (unique []vfs.Node, nodeIDsByGroup [][]string) {
	idxByOffset := make(map[int64]int, len(nodes))
	for _, n := range nodes {
		if idx, exists := idxByOffset[n.ZipOffset]; exists {
			nodeIDsByGroup[idx] = append(nodeIDsByGroup[idx], n.ID)
			continue
		}
		idxByOffset[n.ZipOffset] = len(unique)
		unique = append(unique, n)
		nodeIDsByGroup = append(nodeIDsByGroup, []string{n.ID})
	}
	return unique, nodeIDsByGroup
}

type repackEntryItem struct {
	node      vfs.Node
	ctx       context.Context
	fetcher   BlobRangeFetcher
	masterKey []byte
}

func (r *repackEntryItem) Name() string            { return r.node.Name }
func (r *repackEntryItem) RelPath() string         { return r.node.ID + "/" + r.node.Name }
func (r *repackEntryItem) Size() int64             { return r.node.SizeBytes }
func (r *repackEntryItem) ClientThumbWebP() []byte { return nil }
func (r *repackEntryItem) Open() (io.ReadCloser, error) {
	return &chunkedNodeReader{
		ctx:       r.ctx,
		node:      r.node,
		fetcher:   r.fetcher,
		masterKey: r.masterKey,
	}, nil
}

// chunkedNodeReader streams a node in bounded 512 KB reads without loading the whole file into RAM.
type chunkedNodeReader struct {
	ctx       context.Context
	node      vfs.Node
	fetcher   BlobRangeFetcher
	masterKey []byte
	offset    int64
	buf       []byte
	pos       int
}

func (c *chunkedNodeReader) Read(p []byte) (int, error) {
	if c.pos < len(c.buf) {
		n := copy(p, c.buf[c.pos:])
		c.pos += n
		if c.pos == len(c.buf) {
			if len(c.masterKey) > 0 {
				clear(c.buf)
			}
			c.buf = nil
			c.pos = 0
		}
		return n, nil
	}
	if c.offset >= c.node.SizeBytes {
		return 0, io.EOF
	}
	want := int64(ChunkSize)
	if rem := c.node.SizeBytes - c.offset; rem < want {
		want = rem
	}
	data, err := ReadNodeRange(c.ctx, c.node, c.fetcher, c.masterKey, c.offset, want)
	if err != nil {
		return 0, err
	}
	if len(data) == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	c.offset += int64(len(data))
	c.buf = data
	c.pos = 0
	n := copy(p, c.buf)
	c.pos = n
	if c.pos == len(c.buf) {
		if len(c.masterKey) > 0 {
			clear(c.buf)
		}
		c.buf = nil
		c.pos = 0
	}
	return n, nil
}

func (c *chunkedNodeReader) Close() error {
	if len(c.masterKey) > 0 && len(c.buf) > 0 {
		clear(c.buf)
	}
	c.buf = nil
	c.pos = 0
	return nil
}
