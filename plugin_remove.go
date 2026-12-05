package aula

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/oro"
	"github.com/gofrs/flock"
)

// Removal records the next operation before each irreversible step. The row
// survives package deletion and is retired after both events are acknowledged.
const (
	removeFiles     = "files"
	notifyUnload    = "unloaded"
	notifyUninstall = "uninstalled"
)

func (manager *pluginManager) checkRemoving(ctx context.Context, name string) error {
	db := manager.app.kit.DB()
	if db == nil {
		return nil
	}
	record, err := db.Use[pluginRecord]().Where("Name", name).First(ctx)
	if err == nil && record != nil && record.Removal != "" {
		return fmt.Errorf("aula: removal of plugin %s is pending", name)
	}
	return err
}

func (manager *pluginManager) resumeRemovals(ctx context.Context) error {
	records, err := manager.app.kit.DB().Use[pluginRecord]().Where(oro.Field("Removal").NotEq("")).Get(ctx)
	if err != nil {
		return err
	}
	for _, record := range records {
		if _, err := manager.remove(ctx, record.Name, true); err != nil {
			manager.app.kit.Logger().WarnContext(ctx, "Plugin removal awaits retry", "plugin", record.Name, "err", err)
		}
	}
	return nil
}

func (manager *pluginManager) remove(ctx context.Context, name string, resumeOnly bool) (PluginActionResult, error) {
	result := PluginActionResult{ID: name}
	if !wire.NamePattern.MatchString(name) {
		return result, errors.New("aula: invalid plugin name")
	}
	db := manager.app.kit.DB()
	if db == nil {
		return result, errors.New("aula: database is not configured")
	}
	lockDir := filepath.Join(manager.directory(), ".removals")
	if err := os.MkdirAll(lockDir, 0o700); err != nil {
		return result, err
	}
	guard := flock.New(filepath.Join(lockDir, name))
	held, err := guard.TryLock()
	if err != nil {
		return result, err
	}
	if !held {
		return result, fmt.Errorf("aula: removal of plugin %s is in progress", name)
	}
	defer guard.Close()

	manager.opMu.Lock()
	result.Reload = manager.hasExtension(name)
	phase, err := manager.removePackage(ctx, name, resumeOnly)
	manager.opMu.Unlock()
	if err != nil {
		return result, err
	}
	result.OK = true
	if phase == "" {
		return result, nil
	}
	// Event handlers may call back into the runtime. Only the per-name removal
	// lock stays held. The database phase prevents reinstall until delivery ends.
	if err := manager.notifyRemoval(ctx, name, phase); err != nil {
		result.Pending = true
		manager.app.kit.Logger().WarnContext(ctx, "Plugin removed; lifecycle notification awaits retry", "plugin", name, "err", err)
	}
	return result, nil
}

func (manager *pluginManager) removePackage(ctx context.Context, name string, resumeOnly bool) (string, error) {
	if !resumeOnly {
		if err := manager.checkPendingUpgrade(name); err != nil {
			return "", err
		}
	}
	db := manager.app.kit.DB()
	rows := db.Use[pluginRecord]().Where("Name", name)
	record, err := rows.First(ctx)
	if err != nil {
		return "", err
	}
	if resumeOnly && (record == nil || record.Removal == "") {
		return "", nil
	}
	target := filepath.Join(manager.directory(), name)
	if record == nil {
		if _, err := os.Lstat(target); errors.Is(err, os.ErrNotExist) {
			return "", nil
		} else if err != nil {
			return "", err
		}
	}
	if record == nil || record.Removal == "" {
		manager.mu.Lock()
		err := manager.canDisable(name)
		manager.mu.Unlock()
		if err != nil {
			return "", err
		}
		if manager.app.kit.schema.modules[name] != nil {
			return "", fmt.Errorf("aula: %s is a source module", name)
		}
		if record == nil {
			record, err = db.Use[pluginRecord]().Create(ctx, &pluginRecord{Name: name, Removal: removeFiles})
		} else {
			_, err = rows.Update(ctx, oro.Map{"Enabled": false, "Removal": removeFiles})
		}
		if err != nil {
			return "", err
		}
		record.Removal = removeFiles
	}
	if record.Removal != removeFiles {
		return record.Removal, nil
	}
	if err := manager.disable(ctx, name); err != nil {
		return "", err
	}
	if err := os.RemoveAll(target); err != nil {
		return "", err
	}
	_, err = rows.Update(ctx, oro.Map{"Removal": notifyUnload})
	return notifyUnload, err
}

func (manager *pluginManager) notifyRemoval(ctx context.Context, name, phase string) error {
	rows := manager.app.kit.DB().Use[pluginRecord]().Where("Name", name)
	if phase == notifyUnload {
		if err := manager.app.kit.Events().Emit(ctx, ModuleUnloadedEvent, name); err != nil {
			return err
		}
		if _, err := rows.Update(ctx, oro.Map{"Removal": notifyUninstall}); err != nil {
			return err
		}
		phase = notifyUninstall
	}
	if phase != notifyUninstall {
		return fmt.Errorf("aula: unknown plugin removal phase %q", phase)
	}
	if err := manager.app.kit.Events().Emit(ctx, ModuleUninstalledEvent, name); err != nil {
		return err
	}
	_, err := rows.Delete(ctx)
	return err
}
