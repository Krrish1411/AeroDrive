package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/systray"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

var (
	cachedMinimizeToTray atomic.Bool
	minimizeToTrayLoaded atomic.Bool
	trayReady            atomic.Bool
	trayActionBusy       atomic.Bool
	trayMenuMu           sync.Mutex
	trayMountItem        *systray.MenuItem
	trayPauseItem        *systray.MenuItem

	trayHTTPTransport = &http.Transport{
		MaxIdleConns:        4,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     30 * time.Second,
	}
	trayActionClient = &http.Client{Timeout: 10 * time.Second, Transport: trayHTTPTransport}
	trayConfigClient = &http.Client{Timeout: 1 * time.Second, Transport: trayHTTPTransport}
)

func trayAPIRequest(method, path string, ready EngineReady, body string) (*http.Response, error) {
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
	return trayActionClient.Do(r)
}

func resyncTray(ready EngineReady) {
	if ready.URL == "" || !trayReady.Load() {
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
	req, err := http.NewRequest(http.MethodGet, ready.URL+"/api/v1/config", nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+ready.Token)
	resp, err := trayConfigClient.Do(req)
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
		trayReady.Store(hasSystemTrayHost())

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
					if !trayActionBusy.CompareAndSwap(false, true) {
						continue
					}
					go func() {
						defer trayActionBusy.Store(false)
						handleTrayMountToggle(getReady, mMount, mPause)
					}()
				case <-mPause.ClickedCh:
					if !trayActionBusy.CompareAndSwap(false, true) {
						continue
					}
					go func() {
						defer trayActionBusy.Store(false)
						handleTrayPauseToggle(getReady, mMount, mPause)
					}()
				case <-mQuit.ClickedCh:
					if onQuit != nil { onQuit() }
					return
				}
			}
		}()
	}, func() {
		trayReady.Store(false)
		trayMenuMu.Lock()
		trayMountItem = nil
		trayPauseItem = nil
		trayMenuMu.Unlock()
	})
	start()
	return end
}

func handleTrayMountToggle(getReady func() (EngineReady, bool), mMount, mPause *systray.MenuItem) {
	ready, ok := getReady()
	if !ok || ready.URL == "" {
		notifyTray("AeroDrive", "Engine not ready")
		return
	}
	go refreshMinimizeToTray(ready)
	resp, err := trayAPIRequest(http.MethodGet, "/api/v1/mount/status", ready, "")
	if err != nil {
		notifyTray("AeroDrive", "Mount status failed: "+err.Error())
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := readTrayErrBody(resp.Body)
		_ = resp.Body.Close()
		notifyTray("AeroDrive", "Mount status failed: "+msg)
		return
	}
	var st struct{ Mounted bool `json:"mounted"` }
	_ = json.NewDecoder(resp.Body).Decode(&st)
	_ = resp.Body.Close()
	action := "/api/v1/mount/enable"
	if st.Mounted {
		action = "/api/v1/mount/disable"
	}
	r2, e2 := trayAPIRequest(http.MethodPost, action, ready, "{}")
	if e2 != nil {
		notifyTray("AeroDrive", "Mount action failed: "+e2.Error())
		syncTrayLabels(ready, mMount, mPause)
		return
	}
	if r2.StatusCode < 200 || r2.StatusCode >= 300 {
		msg := readTrayErrBody(r2.Body)
		_ = r2.Body.Close()
		notifyTray("AeroDrive", "Mount action failed: "+msg)
		syncTrayLabels(ready, mMount, mPause)
		return
	}
	_ = r2.Body.Close()
	syncTrayLabels(ready, mMount, mPause)
}

func handleTrayPauseToggle(getReady func() (EngineReady, bool), mMount, mPause *systray.MenuItem) {
	ready, ok := getReady()
	if !ok || ready.URL == "" {
		notifyTray("AeroDrive", "Engine not ready")
		return
	}
	go refreshMinimizeToTray(ready)
	resp, err := trayAPIRequest(http.MethodGet, "/api/v1/transfers/status", ready, "")
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		notifyTray("AeroDrive", "Could not read transfer status")
		return
	}
	var st struct{ Paused bool `json:"paused"` }
	decErr := json.NewDecoder(resp.Body).Decode(&st)
	_ = resp.Body.Close()
	if decErr != nil {
		notifyTray("AeroDrive", "Could not parse transfer status")
		return
	}
	endpoint := "/api/v1/transfers/pause-all"
	if st.Paused {
		endpoint = "/api/v1/transfers/resume-all"
	}
	r2, e2 := trayAPIRequest(http.MethodPost, endpoint, ready, "{}")
	if e2 != nil {
		notifyTray("AeroDrive", "Sync toggle failed: "+e2.Error())
		return
	}
	if r2.StatusCode < 200 || r2.StatusCode >= 300 {
		msg := readTrayErrBody(r2.Body)
		_ = r2.Body.Close()
		notifyTray("AeroDrive", "Sync toggle failed: "+msg)
		return
	}
	_ = r2.Body.Close()
	syncTrayLabels(ready, mMount, mPause)
}

func shouldMinimizeToTray(ready EngineReady) bool {
	if !minimizeToTrayLoaded.Load() {
		refreshMinimizeToTray(ready)
	} else {
		go refreshMinimizeToTray(ready)
	}
	return cachedMinimizeToTray.Load()
}
