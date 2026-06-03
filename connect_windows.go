//go:build windows

package main

import (
	"os"
	"os/exec"
)

// connectTo runs `ssh <host>` inheriting our stdio. Windows has no
// syscall.Exec equivalent, so we wait on the child and propagate its exit.
func connectTo(host string) error {
	cmd := exec.Command("ssh", host)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
