//go:build !windows

package main

import (
	"syscall"
	"time"
)

// detachedSysProcAttr puts the child in its own session so it survives our
// exit, and so killGroup can signal the whole process group.
func detachedSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

// killGroup sends SIGTERM to the process group led by pid, then SIGKILL
// as a fallback if it lingers.
func killGroup(pid int) {
	syscall.Kill(-pid, syscall.SIGTERM)
	for i := 0; i < 10; i++ {
		if !processAlive(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	syscall.Kill(-pid, syscall.SIGKILL)
}
