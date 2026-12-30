//go:build windows

package main

import "os"

func terminateOldInstance(pid int) {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	_ = proc.Kill()
}

func isInstanceAlive(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	_, err = proc.Wait()
	return err == nil
}
