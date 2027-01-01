package api

import (
	"net/http"
	"strings"
)

// OfflineGuardMiddleware allows local SQLite reads when offline (adding X-AeroDrive-Offline: true)
// and rejects cloud-dependent transfers, streaming, and sync mutations with 503 ERR_OFFLINE_READ_ONLY.
func OfflineGuardMiddleware(isOffline func() bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isOffline != nil && isOffline() {
			w.Header().Set("X-AeroDrive-Offline", "true")
			if isCloudDependentRequest(r.Method, r.URL.Path) {
				writeError(w, http.StatusServiceUnavailable, "ERR_OFFLINE_READ_ONLY", "AeroDrive is in Offline Read-Only Mode")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isCloudDependentRequest(method, path string) bool {
	if strings.HasPrefix(path, "/api/v1/stream/") {
		return true
	}
	if method == http.MethodGet && path == "/api/v1/transfers/download-batch-zip" {
		return true
	}
	if method == http.MethodPost && strings.HasPrefix(path, "/api/v1/transfers/") {
		if strings.HasSuffix(path, "/cancel") ||
			strings.HasSuffix(path, "/pause") ||
			strings.HasSuffix(path, "/pause-all") ||
			path == "/api/v1/transfers/resume-all" ||
			strings.HasSuffix(path, "/resume") {
			return false
		}
		return true
	}
	if method == http.MethodPost && (strings.HasPrefix(path, "/api/v1/sync/") ||
		strings.HasPrefix(path, "/api/v1/repack/") ||
		path == "/api/v1/pcsync/scan") {
		return true
	}
	return false
}
