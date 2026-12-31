package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// DesktopBridge exposes native OS dialogs to the embedded frontend via Wails bindings.
type DesktopBridge struct {
	ctx       context.Context
	forceQuit *atomic.Bool
}

// QuitApp bypasses minimize-to-tray and exits AeroDrive completely.
func (b *DesktopBridge) QuitApp() {
	if b.forceQuit != nil {
		b.forceQuit.Store(true)
	}
	if b.ctx != nil {
		wailsruntime.Quit(b.ctx)
	}
}

// PickFolder opens a native OS directory picker and returns the selected absolute path.
func (b *DesktopBridge) PickFolder() (string, error) {
	if b.ctx == nil {
		return "", fmt.Errorf("desktop.pickFolder: window context not ready")
	}
	return wailsruntime.OpenDirectoryDialog(b.ctx, wailsruntime.OpenDialogOptions{
		Title: "Select Folder to Upload to AeroDrive",
	})
}

// OpenExternalURL opens a validated http(s) URL in the user's native OS browser.
func (b *DesktopBridge) OpenExternalURL(rawURL string) error {
	clean := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(clean, "https://") && !strings.HasPrefix(clean, "http://") {
		return fmt.Errorf("desktop.openExternalURL: only http(s) URLs allowed")
	}
	if b.ctx != nil {
		wailsruntime.BrowserOpenURL(b.ctx, clean)
		return nil
	}
	return fmt.Errorf("desktop.openExternalURL: window context not ready")
}

// OpenExternalPlayer launches an installed desktop media player (vlc, mpv, or OS default)
// for a strictly validated loopback AeroDrive stream URL.
func (b *DesktopBridge) OpenExternalPlayer(streamURL string) error {
	clean := strings.TrimSpace(streamURL)
	if !strings.HasPrefix(clean, "http://127.0.0.1:") && !strings.HasPrefix(clean, "http://localhost:") {
		return fmt.Errorf("desktop.openExternalPlayer: non-loopback URL rejected")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		for _, bin := range []string{"vlc", "mpv", "celluloid", "xdg-open"} {
			if path, err := exec.LookPath(bin); err == nil {
				cmd = exec.Command(path, clean)
				break
			}
		}
	case "windows":
		if path, err := exec.LookPath("vlc.exe"); err == nil {
			cmd = exec.Command(path, clean)
		} else {
			cmd = exec.Command("cmd", "/c", "start", "", clean)
		}
	case "darwin":
		cmd = exec.Command("open", clean)
	}
	if cmd == nil {
		return fmt.Errorf("desktop.openExternalPlayer: no external player found (install vlc or mpv)")
	}
	return cmd.Start()
}

// MediaSupportInfo reports desktop media decoder and external player availability.
type MediaSupportInfo struct {
	OS                string `json:"os"`
	HasExternalPlayer bool   `json:"has_external_player"`
	ExternalPlayer    string `json:"external_player"`
	HasInlineH264     bool   `json:"has_inline_h264"`
	Hint              string `json:"hint"`
}

// ProbeMediaSupport checks locally in <20ms whether inline H.264 decoding and VLC/mpv exist.
func (b *DesktopBridge) ProbeMediaSupport() MediaSupportInfo {
	info := MediaSupportInfo{OS: runtime.GOOS, HasInlineH264: true}
	if runtime.GOOS == "linux" {
		for _, bin := range []string{"vlc", "mpv", "celluloid"} {
			if _, err := exec.LookPath(bin); err == nil {
				info.HasExternalPlayer = true
				info.ExternalPlayer = bin
				break
			}
		}
		if gst, err := exec.LookPath("gst-inspect-1.0"); err == nil {
			ok := exec.Command(gst, "avdec_h264").Run() == nil || exec.Command(gst, "openh264dec").Run() == nil
			info.HasInlineH264 = ok
			if !ok {
				info.Hint = "Install GStreamer H.264 codec (sudo pacman -S gst-libav gst-plugins-good gst-plugins-bad) or play in " + info.ExternalPlayer
			}
		}
	} else {
		info.HasExternalPlayer = true
		info.ExternalPlayer = "default"
	}
	return info
}

var trayHintShown atomic.Bool

func shouldShowTrayHintToday() bool {
	today := time.Now().Format("2006-01-02")
	dir, err := os.UserConfigDir()
	if err != nil {
		return !trayHintShown.Swap(true)
	}
	path := filepath.Join(dir, "aerodrive", "tray_hint_date")
	if raw, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(raw)) == today {
		return false
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	_ = os.WriteFile(path, []byte(today), 0o600)
	trayHintShown.Store(true)
	return true
}

//go:embed all:frontend/dist
var embeddedAssets embed.FS

func main() {
	if err := run(); err != nil {
		log.Printf("aerodrive-desktop: %v", err)
		os.Exit(1)
	}
}

func run() error {
	var engineArgs []string
	startMinimized := false
	for _, arg := range os.Args[1:] {
		if arg == "--minimized" {
			startMinimized = true
			continue
		}
		if strings.HasPrefix(arg, "--ram-cap-mb=") || arg == "--safe-gpu" || arg == "--offline" {
			engineArgs = append(engineArgs, arg)
		}
	}

	var (
		enginePtr atomic.Pointer[EngineProcess]
		readyPtr  atomic.Pointer[EngineReady]
	)

	subFS, err := fs.Sub(embeddedAssets, "frontend/dist")
	if err != nil {
		return fmt.Errorf("desktop.assets: %w", err)
	}

	middleware := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
				(r.URL.Path == "/" || r.URL.Path == "/index.html") {
				raw, readErr := fs.ReadFile(subFS, "index.html")
				if readErr == nil {
					injected := raw
					if rp := readyPtr.Load(); rp != nil {
						if cfgJSON, mErr := json.Marshal(map[string]string{
							"apiBaseUrl": rp.URL,
							"token":      rp.Token,
						}); mErr == nil {
							injectScript := []byte(`<script>window.__AERODRIVE_CONFIG__=` + string(cfgJSON) + `;</script>`)
							injected = bytes.Replace(raw, []byte("</head>"), append(append([]byte{}, injectScript...), []byte("</head>")...), 1)
							if !bytes.Contains(injected, injectScript) {
								injected = append(injectScript, raw...)
							}
						}
					}
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.Header().Set("Cache-Control", "no-store")
					w.WriteHeader(http.StatusOK)
					if r.Method == http.MethodGet {
						_, _ = w.Write(injected)
					}
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}

	var forceQuit atomic.Bool
	var stopTray func()
	bridge := &DesktopBridge{forceQuit: &forceQuit}
	return wails.Run(&options.App{
		Title: "AeroDrive", Width: 1200, Height: 780, MinWidth: 380, MinHeight: 560, StartHidden: startMinimized,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "com.krrish1411.aerodrive",
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				if bridge.ctx == nil { return }
				var hErr error
				if rp := readyPtr.Load(); rp != nil {
					hc := &http.Client{Timeout: 300 * time.Millisecond}
					if resp, pErr := hc.Get(rp.URL + "/api/v1/health"); pErr == nil { _ = resp.Body.Close() } else {
						hErr = pErr
						log.Printf("aerodrive-desktop: second-instance health probe failed: %v", pErr)
					}
				}
				wailsruntime.WindowShow(bridge.ctx)
				wailsruntime.WindowUnminimise(bridge.ctx)
				if hErr != nil { wailsruntime.WindowReloadApp(bridge.ctx) }
			},
		},
		BackgroundColour: &options.RGBA{R: 11, G: 18, B: 32, A: 255},
		DragAndDrop: &options.DragAndDrop{EnableFileDrop: true, DisableWebViewDrop: false, CSSDropProperty: "--wails-drop-target", CSSDropValue: "drop"},
		AssetServer: &assetserver.Options{Assets: subFS, Middleware: middleware},
		OnStartup: func(ctx context.Context) {
			bridge.ctx = ctx
			eng, eErr := startEngineProcess(engineArgs)
			if eErr != nil {
				log.Printf("aerodrive-desktop: start engine failed: %v", eErr)
				wailsruntime.Quit(ctx)
				return
			}
			r := eng.Ready()
			enginePtr.Store(eng)
			readyPtr.Store(&r)
			wailsruntime.WindowReloadApp(ctx)
			stopTray = startSystemTray(ctx, eng, func() {
				forceQuit.Store(true)
				wailsruntime.Quit(ctx)
			})
			wailsruntime.OnFileDrop(ctx, func(_ int, _ int, paths []string) {
				if len(paths) > 0 {
					wailsruntime.EventsEmit(ctx, "aerodrive:native-file-drop", paths)
				}
			})
		},
		OnBeforeClose: func(ctx context.Context) bool {
			if forceQuit.Load() {
				return false
			}
			rp := readyPtr.Load()
			if rp != nil && shouldMinimizeToTray(*rp) {
				wailsruntime.WindowHide(ctx)
				if shouldShowTrayHintToday() && runtime.GOOS == "linux" {
					go func() {
						if bin, err := exec.LookPath("notify-send"); err == nil {
							_ = exec.Command(bin, "-a", "AeroDrive", "AeroDrive is running in the System Tray", "Click the tray icon to reopen, or right-click → Quit to exit completely.").Start()
						}
					}()
				}
				return true
			}
			return false
		},
		Bind: []any{bridge},
		OnShutdown: func(_ context.Context) {
			if stopTray != nil {
				stopTray()
			}
			if eng := enginePtr.Load(); eng != nil {
				eng.Stop()
			}
		},
	})
}
