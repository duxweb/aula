package aulatest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/duxweb/aula"
)

func hasIssue(issues []Issue, code string) bool {
	for _, issue := range issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}

func TestEveryStructureRuleRejectsItsViolation(t *testing.T) {
	for _, test := range []struct{ code, name, content string }{
		{"module_root", "extra.go", "package sample"},
		{"module_routes", "module.go", "package sample\nfunc register(kit any){kit.Get(\"/\",nil)}"},
		{"module_routes", "module.go", "package sample\nimport \"github.com/duxweb/runa/route\"\nfunc register(){route.Get[int,string](nil,\"/\",nil)}"},
		{"module_crud", "module.go", "package sample\nimport c \"github.com/duxweb/runa/crud\"\nfunc register(){c.New(nil,nil)}"},
		{"service_transport", "internal/service/chat.go", "package service\nimport \"github.com/duxweb/runa/route\"\nvar ctx *route.Context"},
		{"controller_root_import", "admin/roles.go", "package admin\nimport \"example.com/sample\"\nvar module sample.Module"},
		{"contract_dependency", "contract/events.go", "package contract\nimport \"example.com/sample/internal/model\"\nvar role model.Role"},
	} {
		t.Run(test.code, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/sample\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			name := filepath.Join(root, test.name)
			if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(name, []byte(test.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if issues := InspectStructure(root); !hasIssue(issues, test.code) {
				t.Fatalf("violation %s passed: %#v", test.code, issues)
			}
		})
	}
}

func pageFixture(t *testing.T, mutate func(map[string]any)) fstest.MapFS {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal([]byte(`{"root":"page","elements":{"page":{"type":"FormPage","props":{"resource":"roles","title":{"$t":"sample.roles.create.title"},"valuesPath":"/values"},"children":["name"]},"name":{"type":"FormField","props":{"name":"name","label":{"$t":"sample.name"}},"children":[]}}}`), &document); err != nil {
		t.Fatal(err)
	}
	mutate(document)
	data, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return fstest.MapFS{
		"pages/roles.json":   {Data: data},
		"locales/en-US.json": {Data: []byte(`{"sample.roles.create.title":"New role","sample.name":"Name","sample.create":"Create"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"sample.roles.create.title":"New role","sample.name":"Name","sample.create":"Create"}`)},
	}
}

func TestEveryPageRuleRejectsItsViolation(t *testing.T) {
	for _, test := range []struct {
		code   string
		mutate func(map[string]any)
	}{
		{"translated_text", func(d map[string]any) { object(object(object(d["elements"])["name"])["props"])["label"] = "Name" }},
		{"locale_key", func(d map[string]any) {
			object(object(object(d["elements"])["name"])["props"])["label"] = map[string]any{"$t": "sample.missing"}
		}},
		{"specific_title", func(d map[string]any) { object(pageRoot(d)["props"])["title"] = map[string]any{"$t": "sample.create"} }},
		{"drawer_source", func(d map[string]any) {
			object(d["elements"])["open"] = map[string]any{"type": "Button", "on": map[string]any{"press": map[string]any{"action": "openDrawer", "params": map[string]any{"src": "pages/missing.json"}}}}
		}},
		{"navigate_route", func(d map[string]any) {
			object(d["elements"])["open"] = map[string]any{"type": "Button", "on": map[string]any{"press": map[string]any{"action": "navigate", "params": map[string]any{"to": "/roles/create"}}}}
		}},
	} {
		t.Run(test.code, func(t *testing.T) {
			issues := InspectPages(pageFixture(t, test.mutate), nil, Options{})
			if !hasIssue(issues, test.code) {
				t.Fatalf("violation %s passed: %#v", test.code, issues)
			}
		})
	}
}

func TestResourceAssociationsAndIndependentNavigation(t *testing.T) {
	kit := aula.New().Kit()
	if err := aula.Resource[struct{}](kit, "sample.role", "/roles").Label("Roles", "sample.roles").Page("pages/roles.json").Route("create", "/roles/create", "pages/roles-create.json").Register(); err != nil {
		t.Fatal(err)
	}
	filesystem := pageFixture(t, func(d map[string]any) {
		object(d["elements"])["open"] = map[string]any{"type": "Button", "on": map[string]any{"press": map[string]any{"action": "navigate", "params": map[string]any{"to": "/roles/create"}}}}
	})
	filesystem["pages/roles-create.json"] = filesystem["pages/roles.json"]
	if issues := InspectPages(filesystem, nil, Options{Kit: kit}); len(issues) != 0 {
		t.Fatalf("valid independent page failed: %#v", issues)
	}
	invalid := pageFixture(t, func(d map[string]any) { object(pageRoot(d)["props"])["resource"] = "typo" })
	issues := InspectPages(invalid, nil, Options{Kit: kit})
	for _, code := range []string{"resource_binding", "resource_endpoint", "resource_page"} {
		if !hasIssue(issues, code) {
			t.Fatalf("broken association %s passed: %#v", code, issues)
		}
	}
}

func TestCatalogRejectsUnknownComponents(t *testing.T) {
	if _, available := catalogCommand(); !available {
		t.Skip("Node.js is unavailable")
	}
	filesystem := pageFixture(t, func(d map[string]any) { pageRoot(d)["type"] = "UnknownComponent" })
	if issues := catalogIssues(t, filesystem); !hasIssue(issues, "catalog_validation") {
		t.Fatalf("invalid Catalog component passed: %#v", issues)
	}
}

func TestDrawerResourceCheckLooksThroughPageWrappers(t *testing.T) {
	kit := aula.New().Kit()
	if err := aula.Resource[struct{}](kit, "sample.role", "/roles").Label("Roles", "sample.roles").Page("pages/roles.json").Register(); err != nil {
		t.Fatal(err)
	}
	if err := aula.Resource[struct{}](kit, "sample.department", "/departments").Register(); err != nil {
		t.Fatal(err)
	}
	filesystem := pageFixture(t, func(d map[string]any) {
		object(d["elements"])["open"] = map[string]any{"type": "Button", "on": map[string]any{"press": map[string]any{"action": "openDrawer", "params": map[string]any{"src": "pages/roles-create.json"}}}}
	})
	var target map[string]any
	if err := json.Unmarshal(filesystem["pages/roles.json"].Data, &target); err != nil {
		t.Fatal(err)
	}
	object(pageRoot(target)["props"])["resource"] = "departments"
	object(target["elements"])["wrapper"] = map[string]any{"type": "Page", "props": map[string]any{}, "children": []string{"page"}}
	target["root"] = "wrapper"
	data, _ := json.Marshal(target)
	filesystem["pages/roles-create.json"] = &fstest.MapFile{Data: data}
	if issues := InspectPages(filesystem, nil, Options{Kit: kit}); !hasIssue(issues, "drawer_resource") {
		t.Fatalf("wrong wrapped resource passed: %#v", issues)
	}
}
