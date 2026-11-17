//go:build !windows

package aula

import (
	"os"
	"syscall"
)

func restartProcess(args []string) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	return syscall.Exec(executable, append([]string{executable}, args...), os.Environ())
}
