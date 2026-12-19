package crypto

import (
	"crypto/sha256"
	"fmt"
	"io"
	"strings"

	"github.com/tyler-smith/go-bip39"
	"golang.org/x/crypto/hkdf"
)

const seedHKDFInfo = "aerodrive-vault-seed-v1"

// GenerateMnemonic24 creates a 24-word BIP-39 English recovery phrase from 256-bit entropy.
func GenerateMnemonic24() (string, error) {
	entropy, err := bip39.NewEntropy(256)
	if err != nil {
		return "", fmt.Errorf("crypto.genMnemonic24: entropy: %w", err)
	}
	defer clear(entropy)

	mnemonic, err := bip39.NewMnemonic(entropy)
	if err != nil {
		return "", fmt.Errorf("crypto.genMnemonic24: mnemonic: %w", err)
	}
	return mnemonic, nil
}

// ValidateMnemonic24 verifies word count (24) and BIP-39 SHA-256 checksum.
func ValidateMnemonic24(mnemonic string) error {
	normalized := strings.Join(strings.Fields(strings.ToLower(mnemonic)), " ")
	words := strings.Split(normalized, " ")
	if len(words) != 24 || !bip39.IsMnemonicValid(normalized) {
		return fmt.Errorf("crypto.validateMnemonic24: %w", ErrInvalidMnemonic)
	}
	return nil
}

// DeriveSeedKEK derives a 32-byte key-encryption key from a validated 24-word BIP-39 phrase.
func DeriveSeedKEK(mnemonic string, salt []byte) ([]byte, error) {
	normalized := strings.Join(strings.Fields(strings.ToLower(mnemonic)), " ")
	if err := ValidateMnemonic24(normalized); err != nil {
		return nil, err
	}
	seed := bip39.NewSeed(normalized, "")
	defer clear(seed)

	r := hkdf.New(sha256.New, seed, salt, []byte(seedHKDFInfo))
	kek := make([]byte, VaultKeySize)
	if _, err := io.ReadFull(r, kek); err != nil {
		return nil, fmt.Errorf("crypto.deriveSeedKEK: hkdf: %w", err)
	}
	return kek, nil
}
