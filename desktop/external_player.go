package main

import (
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
)

// OpenExternalPlayer launches an installed desktop media player (vlc, mpv, or OS default)
// for a strictly validated loopback AeroDrive stream URL.
func (b *DesktopBridge) OpenExternalPlayer(streamURL string) error {
	clean := strings.TrimSpace(streamURL)
	if strings.ContainsAny(clean, "\r\n\x00") {
		return fmt.Errorf("desktop.openExternalPlayer: invalid control character in URL")
	}
	u, err := url.Parse(clean)
	if err != nil || u.Scheme != "http" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") {
		return fmt.Errorf("desktop.openExternalPlayer: non-loopback URL rejected")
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
		if path, err := exec.LookPath("vlc.exe"); err == nil {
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
				extName := info.ExternalPlayer
				if extName == "" {
					extName = "an external player"
				}
				info.Hint = "Install GStreamer H.264 plugins (gst-libav, gst-plugins-good, gst-plugins-bad) using your distro package manager, or play in " + extName
			}
		}
	} else {
		info.HasExternalPlayer = true
		info.ExternalPlayer = "default"
	}
	return info
}
