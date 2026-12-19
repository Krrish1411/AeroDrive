package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

type readyMessage struct {
	Event   string `json:"event"`
	URL     string `json:"url"`
	Port    int    `json:"port"`
	Token   string `json:"token"`
	Version string `json:"version"`
}

func main() {
	if err := run(); err != nil {
		log.Printf("aerodrive-desktop: %v", err)
		os.Exit(1)
	}
}

func run() error {
	ramCapMB := flag.Int("ram-cap-mb", 0, "Override RAM budget limit in MB")
	safeGPU := flag.Bool("safe-gpu", false, "Enable safe GPU fallback mode")
	offline := flag.Bool("offline", false, "Start in offline read-only mode")
	_ = flag.Bool("browser", true, "Open UI in system browser (default without Wails tags)")
	uiDirFlag := flag.String("ui-dir", "", "Optional override path to frontend dist directory")
	flag.Parse()

	serverBin, err := locateServerBinary()
	if err != nil {
		return err
	}
	uiDir := *uiDirFlag
	if uiDir == "" {
		uiDir = locateUIDir(filepath.Dir(serverBin))
	}

	args := []string{"--port=0"}
	if uiDir != "" {
		args = append(args, "--ui-dir="+uiDir)
	}
	if *ramCapMB > 0 {
		args = append(args, fmt.Sprintf("--ram-cap-mb=%d", *ramCapMB))
	}
	if *safeGPU {
		args = append(args, "--safe-gpu")
	}
	if *offline {
		args = append(args, "--offline")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd := exec.CommandContext(ctx, serverBin, args...)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("desktop.stdoutPipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("desktop.startServer: %w", err)
	}

	ready, err := waitForReady(bufio.NewScanner(stdout))
	if err != nil {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		return err
	}

	launchURL := fmt.Sprintf("%s/?token=%s", strings.TrimRight(ready.URL, "/"), ready.Token)
	fmt.Printf("AeroDrive %s ready at %s\n", ready.Version, launchURL)
	if err := openBrowser(launchURL); err != nil {
		log.Printf("aerodrive-desktop: open browser failed (%v); open manually: %s", err, launchURL)
	}

	go func() {
		<-ctx.Done()
		_ = cmd.Process.Signal(syscall.SIGTERM)
		time.Sleep(3 * time.Second)
		_ = cmd.Process.Kill()
	}()

	_ = cmd.Wait()
	return nil
}

func waitForReady(scanner *bufio.Scanner) (readyMessage, error) {
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "{") && strings.Contains(line, "AERODRIVE_READY") {
			var msg readyMessage
			if err := json.Unmarshal([]byte(line), &msg); err == nil && msg.URL != "" && msg.Token != "" {
				return msg, nil
			}
		}
		if strings.HasPrefix(line, "AERODRIVE_READY ") {
			var msg readyMessage
			for _, field := range strings.Fields(line[len("AERODRIVE_READY "):]) {
				switch {
				case strings.HasPrefix(field, "url="):
					msg.URL = strings.TrimPrefix(field, "url=")
				case strings.HasPrefix(field, "token="):
					msg.Token = strings.TrimPrefix(field, "token=")
				case strings.HasPrefix(field, "version="):
					msg.Version = strings.TrimPrefix(field, "version=")
				}
			}
			if msg.URL != "" && msg.Token != "" {
				return msg, nil
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return readyMessage{}, fmt.Errorf("desktop.readReady: %w", err)
	}
	return readyMessage{}, fmt.Errorf("desktop.readReady: server exited before ready handshake")
}

func locateServerBinary() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("desktop.executable: %w", err)
	}
	dir := filepath.Dir(exe)
	names := []string{"aerodrive-server", "aerodrive"}
	if runtime.GOOS == "windows" {
		names = []string{"aerodrive-server.exe", "aerodrive.exe"}
	}
	for _, name := range names {
		candidate := filepath.Join(dir, name)
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("desktop.locateServer: aerodrive-server not found beside %s", exe)
}

func locateUIDir(exeDir string) string {
	candidates := []string{
		filepath.Join(exeDir, "dist"),
		filepath.Join(exeDir, "..", "share", "aerodrive", "dist"),
		filepath.Join(exeDir, "..", "..", "frontend", "dist"),
	}
	for _, c := range candidates {
		if info, err := os.Stat(filepath.Join(c, "index.html")); err == nil && !info.IsDir() {
			abs, _ := filepath.Abs(c)
			return abs
		}
	}
	return ""
}

func openBrowser(rawURL string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", rawURL)
	case "darwin":
		cmd = exec.Command("open", rawURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	default:
		return fmt.Errorf("unsupported OS: %s", runtime.GOOS)
	}
	return cmd.Start()
}
