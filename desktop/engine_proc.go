package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type EngineReady struct {
	Event   string `json:"event"`
	URL     string `json:"url"`
	Port    int    `json:"port"`
	Token   string `json:"token"`
	Version string `json:"version"`
}

type EngineProcess struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	ready   EngineReady
	stopped atomic.Bool
	onCrash func()
}

func startEngineProcess(extraArgs []string) (*EngineProcess, error) {
	serverBin, err := locateServerBinary()
	if err != nil {
		return nil, err
	}
	args := append([]string{"--port=0"}, extraArgs...)
	cmd := exec.Command(serverBin, args...)
	cmd.Stderr = os.Stderr
	configureProcAttrs(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("desktop.engine: stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("desktop.engine: start %s: %w", serverBin, err)
	}
	assignJobObject(cmd)

	readyCh := make(chan EngineReady, 1)
	errCh := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if strings.HasPrefix(line, "{") && strings.Contains(line, "AERODRIVE_READY") {
				var msg EngineReady
				if uErr := json.Unmarshal([]byte(line), &msg); uErr == nil && msg.URL != "" && msg.Token != "" {
					readyCh <- msg
					_, _ = io.Copy(io.Discard, stdout)
					return
				}
			}
		}
		if sErr := scanner.Err(); sErr != nil {
			errCh <- fmt.Errorf("desktop.engine: scan stdout: %w", sErr)
			return
		}
		errCh <- fmt.Errorf("desktop.engine: server exited before AERODRIVE_READY")
	}()

	select {
	case ready := <-readyCh:
		ep := &EngineProcess{cmd: cmd, ready: ready}
		go ep.watchProcess(cmd)
		return ep, nil
	case err := <-errCh:
		stopProc(cmd)
		return nil, err
	case <-time.After(15 * time.Second):
		stopProc(cmd)
		return nil, fmt.Errorf("desktop.engine: timed out waiting for AERODRIVE_READY")
	}
}

func (e *EngineProcess) SetOnCrash(fn func()) {
	e.mu.Lock()
	e.onCrash = fn
	e.mu.Unlock()
}

func (e *EngineProcess) watchProcess(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	err := cmd.Wait()
	if e.stopped.Load() {
		return
	}
	log.Printf("aerodrive-desktop: engine exited unexpectedly: %v", err)
	e.mu.Lock()
	cb := e.onCrash
	e.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func (e *EngineProcess) Ready() EngineReady {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.ready
}

func (e *EngineProcess) Stop() {
	e.stopped.Store(true)
	e.mu.Lock()
	cmd := e.cmd
	e.cmd = nil
	e.mu.Unlock()
	stopProc(cmd)
}

func locateServerBinary() (string, error) {
	names := []string{"aerodrive-server", "aerodrive"}
	if runtime.GOOS == "windows" {
		names = []string{"aerodrive-server.exe", "aerodrive.exe"}
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for _, name := range names {
			candidate := filepath.Join(dir, name)
			if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
				return candidate, nil
			}
		}
	}
	if runtime.GOOS == "linux" {
		if info, statErr := os.Stat("/usr/bin/aerodrive-server"); statErr == nil && !info.IsDir() {
			return "/usr/bin/aerodrive-server", nil
		}
	}
	for _, name := range names {
		if found, err := exec.LookPath(name); err == nil {
			return found, nil
		}
	}
	return "", fmt.Errorf("desktop.engine: aerodrive-server binary not found")
}
