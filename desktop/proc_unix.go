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
		if os.Getenv("AERODRIVE_SAFE_GPU") == "1" || driErr != nil {
			_ = os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
		}
	}
}

func assignJobObject(_ *exec.Cmd) {}

func configureProcAttrs(cmd *exec.Cmd) {
	if runtime.GOOS == "linux" && cmd != nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	}
}

func stopProc(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		_, _ = cmd.Process.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(1500 * time.Millisecond):
		_ = cmd.Process.Kill()
	}
}
