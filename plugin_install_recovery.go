package aula

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/oro"
)

// An active journal always rolls back. Renaming it to the done namespace is
// the commit point: cleanup may be interrupted without undoing a committed boot.
// Paths are derived from a validated plugin name, never read from the journal.
const activeInstall = ".upgrade-"
const doneInstall = ".upgrade-done-"

type installIntent struct {
	Name             string
	Operation        string // install-v1 or replace-v1; missing/unknown state must not delete a package
	CandidateDigest  string
	CandidateVersion string
	Previous         *pluginRecord
}

type installSwap struct {
	candidate, target, backup string
	hadPackage                bool
}

func swapAt(dir, target string, had bool) installSwap {
	return installSwap{filepath.Join(dir, "candidate"), target, filepath.Join(dir, "previous"), had}
}

// Reject files and links instead of traversing an unexpected layout.
func installDirExists(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, fmt.Errorf("aula: expected plugin directory at %s", path)
	}
	return true, nil
}

// Each atomic rename checkpoints the upgrade: (candidate, old target), then
// (candidate, backup), then (new target, backup). Recovery walks this sequence
// backwards, so a second interruption can replay the same steps safely.
func (s installSwap) restoreFiles() error {
	candidate, err := installDirExists(s.candidate)
	if err != nil {
		return err
	}
	target, err := installDirExists(s.target)
	if err != nil {
		return err
	}
	backup, err := installDirExists(s.backup)
	if err != nil {
		return err
	}
	if candidate && target == s.hadPackage && !backup {
		return nil
	}
	if backup != s.hadPackage || candidate == target {
		return fmt.Errorf("aula: ambiguous plugin layout; cannot move candidate back to staging safely (previous backup path: %s)", s.backup)
	}
	if target {
		if err := os.Rename(s.target, s.candidate); err != nil {
			return err
		}
	}
	if backup {
		return os.Rename(s.backup, s.target)
	}
	return nil
}

func (s installSwap) run(ctx context.Context, stop, activate, restored func(context.Context) error) error {
	promote := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.hadPackage {
			if err := stop(ctx); err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := os.Rename(s.target, s.backup); err != nil {
				return err
			}
		}
		if err := os.Rename(s.candidate, s.target); err != nil {
			return err
		}
		return activate(ctx)
	}
	err := promote()
	if err == nil {
		return nil
	}
	if recoveryErr := s.restoreFiles(); recoveryErr != nil {
		return errors.Join(err, recoveryErr)
	}
	recoveryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pluginRecoveryTimeout)
	defer cancel()
	return errors.Join(err, restored(recoveryCtx))
}

func (manager *pluginManager) stopPlugin(ctx context.Context, name string) {
	manager.mu.Lock()
	process := manager.running[name]
	delete(manager.running, name)
	manager.mu.Unlock()
	if process != nil {
		manager.unregister(name, process)
		process.stop(ctx)
	}
}

func (manager *pluginManager) finishInstall(ctx context.Context, name string) error {
	root := manager.directory()
	done := filepath.Join(root, doneInstall+name)
	if err := os.Rename(filepath.Join(root, activeInstall+name), done); err != nil {
		return err
	}
	if err := os.RemoveAll(done); err != nil {
		manager.app.kit.Logger().WarnContext(ctx, "Plugin upgrade cleanup awaits retry", "plugin", name, "err", err)
	}
	return nil
}

func (manager *pluginManager) checkPendingUpgrade(name string) error {
	if exists, err := installDirExists(filepath.Join(manager.directory(), activeInstall+name)); err != nil {
		return err
	} else if exists {
		return fmt.Errorf("aula: upgrade recovery pending for %s", name)
	}
	return nil
}

func (manager *pluginManager) replaceInstalled(ctx context.Context, stage string, manifest wire.Manifest, previous *pluginRecord) error {
	name, root := manifest.Name, manager.directory()
	target := filepath.Join(root, name)
	active := filepath.Join(root, activeInstall+name)
	if err := manager.checkPendingUpgrade(name); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(root, doneInstall+name)); err != nil {
		return err
	}
	had, err := installDirExists(target)
	if err != nil {
		return err
	}
	digest, err := wire.FileDigest(filepath.Join(stage, "plugin.yaml"))
	if err != nil {
		return err
	}
	intent := installIntent{Name: name, Operation: "install-v1", CandidateDigest: digest, CandidateVersion: manifest.Version, Previous: previous}
	if had {
		intent.Operation = "replace-v1"
	}
	data, err := json.Marshal(intent)
	if err != nil {
		return err
	}
	prep, err := os.MkdirTemp(root, ".prepare-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(prep)
	if err := os.WriteFile(filepath.Join(prep, "intent.json"), data, 0600); err != nil {
		return err
	}
	if err := os.Rename(stage, filepath.Join(prep, "candidate")); err != nil {
		return err
	}
	if err := os.Rename(prep, active); err != nil {
		return err
	}
	s := swapAt(active, target, had)
	return s.run(ctx, func(ctx context.Context) error {
		// A temporary outage during replacement is not an administrator disable.
		manager.stopPlugin(ctx, name)
		return nil
	}, func(ctx context.Context) error {
		if err := manager.enable(ctx, name); err != nil {
			return err
		}
		if err := manager.finishInstall(ctx, name); err != nil {
			manager.stopPlugin(context.WithoutCancel(ctx), name)
			return err
		}
		return nil
	}, func(ctx context.Context) error {
		if err := manager.restoreInstallIntent(ctx, name, intent); err != nil {
			return err
		}
		if had && previous != nil && previous.Enabled {
			return manager.enable(ctx, name)
		}
		return nil
	})
}

// Restore the row before retiring the undo journal. The candidate may already
// have upserted it when the host exited (also possible on a same-version repair).
func (manager *pluginManager) restoreInstallIntent(ctx context.Context, name string, intent installIntent) error {
	rows := manager.app.kit.DB().Use[pluginRecord]().Where("Name", name)
	current, err := rows.First(ctx)
	if err != nil {
		return err
	}
	old := intent.Previous
	switch {
	case current == nil && old == nil, current != nil && old != nil && *current == *old:
		// The candidate never committed its row, or this recovery already restored it.
	case current == nil || *current != (pluginRecord{Name: name, Version: intent.CandidateVersion, Enabled: true}):
		return fmt.Errorf("aula: conflicting plugin record for %s; preserving upgrade journal", name)
	case old == nil:
		_, err = rows.Delete(ctx)
	default:
		_, err = rows.Update(ctx, oro.Map{"Version": old.Version, "Enabled": old.Enabled, "LastError": old.LastError})
	}
	if err != nil {
		return err
	}
	return manager.finishInstall(ctx, name)
}

func (manager *pluginManager) recoverInstalls(ctx context.Context) error {
	manager.opMu.Lock()
	defer manager.opMu.Unlock()
	root := manager.directory()
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), activeInstall) {
			continue
		}
		path := filepath.Join(root, entry.Name())
		if !entry.IsDir() {
			return fmt.Errorf("aula: invalid upgrade directory %s", path)
		}
		if name, done := strings.CutPrefix(entry.Name(), doneInstall); done && wire.NamePattern.MatchString(name) {
			if err := os.RemoveAll(path); err != nil {
				return err
			}
			continue
		}
		name := strings.TrimPrefix(entry.Name(), activeInstall)
		if !wire.NamePattern.MatchString(name) {
			return fmt.Errorf("aula: invalid upgrade name %q", name)
		}
		intentFile := filepath.Join(path, "intent.json")
		info, err := os.Lstat(intentFile)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("aula: invalid upgrade intent file %s", intentFile)
		}
		data, err := os.ReadFile(intentFile)
		if err != nil {
			return err
		}
		var intent installIntent
		if err := json.Unmarshal(data, &intent); err != nil {
			return err
		}
		if intent.Name != name || intent.CandidateVersion == "" || (intent.Operation != "install-v1" && intent.Operation != "replace-v1") || intent.Previous != nil && intent.Previous.Name != name {
			return fmt.Errorf("aula: invalid upgrade intent for %s", name)
		}
		if err := manager.checkRemoving(ctx, name); err != nil {
			return err
		}
		s := swapAt(path, filepath.Join(root, name), intent.Operation == "replace-v1")
		// A valid layout alone does not identify the candidate: an operator may
		// have restored a different package while the host was down.
		candidate := s.candidate
		exists, err := installDirExists(candidate)
		if err != nil {
			return err
		}
		if !exists {
			candidate = s.target
		}
		if ok, err := installDirExists(candidate); err != nil {
			return err
		} else if !ok {
			return fmt.Errorf("aula: missing upgrade candidate for %s", name)
		}
		manifestPath := filepath.Join(candidate, "plugin.yaml")
		if info, err := os.Lstat(manifestPath); err != nil {
			return err
		} else if !info.Mode().IsRegular() {
			return fmt.Errorf("aula: invalid candidate manifest at %s", manifestPath)
		}
		digest, err := wire.FileDigest(manifestPath)
		if err != nil {
			return err
		}
		if digest != intent.CandidateDigest {
			return fmt.Errorf("aula: upgrade candidate changed for %s; preserving journal", name)
		}
		if err := s.restoreFiles(); err != nil {
			return err
		}
		if err := manager.restoreInstallIntent(ctx, name, intent); err != nil {
			return err
		}
	}
	return nil
}
