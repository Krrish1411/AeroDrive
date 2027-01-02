package crypto

import (
	"bytes"
	"context"
	"io"
	"math"
	"strings"
	"testing"
)

func TestDecryptRangeRejectsInt64Overflow(t *testing.T) {
	mk := make([]byte, VaultKeySize)
	mk[0] = 9
	hdr := ADVCHeader{
		Version:         3,
		PlainBlockSize:  ADVCPlainBlockSize,
		CipherBlockSize: ADVCCipherBlockSz,
	}
	_, err := DecryptRangeWithHeader(
		context.Background(),
		func(_ context.Context, _, _ int64) ([]byte, error) {
			t.Fatalf("fetchCipher should not be called on overflow")
			return nil, nil
		},
		mk,
		hdr,
		math.MaxInt64-10,
		100,
	)
	if err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Fatalf("expected overflow error, got %v", err)
	}
}

func TestADVC0003BindsFlagsAndIsFinal(t *testing.T) {
	mk := make([]byte, VaultKeySize)
	mk[0] = 42
	plain := []byte("hello advc v3 authenticated flags and final block")
	encR, err := NewADVCEncryptReader(bytes.NewReader(plain), mk)
	if err != nil {
		t.Fatalf("NewADVCEncryptReader: %v", err)
	}
	ct, err := io.ReadAll(encR)
	if err != nil {
		t.Fatalf("read cipher: %v", err)
	}
	if string(ct[:8]) != "ADVC0003" {
		t.Fatalf("expected ADVC0003 magic, got %q", ct[:8])
	}
	hdr, err := ParseADVCHeader(ct[:ADVCHeaderSize])
	if err != nil || hdr.Version != 3 {
		t.Fatalf("ParseADVCHeader: hdr=%+v err=%v", hdr, err)
	}
	got, err := DecryptRangeWithHeader(
		context.Background(),
		func(_ context.Context, off, length int64) ([]byte, error) {
			end := off + length
			if end > int64(len(ct)) {
				end = int64(len(ct))
			}
			return ct[off:end], nil
		},
		mk, hdr, 0, int64(len(plain)),
	)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("roundtrip failed: got=%q err=%v", got, err)
	}
	tampered := hdr
	tampered.Flags = 1
	if _, err := DecryptRangeWithHeader(
		context.Background(),
		func(_ context.Context, off, length int64) ([]byte, error) {
			end := off + length
			if end > int64(len(ct)) {
				end = int64(len(ct))
			}
			return ct[off:end], nil
		},
		mk, tampered, 0, int64(len(plain)),
	); err == nil {
		t.Fatalf("expected tampered Header.Flags to fail GCM authentication")
	}
}
