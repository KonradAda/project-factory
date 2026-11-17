//go:build !windows

package main

import "os/exec"

// launchCommand – poza Windows skrypt .cmd/.ps1 i tak nie zadziała; uruchamiamy przez powłokę, bez okna.
func launchCommand(script string) *exec.Cmd { return exec.Command("sh", script) }
