package crypto

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"fmt"
	"math"
)

// DecryptRange performs O(1) random-access decryption of [plainOffset, plainOffset+plainLen)
// from an ADVC v2 encrypted file via fetchCipher(cipherOffset, cipherLen).
func DecryptRange(
	ctx context.Context,
	fetchCipher func(ctx context.Context, offset, length int64) ([]byte, error),
	masterKey []byte,
	plainOffset, plainLen int64,
) ([]byte, error) {
	if len(masterKey) != VaultKeySize {
		return nil, fmt.Errorf("crypto.advc.decryptRange: invalid master key length")
	}
	hdrRaw, err := fetchCipher(ctx, 0, ADVCHeaderSize)
	if err != nil {
		return nil, fmt.Errorf("crypto.advc.decryptRange: fetch header: %w", err)
	}
	hdr, err := ParseADVCHeader(hdrRaw)
	if err != nil {
		return nil, err
	}
	if plainLen == 0 {
		return []byte{}, nil
	}
	return DecryptRangeWithHeader(ctx, fetchCipher, masterKey, hdr, plainOffset, plainLen)
}

// DecryptRangeWithHeader performs O(1) random-access decryption using a pre-parsed ADVCHeader,
// avoiding redundant offset-0 header downloads on every video streaming chunk.
func DecryptRangeWithHeader(
	ctx context.Context,
	fetchCipher func(ctx context.Context, offset, length int64) ([]byte, error),
	masterKey []byte,
	hdr ADVCHeader,
	plainOffset, plainLen int64,
) ([]byte, error) {
	if len(masterKey) != VaultKeySize {
		return nil, fmt.Errorf("crypto.advc.decryptRange: invalid master key length")
	}
	if plainOffset < 0 || plainLen < 0 {
		return nil, fmt.Errorf("crypto.advc.decryptRange: negative offset/length")
	}
	if plainLen > math.MaxInt64-plainOffset {
		return nil, fmt.Errorf("crypto.advc.decryptRange: offset+length overflow")
	}
	if plainLen == 0 {
		return []byte{}, nil
	}

	startBlock := uint64(plainOffset / ADVCPlainBlockSize)
	endBlock := uint64((plainOffset + plainLen - 1) / ADVCPlainBlockSize)
	if startBlock > math.MaxUint32 || endBlock > math.MaxUint32 {
		return nil, fmt.Errorf("crypto.advc.decryptRange: block index overflow")
	}
	if int64(startBlock) > (math.MaxInt64-ADVCHeaderSize)/ADVCCipherBlockSz {
		return nil, fmt.Errorf("crypto.advc.decryptRange: cipherStart overflow")
	}
	blockCount := int64(endBlock - startBlock + 1)
	cipherStart := int64(ADVCHeaderSize) + int64(startBlock)*ADVCCipherBlockSz
	if blockCount > (math.MaxInt64-cipherStart)/ADVCCipherBlockSz {
		return nil, fmt.Errorf("crypto.advc.decryptRange: cipherLen overflow")
	}
	cipherLen := blockCount * ADVCCipherBlockSz

	fileKey, err := deriveFileKey(masterKey, hdr.FileSalt[:])
	if err != nil {
		return nil, err
	}
	defer clear(fileKey)

	block, err := aes.NewCipher(fileKey)
	if err != nil {
		return nil, fmt.Errorf("crypto.advc.decryptRange: aes: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypto.advc.decryptRange: gcm: %w", err)
	}

	cipherBytes, err := fetchCipher(ctx, cipherStart, cipherLen)
	if err != nil {
		return nil, fmt.Errorf("crypto.advc.decryptRange: fetch blocks: %w", err)
	}
	defer clear(cipherBytes)

	out := make([]byte, 0, plainLen)
	for b := startBlock; b <= endBlock; b++ {
		relStart := int64(b-startBlock) * ADVCCipherBlockSz
		if relStart >= int64(len(cipherBytes)) {
			clear(out)
			return nil, fmt.Errorf("crypto.advc.decryptRange: truncated ciphertext at block %d: %w", b, ErrVaultTampered)
		}
		relEnd := relStart + ADVCCipherBlockSz
		if relEnd > int64(len(cipherBytes)) {
			relEnd = int64(len(cipherBytes))
		}
		ct := cipherBytes[relStart:relEnd]
		if b > math.MaxUint32 {
			clear(out)
			return nil, fmt.Errorf("crypto.advc.decryptRange: block index overflow")
		}
		nonce := makeBlockNonce(hdr.NoncePrefix, uint32(b))
		isFinal := len(ct) < ADVCCipherBlockSz
		aad := makeBlockAADForHeader(hdr, b, isFinal)

		plainBlock, err := aead.Open(nil, nonce, ct, aad)
		if err != nil {
			clear(out)
			return nil, fmt.Errorf("crypto.advc.decryptRange: block %d: %w", b, ErrVaultTampered)
		}

		sliceStart := int64(0)
		if b == startBlock {
			sliceStart = plainOffset % ADVCPlainBlockSize
		}
		sliceEnd := int64(len(plainBlock))
		if b == endBlock {
			wantEnd := (plainOffset + plainLen - int64(b)*ADVCPlainBlockSize)
			if wantEnd < sliceEnd {
				sliceEnd = wantEnd
			}
		}
		if sliceStart < sliceEnd {
			out = append(out, plainBlock[sliceStart:sliceEnd]...)
		}
		clear(plainBlock)
	}
	return out, nil
}
