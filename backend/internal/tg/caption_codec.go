package tg

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const (
	MaxTelegramCaptionRunes = 1024
	NormalCaptionPrefix     = "ADv1|"
	VaultCaptionPrefix      = "ADV1:"
	maxCaptionHeaderRunes   = 160
	maxCaptionParentRunes   = 180
	maxCaptionNameRunes     = 255
	vaultCaptionNonceSize   = 12
)

// CaptionMeta stores compact self-describing node metadata inside Telegram captions.
type CaptionMeta struct {
	Version    int    `json:"v"`
	NodeID     string `json:"id"`
	ParentID   string `json:"pid"`
	Name       string `json:"name"`
	Path       string `json:"path,omitempty"`
	ParentPath string `json:"pp,omitempty"`
	NodeType   string `json:"type"`
	MimeType   string `json:"mime,omitempty"`
	Size       int64  `json:"size,omitempty"`
	PartIdx    int    `json:"pi,omitempty"`
	PartTot    int    `json:"pt,omitempty"`
	PartGrp    string `json:"pg,omitempty"`
}

func clampParentPathSegments(dir string, maxRunes int) string {
	clean := strings.Trim(strings.ReplaceAll(strings.TrimSpace(dir), "\\", "/"), "/")
	if clean == "" || maxRunes <= 0 {
		return ""
	}
	parts := strings.Split(clean, "/")
	kept := make([]string, 0, len(parts))
	total := 0
	for i := len(parts) - 1; i >= 0; i-- {
		seg := strings.TrimSpace(parts[i])
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		segLen := utf8.RuneCountInString(seg)
		sep := 0
		if len(kept) > 0 {
			sep = 1
		}
		if len(kept) == 0 {
			if segLen > maxRunes {
				kept = append(kept, clampRunes(seg, maxRunes))
			} else {
				kept = append(kept, seg)
			}
			total = utf8.RuneCountInString(kept[0])
			continue
		}
		if total+sep+segLen+1 > maxRunes {
			break
		}
		kept = append(kept, seg)
		total += sep + segLen
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	return "/" + strings.Join(kept, "/")
}

func extractParentDirPath(displayPath string) string {
	p := strings.TrimSpace(displayPath)
	if p == "" || !strings.Contains(p, "/") {
		return ""
	}
	idx := strings.LastIndex(p, "/")
	if idx <= 0 {
		return ""
	}
	dir := strings.TrimSpace(p[:idx])
	if dir == "" || dir == "/" || strings.Contains(dir, "...") {
		return ""
	}
	return clampParentPathSegments(dir, maxCaptionParentRunes)
}

// ClampTelegramCaption truncates s to at most MaxTelegramCaptionRunes Unicode runes.
func ClampTelegramCaption(s string) string {
	if utf8.RuneCountInString(s) <= MaxTelegramCaptionRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:MaxTelegramCaptionRunes])
}

func middleTruncateRunes(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes || maxRunes < 8 {
		return s
	}
	keepLeft := (maxRunes - 3) / 2
	keepRight := maxRunes - 3 - keepLeft
	return string(runes[:keepLeft]) + "..." + string(runes[len(runes)-keepRight:])
}

func clampRunes(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}

// EncodeNormalCaption builds a 1024-safe 2-line Normal Drive caption:
// Line 1: readable middle-truncated display path
// Line 2: compact ADv1|<base64url-json> metadata keyed by ParentID + Name.
func EncodeNormalCaption(m CaptionMeta) string {
	m.Version = 1
	displayPath := strings.TrimSpace(m.Path)
	if displayPath == "" {
		displayPath = "/" + m.Name
	}
	header := "📁 " + middleTruncateRunes(displayPath, maxCaptionHeaderRunes)

	wire := m
	if wire.ParentPath == "" {
		wire.ParentPath = extractParentDirPath(m.Path)
	}
	wire.ParentPath = clampParentPathSegments(wire.ParentPath, maxCaptionParentRunes)
	wire.Path = ""
	wire.Name = clampRunes(wire.Name, maxCaptionNameRunes)
	encodeFooter := func(w CaptionMeta) string {
		raw, err := json.Marshal(w)
		if err != nil {
			return ""
		}
		return NormalCaptionPrefix + base64.RawURLEncoding.EncodeToString(raw)
	}
	footer := encodeFooter(wire)
	if footer == "" {
		return ClampTelegramCaption(header)
	}
	// Shrink ParentPath then Name BEFORE base64url encoding so the footer is never corrupted mid-token.
	for utf8.RuneCountInString(footer) > MaxTelegramCaptionRunes && wire.ParentPath != "" {
		if idx := strings.IndexByte(wire.ParentPath, '/'); idx >= 0 && idx+1 < len(wire.ParentPath) {
			wire.ParentPath = wire.ParentPath[idx+1:]
		} else {
			wire.ParentPath = ""
		}
		footer = encodeFooter(wire)
	}
	for utf8.RuneCountInString(footer) > MaxTelegramCaptionRunes && utf8.RuneCountInString(wire.Name) > 8 {
		r := []rune(wire.Name)
		wire.Name = string(r[:len(r)-8])
		footer = encodeFooter(wire)
	}
	out := header + "\n" + footer
	if utf8.RuneCountInString(out) > MaxTelegramCaptionRunes {
		return footer
	}
	return out
}

// DecodeNormalCaption extracts and parses an ADv1| CaptionMeta line from caption.
func DecodeNormalCaption(caption string) (CaptionMeta, bool) {
	var headerDir string
	for _, line := range strings.Split(caption, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "📁 ") {
			headerDir = extractParentDirPath(strings.TrimSpace(strings.TrimPrefix(trimmed, "📁 ")))
			continue
		}
		if !strings.HasPrefix(trimmed, NormalCaptionPrefix) {
			continue
		}
		enc := strings.TrimPrefix(trimmed, NormalCaptionPrefix)
		raw, err := base64.RawURLEncoding.DecodeString(enc)
		if err != nil {
			continue
		}
		var m CaptionMeta
		if err := json.Unmarshal(raw, &m); err != nil {
			continue
		}
		if m.ParentPath == "" && headerDir != "" {
			m.ParentPath = headerDir
		}
		return m, true
	}
	return CaptionMeta{}, false
}
