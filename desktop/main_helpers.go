package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

var (
	headCloseRe = regexp.MustCompile(`(?i)</head>`)
	headOpenRe  = regexp.MustCompile(`(?i)<head(?:\s[^>]*)?>`)

	healthProbeTransport = &http.Transport{
		MaxIdleConns:        4,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     30 * time.Second,
	}
	healthProbeClient = &http.Client{
		Timeout:   2 * time.Second,
		Transport: healthProbeTransport,
	}
)

// validateExternalURL validates an http(s) URL before passing it to the OS browser.
func validateExternalURL(rawURL string) (string, error) {
	clean := strings.TrimSpace(rawURL)
	if strings.ContainsAny(clean, "\r\n\x00") {
		return "", fmt.Errorf("desktop.openExternalURL: invalid control character in URL")
	}
	u, err := url.Parse(clean)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("desktop.openExternalURL: only valid http(s) URLs allowed")
	}
	return u.String(), nil
}

// injectAeroDriveConfig injects window.__AERODRIVE_CONFIG__ inside <head> without ever prepending before <!DOCTYPE html>.
func injectAeroDriveConfig(raw []byte, rp *EngineReady) []byte {
	if rp == nil {
		return raw
	}
	cfgJSON, err := json.Marshal(map[string]string{
		"apiBaseUrl": rp.URL,
		"token":      rp.Token,
	})
	if err != nil {
		return raw
	}
	injectScript := []byte(`<script>window.__AERODRIVE_CONFIG__=` + string(cfgJSON) + `;</script>`)
	if loc := headCloseRe.FindIndex(raw); loc != nil {
		out := make([]byte, 0, len(raw)+len(injectScript))
		out = append(out, raw[:loc[0]]...)
		out = append(out, injectScript...)
		out = append(out, raw[loc[0]:]...)
		return out
	}
	if loc := headOpenRe.FindIndex(raw); loc != nil {
		out := make([]byte, 0, len(raw)+len(injectScript))
		out = append(out, raw[:loc[1]]...)
		out = append(out, injectScript...)
		out = append(out, raw[loc[1]:]...)
		return out
	}
	if bytes.Contains(bytes.ToLower(raw), []byte("<!doctype")) {
		return raw
	}
	return append(injectScript, raw...)
}

func isConnRefusedErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && errors.Is(opErr.Err, syscall.ECONNREFUSED) {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "connection refused")
}

// shouldReloadOnHealthProbe probes /api/v1/health with a 2s timeout.
// It returns true only for connection-refused or 401 errors (never on a single slow timeout).
func shouldReloadOnHealthProbe(client *http.Client, rp *EngineReady) bool {
	if rp == nil || rp.URL == "" {
		return false
	}
	if client == nil {
		client = healthProbeClient
	}
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequest(http.MethodGet, rp.URL+"/api/v1/health", nil)
		if err != nil {
			return false
		}
		req.Header.Set("Authorization", "Bearer "+rp.Token)
		resp, err := client.Do(req)
		if err == nil {
			status := resp.StatusCode
			_ = resp.Body.Close()
			if status == http.StatusOK {
				return false
			}
			if status == http.StatusUnauthorized {
				return true
			}
			return false
		}
		if isConnRefusedErr(err) {
			return true
		}
		// Slow response / timeout: retry once, do not force-reload UI on busy engine.
		if attempt == 0 {
			time.Sleep(150 * time.Millisecond)
		}
	}
	return false
}

// storeRestartedEngine guards against quitting while startEngineProcess is in flight.
// If forceQuit became true before or during Store, it stops the newly spawned engine and returns false.
func storeRestartedEngine(
	next *EngineProcess,
	forceQuit *atomic.Bool,
	enginePtr *atomic.Pointer[EngineProcess],
	readyPtr *atomic.Pointer[EngineReady],
) (EngineReady, bool) {
	if next == nil {
		return EngineReady{}, false
	}
	if forceQuit.Load() {
		next.Stop()
		return EngineReady{}, false
	}
	nr := next.Ready()
	enginePtr.Store(next)
	readyPtr.Store(&nr)
	if forceQuit.Load() {
		next.Stop()
		return EngineReady{}, false
	}
	return nr, true
}
