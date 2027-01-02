package secrets

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/argon2"
)

const (
	aeroConfigSaltLen   = 16
	aeroConfigArgonTime = 3
	aeroConfigArgonMem  = 64 * 1024 // 64 MB
	aeroConfigArgonThr  = 2
)

var aeroConfigMagic = []byte("AERO_CFG_V1\x00")

// AeroConfigPayload contains portable credentials and non-sensitive settings.
// UserSessionBlob and BotSessions are strictly excluded to prevent AUTH_KEY_DUPLICATED.
type AeroConfigPayload struct {
	APIID     int             `json:"api_id"`
	APIHash   string          `json:"api_hash"`
	BotTokens []BotCredential `json:"bot_tokens,omitempty"`
	Settings  map[string]any  `json:"settings,omitempty"`
}

// ExportAeroConfig encrypts api_id, api_hash, bot tokens, and settings with Argon2id + AES-256-GCM.
// Session blobs are deliberately stripped and never included in the output.
func ExportAeroConfig(payload SecretsPayload, settings map[string]any, passphrase string) ([]byte, error) {
	if passphrase == "" {
		return nil, fmt.Errorf("secrets.exportAeroConfig: empty passphrase")
	}

	portable := AeroConfigPayload{
		APIID:     payload.APIID,
		APIHash:   payload.APIHash,
		BotTokens: payload.BotTokens,
		Settings:  settings,
	}

	plaintext, err := json.Marshal(portable)
	if err != nil {
		return nil, fmt.Errorf("secrets.exportAeroConfig: encode json: %w", err)
	}
	defer memzero(plaintext)

	salt := make([]byte, aeroConfigSaltLen)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("secrets.exportAeroConfig: random salt: %w", err)
	}

	key := argon2.IDKey([]byte(passphrase), salt, aeroConfigArgonTime, aeroConfigArgonMem, aeroConfigArgonThr, aesKeySize)
	defer memzero(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secrets.exportAeroConfig: aes init: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secrets.exportAeroConfig: gcm init: %w", err)
	}

	nonce := make([]byte, gcmNonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("secrets.exportAeroConfig: random nonce: %w", err)
	}

	aad := append(append([]byte{}, aeroConfigMagic...), salt...)
	sealed := aead.Seal(nil, nonce, plaintext, aad)

	out := make([]byte, 0, len(aeroConfigMagic)+len(salt)+len(nonce)+len(sealed))
	out = append(out, aeroConfigMagic...)
	out = append(out, salt...)
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

// ImportAeroConfig decrypts and validates an .aeroconfig envelope produced by ExportAeroConfig.
func ImportAeroConfig(data []byte, passphrase string) (AeroConfigPayload, error) {
	if passphrase == "" {
		return AeroConfigPayload{}, fmt.Errorf("secrets.importAeroConfig: %w", ErrInvalidPassphrase)
	}

	saltStart := len(aeroConfigMagic)
	nonceStart := saltStart + aeroConfigSaltLen
	ctStart := nonceStart + gcmNonceSize

	const gcmTagSize = 16
	if len(data) < ctStart+gcmTagSize || !bytes.Equal(data[:saltStart], aeroConfigMagic) {
		return AeroConfigPayload{}, fmt.Errorf("secrets.importAeroConfig: %w", ErrInvalidAeroConfig)
	}

	salt := data[saltStart:nonceStart]
	nonce := data[nonceStart:ctStart]
	ciphertext := data[ctStart:]

	key := argon2.IDKey([]byte(passphrase), salt, aeroConfigArgonTime, aeroConfigArgonMem, aeroConfigArgonThr, aesKeySize)
	defer memzero(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return AeroConfigPayload{}, fmt.Errorf("secrets.importAeroConfig: aes init: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return AeroConfigPayload{}, fmt.Errorf("secrets.importAeroConfig: gcm init: %w", err)
	}

	aad := append(append([]byte{}, aeroConfigMagic...), salt...)
	plaintext, err := aead.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return AeroConfigPayload{}, fmt.Errorf("secrets.importAeroConfig: %w", ErrInvalidPassphrase)
	}
	defer memzero(plaintext)

	var out AeroConfigPayload
	if err := json.Unmarshal(plaintext, &out); err != nil {
		return AeroConfigPayload{}, errors.Join(ErrInvalidAeroConfig, fmt.Errorf("secrets.importAeroConfig: decode json: %w", err))
	}
	return out, nil
}
