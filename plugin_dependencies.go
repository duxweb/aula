package aula

import (
	"errors"
	"fmt"

	wire "github.com/duxweb/aula/plugin"
)

func (manager *pluginManager) checkDependencies(manifest wire.Manifest) error {
	for _, name := range manifest.Depends {
		if manager.app.kit.schema.modules[name] != nil {
			continue
		}
		if process := manager.running[name]; process != nil && !process.client.Exited() {
			continue
		}
		return fmt.Errorf("aula: plugin %s requires enabled module %s", manifest.Name, name)
	}
	return nil
}

func (manager *pluginManager) canDisable(name string) error {
	for dependent, process := range manager.running {
		for _, dependency := range process.depends {
			if dependency == name {
				return errors.New("aula: disable dependent plugin " + dependent + " first")
			}
		}
	}
	return nil
}
