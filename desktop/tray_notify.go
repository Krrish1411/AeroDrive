package main

import (
	"log"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"sync/atomic"
)

type trayAlert struct {
	title   string
	message string
}

var (
	winNotifyActive  atomic.Bool
	winNotifyMu      sync.Mutex
	winNotifyPending *trayAlert
)

func buildLinuxNotifyCmd(bin, title, message string) *exec.Cmd {
	return exec.Command(bin, "-a", "AeroDrive", "--", title, message)
}

func buildWindowsNotifyCmd(title, message string) *exec.Cmd {
	const ps = "[void][System.Reflection.Assembly]::LoadWithPartialName('System.Windows.Forms');" +
		"[void][System.Reflection.Assembly]::LoadWithPartialName('System.Drawing');" +
		"$n=New-Object System.Windows.Forms.NotifyIcon;" +
		"$n.Icon=[System.Drawing.SystemIcons]::Information;$n.Visible=$true;" +
		"$n.ShowBalloonTip(4000,$env:AERO_TRAY_TITLE,$env:AERO_TRAY_MSG,'Info');" +
		"Start-Sleep -Seconds 5;$n.Dispose()"
	cmd := exec.Command("powershell.exe", "-NoProfile", "-WindowStyle", "Hidden", "-Command", ps)
	cmd.Env = append(os.Environ(), "AERO_TRAY_TITLE="+title, "AERO_TRAY_MSG="+message)
	hideConsoleWindow(cmd)
	return cmd
}

func dispatchWindowsNotify(title, message string) {
	cmd := buildWindowsNotifyCmd(title, message)
	if cmd.Start() != nil {
		winNotifyActive.Store(false)
		return
	}
	go func(c *exec.Cmd) {
		_ = c.Wait()
		winNotifyMu.Lock()
		next := winNotifyPending
		winNotifyPending = nil
		if next == nil {
			winNotifyActive.Store(false)
			winNotifyMu.Unlock()
			return
		}
		winNotifyMu.Unlock()
		dispatchWindowsNotify(next.title, next.message)
	}(cmd)
}

func notifyTray(title, message string) {
	log.Printf("aerodrive-tray: %s: %s", title, message)
	if runtime.GOOS == "linux" {
		if bin, err := exec.LookPath("notify-send"); err == nil {
			cmd := buildLinuxNotifyCmd(bin, title, message)
			if cmd.Start() == nil {
				go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
			}
		}
		return
	}
	if runtime.GOOS == "windows" {
		winNotifyMu.Lock()
		if winNotifyActive.CompareAndSwap(false, true) {
			winNotifyMu.Unlock()
			dispatchWindowsNotify(title, message)
			return
		}
		winNotifyPending = &trayAlert{title: title, message: message}
		winNotifyMu.Unlock()
	}
}
