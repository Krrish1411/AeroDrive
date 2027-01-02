package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const autostartDesktopEntryName = "aerodrive.desktop"
const autostartWinRegKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
const autostartWinRegName = "AeroDrive"

func linuxAutostartPath() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfgDir, "autostart", autostartDesktopEntryName), nil
}

// SetAutostart enables or disables launching AeroDrive minimized on OS login.
func (b *DesktopBridge) SetAutostart(enabled bool) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("desktop.autostart: executable: %w", err)
	}
	switch runtime.GOOS {
	case "linux":
		if appImg := strings.TrimSpace(os.Getenv("APPIMAGE")); appImg != "" {
			exe = appImg
		}
		p, err := linuxAutostartPath()
		if err != nil {
			return fmt.Errorf("desktop.autostart: config dir: %w", err)
		}
		if !enabled {
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("desktop.autostart: remove: %w", err)
			}
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return fmt.Errorf("desktop.autostart: mkdir: %w", err)
		}
		escapedExe := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`", `%`, `%%`).Replace(exe)
		entry := fmt.Sprintf(
			"[Desktop Entry]\nType=Application\nName=AeroDrive\nExec=\"%s\" --minimized\nX-GNOME-Autostart-enabled=true\nTerminal=false\n",
			escapedExe,
		)
		return os.WriteFile(p, []byte(entry), 0o644)
	case "windows":
		var cmd *exec.Cmd
		if !enabled {
			cmd = exec.Command("reg.exe", "delete", autostartWinRegKey, "/v", autostartWinRegName, "/f")
			hideConsoleWindow(cmd)
			_ = cmd.Run()
			return nil
		}
		val := fmt.Sprintf(`"%s" --minimized`, exe)
		cmd = exec.Command("reg.exe", "add", autostartWinRegKey, "/v", autostartWinRegName, "/t", "REG_SZ", "/d", val, "/f")
		hideConsoleWindow(cmd)
		return cmd.Run()
	default:
		return fmt.Errorf("desktop.autostart: unsupported OS %s", runtime.GOOS)
	}
}

// GetAutostart reports whether launch-on-startup is currently registered with the OS.
func (b *DesktopBridge) GetAutostart() bool {
	switch runtime.GOOS {
	case "linux":
		p, err := linuxAutostartPath()
		if err != nil {
			return false
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return false
		}
		content := strings.ToLower(string(raw))
		if strings.Contains(content, "hidden=true") || strings.Contains(content, "x-gnome-autostart-enabled=false") {
			return false
		}
		return true
	case "windows":
		cmd := exec.Command("reg.exe", "query", autostartWinRegKey, "/v", autostartWinRegName)
		hideConsoleWindow(cmd)
		return cmd.Run() == nil
	default:
		return false
	}
}
