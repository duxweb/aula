package aula

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	wire "github.com/duxweb/aula/plugin"
)

const pluginRecoveryTimeout = 30 * time.Second

// install validates a package before stopping an existing version.
func (manager *pluginManager) install(ctx context.Context, reader io.Reader) (wire.Manifest, error) {
	return manager.installExpected(ctx, reader, "", "")
}

func (manager *pluginManager) installExpected(ctx context.Context, reader io.Reader, name, version string) (wire.Manifest, error) {
	if _, err := manager.database(); err != nil {
		return wire.Manifest{}, err
	}
	if err := os.MkdirAll(manager.directory(), 0o755); err != nil {
		return wire.Manifest{}, err
	}
	stage, err := os.MkdirTemp(manager.directory(), ".install-")
	if err != nil {
		return wire.Manifest{}, err
	}
	defer os.RemoveAll(stage)
	if err := wire.Extract(io.LimitReader(reader, 128<<20), stage, 256<<20); err != nil {
		return wire.Manifest{}, err
	}
	manifest, err := wire.ReadManifest(stage)
	if err != nil {
		return manifest, err
	}
	if err := manifest.Verify(stage, manager.config.TrustedKeys, manager.config.AllowUnsigned); err != nil {
		return manifest, err
	}
	if name != "" && (manifest.Name != name || manifest.Version != version) {
		return manifest, errors.New("aula: downloaded plugin does not match the selected market entry")
	}
	manager.opMu.Lock()
	locked := true
	unlock := func() {
		if locked {
			locked = false
			manager.opMu.Unlock()
		}
	}
	defer unlock()
	if manager.app.kit.schema.modules[manifest.Name] != nil {
		return manifest, errors.New("aula: a source module already uses this name")
	}
	if err := manager.checkInstallCycle(manifest); err != nil {
		return manifest, err
	}
	manager.mu.Lock()
	depErr := manager.checkDependencies(manifest)
	manager.mu.Unlock()
	if depErr != nil {
		return manifest, depErr
	}
	if manager.app.kit.DB() == nil {
		return manifest, errors.New("aula: database is not configured")
	}
	if err := manager.checkRemoving(ctx, manifest.Name); err != nil {
		return manifest, err
	}
	preview, _, err := manager.start(ctx, stage, manifest, true)
	if err != nil {
		return manifest, err
	}
	preview.stop(context.WithoutCancel(ctx))
	current, err := manager.app.kit.DB().Use[pluginRecord]().Where("Name", manifest.Name).First(ctx)
	if err != nil {
		return manifest, err
	}
	if err := manager.replaceInstalled(ctx, stage, manifest, current); err != nil {
		return manifest, err
	}
	unlock()
	// The new process and its installed record are committed at this point.
	if err := manager.app.kit.Events().Emit(ctx, ModuleLoadedEvent, manifest.Name); err != nil {
		manager.app.kit.Logger().WarnContext(ctx, "Failed to emit plugin loaded event after install", "plugin", manifest.Name, "err", err)
	}
	return manifest, nil
}

func containsExtension(urls []string, name string) bool {
	for _, value := range urls {
		if value == "/admin/assets/"+name+"/ext/index.js" {
			return true
		}
	}
	return false
}
