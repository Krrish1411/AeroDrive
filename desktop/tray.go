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
	"time"

	"fyne.io/systray"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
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
			_ = exec.Command(bin, "-a", "AeroDrive", title, message).Start()
		}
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

		if ready, ok := getReady(); ok && ready.URL != "" {
			go syncTrayLabels(ready, mMount, mPause)
		}
		go func() {
			paused := false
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
					var st struct {
						Mounted bool `json:"mounted"`
					}
					_ = json.NewDecoder(resp.Body).Decode(&st)
					_ = resp.Body.Close()
					action := "/api/v1/mount/enable"
					if st.Mounted {
						action = "/api/v1/mount/disable"
					}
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
					if st.Mounted {
						mMount.SetTitle("Mount Drive")
					} else {
						mMount.SetTitle("Unmount Drive")
					}
				case <-mPause.ClickedCh:
					ready, ok := getReady()
					if !ok || ready.URL == "" {
						notifyTray("AeroDrive", "Engine not ready")
						continue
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
					nextPaused := !paused
					endpoint := "/api/v1/transfers/resume-all"
					if nextPaused {
						endpoint = "/api/v1/transfers/pause-all"
					}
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
					paused = nextPaused
					if paused {
						mPause.SetTitle("Resume Auto-Sync")
					} else {
						mPause.SetTitle("Pause Auto-Sync")
					}
				case <-mQuit.ClickedCh:
					if onQuit != nil {
						onQuit()
					}
					return
				}
			}
		}()
	}, func() {})
	start()
	return end
}

func shouldMinimizeToTray(ready EngineReady) bool {
	client := &http.Client{Timeout: 250 * time.Millisecond}
	req, err := http.NewRequest(http.MethodGet, ready.URL+"/api/v1/config", nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+ready.Token)
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	var cfg struct {
		MinimizeToTrayOnClose *bool `json:"minimize_to_tray_on_close"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&cfg); err != nil || cfg.MinimizeToTrayOnClose == nil {
		return false
	}
	return *cfg.MinimizeToTrayOnClose
}
