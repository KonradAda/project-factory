//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// launchCommand – skrypt w nowym oknie konsoli (niezależnym od konsoli Fabryki).
func launchCommand(script string) *exec.Cmd {
	args := launchArgs(script)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000010} // CREATE_NEW_CONSOLE
	return cmd
}
