package aula

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	wire "github.com/duxweb/aula/plugin"
)

// checkInstallCycle checks the installed graph with the candidate manifest replacing
// its previous version. Any cycle introduced by the replacement must reach it again.
func (manager *pluginManager) checkInstallCycle(manifest wire.Manifest) error {
	visited := make(map[string]bool)
	chain := []string{manifest.Name}
	var visit func(string) error
	visit = func(name string) error {
		if name == manifest.Name {
			return fmt.Errorf("aula: plugin dependency cycle: %s", strings.Join(append(chain, name), " -> "))
		}
		if visited[name] || manager.app.kit.schema.modules[name] != nil {
			return nil
		}
		visited[name] = true
		if !wire.NamePattern.MatchString(name) {
			return fmt.Errorf("aula: invalid plugin dependency %q in manifest for %s", name, chain[len(chain)-1])
		}
		installed, err := wire.ReadManifest(filepath.Join(manager.directory(), name))
		if errors.Is(err, os.ErrNotExist) {
			return nil // Availability is checked separately against the running plugins.
		}
		if err != nil {
			return fmt.Errorf("aula: read installed manifest for %s: %w", name, err)
		}
		if installed.Name != name {
			return fmt.Errorf("aula: installed plugin %s does not match manifest name %q", name, installed.Name)
		}
		chain = append(chain, name)
		defer func() { chain = chain[:len(chain)-1] }()
		for _, dependency := range installed.Depends {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		return nil
	}
	for _, name := range manifest.Depends {
		if err := visit(name); err != nil {
			return err
		}
	}
	return nil
}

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

var errDependentPluginActive = errors.New("aula: disable dependent plugin first")

func (manager *pluginManager) canDisable(name string) error {
	for dependent, process := range manager.running {
		for _, dependency := range process.depends {
			if dependency == name {
				return fmt.Errorf("%w: %s", errDependentPluginActive, dependent)
			}
		}
	}
	return nil
}
