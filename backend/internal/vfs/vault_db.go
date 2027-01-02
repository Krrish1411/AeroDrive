package vfs

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/krrish1411/aerodrive/backend/internal/config"
)

const (
	vaultKeySize   = 32
	vaultNonceSize = 12
	vaultFilePerm  = os.FileMode(0o600)
)

var vaultDBMagic = []byte("ADVD_V1\x00")

// VaultDB keeps decrypted Vault metadata strictly inside SQLite :memory:.
// On disk, only the AES-256-GCM + Zstd encrypted vault_vfs.vdb file ever exists.
type VaultDB struct {
	mu        sync.RWMutex
	persistMu sync.Mutex
	vdbPath   string
	db        *sql.DB
	unlocked  bool
	epoch     uint64
}

// NewVaultDB returns a locked VaultDB handle bound to vdbPath.
func NewVaultDB(vdbPath string) *VaultDB {
	return &VaultDB{vdbPath: vdbPath}
}

// IsUnlocked reports whether the in-memory Vault DB is currently open.
func (v *VaultDB) IsUnlocked() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.unlocked && v.db != nil
}

// DB returns the active :memory: SQLite handle, or ErrVaultLocked when locked.
func (v *VaultDB) DB() (*sql.DB, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if !v.unlocked || v.db == nil {
		return nil, ErrVaultLocked
	}
	return v.db, nil
}

// Unlock decrypts vault_vfs.vdb into a fresh :memory: SQLite database.
// If no .vdb file exists yet, a clean :memory: DB is initialized with vault_root.
func (v *VaultDB) Unlock(ctx context.Context, masterKey []byte) error {
	if len(masterKey) != vaultKeySize {
		return fmt.Errorf("vfs.vaultUnlock: expected %d-byte key, got %d", vaultKeySize, len(masterKey))
	}

	v.mu.RLock()
	alreadyUnlocked := v.unlocked && v.db != nil
	vdbPath := v.vdbPath
	v.mu.RUnlock()
	if alreadyUnlocked {
		return nil
	}

	var rawSnapshot []byte
	decodeBlob := func(enc []byte) ([]byte, error) {
		zstdBytes, decErr := decryptVaultBlob(enc, masterKey)
		if decErr != nil {
			return nil, fmt.Errorf("vfs.vaultUnlock: %w", decErr)
		}
		defer clear(zstdBytes)
		snap, dErr := DecompressSnapshot(zstdBytes)
		if dErr != nil {
			return nil, fmt.Errorf("vfs.vaultUnlock: decompress: %w", dErr)
		}
		return snap, nil
	}
	enc, err := os.ReadFile(vdbPath)
	switch {
	case err == nil:
		rawSnapshot, err = decodeBlob(enc)
		if err != nil {
			if bakEnc, bakErr := os.ReadFile(vdbPath + ".bak"); bakErr == nil && len(bakEnc) > 0 {
				if snap, bDecErr := decodeBlob(bakEnc); bDecErr == nil {
					rawSnapshot = snap
					err = nil
				}
			}
			if err != nil {
				return err
			}
		}
		defer clear(rawSnapshot)
	case errors.Is(err, os.ErrNotExist):
		if bakEnc, bakErr := os.ReadFile(vdbPath + ".bak"); bakErr == nil && len(bakEnc) > 0 {
			snap, bDecErr := decodeBlob(bakEnc)
			if bDecErr != nil {
				return fmt.Errorf("vfs.vaultUnlock: primary vdb missing and backup failed: %w", bDecErr)
			}
			rawSnapshot = snap
			defer clear(rawSnapshot)
		}
	default:
		return fmt.Errorf("vfs.vaultUnlock: read vdb: %w", err)
	}

	memDB, err := sql.Open("sqlite", "file::memory:?cache=private&_pragma=foreign_keys(1)&_pragma=secure_delete(1)")
	if err != nil {
		return fmt.Errorf("vfs.vaultUnlock: open memory db: %w", err)
	}
	memDB.SetMaxOpenConns(1)

	if err := ApplySchema(ctx, memDB); err != nil {
		_ = memDB.Close()
		return fmt.Errorf("vfs.vaultUnlock: %w", err)
	}
	if len(rawSnapshot) > 0 {
		if err := RestoreSnapshot(ctx, memDB, rawSnapshot); err != nil {
			_ = memDB.Close()
			return fmt.Errorf("vfs.vaultUnlock: restore: %w", err)
		}
	}
	if err := SeedRootNode(ctx, memDB, VaultRootID, VaultRootName); err != nil {
		_ = memDB.Close()
		return fmt.Errorf("vfs.vaultUnlock: %w", err)
	}

	v.mu.Lock()
	if v.unlocked && v.db != nil {
		v.mu.Unlock()
		_ = memDB.Close()
		return nil
	}
	v.db = memDB
	v.unlocked = true
	v.epoch++
	v.mu.Unlock()
	return nil
}

// Persist compresses and encrypts the :memory: Vault DB and atomically writes vault_vfs.vdb.
func (v *VaultDB) Persist(ctx context.Context, masterKey []byte) error {
	v.persistMu.Lock()
	defer v.persistMu.Unlock()
	if len(masterKey) != vaultKeySize {
		return fmt.Errorf("vfs.vaultPersist: expected %d-byte key, got %d", vaultKeySize, len(masterKey))
	}

	v.mu.RLock()
	db := v.db
	unlocked := v.unlocked
	startEpoch := v.epoch
	if !unlocked || db == nil {
		v.mu.RUnlock()
		return ErrVaultLocked
	}
	zstdBytes, err := CompressSnapshot(ctx, db)
	v.mu.RUnlock()
	if err != nil {
		return fmt.Errorf("vfs.vaultPersist: %w", err)
	}
	defer clear(zstdBytes)

	sealed, err := encryptVaultBlob(zstdBytes, masterKey)
	if err != nil {
		return fmt.Errorf("vfs.vaultPersist: %w", err)
	}
	defer clear(sealed)

	if err := os.MkdirAll(filepath.Dir(v.vdbPath), 0o700); err != nil {
		return fmt.Errorf("vfs.vaultPersist: mkdir: %w", err)
	}
	v.mu.RLock()
	if !v.unlocked || v.db == nil || v.epoch != startEpoch {
		v.mu.RUnlock()
		return ErrVaultLocked
	}
	err = atomicWriteVDB(v.vdbPath, sealed)
	v.mu.RUnlock()
	if err != nil {
		return fmt.Errorf("vfs.vaultPersist: %w", err)
	}
	return nil
}

// Lock closes the :memory: SQLite DB and clears the active handle.
func (v *VaultDB) Lock() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.epoch++
	if v.db != nil {
		EvictDBWriteMu(v.db)
		_ = v.db.Close()
		v.db = nil
	}
	v.unlocked = false
	return nil
}

func encryptVaultBlob(plaintext, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, vaultNonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	sealed := aead.Seal(nil, nonce, plaintext, vaultDBMagic)
	out := make([]byte, 0, len(vaultDBMagic)+len(nonce)+len(sealed))
	out = append(out, vaultDBMagic...)
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

func decryptVaultBlob(raw, key []byte) ([]byte, error) {
	headerLen := len(vaultDBMagic) + vaultNonceSize
	if len(raw) <= headerLen || !bytes.Equal(raw[:len(vaultDBMagic)], vaultDBMagic) {
		return nil, ErrVaultCorrupted
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := raw[len(vaultDBMagic):headerLen]
	plaintext, err := aead.Open(nil, nonce, raw[headerLen:], vaultDBMagic)
	if err != nil {
		return nil, ErrVaultCorrupted
	}
	return plaintext, nil
}

func atomicWriteVDB(target string, data []byte) error {
	return config.AtomicWriteFile(target, data, vaultFilePerm)
}

// ValidateVaultVDBEnvelope validates ADVD_V1 magic, minimum GCM envelope length, and non-zero nonce/tag bytes.
func ValidateVaultVDBEnvelope(raw []byte) error {
	const gcmTagSize = 16
	headerLen := len(vaultDBMagic) + vaultNonceSize
	if len(raw) < headerLen+gcmTagSize+1 || !bytes.Equal(raw[:len(vaultDBMagic)], vaultDBMagic) {
		return ErrVaultCorrupted
	}
	nonce := raw[len(vaultDBMagic):headerLen]
	tag := raw[len(raw)-gcmTagSize:]
	var nOr, tOr byte
	for _, b := range nonce {
		nOr |= b
	}
	for _, b := range tag {
		tOr |= b
	}
	if nOr == 0 || tOr == 0 {
		return ErrVaultCorrupted
	}
	return nil
}
