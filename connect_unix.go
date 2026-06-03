//go:build !windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

// connectTo replaces this process with `ssh <host>`, handing over the TTY.
func connectTo(host string) error {
	sshPath, err := exec.LookPath("ssh")
	if err != nil {
		return err
	}
	return syscall.Exec(sshPath, []string{"ssh", host}, os.Environ())
}
