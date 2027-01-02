package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var (
	gstProbeMu     sync.Mutex
	gstProbeDone   bool
	gstHasH264     bool
)

func findWindowsExternalPlayer() (path string, name string) {
	for _, bin := range []string{"vlc.exe", "mpv.exe"} {
		if p, err := exec.LookPath(bin); err == nil {
			return p, strings.TrimSuffix(bin, ".exe")
		}
	}
	candidates := []struct {
		path string
		name string
	}{
		{filepath.Join(os.Getenv("ProgramFiles"), "VideoLAN", "VLC", "vlc.exe"), "vlc"},
		{filepath.Join(os.Getenv("ProgramFiles(x86)"), "VideoLAN", "VLC", "vlc.exe"), "vlc"},
		{filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "mpv", "mpv.exe"), "mpv"},
		{filepath.Join(os.Getenv("ProgramFiles"), "mpv", "mpv.exe"), "mpv"},
		{filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WindowsApps", "mpv.exe"), "mpv"},
	}
	for _, c := range candidates {
		if c.path == "" {
			continue
		}
		if info, err := os.Stat(c.path); err == nil && !info.IsDir() {
			return c.path, c.name
		}
	}
	return "", ""
}

// OpenExternalPlayer launches an installed desktop media player (vlc, mpv, or OS default)
// for a strictly validated loopback AeroDrive stream URL.
func (b *DesktopBridge) OpenExternalPlayer(streamURL string) error {
	clean := strings.TrimSpace(streamURL)
	if strings.ContainsAny(clean, "\r\n\x00") {
		return fmt.Errorf("desktop.openExternalPlayer: invalid control character in URL")
	}
	u, err := url.Parse(clean)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Hostname() != "127.0.0.1" || !strings.HasPrefix(u.Path, "/api/v1/stream/") {
		return fmt.Errorf("desktop.openExternalPlayer: non-loopback or invalid stream URL rejected")
	}
	if u.Query().Has("token") {
		return fmt.Errorf("desktop.openExternalPlayer: raw bearer token in URL rejected; use short-lived ?ticket=")
	}
	if b.readyPtr != nil {
		if rp := b.readyPtr.Load(); rp != nil && rp.Port > 0 && u.Port() != fmt.Sprintf("%d", rp.Port) {
			return fmt.Errorf("desktop.openExternalPlayer: stream URL port mismatch")
		}
	}
	safeURL := u.String()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		for _, bin := range []string{"vlc", "mpv", "celluloid", "xdg-open"} {
			if path, err := exec.LookPath(bin); err == nil {
				cmd = exec.Command(path, safeURL)
				break
			}
		}
	case "windows":
		if path, _ := findWindowsExternalPlayer(); path != "" {
			cmd = exec.Command(path, safeURL)
		} else {
			cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", safeURL)
		}
	case "darwin":
		cmd = exec.Command("open", safeURL)
	}
	if cmd == nil {
		return fmt.Errorf("desktop.openExternalPlayer: no external player found (install vlc or mpv)")
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
	return nil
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
			gstProbeMu.Lock()
			if !gstProbeDone {
				c1, cancel1 := context.WithTimeout(context.Background(), 3*time.Second)
				err1 := exec.CommandContext(c1, gst, "avdec_h264").Run()
				timedOut := c1.Err() == context.DeadlineExceeded
				cancel1()
				ok := err1 == nil
				if !ok && !timedOut {
					c2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
					err2 := exec.CommandContext(c2, gst, "openh264dec").Run()
					timedOut = c2.Err() == context.DeadlineExceeded
					cancel2()
					ok = err2 == nil
				}
				gstHasH264 = ok
				if !timedOut {
					gstProbeDone = true
				}
			}
			cached := gstHasH264
			gstProbeMu.Unlock()
			info.HasInlineH264 = cached
			if !cached {
				extName := info.ExternalPlayer
				if extName == "" {
					extName = "an external player"
				}
				info.Hint = "Install GStreamer H.264 plugins (gst-libav, gst-plugins-good, gst-plugins-bad) using your distro package manager, or play in " + extName
			}
		}
	} else if runtime.GOOS == "windows" {
		info.HasExternalPlayer = true
		if _, name := findWindowsExternalPlayer(); name != "" {
			info.ExternalPlayer = name
		} else {
			info.ExternalPlayer = "default"
		}
	} else {
		info.HasExternalPlayer = true
		info.ExternalPlayer = "default"
	}
	return info
}
