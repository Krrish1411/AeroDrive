package thumbs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
)

const (
	ATPHeaderSize       = 12 // 8-byte magic + 4-byte uint32 count
	MaxPackItems        = 80
	MaxPackBytes        = 1 * 1024 * 1024 // 1 MB
	DefaultPackIdleWait = 15 * time.Second
)

var (
	atpMagic       = []byte("ATPK_V1\x00")
	ErrCorruptPack = errors.New("ERR_CORRUPT_THUMB_PACK")
)

// ThumbItem is a single queued thumbnail awaiting batch packing into an .atp/.vatp container.
type ThumbItem struct {
	NodeID string
	Data   []byte
	Offset int64
	Size   int64
}

// BuiltPack holds a finalized .atp (plaintext) or .vatp (ADVC v2 encrypted) thumbnail container.
type BuiltPack struct {
	Entries   []ThumbItem
	Payload   []byte
	RawSize   int64
	Encrypted bool
}

// PackBuilder buffers up to 80 thumbnails or 1 MB in RAM before sealing one .atp/.vatp pack.
type PackBuilder struct {
	mu      sync.Mutex
	items   []ThumbItem
	bytes   int64
	onFlush func(pack BuiltPack) error
}

// NewPackBuilder constructs a PackBuilder that seals packs via onFlush.
func NewPackBuilder(onFlush func(pack BuiltPack) error) *PackBuilder {
	return &PackBuilder{onFlush: onFlush}
}

// Add appends a thumbnail and automatically flushes if count >= 80 or bytes >= 1 MB.
func (b *PackBuilder) Add(nodeID string, data []byte, masterKey []byte) (flushed bool, err error) {
	if len(data) > MaxPackBytes {
		return false, fmt.Errorf("thumbs.packBuilder: item exceeds MaxPackBytes (%d > %d)", len(data), MaxPackBytes)
	}
	copied := make([]byte, len(data))
	copy(copied, data)

	b.mu.Lock()
	b.items = append(b.items, ThumbItem{
		NodeID: nodeID,
		Data:   copied,
		Size:   int64(len(copied)),
	})
	b.bytes += int64(len(copied))
	shouldFlush := len(b.items) >= MaxPackItems || b.bytes >= MaxPackBytes
	b.mu.Unlock()

	if !shouldFlush {
		return false, nil
	}
	return true, b.Flush(masterKey)
}

// Flush builds the .atp (or ADVC v2 encrypted .vatp when masterKey is provided) and calls onFlush.
func (b *PackBuilder) Flush(masterKey []byte) error {
	b.mu.Lock()
	if len(b.items) == 0 {
		b.mu.Unlock()
		return nil
	}
	batch := b.items
	b.items = nil
	b.bytes = 0
	b.mu.Unlock()

	pack, err := BuildPack(batch, masterKey)
	if err != nil {
		b.requeueBatch(batch)
		return err
	}
	if b.onFlush != nil {
		if err := b.onFlush(pack); err != nil {
			if pack.Encrypted {
				clear(pack.Payload)
			}
			b.requeueBatch(batch)
			return err
		}
	}
	if pack.Encrypted {
		for i := range batch {
			clear(batch[i].Data)
		}
	}
	return nil
}

func (b *PackBuilder) requeueBatch(batch []ThumbItem) {
	if len(batch) == 0 {
		return
	}
	var batchBytes int64
	for _, it := range batch {
		batchBytes += int64(len(it.Data))
	}
	b.mu.Lock()
	b.items = append(batch, b.items...)
	b.bytes += batchBytes
	b.mu.Unlock()
}

// BuildPack encodes items into ATPK_V1\x00 + uint32(count) + concatenated raw thumbnail bytes.
// If masterKey (32 bytes) is provided, the resulting pack is encrypted with ADVC v2 (.vatp).
func BuildPack(items []ThumbItem, masterKey []byte) (BuiltPack, error) {
	var raw bytes.Buffer
	var hdr [ATPHeaderSize]byte
	copy(hdr[0:8], atpMagic)
	binary.BigEndian.PutUint32(hdr[8:12], uint32(len(items)))
	raw.Write(hdr[:])

	entries := make([]ThumbItem, len(items))
	offset := int64(ATPHeaderSize)
	for i, it := range items {
		raw.Write(it.Data)
		entries[i] = ThumbItem{
			NodeID: it.NodeID,
			Offset: offset,
			Size:   int64(len(it.Data)),
		}
		offset += int64(len(it.Data))
	}

	rawBytes := raw.Bytes()
	if len(masterKey) > 0 && len(masterKey) != crypto.VaultKeySize {
		clear(rawBytes)
		return BuiltPack{}, fmt.Errorf("thumbs.buildPack: invalid vault masterKey length %d", len(masterKey))
	}
	if len(masterKey) == crypto.VaultKeySize {
		encR, err := crypto.NewADVCEncryptReader(bytes.NewReader(rawBytes), masterKey)
		if err != nil {
			clear(rawBytes)
			return BuiltPack{}, fmt.Errorf("thumbs.buildPack: advc encrypt: %w", err)
		}
		maxEnc := int64(MaxPackBytes) + 1024*1024
		encBytes, err := io.ReadAll(io.LimitReader(encR, maxEnc+1))
		clear(rawBytes)
		if err != nil {
			return BuiltPack{}, fmt.Errorf("thumbs.buildPack: read encrypted: %w", err)
		}
		if int64(len(encBytes)) > maxEnc {
			clear(encBytes)
			return BuiltPack{}, fmt.Errorf("thumbs.buildPack: encrypted pack exceeds %d bytes", maxEnc)
		}
		return BuiltPack{
			Entries:   entries,
			Payload:   encBytes,
			RawSize:   int64(len(rawBytes)),
			Encrypted: true,
		}, nil
	}

	return BuiltPack{
		Entries:   entries,
		Payload:   rawBytes,
		RawSize:   int64(len(rawBytes)),
		Encrypted: false,
	}, nil
}

// ExtractFromPack validates the ATPK_V1\x00 header and returns the slice at [offset, offset+size).
// Headerless rolling packs use StripPackFooter / direct range validation via validRange.
func ExtractFromPack(packBytes []byte, offset, size int64) ([]byte, error) {
	if len(packBytes) < ATPHeaderSize || !bytes.Equal(packBytes[0:8], atpMagic) {
		return nil, fmt.Errorf("thumbs.extract: %w", ErrCorruptPack)
	}
	if size <= 0 || offset < ATPHeaderSize || !validRange(offset, size, int64(len(packBytes))) {
		return nil, fmt.Errorf("thumbs.extract: bounds out of range: %w", ErrCorruptPack)
	}
	out := make([]byte, size)
	copy(out, packBytes[offset:offset+size])
	return out, nil
}
