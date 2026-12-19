package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime"
)

const (
	defaultPort = 18420
	windowBgHex = "#0B0F17"
)

func main() {
	browserMode := flag.Bool("browser", false, "Open AeroDrive in the default system browser instead of a native WebView")
	safeGPU := flag.Bool("safe-gpu", false, "Enable safe GPU fallback mode on Linux WebKitGTK")
	port := flag.Int("port", defaultPort, "Loopback HTTP/WS port (0 for random free port)")
	flag.Parse()

	if *safeGPU && runtime.GOOS == "linux" {
		_ = os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
	}

	url := fmt.Sprintf("http://127.0.0.1:%d", *port)
	log.Printf("AeroDrive Desktop v0.9.0-rc1 starting (browser=%t safe_gpu=%t bg=%s url=%s)", *browserMode, *safeGPU, windowBgHex, url)

	if *browserMode {
		if err := openSystemBrowser(url); err != nil {
			log.Printf("open browser manually at %s (%v)", url, err)
		}
		return
	}

	log.Printf("Run with 'wails build' in desktop/ to bundle frontend/dist with native tray & WebView.")
}

func openSystemBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		return fmt.Errorf("unsupported platform %s", runtime.GOOS)
	}
	return cmd.Start()
}
