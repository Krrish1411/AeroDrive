package thumbs

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
)

var packFooterMagic = []byte("ATP1")

const (
	packFooterTrailerLen = 8 // 4-byte BE jsonLen + 4-byte "ATP1"
	maxPackFooterJSONLen = 256 * 1024
)

// AppendPackFooter returns a new byte slice containing payload followed by a compact
// self-describing JSON index footer: [payload][json][uint32 BE jsonLen]["ATP1"].
// Existing byte offsets inside payload remain 100% unchanged for direct range reads.
func AppendPackFooter(payload []byte, entries []ActivePackEntry) []byte {
	if len(payload) == 0 || len(entries) == 0 {
		out := make([]byte, len(payload))
		copy(out, payload)
		return out
	}
	idxJSON, err := json.Marshal(entries)
	if err != nil || len(idxJSON) == 0 || len(idxJSON) > maxPackFooterJSONLen {
		out := make([]byte, len(payload))
		copy(out, payload)
		return out
	}
	out := make([]byte, len(payload)+len(idxJSON)+packFooterTrailerLen)
	copy(out, payload)
	copy(out[len(payload):], idxJSON)
	binary.BigEndian.PutUint32(out[len(payload)+len(idxJSON):], uint32(len(idxJSON)))
	copy(out[len(out)-4:], packFooterMagic)
	return out
}

// validRange reports whether [offset, offset+size) fits inside [0, total] without integer overflow.
func validRange(offset, size, total int64) bool {
	return offset >= 0 && size >= 0 && total >= 0 && offset <= total && size <= total-offset
}

// StripPackFooter inspects packBytes for a trailing "ATP1" footer.
// If valid, it returns (rawPayload, validatedEntries, true).
// For legacy packs without a footer or malformed trailers, it returns (packBytes, nil, false).
func StripPackFooter(packBytes []byte) (payload []byte, entries []ActivePackEntry, ok bool) {
	if len(packBytes) < packFooterTrailerLen {
		return packBytes, nil, false
	}
	if !bytes.Equal(packBytes[len(packBytes)-4:], packFooterMagic) {
		return packBytes, nil, false
	}
	jsonLen := int(binary.BigEndian.Uint32(packBytes[len(packBytes)-8 : len(packBytes)-4]))
	if jsonLen <= 0 || jsonLen > maxPackFooterJSONLen || jsonLen+packFooterTrailerLen > len(packBytes) {
		return packBytes, nil, false
	}
	payloadEnd := len(packBytes) - packFooterTrailerLen - jsonLen
	var parsed []ActivePackEntry
	if err := json.Unmarshal(packBytes[payloadEnd:payloadEnd+jsonLen], &parsed); err != nil {
		return packBytes, nil, false
	}
	valid := make([]ActivePackEntry, 0, len(parsed))
	for _, e := range parsed {
		if e.NodeID == "" || e.Size <= 0 || !validRange(e.Offset, e.Size, int64(payloadEnd)) {
			continue
		}
		valid = append(valid, e)
	}
	if len(valid) == 0 {
		return packBytes[:payloadEnd], nil, false
	}
	return packBytes[:payloadEnd], valid, true
}
