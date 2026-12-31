package engine

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type mpMemBlobFetcher struct {
	blobs map[string][]byte
}

func (m *mpMemBlobFetcher) FetchBlobRange(_ context.Context, blobID string, offset, length int64) ([]byte, error) {
	data := m.blobs[blobID]
	if offset >= int64(len(data)) {
		return []byte{}, nil
	}
	end := min(int64(len(data)), offset+length)
	cp := make([]byte, end-offset)
	copy(cp, data[offset:end])
	return cp, nil
}

func TestReadNodeRangeDBMultiPartNormalAndVault(t *testing.T) {
	ClearMultiPartCache()
	ClearVaultHeaderCache()
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "mp_read.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	part1Plain := make([]byte, 200*1024)
	part2Plain := make([]byte, 150*1024)
	for i := range part1Plain {
		part1Plain[i] = byte(i % 251)
	}
	for i := range part2Plain {
		part2Plain[i] = byte((i + 77) % 241)
	}
	fullPlain := append(append([]byte(nil), part1Plain...), part2Plain...)

	// 1. Normal plaintext 2-part merge + cross-boundary seek [180KB .. 230KB).
	nGrp := "grp-normal"
	_, err = vfs.ApplyTelegramRebuild(ctx, db, "normal", []vfs.RebuiltMessage{
		{MsgID: 1, ChannelID: 1, TopicID: 2, FileName: "big.bin", SizeBytes: int64(len(part1Plain)), BlobKind: "individual", NodeID: "np-0", ParentID: vfs.NormalRootID, PartIdx: 1, PartTot: 2, PartGrp: nGrp},
		{MsgID: 2, ChannelID: 1, TopicID: 2, FileName: "big.bin.part002", SizeBytes: int64(len(part2Plain)), BlobKind: "individual", NodeID: "np-1", ParentID: vfs.NormalRootID, PartIdx: 2, PartTot: 2, PartGrp: nGrp},
	}, nil)
	if err != nil {
		t.Fatalf("rebuild normal: %v", err)
	}
	nNode, err := vfs.GetNode(ctx, db, "np-0")
	if err != nil {
		t.Fatalf("get np-0: %v", err)
	}
	nf := &mpMemBlobFetcher{blobs: map[string][]byte{"1:1": part1Plain, "1:2": part2Plain}}
	gotFull, err := ReadNodeRangeDB(ctx, db, nNode, nf, nil, 0, int64(len(fullPlain)))
	if err != nil || !bytes.Equal(gotFull, fullPlain) {
		t.Fatalf("normal full merge mismatch (err=%v, len=%d)", err, len(gotFull))
	}
	seekOff, seekLen := int64(180*1024), int64(50*1024)
	gotSeek, err := ReadNodeRangeDB(ctx, db, nNode, nf, nil, seekOff, seekLen)
	if err != nil || !bytes.Equal(gotSeek, fullPlain[seekOff:seekOff+seekLen]) {
		t.Fatalf("normal cross-boundary seek mismatch (err=%v, len=%d)", err, len(gotSeek))
	}

	// 2. Vault ADVC-encrypted 2-part merge + cross-boundary seek.
	mk := bytes.Repeat([]byte{0x5A}, crypto.VaultKeySize)
	enc1R, _ := crypto.NewADVCEncryptReader(bytes.NewReader(part1Plain), mk)
	enc2R, _ := crypto.NewADVCEncryptReader(bytes.NewReader(part2Plain), mk)
	enc1, _ := io.ReadAll(enc1R)
	enc2, _ := io.ReadAll(enc2R)
	vGrp := "grp-vault"
	_, err = vfs.ApplyTelegramRebuild(ctx, db, "vault", []vfs.RebuiltMessage{
		{MsgID: 10, ChannelID: 2, TopicID: 3, FileName: "secret.mkv", SizeBytes: int64(len(part1Plain)), BlobKind: "vault_volume", IsEncrypted: true, NodeID: "vp-0", ParentID: vfs.VaultRootID, PartIdx: 1, PartTot: 2, PartGrp: vGrp},
		{MsgID: 11, ChannelID: 2, TopicID: 3, FileName: "secret.mkv.part002", SizeBytes: int64(len(part2Plain)), BlobKind: "vault_volume", IsEncrypted: true, NodeID: "vp-1", ParentID: vfs.VaultRootID, PartIdx: 2, PartTot: 2, PartGrp: vGrp},
	}, nil)
	if err != nil {
		t.Fatalf("rebuild vault: %v", err)
	}
	vNode, err := vfs.GetNode(ctx, db, "vp-0")
	if err != nil {
		t.Fatalf("get vp-0: %v", err)
	}
	vf := &mpMemBlobFetcher{blobs: map[string][]byte{"2:10": enc1, "2:11": enc2}}
	gotVSeek, err := ReadNodeRangeDB(ctx, db, vNode, vf, mk, seekOff, seekLen)
	if err != nil || !bytes.Equal(gotVSeek, fullPlain[seekOff:seekOff+seekLen]) {
		t.Fatalf("vault cross-boundary seek mismatch (err=%v, len=%d)", err, len(gotVSeek))
	}
}
