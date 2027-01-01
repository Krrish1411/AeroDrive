package tg

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

const maxVaultPlainBytes = 720 // 5 + ceil((720 + 28) * 4 / 3) = 1003 <= 1024 runes

func deriveVaultCaptionKey(masterKey []byte) ([]byte, error) {
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("tg.vaultCaption: expected 32-byte master key, got %d", len(masterKey))
	}
	buf := make([]byte, 0, len("aerodrive-vault-caption-v1:")+len(masterKey))
	buf = append(buf, "aerodrive-vault-caption-v1:"...)
	buf = append(buf, masterKey...)
	sum := sha256.Sum256(buf)
	clear(buf)
	return sum[:], nil
}

// EncodeVaultCaption encrypts CaptionMeta with AES-256-GCM using a key derived from masterKey.
// Progressively shrinks ParentPath, MimeType, and Name before sealing so long UTF-8/emoji names
// never exceed Telegram's 1024-rune caption limit. Contains ZERO plaintext metadata.
func EncodeVaultCaption(m CaptionMeta, masterKey []byte) (string, error) {
	subkey, err := deriveVaultCaptionKey(masterKey)
	if err != nil {
		return "", err
	}
	defer clear(subkey)

	wire := m
	wire.Version = 1
	if wire.ParentPath == "" {
		wire.ParentPath = extractParentDirPath(m.Path)
	}
	wire.ParentPath = clampParentPathSegments(wire.ParentPath, maxCaptionParentRunes)
	wire.Path = ""
	wire.Name = clampRunes(wire.Name, maxCaptionNameRunes)

	var plain []byte
	marshalAndCheck := func() ([]byte, error) {
		b, mErr := json.Marshal(wire)
		if mErr != nil {
			return nil, fmt.Errorf("tg.encodeVaultCaption: marshal: %w", mErr)
		}
		return b, nil
	}

	plain, err = marshalAndCheck()
	if err != nil {
		return "", err
	}
	// 1. Shrink ParentPath by halving rune budget down to empty.
	for len(plain) > maxVaultPlainBytes && wire.ParentPath != "" {
		clear(plain)
		curLen := utf8.RuneCountInString(wire.ParentPath)
		if curLen <= 16 {
			wire.ParentPath = ""
		} else {
			wire.ParentPath = clampParentPathSegments(wire.ParentPath, curLen/2)
		}
		plain, err = marshalAndCheck()
		if err != nil {
			return "", err
		}
	}
	// 2. Drop MimeType if still over budget.
	if len(plain) > maxVaultPlainBytes && wire.MimeType != "" {
		clear(plain)
		wire.MimeType = ""
		plain, err = marshalAndCheck()
		if err != nil {
			return "", err
		}
	}
	// 3. Shrink Name down to 32 runes if still over budget.
	for len(plain) > maxVaultPlainBytes && utf8.RuneCountInString(wire.Name) > 32 {
		clear(plain)
		r := []rune(wire.Name)
		nextLen := len(r) - 16
		if nextLen < 32 {
			nextLen = 32
		}
		wire.Name = string(r[:nextLen])
		plain, err = marshalAndCheck()
		if err != nil {
			return "", err
		}
	}
	defer clear(plain)

	block, err := aes.NewCipher(subkey)
	if err != nil {
		return "", fmt.Errorf("tg.encodeVaultCaption: cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("tg.encodeVaultCaption: gcm: %w", err)
	}
	nonce := make([]byte, vaultCaptionNonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("tg.encodeVaultCaption: nonce: %w", err)
	}
	sealed := aead.Seal(nonce, nonce, plain, []byte(VaultCaptionPrefix))
	out := VaultCaptionPrefix + base64.RawURLEncoding.EncodeToString(sealed)
	if utf8.RuneCountInString(out) > MaxTelegramCaptionRunes {
		return "", errors.New("tg.encodeVaultCaption: encrypted caption exceeds 1024 runes")
	}
	return out, nil
}

// DecodeVaultCaption decrypts an ADV1:<ciphertext> caption using masterKey.
func DecodeVaultCaption(caption string, masterKey []byte) (CaptionMeta, bool, error) {
	trimmed := strings.TrimSpace(caption)
	if !strings.HasPrefix(trimmed, VaultCaptionPrefix) {
		return CaptionMeta{}, false, nil
	}
	subkey, err := deriveVaultCaptionKey(masterKey)
	if err != nil {
		return CaptionMeta{}, true, err
	}
	defer clear(subkey)

	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(trimmed, VaultCaptionPrefix))
	if err != nil || len(raw) <= vaultCaptionNonceSize {
		return CaptionMeta{}, true, errors.New("tg.decodeVaultCaption: invalid ciphertext")
	}
	block, err := aes.NewCipher(subkey)
	if err != nil {
		return CaptionMeta{}, true, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return CaptionMeta{}, true, err
	}
	plain, err := aead.Open(nil, raw[:vaultCaptionNonceSize], raw[vaultCaptionNonceSize:], []byte(VaultCaptionPrefix))
	if err != nil {
		return CaptionMeta{}, true, fmt.Errorf("tg.decodeVaultCaption: decrypt: %w", err)
	}
	defer clear(plain)

	var m CaptionMeta
	if err := json.Unmarshal(plain, &m); err != nil {
		return CaptionMeta{}, true, fmt.Errorf("tg.decodeVaultCaption: unmarshal: %w", err)
	}
	return m, true, nil
}
