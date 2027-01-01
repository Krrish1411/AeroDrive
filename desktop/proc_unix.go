//go:build !windows

package main

import (
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"
)

func init() {
	if runtime.GOOS != "linux" {
		return
	}
	if os.Getenv("AERODRIVE_ENABLE_DMABUF") == "1" {
		return
	}
	if _, exists := os.LookupEnv("WEBKIT_DISABLE_DMABUF_RENDERER"); !exists {
		_, driErr := os.Stat("/dev/dri/renderD128")
		_, nvErr := os.Stat("/proc/driver/nvidia/version")
		nvidiaWayland := os.Getenv("XDG_SESSION_TYPE") == "wayland" && nvErr == nil
		if os.Getenv("AERODRIVE_SAFE_GPU") == "1" || driErr != nil || nvidiaWayland {
			_ = os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
		}
	}
}

func assignJobObject(_ *exec.Cmd) uintptr { return 0 }

func closeJobObject(_ uintptr) {}

func configureProcAttrs(cmd *exec.Cmd) {
	if runtime.GOOS == "linux" && cmd != nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	}
}

func stopProc(cmd *exec.Cmd, done <-chan struct{}, _ EngineReady) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(12 * time.Second):
		_ = cmd.Process.Kill()
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
		}
	}
}
