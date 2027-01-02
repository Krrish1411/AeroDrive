package crypto

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"math"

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

// ADVC0002 (legacy) binds advcMagic + blockIdx; ADVC0003 additionally binds Header.Flags and isFinal.
var (
	advcMagicV2 = []byte("ADVC0002")
	advcMagic   = []byte("ADVC0003")
)

// ADVCHeader is the parsed 64-byte header at the start of every .vault file.
type ADVCHeader struct {
	Version         uint8
	PlainBlockSize  uint32
	CipherBlockSize uint32
	FileSalt        [ADVCSaltSize]byte
	NoncePrefix     [ADVCNoncePrefixSz]byte
	Flags           uint64
}

// EncodeADVCHeader serializes h into exactly 64 bytes (defaults to ADVC0003).
func EncodeADVCHeader(h ADVCHeader) [ADVCHeaderSize]byte {
	var out [ADVCHeaderSize]byte
	magic := advcMagic
	if h.Version == 2 {
		magic = advcMagicV2
	}
	copy(out[0:8], magic)
	binary.BigEndian.PutUint32(out[8:12], h.PlainBlockSize)
	binary.BigEndian.PutUint32(out[12:16], h.CipherBlockSize)
	copy(out[16:48], h.FileSalt[:])
	copy(out[48:56], h.NoncePrefix[:])
	binary.BigEndian.PutUint64(out[56:64], h.Flags)
	return out
}

// ParseADVCHeader validates and parses the 64-byte ADVC v2/v3 header.
func ParseADVCHeader(raw []byte) (ADVCHeader, error) {
	if len(raw) < ADVCHeaderSize {
		return ADVCHeader{}, fmt.Errorf("crypto.advc.parseHeader: %w", ErrVaultTampered)
	}
	var ver uint8
	switch {
	case bytes.Equal(raw[0:8], advcMagic):
		ver = 3
	case bytes.Equal(raw[0:8], advcMagicV2):
		ver = 2
	default:
		return ADVCHeader{}, fmt.Errorf("crypto.advc.parseHeader: %w", ErrVaultTampered)
	}
	h := ADVCHeader{
		Version:         ver,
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
// Saturates at math.MaxInt64 on overflow instead of wrapping negative.
func EncryptedSize(plainSize int64) int64 {
	if plainSize <= 0 {
		return ADVCHeaderSize
	}
	fullBlocks := plainSize / ADVCPlainBlockSize
	rem := plainSize % ADVCPlainBlockSize
	const maxFullBlocks = (math.MaxInt64 - ADVCHeaderSize - ADVCTagSize) / ADVCCipherBlockSz
	if fullBlocks > maxFullBlocks {
		return math.MaxInt64
	}
	total := int64(ADVCHeaderSize) + fullBlocks*ADVCCipherBlockSz
	if rem > 0 {
		if rem > math.MaxInt64-ADVCTagSize-total {
			return math.MaxInt64
		}
		total += rem + ADVCTagSize
	} else {
		total += ADVCTagSize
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
	flags      uint64
	eof        bool
}

// NewADVCEncryptReader streams plaintext through 64 KB independent ADVC v2 AES-256-GCM blocks.
func NewADVCEncryptReader(plainReader io.Reader, masterKey []byte) (io.Reader, error) {
	if len(masterKey) != VaultKeySize {
		return nil, fmt.Errorf("crypto.advc.newEncryptReader: invalid master key length %d", len(masterKey))
	}
	var hdr ADVCHeader
	hdr.Version = 3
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
		if r.blockIndex == 0 {
			return 0, io.EOF
		}
		if r.blockIndex > math.MaxUint32 {
			return 0, fmt.Errorf("crypto.advc: block index overflow")
		}
		nonce := makeBlockNonce(r.noncePref, uint32(r.blockIndex))
		aad := makeBlockAADForHeader(ADVCHeader{Version: 3, Flags: r.flags}, r.blockIndex, true)
		r.pending = r.aead.Seal(nil, nonce, nil, aad)
		r.blockIndex++
		n := copy(p, r.pending)
		r.pending = r.pending[n:]
		return n, nil
	}
	if err != nil && err != io.ErrUnexpectedEOF {
		return 0, fmt.Errorf("crypto.advc.readPlain: %w", err)
	}
	if err == io.ErrUnexpectedEOF {
		r.eof = true
	}

	if r.blockIndex > math.MaxUint32 {
		return 0, fmt.Errorf("crypto.advc: block index overflow")
	}
	nonce := makeBlockNonce(r.noncePref, uint32(r.blockIndex))
	aad := makeBlockAADForHeader(ADVCHeader{Version: 3, Flags: r.flags}, r.blockIndex, r.eof)
	r.pending = r.aead.Seal(nil, nonce, r.plainBuf[:nRead], aad)
	clear(r.plainBuf[:nRead])
	r.blockIndex++

	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	return n, nil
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

// Note (M3-M06): ADVC0002/ADVC0003 authenticate magic, blockIdx, hdr.Flags, and isFinal.
// Binding immutable node identity into HKDF info / block AAD is deferred to a future ADVC0004 format version
// to preserve backward compatibility with existing encrypted Vault blobs.
func makeBlockAADForHeader(hdr ADVCHeader, blockIdx uint64, isFinal bool) []byte {
	if hdr.Version == 2 {
		var aad [16]byte
		copy(aad[0:8], advcMagicV2)
		binary.BigEndian.PutUint64(aad[8:16], blockIdx)
		return aad[:]
	}
	var aad [25]byte
	copy(aad[0:8], advcMagic)
	binary.BigEndian.PutUint64(aad[8:16], blockIdx)
	binary.BigEndian.PutUint64(aad[16:24], hdr.Flags)
	if isFinal {
		aad[24] = 1
	}
	return aad[:]
}
