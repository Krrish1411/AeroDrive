package crypto

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"

	"golang.org/x/crypto/hkdf"
)

const (
	ADVCHeaderSize     = 64
	ADVCPlainBlockSize = 65536 // 64 KB
	ADVCTagSize        = 16
	ADVCCipherBlockSz  = ADVCPlainBlockSize + ADVCTagSize // 65552 B
	ADVCSaltSize       = 32
	ADVCNoncePrefixSz  = 8
	advcHKDFInfo       = "aerodrive-advc-v2"
)

var advcMagic = []byte("ADVC0002")

// ADVCHeader is the parsed 64-byte header at the start of every .vault file.
type ADVCHeader struct {
	PlainBlockSize  uint32
	CipherBlockSize uint32
	FileSalt        [ADVCSaltSize]byte
	NoncePrefix     [ADVCNoncePrefixSz]byte
	Flags           uint64
}

// EncodeADVCHeader serializes h into exactly 64 bytes.
func EncodeADVCHeader(h ADVCHeader) [ADVCHeaderSize]byte {
	var out [ADVCHeaderSize]byte
	copy(out[0:8], advcMagic)
	binary.BigEndian.PutUint32(out[8:12], h.PlainBlockSize)
	binary.BigEndian.PutUint32(out[12:16], h.CipherBlockSize)
	copy(out[16:48], h.FileSalt[:])
	copy(out[48:56], h.NoncePrefix[:])
	binary.BigEndian.PutUint64(out[56:64], h.Flags)
	return out
}

// ParseADVCHeader validates and parses the 64-byte ADVC v2 header.
func ParseADVCHeader(raw []byte) (ADVCHeader, error) {
	if len(raw) < ADVCHeaderSize || !bytes.Equal(raw[0:8], advcMagic) {
		return ADVCHeader{}, fmt.Errorf("crypto.advc.parseHeader: %w", ErrVaultTampered)
	}
	h := ADVCHeader{
		PlainBlockSize:  binary.BigEndian.Uint32(raw[8:12]),
		CipherBlockSize: binary.BigEndian.Uint32(raw[12:16]),
		Flags:           binary.BigEndian.Uint64(raw[56:64]),
	}
	if h.PlainBlockSize != ADVCPlainBlockSize || h.CipherBlockSize != ADVCCipherBlockSz {
		return ADVCHeader{}, fmt.Errorf("crypto.advc.parseHeader: unexpected block sizes: %w", ErrVaultTampered)
	}
	copy(h.FileSalt[:], raw[16:48])
	copy(h.NoncePrefix[:], raw[48:56])
	return h, nil
}

// EncryptedSize returns the exact ADVC v2 ciphertext file size for plainSize bytes.
func EncryptedSize(plainSize int64) int64 {
	if plainSize <= 0 {
		return ADVCHeaderSize
	}
	fullBlocks := plainSize / ADVCPlainBlockSize
	rem := plainSize % ADVCPlainBlockSize
	total := int64(ADVCHeaderSize) + fullBlocks*ADVCCipherBlockSz
	if rem > 0 {
		total += rem + ADVCTagSize
	}
	return total
}

type advcEncryptReader struct {
	src        io.Reader
	aead       cipher.AEAD
	noncePref  [ADVCNoncePrefixSz]byte
	blockIndex uint64
	header     []byte
	pending    []byte
	plainBuf   []byte
	eof        bool
}

// NewADVCEncryptReader streams plaintext through 64 KB independent ADVC v2 AES-256-GCM blocks.
func NewADVCEncryptReader(plainReader io.Reader, masterKey []byte) (io.Reader, error) {
	if len(masterKey) != VaultKeySize {
		return nil, fmt.Errorf("crypto.advc.newEncryptReader: invalid master key length %d", len(masterKey))
	}
	var hdr ADVCHeader
	hdr.PlainBlockSize = ADVCPlainBlockSize
	hdr.CipherBlockSize = ADVCCipherBlockSz
	if _, err := io.ReadFull(rand.Reader, hdr.FileSalt[:]); err != nil {
		return nil, fmt.Errorf("crypto.advc.newEncryptReader: salt: %w", err)
	}
	if _, err := io.ReadFull(rand.Reader, hdr.NoncePrefix[:]); err != nil {
		return nil, fmt.Errorf("crypto.advc.newEncryptReader: nonce prefix: %w", err)
	}

	fileKey, err := deriveFileKey(masterKey, hdr.FileSalt[:])
	if err != nil {
		return nil, err
	}
	defer clear(fileKey)

	block, err := aes.NewCipher(fileKey)
	if err != nil {
		return nil, fmt.Errorf("crypto.advc.newEncryptReader: aes: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypto.advc.newEncryptReader: gcm: %w", err)
	}

	encHdr := EncodeADVCHeader(hdr)
	return &advcEncryptReader{
		src:       plainReader,
		aead:      aead,
		noncePref: hdr.NoncePrefix,
		header:    encHdr[:],
		plainBuf:  make([]byte, ADVCPlainBlockSize),
	}, nil
}

func (r *advcEncryptReader) Read(p []byte) (int, error) {
	if len(r.header) > 0 {
		n := copy(p, r.header)
		r.header = r.header[n:]
		return n, nil
	}
	if len(r.pending) > 0 {
		n := copy(p, r.pending)
		r.pending = r.pending[n:]
		return n, nil
	}
	if r.eof {
		return 0, io.EOF
	}

	nRead, err := io.ReadFull(r.src, r.plainBuf)
	if err == io.EOF {
		r.eof = true
		return 0, io.EOF
	}
	if err != nil && err != io.ErrUnexpectedEOF {
		return 0, fmt.Errorf("crypto.advc.readPlain: %w", err)
	}
	if err == io.ErrUnexpectedEOF {
		r.eof = true
	}

	nonce := makeBlockNonce(r.noncePref, uint32(r.blockIndex))
	aad := makeBlockAAD(r.blockIndex)
	r.pending = r.aead.Seal(nil, nonce, r.plainBuf[:nRead], aad)
	clear(r.plainBuf[:nRead])
	r.blockIndex++

	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}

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
	if plainOffset < 0 || plainLen < 0 {
		return nil, fmt.Errorf("crypto.advc.decryptRange: negative offset/length")
	}
	if plainLen == 0 {
		return []byte{}, nil
	}

	hdrRaw, err := fetchCipher(ctx, 0, ADVCHeaderSize)
	if err != nil {
		return nil, fmt.Errorf("crypto.advc.decryptRange: fetch header: %w", err)
	}
	hdr, err := ParseADVCHeader(hdrRaw)
	if err != nil {
		return nil, err
	}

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

	startBlock := uint64(plainOffset / ADVCPlainBlockSize)
	endBlock := uint64((plainOffset + plainLen - 1) / ADVCPlainBlockSize)
	blockCount := int64(endBlock - startBlock + 1)
	cipherStart := int64(ADVCHeaderSize) + int64(startBlock)*ADVCCipherBlockSz
	cipherLen := blockCount * ADVCCipherBlockSz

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
		nonce := makeBlockNonce(hdr.NoncePrefix, uint32(b))
		aad := makeBlockAAD(b)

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

func deriveFileKey(masterKey, fileSalt []byte) ([]byte, error) {
	r := hkdf.New(sha256.New, masterKey, fileSalt, []byte(advcHKDFInfo))
	key := make([]byte, VaultKeySize)
	if _, err := io.ReadFull(r, key); err != nil {
		return nil, fmt.Errorf("crypto.advc.deriveFileKey: %w", err)
	}
	return key, nil
}

func makeBlockNonce(prefix [ADVCNoncePrefixSz]byte, blockIdx uint32) []byte {
	var nonce [12]byte
	copy(nonce[0:8], prefix[:])
	binary.BigEndian.PutUint32(nonce[8:12], blockIdx)
	return nonce[:]
}

func makeBlockAAD(blockIdx uint64) []byte {
	var aad [16]byte
	copy(aad[0:8], advcMagic)
	binary.BigEndian.PutUint64(aad[8:16], blockIdx)
	return aad[:]
}
