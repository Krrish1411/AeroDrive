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

func validateAutostartPath(p string) error {
	if strings.ContainsAny(p, "\r\n\x00") {
		return fmt.Errorf("desktop.autostart: invalid control character in executable path")
	}
	return nil
}

func formatLinuxAutostartEntry(exe string) (string, error) {
	if err := validateAutostartPath(exe); err != nil {
		return "", err
	}
	escapedExe := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`", `%`, `%%`).Replace(exe)
	return fmt.Sprintf(
		"[Desktop Entry]\nType=Application\nName=AeroDrive\nExec=\"%s\" --minimized\nX-GNOME-Autostart-enabled=true\nTerminal=false\n",
		escapedExe,
	), nil
}

func parseDesktopExecPath(content string) string {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "Exec=") {
			continue
		}
		val := strings.TrimSpace(strings.TrimPrefix(trimmed, "Exec="))
		if val == "" {
			return ""
		}
		if strings.HasPrefix(val, `"`) {
			rest := val[1:]
			var b strings.Builder
			escaped := false
			for i := 0; i < len(rest); i++ {
				ch := rest[i]
				if escaped {
					b.WriteByte(ch)
					escaped = false
					continue
				}
				if ch == '\\' {
					escaped = true
					continue
				}
				if ch == '"' {
					return strings.ReplaceAll(b.String(), "%%", "%")
				}
				b.WriteByte(ch)
			}
			return strings.ReplaceAll(b.String(), "%%", "%")
		}
		fields := strings.Fields(val)
		if len(fields) == 0 {
			return ""
		}
		return strings.ReplaceAll(fields[0], "%%", "%")
	}
	return ""
}

// SetAutostart enables or disables launching AeroDrive minimized on OS login.
func (b *DesktopBridge) SetAutostart(enabled bool) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("desktop.autostart: executable: %w", err)
	}
	if err := validateAutostartPath(exe); err != nil {
		return err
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
		entry, err := formatLinuxAutostartEntry(exe)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return fmt.Errorf("desktop.autostart: mkdir: %w", err)
		}
		return os.WriteFile(p, []byte(entry), 0o644)
	case "windows":
		var cmd *exec.Cmd
		if !enabled {
			cmd = exec.Command("reg.exe", "delete", autostartWinRegKey, "/v", autostartWinRegName, "/f")
			hideConsoleWindow(cmd)
			if out, delErr := cmd.CombinedOutput(); delErr != nil && b.GetAutostart() {
				return fmt.Errorf("desktop.autostart: delete registry value: %w (%s)", delErr, strings.TrimSpace(string(out)))
			}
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
		execPath := parseDesktopExecPath(string(raw))
		if execPath == "" {
			return false
		}
		if _, statErr := os.Stat(execPath); statErr != nil {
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
