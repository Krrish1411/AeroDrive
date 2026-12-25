package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	streamTicketTTL         = 5 * time.Minute
	externalStreamTicketTTL = 4 * time.Hour
)

// IssueStreamTicketWithTTL signs a node-scoped HMAC ticket with the given TTL: "<expHex>.<hmacHex>".
func IssueStreamTicketWithTTL(secret, drive, nodeID string, ttl time.Duration, now time.Time) (string, int64) {
	exp := now.Add(ttl).Unix()
	expHex := strconv.FormatInt(exp, 16)
	mac := computeStreamTicketMAC(secret, drive, nodeID, expHex)
	return expHex + "." + mac, exp
}

// IssueStreamTicket signs a short-lived (5m) node-scoped HMAC ticket: "<expHex>.<hmacHex>".
func IssueStreamTicket(secret, drive, nodeID string, now time.Time) (string, int64) {
	return IssueStreamTicketWithTTL(secret, drive, nodeID, streamTicketTTL, now)
}

// VerifyStreamTicket validates signature, expiry, drive, and nodeID in constant time.
func VerifyStreamTicket(secret, ticket, drive, nodeID string, now time.Time) bool {
	if secret == "" || ticket == "" || drive == "" || nodeID == "" {
		return false
	}
	parts := strings.SplitN(ticket, ".", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}
	exp, err := strconv.ParseInt(parts[0], 16, 64)
	if err != nil || now.Unix() > exp {
		return false
	}
	expected := computeStreamTicketMAC(secret, drive, nodeID, parts[0])
	return hmac.Equal([]byte(parts[1]), []byte(expected))
}

func computeStreamTicketMAC(secret, drive, nodeID, expHex string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte("aerodrive-stream-ticket|"))
	h.Write([]byte(drive))
	h.Write([]byte("|"))
	h.Write([]byte(nodeID))
	h.Write([]byte("|"))
	h.Write([]byte(expHex))
	return hex.EncodeToString(h.Sum(nil))
}

func parseStreamOrThumbScope(path string) (drive, nodeID string, ok bool) {
	var rest string
	switch {
	case strings.HasPrefix(path, "/api/v1/stream/"):
		rest = strings.TrimPrefix(path, "/api/v1/stream/")
	case strings.HasPrefix(path, "/api/v1/thumbs/"):
		rest = strings.TrimPrefix(path, "/api/v1/thumbs/")
	default:
		return "", "", false
	}
	parts := strings.SplitN(rest, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.Contains(parts[1], "/") {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func (s *Server) handleIssueStreamTicket(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Drive   string `json:"drive"`
		NodeID  string `json:"node_id"`
		Purpose string `json:"purpose"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid ticket request body.")
		return
	}
	if (body.Drive != "normal" && body.Drive != "vault") || strings.TrimSpace(body.NodeID) == "" {
		writeError(w, http.StatusBadRequest, "INVALID_TICKET_SCOPE", "drive ('normal'|'vault') and node_id are required.")
		return
	}
	ttl := streamTicketTTL
	if body.Purpose == "external" {
		ttl = externalStreamTicketTTL
	}
	ticket, expiresAt := IssueStreamTicketWithTTL(s.token, body.Drive, body.NodeID, ttl, time.Now())
	writeJSON(w, http.StatusOK, map[string]any{
		"ticket":     ticket,
		"expires_at": expiresAt,
	})
}
