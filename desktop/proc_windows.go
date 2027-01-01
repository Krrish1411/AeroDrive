//go:build windows

package main

import (
	"net/http"
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

const (
	jobObjectLimitKillOnJobClose = 0x00002000
	processAllAccess             = 0x001F0FFF
)

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW   = kernel32.NewProc("CreateJobObjectW")
	procSetInfoJobObject   = kernel32.NewProc("SetInformationJobObject")
	procAssignProcToJobObj = kernel32.NewProc("AssignProcessToJobObject")
)

type jobBasicLimitInfo struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type jobIOCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobExtendedLimitInfo struct {
	BasicLimitInfo  jobBasicLimitInfo
	IOInfo          jobIOCounters
	ProcessMemory   uintptr
	JobMemory       uintptr
	PeakProcessMem  uintptr
	PeakJobMem      uintptr
}

func configureProcAttrs(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow: true,
	}
}

func assignJobObject(cmd *exec.Cmd) uintptr {
	if cmd == nil || cmd.Process == nil {
		return 0
	}
	job, _, _ := procCreateJobObjectW.Call(0, 0)
	if job == 0 {
		return 0
	}
	info := jobExtendedLimitInfo{
		BasicLimitInfo: jobBasicLimitInfo{LimitFlags: jobObjectLimitKillOnJobClose},
	}
	_, _, _ = procSetInfoJobObject.Call(job, 9, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Sizeof(info)))
	if h, err := syscall.OpenProcess(processAllAccess, false, uint32(cmd.Process.Pid)); err == nil {
		_, _, _ = procAssignProcToJobObj.Call(job, uintptr(h))
		_ = syscall.CloseHandle(h)
	}
	return job
}

func closeJobObject(h uintptr) {
	if h != 0 {
		_ = syscall.CloseHandle(syscall.Handle(h))
	}
}

func stopProc(cmd *exec.Cmd, done <-chan struct{}, ready EngineReady) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	waitDur := 1500 * time.Millisecond
	if ready.URL != "" {
		client := &http.Client{Timeout: 2 * time.Second}
		if req, err := http.NewRequest(http.MethodPost, ready.URL+"/api/v1/shutdown", nil); err == nil {
			req.Header.Set("Authorization", "Bearer "+ready.Token)
			if resp, rErr := client.Do(req); rErr == nil {
				if resp.StatusCode == http.StatusOK {
					waitDur = 12 * time.Second
				}
				_ = resp.Body.Close()
			}
		}
	}
	select {
	case <-done:
		return
	case <-time.After(waitDur):
	}
	_ = cmd.Process.Kill()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
	}
}
