package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const tokenRandomBytes = 32

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code          string `json:"code"`
	Message       string `json:"message"`
	RetryAfterSec int    `json:"retry_after_sec"`
}

// GenerateLaunchToken returns a cryptographically random 64-hex-char per-launch token.
func GenerateLaunchToken() (string, error) {
	buf := make([]byte, tokenRandomBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api.generateLaunchToken: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// AuthMiddleware enforces Bearer token auth on REST calls and allows ?token=
// strictly for /ws, /api/v1/stream/*, and /api/v1/thumbs/*.
func AuthMiddleware(expectedToken string, next http.Handler) http.Handler {
	return AuthMiddlewareWithEpoch(expectedToken, nil, next)
}

// AuthMiddlewareWithEpoch is AuthMiddleware with Vault stream-ticket epoch revocation.
func AuthMiddlewareWithEpoch(expectedToken string, epochFn func() uint64, next http.Handler) http.Handler {
	return AuthMiddlewareWithEpochs(expectedToken, epochFn, nil, next)
}

// AuthMiddlewareWithEpochs validates both Vault tickets (vaultEpochFn) and Normal tickets (authEpochFn).
func AuthMiddlewareWithEpochs(expectedToken string, vaultEpochFn, authEpochFn func() uint64, next http.Handler) http.Handler {
	expected := []byte(expectedToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}

		provided := extractBearerToken(r.Header.Get("Authorization"))
		if provided == "" {
			if drive, nodeID, ok := parseStreamOrThumbScope(r.URL.Path); ok {
				var ep uint64
				if drive == "vault" && vaultEpochFn != nil {
					ep = vaultEpochFn()
				} else if drive != "vault" && authEpochFn != nil {
					ep = authEpochFn()
				}
				kind := "stream"
				if strings.HasPrefix(r.URL.Path, "/api/v1/thumbs/") {
					kind = "thumbs"
				}
				if ticket := r.URL.Query().Get("ticket"); ticket != "" && (VerifyStreamTicketScoped(expectedToken, ticket, kind, drive, nodeID, ep, time.Now()) || (kind == "stream" && vaultEpochFn == nil && authEpochFn == nil && VerifyStreamTicketWithEpoch(expectedToken, ticket, drive, nodeID, ep, time.Now()))) {
					next.ServeHTTP(w, r)
					return
				}
			}
		}
		if provided == "" && allowsQueryToken(r.URL.Path) {
			provided = r.URL.Query().Get("token")
		}

		if provided == "" || subtle.ConstantTimeCompare([]byte(provided), expected) != 1 {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Missing or invalid bearer token.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// LoopbackHostMiddleware blocks DNS-rebinding requests whose Host header is not a loopback host.
func LoopbackHostMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if host == "" {
			writeError(w, http.StatusForbidden, "FORBIDDEN_HOST", "Invalid Host header.")
			return
		}
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		} else {
			host = strings.Trim(host, "[]")
		}
		switch strings.ToLower(host) {
		case "127.0.0.1", "localhost", "::1":
			next.ServeHTTP(w, r)
		default:
			writeError(w, http.StatusForbidden, "FORBIDDEN_HOST", "Request blocked: non-loopback Host header.")
		}
	})
}

// LoopbackCORSMiddleware reflects only strict loopback/local app origins (zero wildcard *).
func LoopbackCORSMiddleware(next http.Handler) http.Handler {
	return LoopbackCORSMiddlewareForPort(nil, next)
}

// LoopbackCORSMiddlewareForPort restricts http/https loopback origins to the active server port when known.
func LoopbackCORSMiddlewareForPort(portFn func() int, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		expectedPort := 0
		if portFn != nil {
			expectedPort = portFn()
		}
		if origin != "" && isLoopbackOriginForPort(origin, expectedPort) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Range")
			w.Header().Set("Access-Control-Expose-Headers", "Content-Range, Content-Length, Accept-Ranges, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PATCH, PUT, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func extractBearerToken(authHeader string) string {
	if authHeader == "" {
		return ""
	}
	parts := strings.SplitN(authHeader, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

func allowsQueryToken(path string) bool {
	return path == "/ws" ||
		strings.HasPrefix(path, "/api/v1/stream/") ||
		strings.HasPrefix(path, "/api/v1/thumbs/")
}

func isLoopbackOrigin(origin string) bool {
	return isLoopbackOriginForPort(origin, 0)
}

func isLoopbackOriginForPort(origin string, expectedPort int) bool {
	u, err := url.Parse(origin)
	if err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch u.Scheme {
	case "wails":
		return host == "wails" || host == "wails.localhost" || host == "localhost"
	case "capacitor":
		return host == "localhost"
	case "https":
		if host == "localhost" && u.Port() == "" {
			return true
		}
		if host != "127.0.0.1" && host != "localhost" && host != "wails.localhost" {
			return false
		}
		if expectedPort > 0 {
			return u.Port() == fmt.Sprintf("%d", expectedPort)
		}
		return true
	case "http":
		if host != "127.0.0.1" && host != "localhost" && host != "wails.localhost" {
			return false
		}
		if expectedPort > 0 {
			return u.Port() == fmt.Sprintf("%d", expectedPort)
		}
		return true
	default:
		return false
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, errorEnvelope{
		Error: errorBody{
			Code:          code,
			Message:       msg,
			RetryAfterSec: 0,
		},
	})
}
