//go:build windows

package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

const (
	winProcessQueryLimitedInfo = 0x1000
	winStillActive             = 259
)

var (
	instKernel32              = syscall.NewLazyDLL("kernel32.dll")
	procQueryFullProcImgNameW = instKernel32.NewProc("QueryFullProcessImageNameW")
)

func tryAcquireInstanceLock(path string) (func(), bool) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, false
	}
	// shareMode = 0 requests exclusive access; fails with ERROR_SHARING_VIOLATION if another instance holds it.
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, false
	}
	return func() {
		_ = syscall.CloseHandle(h)
	}, true
}

func isAeroDriveProcess(pid int) bool {
	h, err := syscall.OpenProcess(winProcessQueryLimitedInfo, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	r1, _, _ := procQueryFullProcImgNameW.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r1 == 0 || size == 0 {
		return false
	}
	name := syscall.UTF16ToString(buf[:size])
	return strings.Contains(strings.ToLower(name), "aerodrive")
}

func terminateOldInstance(pid int) {
	// Attempt a graceful close before claimSingleEngineInstance falls back to forceKillOldInstance.
	_ = exec.Command("taskkill", "/PID", strconv.Itoa(pid)).Run()
}

func forceKillOldInstance(pid int) {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	_ = proc.Kill()
}

func isInstanceAlive(pid int) bool {
	h, err := syscall.OpenProcess(winProcessQueryLimitedInfo, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == winStillActive
}
