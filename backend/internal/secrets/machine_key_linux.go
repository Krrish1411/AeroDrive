//go:build linux && !android

package secrets

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/hkdf"
)

const linuxSaltFileName = "secrets.salt"

func deriveMachineKey(dataDir string) ([]byte, error) {
	machineID, err := readLinuxMachineID()
	if err != nil {
		return nil, fmt.Errorf("secrets.linuxKey: %w", err)
	}
	salt, err := loadOrCreateSalt(filepath.Join(dataDir, linuxSaltFileName))
	if err != nil {
		return nil, fmt.Errorf("secrets.linuxKey: %w", err)
	}

	info := fmt.Sprintf("aerodrive-secrets-v1:%d", os.Getuid())
	r := hkdf.New(sha256.New, []byte(machineID), salt, []byte(info))

	key := make([]byte, aesKeySize)
	if _, err := io.ReadFull(r, key); err != nil {
		return nil, fmt.Errorf("secrets.linuxKey: hkdf expand: %w", err)
	}
	return key, nil
}

func readLinuxMachineID() (string, error) {
	candidates := []string{"/etc/machine-id", "/var/lib/dbus/machine-id"}
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err == nil {
			id := strings.TrimSpace(string(data))
			if id != "" {
				return id, nil
			}
		}
	}
	return "", errors.New("could not read /etc/machine-id or /var/lib/dbus/machine-id")
}

func loadOrCreateSalt(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err == nil && len(data) == aesKeySize {
		return data, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read salt: %w", err)
	}

	salt := make([]byte, aesKeySize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}
	if err := atomicWriteFile(path, salt, filePerm); err != nil {
		return nil, fmt.Errorf("write salt: %w", err)
	}
	return salt, nil
}
