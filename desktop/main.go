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
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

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
	for _, arg := range os.Args[1:] {
		if strings.HasPrefix(arg, "--ram-cap-mb=") || arg == "--safe-gpu" || arg == "--offline" {
			engineArgs = append(engineArgs, arg)
		}
	}

	engine, err := startEngineProcess(engineArgs)
	if err != nil {
		return err
	}
	defer engine.Stop()

	subFS, err := fs.Sub(embeddedAssets, "frontend/dist")
	if err != nil {
		return fmt.Errorf("desktop.assets: %w", err)
	}

	ready := engine.Ready()
	cfgJSON, err := json.Marshal(map[string]string{
		"apiBaseUrl": ready.URL,
		"token":      ready.Token,
	})
	if err != nil {
		return fmt.Errorf("desktop.config: %w", err)
	}
	injectScript := []byte(`<script>window.__AERODRIVE_CONFIG__=` + string(cfgJSON) + `;</script>`)

	middleware := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
				(r.URL.Path == "/" || r.URL.Path == "/index.html") {
				raw, readErr := fs.ReadFile(subFS, "index.html")
				if readErr == nil {
					injected := bytes.Replace(raw, []byte("</head>"), append(append([]byte{}, injectScript...), []byte("</head>")...), 1)
					if !bytes.Contains(injected, injectScript) {
						injected = append(injectScript, raw...)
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

	return wails.Run(&options.App{
		Title:            "AeroDrive",
		Width:            1200,
		Height:           780,
		MinWidth:         380,
		MinHeight:        560,
		BackgroundColour: &options.RGBA{R: 11, G: 18, B: 32, A: 255},
		AssetServer: &assetserver.Options{
			Assets:     subFS,
			Middleware: middleware,
		},
		OnShutdown: func(_ context.Context) {
			engine.Stop()
		},
	})
}
