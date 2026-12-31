package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// wrapStaticHandler serves built SPA assets from uiDir on non-/api/ and non-/ws
// GET/HEAD requests without requiring Bearer authentication. API and WebSocket
// traffic always routes directly through apiHandler (CORS + Auth + OfflineGuard).
func wrapStaticHandler(uiDir string, apiHandler http.Handler) http.Handler {
	if uiDir == "" {
		return apiHandler
	}
	indexPath := filepath.Join(uiDir, "index.html")
	if info, err := os.Stat(indexPath); err != nil || info.IsDir() {
		return apiHandler
	}
	absUI, err := filepath.Abs(uiDir)
	if err != nil {
		return apiHandler
	}
	fileServer := http.FileServer(http.Dir(absUI))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/ws" {
			apiHandler.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			apiHandler.ServeHTTP(w, r)
			return
		}
		cleaned := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
		candidate := filepath.Join(absUI, cleaned)
		prefix := absUI + string(filepath.Separator)
		if (candidate == absUI || strings.HasPrefix(candidate, prefix)) && cleaned != "." && !strings.HasPrefix(cleaned, "..") {
			if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		http.ServeFile(w, r, indexPath)
	})
}
