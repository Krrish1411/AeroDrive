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
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/krrish1411/aerodrive/backend/internal/config"
)

const (
	secretsFileName = "secrets.enc"
	filePerm        = os.FileMode(0o600)
	dirPerm         = os.FileMode(0o700)
	gcmNonceSize    = 12
	aesKeySize      = 32
)

var (
	secretsMagic = []byte("AERO_SEC_V1\x00")

	ErrNotFound          = errors.New("secrets store not found")
	ErrCorruptedStore    = errors.New("secrets store is corrupted")
	ErrInvalidPassphrase = errors.New("ERR_INVALID_PASSPHRASE")
	ErrInvalidAeroConfig = errors.New("invalid aeroconfig payload")
)

// BotCredential stores a local-only Telegram bot token (never cloud-synced).
type BotCredential struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Token    string `json:"token"`
	Username string `json:"username"`
	Enabled  bool   `json:"enabled"`
}

// SecretsPayload holds encrypted Telegram API credentials, sessions, and local bot tokens.
type SecretsPayload struct {
	APIID           int               `json:"api_id"`
	APIHash         string            `json:"api_hash"`
	AuthVerified    bool              `json:"auth_verified,omitempty"`
	UserSessionBlob []byte            `json:"user_session_blob,omitempty"`
	BotSessions     map[string][]byte `json:"bot_sessions,omitempty"`
	BotTokens       []BotCredential   `json:"bot_tokens,omitempty"`
}

// Store seals and unseals SecretsPayload using a platform-derived AES-256-GCM key.
type Store struct {
	mu      sync.Mutex
	dataDir string
	path    string
	keyFn   func(dataDir string) ([]byte, error)
}

// NewStore returns a Store backed by <dataDir>/secrets.enc using the OS key provider.
func NewStore(dataDir string) *Store {
	return &Store{
		dataDir: dataDir,
		path:    filepath.Join(dataDir, secretsFileName),
		keyFn:   deriveMachineKey,
	}
}

// Path returns the full path to the encrypted secrets file.
func (s *Store) Path() string {
	return s.path
}

// Seal encrypts payload with AES-256-GCM and writes secrets.enc atomically (0600).
func (s *Store) Seal(payload SecretsPayload) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dataDir, dirPerm); err != nil {
		return fmt.Errorf("secrets.seal: mkdir %s: %w", s.dataDir, err)
	}
	key, err := s.keyFn(s.dataDir)
	if err != nil {
		return fmt.Errorf("secrets.seal: derive key: %w", err)
	}
	defer memzero(key)

	plaintext, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("secrets.seal: encode json: %w", err)
	}
	defer memzero(plaintext)

	block, err := aes.NewCipher(key)
	if err != nil {
		return fmt.Errorf("secrets.seal: aes init: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return fmt.Errorf("secrets.seal: gcm init: %w", err)
	}

	nonce := make([]byte, gcmNonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return fmt.Errorf("secrets.seal: random nonce: %w", err)
	}

	sealed := aead.Seal(nil, nonce, plaintext, secretsMagic)
	out := make([]byte, 0, len(secretsMagic)+len(nonce)+len(sealed))
	out = append(out, secretsMagic...)
	out = append(out, nonce...)
	out = append(out, sealed...)

	if err := atomicWriteFile(s.path, out, filePerm); err != nil {
		return fmt.Errorf("secrets.seal: %w", err)
	}
	return nil
}

// Unseal reads and decrypts secrets.enc, failing closed on corruption or tamper.
// Backup recovery is only performed when the caller explicitly invokes RestoreFromBackup.
func (s *Store) Unseal() (SecretsPayload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return SecretsPayload{}, fmt.Errorf("secrets.unseal: %w", ErrNotFound)
		}
		return SecretsPayload{}, fmt.Errorf("secrets.unseal: read: %w", err)
	}
	if len(raw) == 0 {
		return SecretsPayload{}, fmt.Errorf("secrets.unseal: empty store: %w", ErrCorruptedStore)
	}
	return s.unsealRaw(raw)
}

// RestoreFromBackup explicitly recovers secrets from secrets.enc.bak when confirmed by the user.
func (s *Store) RestoreFromBackup() (SecretsPayload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bakRaw, bakErr := os.ReadFile(s.path + ".bak")
	if bakErr != nil {
		if errors.Is(bakErr, os.ErrNotExist) {
			return SecretsPayload{}, fmt.Errorf("secrets.restoreBackup: %w", ErrNotFound)
		}
		return SecretsPayload{}, fmt.Errorf("secrets.restoreBackup: read: %w", bakErr)
	}
	if len(bakRaw) == 0 {
		return SecretsPayload{}, fmt.Errorf("secrets.restoreBackup: empty backup: %w", ErrCorruptedStore)
	}
	payload, err := s.unsealRaw(bakRaw)
	if err != nil {
		return SecretsPayload{}, fmt.Errorf("secrets.restoreBackup: %w", err)
	}
	log.Printf("secrets.restoreBackup: explicitly recovered store from %s.bak", s.path)
	return payload, nil
}

func (s *Store) unsealRaw(raw []byte) (SecretsPayload, error) {
	headerLen := len(secretsMagic) + gcmNonceSize
	if len(raw) <= headerLen || !bytes.Equal(raw[:len(secretsMagic)], secretsMagic) {
		return SecretsPayload{}, fmt.Errorf("secrets.unseal: bad header: %w", ErrCorruptedStore)
	}

	key, err := s.keyFn(s.dataDir)
	if err != nil {
		return SecretsPayload{}, fmt.Errorf("secrets.unseal: derive key: %w", err)
	}
	defer memzero(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return SecretsPayload{}, fmt.Errorf("secrets.unseal: aes init: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return SecretsPayload{}, fmt.Errorf("secrets.unseal: gcm init: %w", err)
	}

	nonce := raw[len(secretsMagic):headerLen]
	ciphertext := raw[headerLen:]
	plaintext, err := aead.Open(nil, nonce, ciphertext, secretsMagic)
	if err != nil {
		return SecretsPayload{}, fmt.Errorf("secrets.unseal: decrypt failed: %w", ErrCorruptedStore)
	}
	defer memzero(plaintext)

	var payload SecretsPayload
	if err := json.Unmarshal(plaintext, &payload); err != nil {
		return SecretsPayload{}, fmt.Errorf("secrets.unseal: decode json: %w", ErrCorruptedStore)
	}
	return payload, nil
}

func atomicWriteFile(target string, data []byte, perm os.FileMode) error {
	return config.AtomicWriteFile(target, data, perm)
}

func memzero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
