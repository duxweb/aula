package aula

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	target := filepath.Join(manager.directory(), manifest.Name)
	backup := stage + "-previous"
	current, err := manager.app.kit.DB().Use[pluginRecord]().Where("Name", manifest.Name).First(ctx)
	if err != nil {
		return manifest, err
	}
	wasEnabled := current != nil && current.Enabled
	if err := replacePlugin(ctx, stage, target, backup, wasEnabled,
		func(ctx context.Context) error { return manager.disable(ctx, manifest.Name) },
		func(ctx context.Context) error { return manager.enable(ctx, manifest.Name) },
	); err != nil {
		return manifest, err
	}
	if err := os.RemoveAll(backup); err != nil {
		manager.app.kit.Logger().WarnContext(ctx, "Failed to clean up previous plugin backup", "plugin", manifest.Name, "err", err)
	}
	unlock()
	// The new process and its installed record are committed at this point.
	if err := manager.app.kit.Events().Emit(ctx, ModuleLoadedEvent, manifest.Name); err != nil {
		manager.app.kit.Logger().WarnContext(ctx, "Failed to emit plugin loaded event after install", "plugin", manifest.Name, "err", err)
	}
	return manifest, nil
}

// replacePlugin swaps the staged package into place. Its caller holds the
// lifecycle lock and owns cleanup of the stage and of the backup on success.
func replacePlugin(ctx context.Context, stage, target, backup string, wasEnabled bool, disable, enable func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := os.Lstat(target)
	hadPrevious := err == nil
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	backedUp := false
	rollback := func(cause error, promoted bool) error {
		recoveryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pluginRecoveryTimeout)
		defer cancel()
		if promoted {
			if err := os.Rename(target, stage); err != nil {
				return errors.Join(cause, fmt.Errorf("aula: move failed plugin from %s back to staging: %w (previous backup path: %s)", target, err, backup))
			}
		}
		if backedUp {
			if err := os.Rename(backup, target); err != nil {
				return errors.Join(cause, fmt.Errorf("aula: restore previous plugin from backup %s: %w", backup, err))
			}
		}
		if hadPrevious && wasEnabled {
			if err := enable(recoveryCtx); err != nil {
				return errors.Join(cause, fmt.Errorf("aula: restart previous plugin at %s: %w", target, err))
			}
		}
		return cause
	}
	if hadPrevious {
		if err := disable(ctx); err != nil {
			return rollback(err, false)
		}
		if err := ctx.Err(); err != nil {
			return rollback(err, false)
		}
		if err := os.Rename(target, backup); err != nil {
			return rollback(err, false)
		}
		backedUp = true
	}
	if err := os.Rename(stage, target); err != nil {
		return rollback(err, false)
	}
	if err := enable(ctx); err != nil {
		return rollback(err, true)
	}
	return nil
}

func containsExtension(urls []string, name string) bool {
	for _, value := range urls {
		if value == "/admin/assets/"+name+"/ext/index.js" {
			return true
		}
	}
	return false
}
