//go:build !windows

package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

func readSafeGPUConfig() bool {
	cfgHome := os.Getenv("XDG_CONFIG_HOME")
	if cfgHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		cfgHome = filepath.Join(home, ".config")
	}
	raw, err := os.ReadFile(filepath.Join(cfgHome, "AeroDrive", "config.json"))
	if err != nil {
		return false
	}
	var cfg struct {
		SafeGPUFallback bool `json:"safe_gpu_fallback"`
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return false
	}
	return cfg.SafeGPUFallback
}

func init() {
	if runtime.GOOS != "linux" {
		return
	}
	if os.Getenv("AERODRIVE_ENABLE_DMABUF") == "1" {
		return
	}
	safeGPU := false
	for _, arg := range os.Args[1:] {
		if arg == "--safe-gpu" {
			safeGPU = true
			break
		}
	}
	if !safeGPU {
		safeGPU = readSafeGPUConfig()
	}
	if _, exists := os.LookupEnv("WEBKIT_DISABLE_DMABUF_RENDERER"); !exists {
		renderNodes, _ := filepath.Glob("/dev/dri/renderD*")
		_, nvErr := os.Stat("/proc/driver/nvidia/version")
		nvidiaWayland := os.Getenv("XDG_SESSION_TYPE") == "wayland" && nvErr == nil
		if safeGPU || os.Getenv("AERODRIVE_SAFE_GPU") == "1" || len(renderNodes) == 0 || nvidiaWayland {
			_ = os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
		}
	}
}

func assignJobObject(_ *exec.Cmd) uintptr { return 0 }

func closeJobObject(_ uintptr) {}

func hideConsoleWindow(_ *exec.Cmd) {}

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
	case <-time.After(16 * time.Second):
		_ = cmd.Process.Kill()
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
		}
	}
}
