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
	inlineStreamTicketTTL   = 6 * time.Hour
	externalStreamTicketTTL = 4 * time.Hour
)

// IssueStreamTicketWithEpoch signs a node-scoped HMAC ticket bound to vaultEpoch when drive == "vault".
func IssueStreamTicketWithEpoch(secret, drive, nodeID string, ttl time.Duration, vaultEpoch uint64, now time.Time) (string, int64) {
	exp := now.Add(ttl).Unix()
	expHex := strconv.FormatInt(exp, 16)
	epoch := uint64(0)
	if drive == "vault" {
		epoch = vaultEpoch
	}
	mac := computeStreamTicketMAC(secret, drive, nodeID, expHex, epoch)
	return expHex + "." + mac, exp
}

// IssueStreamTicketBound signs a ticket bound strictly to epoch for both normal (authEpoch) and vault (vaultEpoch).
func IssueStreamTicketBound(secret, drive, nodeID string, ttl time.Duration, epoch uint64, now time.Time) (string, int64) {
	return IssueStreamTicketScoped(secret, "stream", drive, nodeID, ttl, epoch, now)
}

// IssueStreamTicketScoped signs a ticket bound to endpoint kind ("stream" or "thumbs"), drive, nodeID, and epoch.
func IssueStreamTicketScoped(secret, kind, drive, nodeID string, ttl time.Duration, epoch uint64, now time.Time) (string, int64) {
	exp := now.Add(ttl).Unix()
	expHex := strconv.FormatInt(exp, 16)
	mac := computeStreamTicketMACScoped(secret, kind, drive, nodeID, expHex, epoch)
	return expHex + "." + mac, exp
}

// IssueStreamTicketWithTTL signs a node-scoped HMAC ticket with the given TTL: "<expHex>.<hmacHex>".
func IssueStreamTicketWithTTL(secret, drive, nodeID string, ttl time.Duration, now time.Time) (string, int64) {
	return IssueStreamTicketWithEpoch(secret, drive, nodeID, ttl, 0, now)
}

// IssueStreamTicket signs a short-lived (5m) node-scoped HMAC ticket: "<expHex>.<hmacHex>".
func IssueStreamTicket(secret, drive, nodeID string, now time.Time) (string, int64) {
	return IssueStreamTicketWithEpoch(secret, drive, nodeID, streamTicketTTL, 0, now)
}

// VerifyStreamTicketWithEpoch validates signature, expiry, drive, nodeID, and vaultEpoch in constant time.
func VerifyStreamTicketWithEpoch(secret, ticket, drive, nodeID string, vaultEpoch uint64, now time.Time) bool {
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
	epoch := uint64(0)
	if drive == "vault" {
		epoch = vaultEpoch
	}
	expected := computeStreamTicketMAC(secret, drive, nodeID, parts[0], epoch)
	return hmac.Equal([]byte(parts[1]), []byte(expected))
}

// VerifyStreamTicket validates signature, expiry, drive, and nodeID in constant time.
func VerifyStreamTicket(secret, ticket, drive, nodeID string, now time.Time) bool {
	return VerifyStreamTicketWithEpoch(secret, ticket, drive, nodeID, 0, now)
}

// VerifyStreamTicketBound validates a ticket bound strictly to epoch for both normal and vault drives.
func VerifyStreamTicketBound(secret, ticket, drive, nodeID string, epoch uint64, now time.Time) bool {
	return VerifyStreamTicketScoped(secret, ticket, "stream", drive, nodeID, epoch, now)
}

// VerifyStreamTicketScoped validates signature, expiry, endpoint kind ("stream" or "thumbs"), drive, nodeID, and epoch.
func VerifyStreamTicketScoped(secret, ticket, kind, drive, nodeID string, epoch uint64, now time.Time) bool {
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
	expected := computeStreamTicketMACScoped(secret, kind, drive, nodeID, parts[0], epoch)
	return hmac.Equal([]byte(parts[1]), []byte(expected))
}

func computeStreamTicketMACScoped(secret, kind, drive, nodeID, expHex string, epoch uint64) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte("aerodrive-stream-ticket|"))
	h.Write([]byte(kind))
	h.Write([]byte("|"))
	h.Write([]byte(drive))
	h.Write([]byte("|"))
	h.Write([]byte(nodeID))
	h.Write([]byte("|"))
	h.Write([]byte(expHex))
	h.Write([]byte("|"))
	h.Write([]byte(strconv.FormatUint(epoch, 16)))
	return hex.EncodeToString(h.Sum(nil))
}

func computeStreamTicketMAC(secret, drive, nodeID, expHex string, vaultEpoch uint64) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte("aerodrive-stream-ticket|"))
	h.Write([]byte(drive))
	h.Write([]byte("|"))
	h.Write([]byte(nodeID))
	h.Write([]byte("|"))
	h.Write([]byte(expHex))
	if drive == "vault" {
		h.Write([]byte("|"))
		h.Write([]byte(strconv.FormatUint(vaultEpoch, 16)))
	}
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
		Kind    string `json:"kind"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid ticket request body.")
		return
	}
	nodeID := strings.TrimSpace(body.NodeID)
	if (body.Drive != "normal" && body.Drive != "vault") || nodeID == "" || strings.ContainsAny(nodeID, "/\\?&#") || nodeID == "." || nodeID == ".." {
		writeError(w, http.StatusBadRequest, "INVALID_TICKET_SCOPE", "drive ('normal'|'vault') and valid node_id are required.")
		return
	}
	if body.Drive == "vault" && (s.vaultHolder == nil || !s.vaultHolder.IsUnlocked()) {
		writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
		return
	}
	kind := body.Kind
	if kind != "thumbs" {
		kind = "stream"
	}
	ttl := streamTicketTTL
	switch body.Purpose {
	case "inline":
		ttl = inlineStreamTicketTTL
	case "external":
		ttl = externalStreamTicketTTL
	}
	ep := s.authEpoch.Load()
	if body.Drive == "vault" {
		ep = s.vaultEpoch.Load()
	}
	ticket, expiresAt := IssueStreamTicketScoped(s.token, kind, body.Drive, nodeID, ttl, ep, time.Now())
	writeJSON(w, http.StatusOK, map[string]any{
		"ticket":     ticket,
		"expires_at": expiresAt,
	})
}
