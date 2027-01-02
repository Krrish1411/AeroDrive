package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStoreRestartedEngineStopsWhenForceQuit(t *testing.T) {
	var forceQuit atomic.Bool
	var enginePtr atomic.Pointer[EngineProcess]
	var readyPtr atomic.Pointer[EngineReady]
	forceQuit.Store(true)

	ep := &EngineProcess{
		ready: EngineReady{URL: "http://127.0.0.1:18420", Port: 18420, Token: "tok"},
		done:  make(chan struct{}),
	}
	close(ep.done)

	nr, ok := storeRestartedEngine(ep, &forceQuit, &enginePtr, &readyPtr)
	if ok || nr.URL != "" {
		t.Fatalf("expected restarted engine to be rejected when forceQuit=true, got ok=%v nr=%+v", ok, nr)
	}
	if !ep.stopped.Load() {
		t.Fatalf("expected ep.Stop() to be called when forceQuit=true")
	}
	if enginePtr.Load() != nil || readyPtr.Load() != nil {
		t.Fatalf("expected enginePtr/readyPtr to remain nil when forceQuit=true")
	}
}

func TestValidateExternalStreamURLBlocksTraversal(t *testing.T) {
	cases := []string{
		"http://127.0.0.1:18420/api/v1/stream/../nodes?ticket=abc",
		"http://127.0.0.1:18420/api/v1/stream/../auth/logout",
		"http://127.0.0.1:18420/api/v1/stream/%2e%2e/nodes",
		"http://127.0.0.1:18420/api/v1/nodes?ticket=abc",
		"http://127.0.0.1:18420/api/v1/stream/normal/n1?token=secret",
		"http://127.0.0.1:18420/api/v1/stream/normal/n1\n?ticket=abc",
	}
	for _, raw := range cases {
		if _, err := validateExternalStreamURL(raw, 18420); err == nil {
			t.Fatalf("expected invalid stream URL to be rejected: %q", raw)
		}
	}
	valid := "http://127.0.0.1:18420/api/v1/stream/normal/n1?ticket=abc"
	got, err := validateExternalStreamURL(valid, 18420)
	if err != nil {
		t.Fatalf("expected valid stream URL to pass: %v", err)
	}
	if got != valid {
		t.Fatalf("unexpected cleaned URL: got %q want %q", got, valid)
	}
}

func TestValidateExternalURLRejectsControlCharsAndInvalidHosts(t *testing.T) {
	bad := []string{
		"https://example.com/\nfoo",
		"https://example.com/\rfoo",
		"https://example.com/\x00foo",
		"https://",
		"ftp://example.com/file",
		"javascript:alert(1)",
	}
	for _, raw := range bad {
		if _, err := validateExternalURL(raw); err == nil {
			t.Fatalf("expected URL to be rejected: %q", raw)
		}
	}
	if _, err := validateExternalURL("https://github.com/krrish1411/AeroDrive"); err != nil {
		t.Fatalf("expected valid https URL to pass: %v", err)
	}
}

func TestInjectAeroDriveConfigCaseInsensitiveAndNoDoctypePrepend(t *testing.T) {
	rp := &EngineReady{URL: "http://127.0.0.1:18420", Token: "t1"}

	upper := []byte("<!DOCTYPE html><html><HEAD><title>A</title></HEAD><body></body></html>")
	out := injectAeroDriveConfig(upper, rp)
	if !bytes.HasPrefix(out, []byte("<!DOCTYPE html>")) {
		t.Fatalf("script prepended before DOCTYPE: %s", string(out))
	}
	if !bytes.Contains(out, []byte(`window.__AERODRIVE_CONFIG__=`)) {
		t.Fatalf("missing injected config script: %s", string(out))
	}

	noHead := []byte("<!DOCTYPE html><html><body>hi</body></html>")
	outNoHead := injectAeroDriveConfig(noHead, rp)
	if !bytes.HasPrefix(outNoHead, []byte("<!DOCTYPE html>")) {
		t.Fatalf("script prepended before DOCTYPE when head is missing: %s", string(outNoHead))
	}
}

func TestShouldReloadOnHealthProbeSkipsSlowTimeoutAndReloadsOn401(t *testing.T) {
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowSrv.Close()

	fastClient := &http.Client{Timeout: 40 * time.Millisecond}
	rpSlow := &EngineReady{URL: slowSrv.URL, Token: "tok"}
	if shouldReloadOnHealthProbe(fastClient, rpSlow) {
		t.Fatalf("slow timeout must NOT trigger destructive reload")
	}

	unauthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer unauthSrv.Close()
	rpUnauth := &EngineReady{URL: unauthSrv.URL, Token: "bad"}
	if !shouldReloadOnHealthProbe(fastClient, rpUnauth) {
		t.Fatalf("expected 401 health probe to trigger reload")
	}
}

func TestFormatLinuxAutostartEntryRejectsCRLFNUL(t *testing.T) {
	for _, bad := range []string{"/tmp/a\nExec=/tmp/evil", "/tmp/a\rExec=/tmp/evil", "/tmp/a\x00b"} {
		if _, err := formatLinuxAutostartEntry(bad); err == nil {
			t.Fatalf("expected control chars in autostart path to be rejected: %q", bad)
		}
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "AeroDrive.AppImage")
	if err := os.WriteFile(bin, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	entry, err := formatLinuxAutostartEntry(bin)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := parseDesktopExecPath(entry); got != bin {
		t.Fatalf("parseDesktopExecPath: got %q want %q", got, bin)
	}
}

func TestBuildWindowsNotifyCmdLoadsSystemDrawing(t *testing.T) {
	cmd := buildWindowsNotifyCmd("Title", "Message")
	joined := strings.Join(cmd.Args, " ")
	if !strings.Contains(joined, "LoadWithPartialName('System.Drawing')") {
		t.Fatalf("expected Windows notify script to load System.Drawing: %q", joined)
	}
}

func TestResyncTrayReturnsEarlyWhenNotReady(t *testing.T) {
	prev := trayReady.Swap(false)
	defer trayReady.Store(prev)
	minimizeToTrayLoaded.Store(false)
	// Must not panic, touch nil menu items, or attempt to load config when tray is not ready.
	resyncTray(EngineReady{URL: "http://127.0.0.1:1", Token: "tok"})
	if minimizeToTrayLoaded.Load() {
		t.Fatalf("expected resyncTray to return early without loading config when trayReady=false")
	}
}

func TestProcWindowsClosesJobOnSetInfoFailure(t *testing.T) {
	raw, err := os.ReadFile("proc_windows.go")
	if err != nil {
		t.Fatalf("read proc_windows.go: %v", err)
	}
	src := string(raw)
	idx := strings.Index(src, "SetInformationJobObject failed")
	if idx < 0 {
		t.Fatalf("expected SetInformationJobObject error log in proc_windows.go")
	}
	snippet := src[idx : idx+160]
	if !strings.Contains(snippet, "closeJobObject(job)") || !strings.Contains(snippet, "return 0") {
		t.Fatalf("expected closeJobObject(job) and return 0 on SetInformationJobObject failure, got: %s", snippet)
	}
}

func TestProcUnixGlobsRenderNodes(t *testing.T) {
	raw, err := os.ReadFile("proc_unix.go")
	if err != nil {
		t.Fatalf("read proc_unix.go: %v", err)
	}
	src := string(raw)
	if strings.Contains(src, "/dev/dri/renderD128") {
		t.Fatalf("proc_unix.go must not hardcode /dev/dri/renderD128")
	}
	if !strings.Contains(src, `filepath.Glob("/dev/dri/renderD*")`) {
		t.Fatalf("proc_unix.go should glob /dev/dri/renderD*")
	}
}
