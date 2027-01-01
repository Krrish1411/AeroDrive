package vfs

import (
	"errors"
	"strings"
)

var ErrInvalidFileName = errors.New("ERR_INVALID_FILENAME")

// SanitizeNodeName validates and cleans a single path segment (no /, \, .., ., or NUL).
func SanitizeNodeName(raw string) (string, error) {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\x00", ""))
	if s == "" || s == "." || s == ".." || strings.ContainsAny(s, "/\\") {
		return "", ErrInvalidFileName
	}
	return s, nil
}
