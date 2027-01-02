//go:build linux

package main

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// hasSystemTrayHost checks whether a StatusNotifierWatcher D-Bus owner is active on Linux.
// When no tray host is present (e.g. vanilla GNOME Wayland), hide-on-close is disabled so the window cannot vanish invisibly.
func hasSystemTrayHost() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	if bin, err := exec.LookPath("dbus-send"); err == nil {
		out, err := exec.CommandContext(
			ctx, bin,
			"--session", "--print-reply=literal",
			"--dest=org.freedesktop.DBus",
			"/org/freedesktop/DBus",
			"org.freedesktop.DBus.NameHasOwner",
			"string:org.kde.StatusNotifierWatcher",
		).Output()
		if err == nil {
			return strings.Contains(string(out), "true")
		}
	}
	if bin, err := exec.LookPath("gdbus"); err == nil {
		out, err := exec.CommandContext(
			ctx, bin, "call", "--session",
			"--dest", "org.freedesktop.DBus",
			"--object-path", "/org/freedesktop/DBus",
			"--method", "org.freedesktop.DBus.NameHasOwner",
			"org.kde.StatusNotifierWatcher",
		).Output()
		if err == nil {
			return strings.Contains(string(out), "true")
		}
	}
	return false
}
