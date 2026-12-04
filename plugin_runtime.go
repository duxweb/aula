package aula

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	wire "github.com/duxweb/aula/plugin"
)

// ErrDependentPluginActive is returned when disabling or removing a plugin required by another active plugin.
var ErrDependentPluginActive = errDependentPluginActive

// PluginStatus describes an installed process plugin's runtime state.
type PluginStatus struct {
	ID        string `json:"id"`
	Version   string `json:"version"`
	Enabled   bool   `json:"enabled"`
	Running   bool   `json:"running"`
	LastError string `json:"last_error"`
}

// PluginActionResult reports the outcome of a plugin lifecycle mutation.
type PluginActionResult struct {
	ID      string `json:"id,omitempty"`
	Version string `json:"version,omitempty"`
	OK      bool   `json:"ok"`
	Reload  bool   `json:"reload"`
}

// PluginRuntime exposes process-plugin lifecycle operations to pluggable management modules.
type PluginRuntime struct {
	manager *pluginManager
}

// Plugins returns the process-plugin runtime handle when App.Plugins was configured, or nil otherwise.
func (kit *Kit) Plugins() *PluginRuntime {
	if kit == nil || kit.plugins == nil {
		return nil
	}
	return &PluginRuntime{manager: kit.plugins}
}

// List returns installed process plugins and whether the active database supports process plugins.
func (rt *PluginRuntime) List(ctx context.Context) ([]PluginStatus, bool, error) {
	items, err := rt.manager.app.kit.DB().Use[pluginRecord]().OrderBy("Name").Get(ctx)
	if err != nil {
		return nil, false, err
	}
	rt.manager.mu.Lock()
	rows := make([]PluginStatus, 0, len(items))
	for _, item := range items {
		process := rt.manager.running[item.Name]
		rows = append(rows, PluginStatus{
			ID:        item.Name,
			Version:   item.Version,
			Enabled:   item.Enabled,
			LastError: item.LastError,
			Running:   process != nil && !process.client.Exited(),
		})
	}
	rt.manager.mu.Unlock()
	_, databaseErr := rt.manager.database()
	return rows, databaseErr == nil, nil
}

// Enable starts an installed process plugin.
func (rt *PluginRuntime) Enable(ctx context.Context, name string) (PluginActionResult, error) {
	reload := rt.manager.hasExtension(name)
	if err := rt.manager.Enable(ctx, name); err != nil {
		return PluginActionResult{}, err
	}
	return PluginActionResult{ID: name, OK: true, Reload: reload || rt.manager.hasExtension(name)}, nil
}

// Disable stops an installed process plugin.
func (rt *PluginRuntime) Disable(ctx context.Context, name string) (PluginActionResult, error) {
	reload := rt.manager.hasExtension(name)
	if err := rt.manager.Disable(ctx, name); err != nil {
		return PluginActionResult{}, err
	}
	return PluginActionResult{ID: name, OK: true, Reload: reload}, nil
}

// Install validates and installs a signed plugin tar.gz archive.
func (rt *PluginRuntime) Install(ctx context.Context, reader io.Reader) (PluginActionResult, error) {
	before := rt.manager.app.kit.assets.ExtensionURLs("/admin/assets")
	manifest, err := rt.manager.install(ctx, reader)
	if err != nil {
		return PluginActionResult{}, err
	}
	return PluginActionResult{
		ID:      manifest.Name,
		Version: manifest.Version,
		OK:      true,
		Reload:  rt.manager.hasExtension(manifest.Name) || containsExtension(before, manifest.Name),
	}, nil
}

// InstallExpected validates and installs a signed plugin archive matching name and version.
func (rt *PluginRuntime) InstallExpected(ctx context.Context, reader io.Reader, name, version string) (PluginActionResult, error) {
	before := rt.manager.app.kit.assets.ExtensionURLs("/admin/assets")
	manifest, err := rt.manager.installExpected(ctx, reader, name, version)
	if err != nil {
		return PluginActionResult{}, err
	}
	return PluginActionResult{
		ID:      manifest.Name,
		Version: manifest.Version,
		OK:      true,
		Reload:  rt.manager.hasExtension(manifest.Name) || containsExtension(before, manifest.Name),
	}, nil
}

// Remove disables and deletes an installed process plugin while preserving its business tables.
func (rt *PluginRuntime) Remove(ctx context.Context, name string) (PluginActionResult, error) {
	if !wire.NamePattern.MatchString(name) {
		return PluginActionResult{}, errors.New("invalid plugin name")
	}
	reload := rt.manager.hasExtension(name)
	rt.manager.opMu.Lock()
	rt.manager.mu.Lock()
	depErr := rt.manager.canDisable(name)
	rt.manager.mu.Unlock()
	if depErr != nil {
		rt.manager.opMu.Unlock()
		return PluginActionResult{}, depErr
	}
	if err := rt.manager.disable(ctx, name); err != nil {
		rt.manager.opMu.Unlock()
		return PluginActionResult{}, err
	}
	if err := os.RemoveAll(filepath.Join(rt.manager.directory(), name)); err != nil {
		rt.manager.opMu.Unlock()
		return PluginActionResult{}, err
	}
	if _, err := rt.manager.app.kit.DB().Use[pluginRecord]().Where("Name", name).Delete(ctx); err != nil {
		rt.manager.opMu.Unlock()
		return PluginActionResult{}, err
	}
	rt.manager.opMu.Unlock()
	if err := rt.manager.app.kit.Events().Emit(ctx, ModuleUnloadedEvent, name); err != nil {
		return PluginActionResult{}, err
	}
	if err := rt.manager.app.kit.Events().Emit(ctx, ModuleUninstalledEvent, name); err != nil {
		return PluginActionResult{}, err
	}
	return PluginActionResult{ID: name, OK: true, Reload: reload}, nil
}

// DefaultMarket returns the configured fallback market index URL or path.
func (rt *PluginRuntime) DefaultMarket() string {
	return rt.manager.config.Market
}

// CompiledModules returns module names compiled into the host binary.
func (rt *PluginRuntime) CompiledModules() []string {
	return rt.manager.app.kit.assets.Modules()
}
