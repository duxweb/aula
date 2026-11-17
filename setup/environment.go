package setup

import (
	"os"
	"path/filepath"
	"runtime"
)

type EnvironmentCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Environment checks the paths required throughout installation and upgrades.
func (manager *Manager) Environment() []EnvironmentCheck {
	checks := []EnvironmentCheck{{Name: "runtime", OK: true, Detail: runtime.Version() + " " + runtime.GOOS + "/" + runtime.GOARCH}}
	for _, name := range []string{"config", "storage"} {
		dir := filepath.Join(manager.root, name)
		err := os.MkdirAll(dir, 0o755)
		if err == nil {
			var file *os.File
			file, err = os.CreateTemp(dir, ".write-check-*")
			if err == nil {
				err = file.Close()
				_ = os.Remove(file.Name())
			}
		}
		check := EnvironmentCheck{Name: name, OK: err == nil, Detail: "Writable"}
		if err != nil {
			check.Detail = "Directory must be writable"
		}
		checks = append(checks, check)
	}
	return checks
}
