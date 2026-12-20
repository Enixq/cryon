package main

import (
	"os"
	"os/exec"
	"path/filepath"
)

func main() {
	commandShell := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	args := append([]string{"/d"}, os.Args[1:]...)
	command := exec.Command(commandShell, args...)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		if exitError, ok := err.(*exec.ExitError); ok {
			os.Exit(exitError.ExitCode())
		}
		os.Exit(1)
	}
}
