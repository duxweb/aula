// Package aulatest checks module structure and Lumi page contracts in tests.
package aulatest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"golang.org/x/mod/modfile"
)

// Issue identifies a violated module or page rule.
type Issue struct {
	Code    string
	File    string
	Path    string
	Message string
}

func (issue Issue) String() string {
	return fmt.Sprintf("%s%s: %s [%s]", issue.File, issue.Path, issue.Message, issue.Code)
}

// Options connects page checks to registered APIs, independent routes, named drawers and custom catalogs.
type Options struct {
	Module string
	Kit    *aula.Kit
	// NamedDrawers maps static drawer names to JavaScript implementation paths in assets.
	NamedDrawers map[string]string
	// Catalog is an optional path to a custom lumi-check catalog module (forwarded via --catalog).
	Catalog string
}

// CheckModule validates source structure, permission text, preset menus, page
// links, translations and Catalogs.
// root is the module source directory; assets is its embedded or disk filesystem.
func CheckModule(t testing.TB, root string, assets fs.FS, locales []string, options ...Options) {
	t.Helper()
	settings := Options{Module: filepath.Base(filepath.Clean(root))}
	if absolute, err := filepath.Abs(root); err == nil {
		settings.Module = filepath.Base(absolute)
	}
	if len(options) > 0 {
		settings = options[0]
	}
	for _, issue := range InspectStructure(root) {
		t.Error(issue.String())
	}
	for _, issue := range InspectPermissions(assets, locales, settings) {
		t.Error(issue.String())
	}
	CheckPages(t, assets, locales, settings)
}

// moduleImportPath supports standalone Go modules and application modules
// such as app/orders that share a go.mod with their parent application.
func moduleImportPath(root string) string {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return ""
	}
	for dir := absolute; ; dir = filepath.Dir(dir) {
		data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err == nil {
			base := modfile.ModulePath(data)
			relative, err := filepath.Rel(dir, absolute)
			if base == "" || err != nil {
				return ""
			}
			return path.Join(base, filepath.ToSlash(relative))
		}
		if !os.IsNotExist(err) || dir == filepath.Dir(dir) {
			return ""
		}
	}
}

// InspectStructure provides the same source checks for tooling and rule tests.
func InspectStructure(root string) []Issue {
	var issues []Issue
	modulePath := moduleImportPath(root)
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		relative, _ := filepath.Rel(root, name)
		relative = filepath.ToSlash(relative)
		if !strings.Contains(relative, "/") && relative != "module.go" && relative != "assets.go" {
			issues = append(issues, Issue{Code: "module_root", File: relative, Message: "Move Go implementation and tests below the module root"})
		}
		if strings.HasSuffix(name, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			issues = append(issues, Issue{Code: "go_syntax", File: relative, Message: err.Error()})
			return nil
		}
		aliases := map[string]string{}
		for _, item := range file.Imports {
			path, _ := strconv.Unquote(item.Path.Value)
			alias := filepath.Base(path)
			if item.Name != nil {
				alias = item.Name.Name
			}
			aliases[alias] = path
			if strings.HasPrefix(relative, "internal/service/") && path == "github.com/duxweb/runa/route" {
				issues = append(issues, Issue{Code: "service_transport", File: relative, Message: "Services must not import runa/route"})
			}
			if (strings.HasPrefix(relative, "admin/") || strings.HasPrefix(relative, "api/")) && path == modulePath {
				issues = append(issues, Issue{Code: "controller_root_import", File: relative, Message: "Controllers must receive dependencies instead of importing the module root"})
			}
			if strings.HasPrefix(relative, "contract/") && modulePath != "" && (path == modulePath || strings.HasPrefix(path, modulePath+"/")) {
				issues = append(issues, Issue{Code: "contract_dependency", File: relative, Message: "Contracts must not depend on their module implementation"})
			}
		}
		if relative == "module.go" {
			ast.Inspect(file, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				function := call.Fun
				switch typed := function.(type) {
				case *ast.IndexExpr:
					function = typed.X
				case *ast.IndexListExpr:
					function = typed.X
				}
				selector, ok := function.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				for _, method := range []string{"Get", "Post", "Put", "Patch", "Delete", "Handle", "Any"} {
					if selector.Sel.Name == method {
						issues = append(issues, Issue{Code: "module_routes", File: relative, Message: "Register HTTP endpoints in admin, api or web"})
					}
				}
				if receiver, ok := selector.X.(*ast.Ident); ok && selector.Sel.Name == "New" && (aliases[receiver.Name] == "github.com/duxweb/runa/crud" || aliases[receiver.Name] == "github.com/duxweb/runa/resource") {
					issues = append(issues, Issue{Code: "module_crud", File: relative, Message: "Register resources in their controller files"})
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		issues = append(issues, Issue{Code: "module_read", File: root, Message: err.Error()})
	}
	return issues
}
