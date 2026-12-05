package aula

import (
	"context"
	"io"
)

// ErrDependentPluginActive is returned when disabling or removing a plugin required by another active plugin.
var ErrDependentPluginActive = errDependentPluginActive

// PluginStatus describes an installed process plugin's runtime state.
type PluginStatus struct {
	ID             string `json:"id"`
	Version        string `json:"version"`
	Enabled        bool   `json:"enabled"`
	Running        bool   `json:"running"`
	RemovalPending bool   `json:"removal_pending,omitempty"`
	LastError      string `json:"last_error"`
}

// PluginActionResult reports the outcome of a plugin lifecycle mutation.
type PluginActionResult struct {
	ID      string `json:"id,omitempty"`
	Version string `json:"version,omitempty"`
	OK      bool   `json:"ok"`
	Reload  bool   `json:"reload"`
	// Pending means the package has been removed and a lifecycle notification awaits retry.
	Pending bool `json:"pending,omitempty"`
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
	db := rt.manager.app.kit.DB()
	if db == nil {
		return []PluginStatus{}, false, nil
	}
	items, err := db.Use[pluginRecord]().OrderBy("Name").Get(ctx)
	if err != nil {
		return nil, false, err
	}
	rt.manager.mu.Lock()
	rows := make([]PluginStatus, 0, len(items))
	for _, item := range items {
		process := rt.manager.running[item.Name]
		rows = append(rows, PluginStatus{
			ID:             item.Name,
			Version:        item.Version,
			Enabled:        item.Enabled && item.Removal == "",
			RemovalPending: item.Removal != "",
			LastError:      item.LastError,
			Running:        process != nil && !process.client.Exited(),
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
	return rt.InstallExpected(ctx, reader, "", "")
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
	return rt.manager.remove(ctx, name, false)
}

// DefaultMarket returns the configured fallback market index URL or path.
func (rt *PluginRuntime) DefaultMarket() string {
	return rt.manager.config.Market
}

// CompiledModules returns module names compiled into the host binary.
func (rt *PluginRuntime) CompiledModules() []string {
	return rt.manager.app.kit.assets.Modules()
}
