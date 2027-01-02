package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	defaultWinWidth  = 1200
	defaultWinHeight = 780
	minWinWidth      = 380
	minWinHeight     = 560
)

type windowState struct {
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximized bool `json:"maximized"`
}

func windowStatePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "AeroDrive", "window_state.json"), nil
}

func loadWindowState() windowState {
	ws := windowState{Width: defaultWinWidth, Height: defaultWinHeight}
	path, err := windowStatePath()
	if err != nil {
		return ws
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ws
	}
	var loaded windowState
	if json.Unmarshal(raw, &loaded) != nil {
		return ws
	}
	if loaded.Width >= minWinWidth {
		ws.Width = loaded.Width
	}
	if loaded.Height >= minWinHeight {
		ws.Height = loaded.Height
	}
	ws.Maximized = loaded.Maximized
	return ws
}

func saveWindowState(ws windowState) {
	path, err := windowStatePath()
	if err != nil {
		return
	}
	if ws.Width < minWinWidth {
		ws.Width = defaultWinWidth
	}
	if ws.Height < minWinHeight {
		ws.Height = defaultWinHeight
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	data, err := json.Marshal(ws)
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

func captureWindowState(ctx context.Context, ws *windowState) {
	if ctx == nil || ws == nil {
		return
	}
	if w, h := wailsruntime.WindowGetSize(ctx); w >= minWinWidth && h >= minWinHeight {
		ws.Width = w
		ws.Height = h
	}
	ws.Maximized = wailsruntime.WindowIsMaximised(ctx)
}

// SyncTray refreshes system tray labels and minimize-to-tray config from the live engine.
func (b *DesktopBridge) SyncTray() {
	if b.readyPtr == nil {
		return
	}
	if rp := b.readyPtr.Load(); rp != nil && rp.URL != "" {
		go resyncTray(*rp)
	}
}
