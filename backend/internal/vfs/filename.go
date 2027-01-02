package vfs

import (
	"errors"
	"strings"

	"golang.org/x/text/unicode/norm"
)

var ErrInvalidFileName = errors.New("ERR_INVALID_FILENAME")

var windowsReservedNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {},
	"COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {},
	"LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

func isBidiControlRune(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069)
}

func isWindowsReservedName(name string) bool {
	base := name
	if dot := strings.IndexByte(name, '.'); dot >= 0 {
		base = name[:dot]
	}
	base = strings.ToUpper(strings.TrimRight(base, " "))
	_, reserved := windowsReservedNames[base]
	return reserved
}

// SanitizeNodeName validates and cleans a single path segment: NFC-normalizes Unicode,
// strips NUL and bidi override controls, trims trailing dots/spaces, and rejects
// path separators, Windows-reserved characters, and reserved device names.
func SanitizeNodeName(raw string) (string, error) {
	s := strings.Map(func(r rune) rune {
		if r == 0 || isBidiControlRune(r) {
			return -1
		}
		return r
	}, raw)
	s = norm.NFC.String(s)
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, ". ")
	if s == "" || s == "." || s == ".." || strings.ContainsAny(s, "/\\<>:\"|?*") {
		return "", ErrInvalidFileName
	}
	if isWindowsReservedName(s) {
		return "", ErrInvalidFileName
	}
	return s, nil
}
