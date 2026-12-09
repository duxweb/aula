package aula_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Aula is imported by the starter and official modules. Source modules are
// optional even when they provide a contract consumed by another module.
func TestCoreImportDirection(t *testing.T) {
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != "." && (strings.HasPrefix(entry.Name(), ".") || entry.Name() == "testdata" || entry.Name() == "vendor" || entry.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			imp, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			for _, consumer := range []string{"github.com/duxweb/aula-starter", "github.com/duxweb/aula-modules"} {
				if imp == consumer || strings.HasPrefix(imp, consumer+"/") {
					t.Errorf("%s imports consumer %s", path, imp)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestCoreDomainBoundaries ensures core Aula stays free of business-module-specific
// files, events, routes, and ownership literals (such as CMS or data-module internals).
func TestCoreDomainBoundaries(t *testing.T) {
	forbiddenFiles := map[string]bool{
		"cms.go":          true,
		"report_pages.go": true,
	}
	forbiddenLiterals := []string{
		`"aula.cms.`,
		`"cms.entry.`,
		`"cms.form.`,
		`"/api/admin/data/`,
		`"data.entry.`,
		`"data.reports"`,
		`"data.models"`,
		`Owner: "data"`,
	}

	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != "." && (strings.HasPrefix(entry.Name(), ".") || entry.Name() == "testdata" || entry.Name() == "vendor" || entry.Name() == "node_modules" || entry.Name() == "benchmarks" || entry.Name() == "docs") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if forbiddenFiles[filepath.Base(path)] {
			t.Errorf("core must not contain business-module file %s", path)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		content := string(raw)
		for _, literal := range forbiddenLiterals {
			if strings.Contains(content, literal) {
				t.Errorf("%s contains business-module literal %s; keep core domain-agnostic", path, literal)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
