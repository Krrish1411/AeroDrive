package main

import (
	"os"
	"strings"
	"testing"
)

func TestTrayIconIsICOOnWindowsAndValidHeader(t *testing.T) {
	if len(trayIconBytes) < 8 {
		t.Fatalf("tray icon bytes too short: %d", len(trayIconBytes))
	}
	ico, err := os.ReadFile("build/appicon.ico")
	if err != nil {
		t.Fatalf("expected desktop/build/appicon.ico to exist: %v", err)
	}
	if len(ico) < 22 || ico[0] != 0 || ico[1] != 0 || ico[2] != 1 || ico[3] != 0 {
		t.Fatalf("desktop/build/appicon.ico does not have a valid ICO header")
	}
}

func TestBuildWindowsNotifyCmdUsesEnvVars(t *testing.T) {
	evilTitle := "Hello\u2019; Write-Host PWNED; #\u2018"
	evilMsg := "Body\u2019$(calc.exe)\u2018"
	cmd := buildWindowsNotifyCmd(evilTitle, evilMsg)
	joinedArgs := strings.Join(cmd.Args, " ")
	if strings.Contains(joinedArgs, "PWNED") || strings.Contains(joinedArgs, "calc.exe") {
		t.Fatalf("Windows tray notification interpolated untrusted text into PowerShell command: %q", joinedArgs)
	}
	if !strings.Contains(joinedArgs, "$env:AERO_TRAY_TITLE") || !strings.Contains(joinedArgs, "$env:AERO_TRAY_MSG") {
		t.Fatalf("expected PowerShell command to read AERO_TRAY_TITLE and AERO_TRAY_MSG from env: %q", joinedArgs)
	}
	var gotTitle, gotMsg bool
	for _, e := range cmd.Env {
		if e == "AERO_TRAY_TITLE="+evilTitle {
			gotTitle = true
		}
		if e == "AERO_TRAY_MSG="+evilMsg {
			gotMsg = true
		}
	}
	if !gotTitle || !gotMsg {
		t.Fatalf("expected untrusted title/msg passed via env vars (gotTitle=%v gotMsg=%v)", gotTitle, gotMsg)
	}
}

func TestBuildLinuxNotifyCmdHasOptionTerminator(t *testing.T) {
	cmd := buildLinuxNotifyCmd("/usr/bin/notify-send", "-title", "-message")
	want := []string{"/usr/bin/notify-send", "-a", "AeroDrive", "--", "-title", "-message"}
	if len(cmd.Args) != len(want) {
		t.Fatalf("unexpected args len: got %v want %v", cmd.Args, want)
	}
	for i := range want {
		if cmd.Args[i] != want[i] {
			t.Fatalf("arg[%d]: got %q want %q", i, cmd.Args[i], want[i])
		}
	}
}

func TestOpenExternalPlayerRejectsUserinfoAndRawToken(t *testing.T) {
	b := &DesktopBridge{}
	if err := b.OpenExternalPlayer("http://user:pass@127.0.0.1:18420/api/v1/stream/normal/n1?ticket=abc"); err == nil {
		t.Fatalf("expected userinfo URL to be rejected")
	}
	if err := b.OpenExternalPlayer("http://127.0.0.1:18420/api/v1/stream/normal/n1?token=secret"); err == nil {
		t.Fatalf("expected raw ?token= URL to be rejected")
	}
}
