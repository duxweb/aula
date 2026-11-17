package project

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEjectPreservesModuleIdentityAndFindsParentProject(t *testing.T) {
	t.Setenv("GOFLAGS", "")
	root := t.TempDir()
	source := filepath.Join(t.TempDir(), "shop")
	if err := os.MkdirAll(source, 0755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(source, "go.mod"), []byte("module example.com/shop\n\ngo 1.27.3\n"), 0644)
	os.WriteFile(filepath.Join(source, "module.go"), []byte("package shop\n\ntype Module struct{}\n"), 0644)
	os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/project\n\ngo 1.27.3\n\nrequire example.com/shop v0.1.0\n\nreplace example.com/shop => "+source+"\n"), 0644)
	project, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := project.save([]Module{{Name: "shop", Path: "example.com/shop", Version: "v0.1.0"}}); err != nil {
		t.Fatal(err)
	}
	if err := project.Eject(context.Background(), "shop"); err != nil {
		t.Fatal(err)
	}
	mod, err := os.ReadFile(filepath.Join(root, "app", "shop", "go.mod"))
	if err != nil || !strings.Contains(string(mod), "module example.com/shop") {
		t.Fatal("eject changed the public module path")
	}
	projectMod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil || !strings.Contains(string(projectMod), "replace example.com/shop => ./app/shop") {
		t.Fatalf("local project replacement missing: %v", err)
	}
	nested, err := Open(filepath.Join(root, "app", "shop"))
	if err != nil || nested.Root != root {
		t.Fatalf("nested command selected the wrong project: %v", err)
	}
}
