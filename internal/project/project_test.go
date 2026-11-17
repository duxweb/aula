package project

import (
	"context"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testProject(t *testing.T) *Project {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/project\n\ngo 1.27.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGenerateRegistersCompilableSourceWithoutOverwriting(t *testing.T) {
	p := testProject(t)
	if err := p.Generate(context.Background(), "shop"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"modules.gen.go", "app/shop/module.go", "app/shop/assets.go", "app/shop/admin/register.go", "app/shop/admin/statuses.go"} {
		if _, err := parser.ParseFile(token.NewFileSet(), filepath.Join(p.Root, name), nil, parser.AllErrors); err != nil {
			t.Fatal(err)
		}
	}
	modules, err := p.Modules()
	if err != nil || len(modules) != 1 || modules[0].Path != "example.com/project/app/shop" {
		t.Fatalf("modules=%v error=%v", modules, err)
	}
	if err := p.Generate(context.Background(), "shop"); err == nil {
		t.Fatal("existing module was overwritten")
	}
	if err := p.Generate(context.Background(), "../escape"); err == nil {
		t.Fatal("unsafe module name accepted")
	}
}

func TestModuleChangesRollBackAndRemovalKeepsSource(t *testing.T) {
	p := testProject(t)
	ctx := context.Background()
	original, err := os.ReadFile(filepath.Join(p.Root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	p.Run = func(context.Context, string, ...string) ([]byte, error) {
		if err := os.WriteFile(filepath.Join(p.Root, "go.mod"), []byte("broken"), 0o644); err != nil {
			return nil, err
		}
		return nil, errors.New("download failed")
	}
	if err := p.Add(ctx, Module{Name: "shop", Path: "example.com/shop", Version: "v0.1.0"}); err == nil {
		t.Fatal("failed download accepted")
	}
	current, err := os.ReadFile(filepath.Join(p.Root, "go.mod"))
	if err != nil || string(current) != string(original) {
		t.Fatalf("go.mod was not restored: %s, %v", current, err)
	}
	p.Run = func(context.Context, string, ...string) ([]byte, error) { return nil, nil }
	if err := p.Generate(ctx, "shop"); err != nil {
		t.Fatal(err)
	}
	if err := p.Remove(ctx, "shop"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.Root, "app/shop/module.go")); err != nil {
		t.Fatal("remove deleted application source")
	}
	generated, err := os.ReadFile(filepath.Join(p.Root, "modules.gen.go"))
	if err != nil || strings.Contains(string(generated), "app/shop") {
		t.Fatalf("removed import remains: %s, %v", generated, err)
	}
}
