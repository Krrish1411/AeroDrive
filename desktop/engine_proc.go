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
	mu        sync.Mutex
	cmd       *exec.Cmd
	ready     EngineReady
	stopped   atomic.Bool
	onCrash   func()
	done      chan struct{}
	jobHandle uintptr
}

func startEngineProcess(extraArgs []string, onCrash func()) (*EngineProcess, error) {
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

	ep := &EngineProcess{cmd: cmd, done: make(chan struct{}), onCrash: onCrash}
	startedCh := make(chan error, 1)
	go func() {
		// Lock OS thread so Linux Pdeathsig tracks this goroutine's lifetime instead of a recycled M.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(ep.done)
		if sErr := cmd.Start(); sErr != nil {
			startedCh <- fmt.Errorf("desktop.engine: start %s: %w", serverBin, sErr)
			return
		}
		jh := assignJobObject(cmd)
		ep.mu.Lock()
		ep.jobHandle = jh
		ep.mu.Unlock()
		startedCh <- nil
		waitErr := cmd.Wait()
		closeJobObject(jh)
		ep.mu.Lock()
		ep.jobHandle = 0
		cb := ep.onCrash
		ep.mu.Unlock()
		if ep.stopped.Load() {
			return
		}
		log.Printf("aerodrive-desktop: engine exited unexpectedly: %v", waitErr)
		if cb != nil {
			cb()
		}
	}()
	if sErr := <-startedCh; sErr != nil {
		return nil, sErr
	}

	readyCh := make(chan EngineReady, 1)
	errCh := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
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
		ep.mu.Lock()
		ep.ready = ready
		ep.mu.Unlock()
		return ep, nil
	case err := <-errCh:
		ep.stopped.Store(true)
		stopProc(cmd, ep.done, EngineReady{})
		return nil, err
	case <-time.After(15 * time.Second):
		ep.stopped.Store(true)
		stopProc(cmd, ep.done, EngineReady{})
		return nil, fmt.Errorf("desktop.engine: timed out waiting for AERODRIVE_READY")
	}
}

func (e *EngineProcess) SetOnCrash(fn func()) {
	e.mu.Lock()
	e.onCrash = fn
	e.mu.Unlock()
	if fn == nil || e.stopped.Load() {
		return
	}
	select {
	case <-e.done:
		fn()
	default:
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
	done := e.done
	ready := e.ready
	e.cmd = nil
	e.mu.Unlock()
	stopProc(cmd, done, ready)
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
