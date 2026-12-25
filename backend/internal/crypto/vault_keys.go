package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"sync"
	"time"
)

const wrapNonceSize = 12

var wrapAAD = []byte("ADVC_MK_WRAP_V1")

// VaultHeader stores independently wrapped copies of the 256-bit Master Key.
// Changing the Vault password only re-wraps pw_wrapped_mk (zero file re-encryption).
type VaultHeader struct {
	PWSalt        string `json:"pw_salt"`
	PWWrappedMK   string `json:"pw_wrapped_mk"`
	SeedSalt      string `json:"seed_salt"`
	SeedWrappedMK string `json:"seed_wrapped_mk"`
}

// CreateVaultHeader initializes a fresh random 256-bit Master Key, 24-word mnemonic,
// and dual-wrapped VaultHeader. The caller should display mnemonic once and zero masterKey on lock.
func CreateVaultHeader(password string) (VaultHeader, string, []byte, error) {
	if err := ValidatePassword(password); err != nil {
		return VaultHeader{}, "", nil, err
	}
	mnemonic, err := GenerateMnemonic24()
	if err != nil {
		return VaultHeader{}, "", nil, err
	}

	masterKey := make([]byte, VaultKeySize)
	if _, err := io.ReadFull(rand.Reader, masterKey); err != nil {
		return VaultHeader{}, "", nil, fmt.Errorf("crypto.createVaultHeader: random mk: %w", err)
	}

	pwSalt := make([]byte, VaultSaltSize)
	seedSalt := make([]byte, VaultSaltSize)
	if _, err := io.ReadFull(rand.Reader, pwSalt); err != nil {
		clear(masterKey)
		return VaultHeader{}, "", nil, fmt.Errorf("crypto.createVaultHeader: pw salt: %w", err)
	}
	if _, err := io.ReadFull(rand.Reader, seedSalt); err != nil {
		clear(masterKey)
		return VaultHeader{}, "", nil, fmt.Errorf("crypto.createVaultHeader: seed salt: %w", err)
	}

	pwKEK := DerivePasswordKEK(password, pwSalt)
	defer clear(pwKEK)
	pwWrapped, err := wrapKey(masterKey, pwKEK)
	if err != nil {
		clear(masterKey)
		return VaultHeader{}, "", nil, fmt.Errorf("crypto.createVaultHeader: wrap pw: %w", err)
	}

	seedKEK, err := DeriveSeedKEK(mnemonic, seedSalt)
	if err != nil {
		clear(masterKey)
		return VaultHeader{}, "", nil, err
	}
	defer clear(seedKEK)
	seedWrapped, err := wrapKey(masterKey, seedKEK)
	if err != nil {
		clear(masterKey)
		return VaultHeader{}, "", nil, fmt.Errorf("crypto.createVaultHeader: wrap seed: %w", err)
	}

	hdr := VaultHeader{
		PWSalt:        base64.StdEncoding.EncodeToString(pwSalt),
		PWWrappedMK:   base64.StdEncoding.EncodeToString(pwWrapped),
		SeedSalt:      base64.StdEncoding.EncodeToString(seedSalt),
		SeedWrappedMK: base64.StdEncoding.EncodeToString(seedWrapped),
	}
	return hdr, mnemonic, masterKey, nil
}

// UnlockWithPassword unwraps the Master Key using the user's password.
func UnlockWithPassword(hdr VaultHeader, password string) ([]byte, error) {
	salt, err := base64.StdEncoding.DecodeString(hdr.PWSalt)
	if err != nil {
		return nil, fmt.Errorf("crypto.unlockPassword: bad salt: %w", ErrInvalidPassword)
	}
	wrapped, err := base64.StdEncoding.DecodeString(hdr.PWWrappedMK)
	if err != nil {
		return nil, fmt.Errorf("crypto.unlockPassword: bad wrapped mk: %w", ErrInvalidPassword)
	}
	kek := DerivePasswordKEK(password, salt)
	defer clear(kek)
	mk, err := unwrapKey(wrapped, kek)
	if err != nil {
		return nil, ErrInvalidPassword
	}
	return mk, nil
}

// UnlockWithMnemonic unwraps the Master Key using the 24-word BIP-39 recovery phrase.
func UnlockWithMnemonic(hdr VaultHeader, mnemonic string) ([]byte, error) {
	salt, err := base64.StdEncoding.DecodeString(hdr.SeedSalt)
	if err != nil {
		return nil, fmt.Errorf("crypto.unlockMnemonic: bad salt: %w", ErrInvalidMnemonic)
	}
	wrapped, err := base64.StdEncoding.DecodeString(hdr.SeedWrappedMK)
	if err != nil {
		return nil, fmt.Errorf("crypto.unlockMnemonic: bad wrapped mk: %w", ErrInvalidMnemonic)
	}
	kek, err := DeriveSeedKEK(mnemonic, salt)
	if err != nil {
		return nil, err
	}
	defer clear(kek)
	mk, err := unwrapKey(wrapped, kek)
	if err != nil {
		return nil, ErrInvalidMnemonic
	}
	return mk, nil
}

// ChangePassword re-wraps pw_wrapped_mk using newPassword without touching any Vault files.
func ChangePassword(hdr VaultHeader, currentPassword, mnemonic, newPassword string) (VaultHeader, error) {
	if err := ValidatePassword(newPassword); err != nil {
		return VaultHeader{}, err
	}
	var (
		mk  []byte
		err error
	)
	if currentPassword != "" {
		mk, err = UnlockWithPassword(hdr, currentPassword)
	} else {
		mk, err = UnlockWithMnemonic(hdr, mnemonic)
	}
	if err != nil {
		return VaultHeader{}, err
	}
	defer clear(mk)

	newSalt := make([]byte, VaultSaltSize)
	if _, err := io.ReadFull(rand.Reader, newSalt); err != nil {
		return VaultHeader{}, fmt.Errorf("crypto.changePassword: salt: %w", err)
	}
	newKEK := DerivePasswordKEK(newPassword, newSalt)
	defer clear(newKEK)
	wrapped, err := wrapKey(mk, newKEK)
	if err != nil {
		return VaultHeader{}, fmt.Errorf("crypto.changePassword: wrap: %w", err)
	}

	hdr.PWSalt = base64.StdEncoding.EncodeToString(newSalt)
	hdr.PWWrappedMK = base64.StdEncoding.EncodeToString(wrapped)
	return hdr, nil
}

func wrapKey(mk, kek []byte) ([]byte, error) {
	block, err := aes.NewCipher(kek)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, wrapNonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	sealed := aead.Seal(nil, nonce, mk, wrapAAD)
	out := make([]byte, 0, len(nonce)+len(sealed))
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

func unwrapKey(blob, kek []byte) ([]byte, error) {
	if len(blob) <= wrapNonceSize {
		return nil, ErrInvalidPassword
	}
	block, err := aes.NewCipher(kek)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return aead.Open(nil, blob[:wrapNonceSize], blob[wrapNonceSize:], wrapAAD)
}

// VaultKeyHolder keeps the 256-bit Master Key strictly in RAM with an inactivity auto-lock timer.
type VaultKeyHolder struct {
	mu       sync.RWMutex
	mk       []byte
	autoLock time.Duration
	timer    *time.Timer
	onLock   func(reason string)
}

// NewVaultKeyHolder creates a locked VaultKeyHolder.
func NewVaultKeyHolder(autoLock time.Duration, onLock func(reason string)) *VaultKeyHolder {
	return &VaultKeyHolder{autoLock: autoLock, onLock: onLock}
}

// Unlock stores a copy of masterKey in RAM and arms the inactivity auto-lock timer.
func (h *VaultKeyHolder) Unlock(masterKey []byte) error {
	if len(masterKey) != VaultKeySize {
		return fmt.Errorf("crypto.keyHolder.unlock: expected %d bytes, got %d", VaultKeySize, len(masterKey))
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.mk != nil {
		clear(h.mk)
	}
	h.mk = make([]byte, VaultKeySize)
	copy(h.mk, masterKey)
	h.resetTimerLocked()
	return nil
}

// Touch resets the inactivity auto-lock timer on active Vault interaction.
func (h *VaultKeyHolder) Touch() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.mk != nil {
		h.resetTimerLocked()
	}
}

// SetAutoLock updates the inactivity auto-lock duration live (<= 0 disables auto-lock).
func (h *VaultKeyHolder) SetAutoLock(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.autoLock = d
	if h.mk != nil {
		h.resetTimerLocked()
	} else if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
}

// CopyKey returns a copy of the active Master Key and resets the inactivity auto-lock timer.
func (h *VaultKeyHolder) CopyKey() ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.mk) != VaultKeySize {
		return nil, ErrVaultLocked
	}
	h.resetTimerLocked()
	out := make([]byte, VaultKeySize)
	copy(out, h.mk)
	return out, nil
}

// IsUnlocked reports whether a Master Key is currently held in RAM.
func (h *VaultKeyHolder) IsUnlocked() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.mk) == VaultKeySize
}

// Lock zeroes the Master Key bytes in RAM, stops the timer, and fires onLock.
func (h *VaultKeyHolder) Lock(reason string) {
	h.mu.Lock()
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	wasUnlocked := len(h.mk) > 0
	if h.mk != nil {
		clear(h.mk)
		h.mk = nil
	}
	cb := h.onLock
	h.mu.Unlock()

	if wasUnlocked && cb != nil {
		cb(reason)
	}
}

func (h *VaultKeyHolder) resetTimerLocked() {
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	if h.autoLock > 0 {
		h.timer = time.AfterFunc(h.autoLock, func() {
			h.Lock("timeout")
		})
	}
}
