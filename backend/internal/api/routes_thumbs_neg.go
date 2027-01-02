package api

import "strings"

func ClearThumbNegCache() {
	thumbFlightMu.Lock()
	clear(thumbNegCache)
	thumbFlightMu.Unlock()
}

func ClearVaultThumbNegCache() {
	thumbFlightMu.Lock()
	for k := range thumbNegCache {
		if strings.HasPrefix(k, "vault:") {
			delete(thumbNegCache, k)
		}
	}
	thumbFlightMu.Unlock()
}

func normalThumbContentKey(drive, blake3Hash, blobID string) string {
	if drive != "normal" {
		return ""
	}
	if blake3Hash != "" {
		return "h_" + blake3Hash
	}
	if blobID != "" {
		return "b_" + blobID
	}
	return ""
}

func isValidImageMagic(b []byte) bool {
	if len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF {
		return true
	}
	if len(b) >= 4 && b[0] == 0x89 && b[1] == 0x50 && b[2] == 0x4E && b[3] == 0x47 {
		return true
	}
	if len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		return true
	}
	return len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a")
}
