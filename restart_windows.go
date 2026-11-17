//go:build windows

package aula

import (
	"os"
	"os/exec"
)

func restartProcess(args []string) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	command := exec.Command(executable, args...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	return command.Start()
}
