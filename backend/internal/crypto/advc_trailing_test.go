package crypto

import (
	"bytes"
	"context"
	"io"
	"testing"
)

func TestDecryptRangeNonAlignedTrailingBlock(t *testing.T) {
	ctx := context.Background()
	mk := bytes.Repeat([]byte{0x5A}, VaultKeySize)
	plain := make([]byte, 100_000) // non-multiple of 64 KiB (65536)
	for i := range plain {
		plain[i] = byte((i * 31) % 251)
	}

	encR, err := NewADVCEncryptReader(bytes.NewReader(plain), mk)
	if err != nil {
		t.Fatalf("NewADVCEncryptReader: %v", err)
	}
	ciphertext, err := io.ReadAll(encR)
	if err != nil {
		t.Fatalf("read ciphertext: %v", err)
	}
	hdr, err := ParseADVCHeader(ciphertext[:ADVCHeaderSize])
	if err != nil {
		t.Fatalf("ParseADVCHeader: %v", err)
	}

	// Simulate Telegram clamping at EOF (doc.Size == len(ciphertext)).
	fetchClamped := func(_ context.Context, offset, length int64) ([]byte, error) {
		if offset < 0 || offset >= int64(len(ciphertext)) {
			return nil, io.ErrUnexpectedEOF
		}
		end := offset + length
		if end > int64(len(ciphertext)) {
			end = int64(len(ciphertext))
		}
		cp := make([]byte, end-offset)
		copy(cp, ciphertext[offset:end])
		return cp, nil
	}

	ranges := []struct{ off, ln int64 }{
		{0, 1024},         // first block
		{60_000, 10_000},  // straddling 64 KiB boundary
		{90_000, 10_000},  // final trailing block up to exact EOF
	}
	for _, rg := range ranges {
		got, dErr := DecryptRangeWithHeader(ctx, fetchClamped, mk, hdr, rg.off, rg.ln)
		if dErr != nil {
			t.Fatalf("range [%d, +%d) failed: %v", rg.off, rg.ln, dErr)
		}
		want := plain[rg.off : rg.off+rg.ln]
		if !bytes.Equal(got, want) {
			t.Fatalf("range [%d, +%d) mismatch", rg.off, rg.ln)
		}
	}
}
