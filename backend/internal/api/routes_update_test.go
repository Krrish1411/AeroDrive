package api

import (
	"strings"
	"testing"
)

func TestBuildTailoredCommandFishSafe(t *testing.T) {
	cmd := buildTailoredCommand(
		"arch",
		"aerodrive-0.9.0-rc21-1-x86_64.pkg.tar.zst",
		"https://github.com/krrish1411/AeroDrive/releases/download/v0.9.0-rc21/aerodrive-0.9.0-rc21-1-x86_64.pkg.tar.zst",
	)
	if !strings.HasPrefix(cmd, "sh -c '") {
		t.Fatalf("expected fish-safe sh -c wrapper, got %q", cmd)
	}
	if strings.HasPrefix(cmd, "( TMPD=") {
		t.Fatalf("command must not start with subshell syntax incompatible with fish: %q", cmd)
	}
}
