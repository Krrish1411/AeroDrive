package engine

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type noopRangeFetcher struct{}

func (noopRangeFetcher) FetchBlobRange(context.Context, string, int64, int64) ([]byte, error) {
	return nil, errors.New("should not fetch")
}

func TestReadNodeRangeEnforcesMaxBytes(t *testing.T) {
	blobID := "1:1"
	node := vfs.Node{
		ID:        "n1",
		NodeType:  "file",
		BlobID:    &blobID,
		SizeBytes: maxReadRangeBytes + 1024,
	}
	_, err := ReadNodeRange(context.Background(), node, noopRangeFetcher{}, nil, 0, maxReadRangeBytes+1)
	if err == nil {
		t.Fatalf("expected ReadNodeRange to reject range > maxReadRangeBytes")
	}
}

type fakeUploadItem struct {
	name string
	size int64
	data []byte
}

func (f fakeUploadItem) Name() string          { return f.name }
func (f fakeUploadItem) RelPath() string       { return f.name }
func (f fakeUploadItem) Size() int64           { return f.size }
func (f fakeUploadItem) ClientThumbWebP() []byte { return nil }
func (f fakeUploadItem) Open() (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(f.data)), nil
}

func TestStreamZipVolumesRejectsOverflowAndTruncation(t *testing.T) {
	// Negative or overflowing Size() must fail with ErrFileExceedsZipVolume.
	for _, sz := range []int64{-1, math.MaxInt64 - 10, DefaultZipVolumeMaxBytes} {
		err := StreamZipVolumes(context.Background(), []UploadItem{fakeUploadItem{name: "big.txt", size: sz}}, DefaultZipVolumeMaxBytes, func(context.Context, int, io.Reader, func() ([]ZipEntryMeta, int64, error)) error {
			return nil
		})
		if !errors.Is(err, ErrFileExceedsZipVolume) {
			t.Fatalf("size=%d: expected ErrFileExceedsZipVolume, got %v", sz, err)
		}
	}

	// Oversized DEFLATE entry claiming smaller Size() must fail instead of silently truncating.
	payload := bytes.Repeat([]byte("a"), 2048)
	err := StreamZipVolumes(context.Background(), []UploadItem{fakeUploadItem{name: "a.txt", size: 100, data: payload}}, 1024, func(ctx context.Context, _ int, r io.Reader, finalize func() ([]ZipEntryMeta, int64, error)) error {
		_, _ = io.Copy(io.Discard, r)
		_, _, ferr := finalize()
		return ferr
	})
	if !errors.Is(err, ErrFileExceedsZipVolume) {
		t.Fatalf("expected ErrFileExceedsZipVolume on oversized DEFLATE entry, got %v", err)
	}
}
