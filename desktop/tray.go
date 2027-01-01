package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/http"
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

func startSystemTray(ctx context.Context, engine *EngineProcess, onQuit func()) func() {
	ready := engine.Ready()
	start, end := systray.RunWithExternalLoop(func() {
		if len(trayIconBytes) > 0 {
			systray.SetIcon(trayIconBytes)
		}
		systray.SetTitle("AeroDrive")
		systray.SetTooltip("AeroDrive — Telegram Cloud Drive")

		mOpen := systray.AddMenuItem("Open AeroDrive", "Show AeroDrive window")
		mMount := systray.AddMenuItem("Toggle Mount Drive", "Mount or unmount ~/AeroDrive")
		mPause := systray.AddMenuItem("Pause / Resume Auto-Sync", "Pause or resume active transfers")
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("Quit AeroDrive", "Unmount drive and exit completely")

		paused := false
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-mOpen.ClickedCh:
					wailsruntime.WindowShow(ctx)
					wailsruntime.WindowUnminimise(ctx)
				case <-mMount.ClickedCh:
					resp, err := trayAPIRequest(http.MethodGet, "/api/v1/mount/status", ready, "")
					if err != nil {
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
					if r2, e2 := trayAPIRequest(http.MethodPost, action, ready, "{}"); e2 == nil {
						_ = r2.Body.Close()
					}
				case <-mPause.ClickedCh:
					if resp, err := trayAPIRequest(http.MethodGet, "/api/v1/transfers/status", ready, ""); err == nil {
						var st struct {
							Paused bool `json:"paused"`
						}
						if json.NewDecoder(resp.Body).Decode(&st) == nil {
							paused = st.Paused
						}
						_ = resp.Body.Close()
					}
					paused = !paused
					endpoint := "/api/v1/transfers/resume-all"
					if paused {
						endpoint = "/api/v1/transfers/pause-all"
					}
					if r2, e2 := trayAPIRequest(http.MethodPost, endpoint, ready, "{}"); e2 == nil {
						_ = r2.Body.Close()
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
