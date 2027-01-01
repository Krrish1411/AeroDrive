package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/systray"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

var (
	cachedMinimizeToTray   atomic.Bool
	minimizeToTrayLoaded   atomic.Bool
	trayMenuMu             sync.Mutex
	trayMountItem          *systray.MenuItem
	trayPauseItem          *systray.MenuItem
)

//go:embed build/appicon.png
var trayIconBytes []byte

func trayAPIRequest(method, path string, ready EngineReady, body string) (*http.Response, error) {
	client := &http.Client{Timeout: 2 * time.Second}
	var r *http.Request
	var err error
	if body != "" {
		r, err = http.NewRequest(method, ready.URL+path, strings.NewReader(body))
	} else {
		r, err = http.NewRequest(method, ready.URL+path, nil)
	}
	if err != nil {
		return nil, err
	}
	r.Header.Set("Authorization", "Bearer "+ready.Token)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	return client.Do(r)
}

func notifyTray(title, message string) {
	log.Printf("aerodrive-tray: %s: %s", title, message)
	if runtime.GOOS == "linux" {
		if bin, err := exec.LookPath("notify-send"); err == nil {
			cmd := exec.Command(bin, "-a", "AeroDrive", title, message)
			if cmd.Start() == nil {
				go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
			}
		}
		return
	}
	if runtime.GOOS == "windows" {
		safeT := strings.ReplaceAll(title, "'", "''")
		safeM := strings.ReplaceAll(message, "'", "''")
		ps := "[void][System.Reflection.Assembly]::LoadWithPartialName('System.Windows.Forms');" +
			"$n=New-Object System.Windows.Forms.NotifyIcon;" +
			"$n.Icon=[System.Drawing.SystemIcons]::Information;$n.Visible=$true;" +
			"$n.ShowBalloonTip(4000,'" + safeT + "','" + safeM + "','Info');Start-Sleep -Seconds 5;$n.Dispose()"
		cmd := exec.Command("powershell.exe", "-NoProfile", "-WindowStyle", "Hidden", "-Command", ps)
		if cmd.Start() == nil {
			go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
		}
	}
}

func resyncTray(ready EngineReady) {
	if ready.URL == "" {
		return
	}
	refreshMinimizeToTray(ready)
	trayMenuMu.Lock()
	mm, mp := trayMountItem, trayPauseItem
	trayMenuMu.Unlock()
	if mm != nil && mp != nil {
		go syncTrayLabels(ready, mm, mp)
	}
}

func refreshMinimizeToTray(ready EngineReady) {
	if ready.URL == "" {
		return
	}
	client := &http.Client{Timeout: 1 * time.Second}
	req, err := http.NewRequest(http.MethodGet, ready.URL+"/api/v1/config", nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+ready.Token)
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer func() { _ = resp.Body.Close() }()
	var cfg struct {
		MinimizeToTrayOnClose *bool `json:"minimize_to_tray_on_close"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&cfg); err == nil && cfg.MinimizeToTrayOnClose != nil {
		cachedMinimizeToTray.Store(*cfg.MinimizeToTrayOnClose)
		minimizeToTrayLoaded.Store(true)
	}
}

func readTrayErrBody(r io.Reader) string {
	b, _ := io.ReadAll(io.LimitReader(r, 256))
	s := strings.TrimSpace(string(b))
	if s == "" {
		return "request failed"
	}
	return s
}

func syncTrayLabels(ready EngineReady, mMount, mPause *systray.MenuItem) (mounted, paused bool) {
	if resp, err := trayAPIRequest(http.MethodGet, "/api/v1/mount/status", ready, ""); err == nil {
		if resp.StatusCode == http.StatusOK {
			var st struct {
				Mounted bool `json:"mounted"`
			}
			if json.NewDecoder(resp.Body).Decode(&st) == nil {
				mounted = st.Mounted
			}
		}
		_ = resp.Body.Close()
	}
	if mounted {
		mMount.SetTitle("Unmount Drive")
	} else {
		mMount.SetTitle("Mount Drive")
	}
	if resp, err := trayAPIRequest(http.MethodGet, "/api/v1/transfers/status", ready, ""); err == nil {
		if resp.StatusCode == http.StatusOK {
			var st struct {
				Paused bool `json:"paused"`
			}
			if json.NewDecoder(resp.Body).Decode(&st) == nil {
				paused = st.Paused
			}
		}
		_ = resp.Body.Close()
	}
	if paused {
		mPause.SetTitle("Resume Auto-Sync")
	} else {
		mPause.SetTitle("Pause Auto-Sync")
	}
	return mounted, paused
}

func startSystemTray(ctx context.Context, getReady func() (EngineReady, bool), onQuit func()) func() {
	start, end := systray.RunWithExternalLoop(func() {
		if len(trayIconBytes) > 0 {
			systray.SetIcon(trayIconBytes)
		}
		systray.SetTitle("AeroDrive")
		systray.SetTooltip("AeroDrive — Telegram Cloud Drive")

		mOpen := systray.AddMenuItem("Open AeroDrive", "Show AeroDrive window")
		mMount := systray.AddMenuItem("Mount Drive", "Mount or unmount ~/AeroDrive")
		mPause := systray.AddMenuItem("Pause Auto-Sync", "Pause or resume active transfers")
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("Quit AeroDrive", "Unmount drive and exit completely")

		trayMenuMu.Lock()
		trayMountItem, trayPauseItem = mMount, mPause
		trayMenuMu.Unlock()

		if ready, ok := getReady(); ok && ready.URL != "" {
			go resyncTray(ready)
		}
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-mOpen.ClickedCh:
					wailsruntime.WindowShow(ctx)
					wailsruntime.WindowUnminimise(ctx)
				case <-mMount.ClickedCh:
					ready, ok := getReady()
					if !ok || ready.URL == "" {
						notifyTray("AeroDrive", "Engine not ready")
						continue
					}
					go refreshMinimizeToTray(ready)
					resp, err := trayAPIRequest(http.MethodGet, "/api/v1/mount/status", ready, "")
					if err != nil {
						notifyTray("AeroDrive", "Mount status failed: "+err.Error())
						continue
					}
					if resp.StatusCode < 200 || resp.StatusCode >= 300 {
						msg := readTrayErrBody(resp.Body)
						_ = resp.Body.Close()
						notifyTray("AeroDrive", "Mount status failed: "+msg)
						continue
					}
					var st struct{ Mounted bool `json:"mounted"` }
					_ = json.NewDecoder(resp.Body).Decode(&st)
					_ = resp.Body.Close()
					action := "/api/v1/mount/enable"
					if st.Mounted { action = "/api/v1/mount/disable" }
					r2, e2 := trayAPIRequest(http.MethodPost, action, ready, "{}")
					if e2 != nil {
						notifyTray("AeroDrive", "Mount action failed: "+e2.Error())
						continue
					}
					if r2.StatusCode < 200 || r2.StatusCode >= 300 {
						msg := readTrayErrBody(r2.Body)
						_ = r2.Body.Close()
						notifyTray("AeroDrive", "Mount action failed: "+msg)
						continue
					}
					_ = r2.Body.Close()
					syncTrayLabels(ready, mMount, mPause)
				case <-mPause.ClickedCh:
					ready, ok := getReady()
					if !ok || ready.URL == "" {
						notifyTray("AeroDrive", "Engine not ready")
						continue
					}
					go refreshMinimizeToTray(ready)
					resp, err := trayAPIRequest(http.MethodGet, "/api/v1/transfers/status", ready, "")
					if err != nil || resp.StatusCode != http.StatusOK {
						if resp != nil { _ = resp.Body.Close() }
						notifyTray("AeroDrive", "Could not read transfer status")
						continue
					}
					var st struct{ Paused bool `json:"paused"` }
					decErr := json.NewDecoder(resp.Body).Decode(&st)
					_ = resp.Body.Close()
					if decErr != nil {
						notifyTray("AeroDrive", "Could not parse transfer status")
						continue
					}
					endpoint := "/api/v1/transfers/pause-all"
					if st.Paused { endpoint = "/api/v1/transfers/resume-all" }
					r2, e2 := trayAPIRequest(http.MethodPost, endpoint, ready, "{}")
					if e2 != nil {
						notifyTray("AeroDrive", "Sync toggle failed: "+e2.Error())
						continue
					}
					if r2.StatusCode < 200 || r2.StatusCode >= 300 {
						msg := readTrayErrBody(r2.Body)
						_ = r2.Body.Close()
						notifyTray("AeroDrive", "Sync toggle failed: "+msg)
						continue
					}
					_ = r2.Body.Close()
					syncTrayLabels(ready, mMount, mPause)
				case <-mQuit.ClickedCh:
					if onQuit != nil { onQuit() }
					return
				}
			}
		}()
	}, func() {})
	start()
	return end
}

func shouldMinimizeToTray(ready EngineReady) bool {
	if !minimizeToTrayLoaded.Load() {
		refreshMinimizeToTray(ready)
	} else {
		go refreshMinimizeToTray(ready)
	}
	return cachedMinimizeToTray.Load()
}
