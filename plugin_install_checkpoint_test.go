package aula

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	wire "github.com/duxweb/aula/plugin"
)

// These are the other atomic rename boundaries. The host-exit test interrupts
// an actual Install; here we select otherwise sub-millisecond windows exactly.
func TestInstallRecoveryCheckpoints(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AULA_UPGRADE_EXE", exe)
	for _, phase := range []string{"prepared", "old-moved", "candidate-upserted", "files-restored", "committed", "wrong-candidate"} {
		t.Run(phase, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "plugins")
			target := filepath.Join(dir, "sample")
			active := filepath.Join(dir, activeInstall+"sample")
			t.Run("persist", func(t *testing.T) {
				app := upgradeHost(t, root)
				rt := app.Kit().Plugins()
				ctx := t.Context()
				if _, err := rt.Install(ctx, fixtureArchive(t, "old", "v1.0.0")); err != nil {
					t.Fatal(err)
				}
				if _, err := rt.Disable(ctx, "sample"); err != nil {
					t.Fatal(err)
				}
				old, err := app.Kit().DB().Use[pluginRecord]().Where("Name", "sample").First(ctx)
				if err != nil || old == nil {
					t.Fatalf("old record: %+v, %v", old, err)
				}
				if err := os.Mkdir(active, 0700); err != nil {
					t.Fatal(err)
				}
				candidate := filepath.Join(active, "candidate")
				backup := filepath.Join(active, "previous")
				if err := os.Mkdir(candidate, 0700); err != nil {
					t.Fatal(err)
				}
				if err := wire.Extract(fixtureArchive(t, "new", "v2.0.0"), candidate, 1<<20); err != nil {
					t.Fatal(err)
				}
				digest, err := wire.FileDigest(filepath.Join(candidate, "plugin.yaml"))
				if err != nil {
					t.Fatal(err)
				}
				intent, err := json.Marshal(installIntent{Name: "sample", Operation: "replace-v1", CandidateDigest: digest, CandidateVersion: "v2.0.0", Previous: old})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(active, "intent.json"), intent, 0600); err != nil {
					t.Fatal(err)
				}
				if phase == "prepared" {
					return
				}
				if err := os.Rename(target, backup); err != nil {
					t.Fatal(err)
				}
				if phase == "old-moved" {
					return
				}
				if err := os.Rename(candidate, target); err != nil {
					t.Fatal(err)
				}
				if err := app.plugins.enable(ctx, "sample"); err != nil {
					t.Fatal(err)
				}
				switch phase {
				case "files-restored":
					if err := os.Rename(target, candidate); err != nil {
						t.Fatal(err)
					}
					if err := os.Rename(backup, target); err != nil {
						t.Fatal(err)
					}
				case "committed":
					if err := os.Rename(active, filepath.Join(dir, doneInstall+"sample")); err != nil {
						t.Fatal(err)
					}
				case "wrong-candidate":
					if err := os.WriteFile(filepath.Join(target, "plugin.yaml"), []byte("operator replacement"), 0600); err != nil {
						t.Fatal(err)
					}
				}
			})
			if phase == "wrong-candidate" {
				// The mismatch is detected before either package or the DB row changes.
				app := New().Plugins(PluginConfig{Dir: dir})
				if err := app.plugins.recoverInstalls(t.Context()); err == nil {
					t.Fatal("mismatched candidate was accepted")
				}
				data, err := os.ReadFile(filepath.Join(target, "plugin.yaml"))
				if err != nil || string(data) != "operator replacement" {
					t.Fatalf("target changed: %q, %v", data, err)
				}
				old, err := wire.ReadManifest(filepath.Join(active, "previous"))
				if err != nil || old.Version != "v1.0.0" {
					t.Fatalf("backup changed: %+v, %v", old, err)
				}
				return
			}
			for range 2 {
				t.Run("restart", func(t *testing.T) {
					app := upgradeHost(t, root)
					if phase == "committed" {
						checkUpgrade(t, app, "v2.0.0", "new", true)
					} else {
						checkUpgrade(t, app, "v1.0.0", "old", false)
					}
				})
			}
			for _, p := range []string{active, filepath.Join(dir, doneInstall+"sample")} {
				if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("journal not retired: %s, %v", p, err)
				}
			}
		})
	}
}
