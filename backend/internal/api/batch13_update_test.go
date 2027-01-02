package api

import (
	"strings"
	"testing"
)

func TestBuildTailoredCommandWaitsForProcessExit(t *testing.T) {
	debURL := "https://github.com/krrish1411/AeroDrive/releases/download/v0.9.0-rc43/AeroDrive-0.9.0-rc43-linux-amd64.deb"
	cmd := buildTailoredCommand("deb", "AeroDrive-0.9.0-rc43-linux-amd64.deb", debURL)
	if !strings.Contains(cmd, "pkill -TERM -f") {
		t.Fatalf("expected pkill -TERM in deb update command: %q", cmd)
	}
	if !strings.Contains(cmd, "pgrep -f") || !strings.Contains(cmd, `while [ "$i" -lt 30 ]`) {
		t.Fatalf("expected up to 15s wait loop for processes to exit before replace: %q", cmd)
	}
}
