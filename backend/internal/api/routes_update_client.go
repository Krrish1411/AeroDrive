package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

func newUpdateHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 {
				return fmt.Errorf("update check: too many redirects")
			}
			if req.URL.Scheme != "https" {
				return fmt.Errorf("update check: refusing non-HTTPS redirect to %s", req.URL.Scheme)
			}
			host := strings.ToLower(req.URL.Hostname())
			if host != "api.github.com" && host != "github.com" {
				return fmt.Errorf("update check: refusing redirect to untrusted host %q", host)
			}
			return nil
		},
	}
}
