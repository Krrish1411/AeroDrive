//go:build windows

package main

import (
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

const jobObjectLimitKillOnJobClose = 0x00002000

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

func assignJobObject(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	job, _, _ := procCreateJobObjectW.Call(0, 0)
	if job == 0 {
		return
	}
	info := jobExtendedLimitInfo{
		BasicLimitInfo: jobBasicLimitInfo{LimitFlags: jobObjectLimitKillOnJobClose},
	}
	_, _, _ = procSetInfoJobObject.Call(job, 9, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Sizeof(info)))
	if h, err := syscall.OpenProcess(syscall.PROCESS_ALL_ACCESS, false, uint32(cmd.Process.Pid)); err == nil {
		_, _, _ = procAssignProcToJobObj.Call(job, uintptr(h))
		_ = syscall.CloseHandle(h)
	}
}

func stopProc(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		_, _ = cmd.Process.Wait()
		close(done)
	}()
	_ = cmd.Process.Kill()
	select {
	case <-done:
	case <-time.After(1500 * time.Millisecond):
	}
}
