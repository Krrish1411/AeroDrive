package crypto

import (
	"errors"
	"fmt"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	MinPasswordLength = 10
	argonTime         = 3
	argonMemoryKiB    = 64 * 1024 // 64 MB
	argonThreads      = 2
	VaultKeySize      = 32
	VaultSaltSize     = 16
)

var (
	ErrWeakPassword    = errors.New("ERR_VAULT_WEAK_PASSWORD")
	ErrInvalidPassword = errors.New("ERR_VAULT_INVALID_PASSWORD")
	ErrInvalidMnemonic = errors.New("ERR_INVALID_MNEMONIC")
	ErrVaultTampered   = errors.New("ERR_VAULT_TAMPERED")
	ErrVaultLocked     = errors.New("ERR_VAULT_LOCKED")
)

// ValidatePassword enforces >= 10 chars with at least 1 upper, 1 lower, 1 digit, and 1 symbol.
func ValidatePassword(password string) error {
	if utf8.RuneCountInString(password) < MinPasswordLength {
		return fmt.Errorf("crypto.validatePassword: must be at least %d characters: %w", MinPasswordLength, ErrWeakPassword)
	}
	var hasUpper, hasLower, hasDigit, hasSymbol bool
	for _, r := range password {
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsDigit(r):
			hasDigit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			hasSymbol = true
		}
	}
	if !hasUpper || !hasLower || !hasDigit || !hasSymbol {
		return fmt.Errorf("crypto.validatePassword: requires upper, lower, digit, and symbol: %w", ErrWeakPassword)
	}
	return nil
}

// DerivePasswordKEK derives a 32-byte key-encryption key using Argon2id.
func DerivePasswordKEK(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, argonTime, argonMemoryKiB, argonThreads, VaultKeySize)
}
