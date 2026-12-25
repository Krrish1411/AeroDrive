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
		_ = os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
	}
}

func configureProcAttrs(_ *exec.Cmd) {}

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
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
	}
}
