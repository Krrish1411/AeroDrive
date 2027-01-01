package api

import (
	"strings"
	"testing"
)

func TestBuildTailoredCommandSecurity(t *testing.T) {
	okURL := "https://github.com/krrish1411/AeroDrive/releases/download/v0.9.0-rc41/AeroDrive-0.9.0-rc41-linux-amd64.deb"
	if cmd := buildTailoredCommand("deb", "AeroDrive-0.9.0-rc41-linux-amd64.deb", okURL); cmd == "" || !strings.Contains(cmd, "aerodrive-(desktop|server)") {
		t.Fatalf("expected valid deb command with safe pkill, got %q", cmd)
	}
	badCases := []struct {
		name string
		url  string
	}{
		{"evil$(id).deb", okURL},
		{"../evil.deb", okURL},
		{"AeroDrive.deb", "https://evil.example/AeroDrive.deb"},
		{"AeroDrive.deb", okURL + "$(id)"},
		{"AeroDrive.deb", okURL + ";rm -rf /"},
	}
	for _, tc := range badCases {
		if cmd := buildTailoredCommand("deb", tc.name, tc.url); cmd != "" {
			t.Fatalf("expected empty command for (%q, %q), got %q", tc.name, tc.url, cmd)
		}
	}
	winURL := "https://github.com/krrish1411/AeroDrive/releases/download/v0.9.0-rc41/AeroDrive-0.9.0-rc41-windows-amd64-setup.exe"
	if cmd := buildTailoredCommand("windows", "AeroDrive-0.9.0-rc41-windows-amd64-setup.exe", winURL); !strings.Contains(cmd, "powershell") {
		t.Fatalf("expected powershell command for windows, got %q", cmd)
	}
}
