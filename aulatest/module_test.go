package aulatest

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/route"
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

func TestCatalogForwardsCustomCatalogOption(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node.js is unavailable")
	}
	dir := t.TempDir()
	customCatalog := filepath.Join(dir, "catalog.mjs")
	script := filepath.Join(dir, "fake-lumi-check.mjs")
	source := `
const idx = process.argv.indexOf("--catalog");
const expected = process.env.TEST_EXPECTED_CATALOG;
if (idx !== -1 && process.argv[idx + 1] === expected) {
  process.exit(0);
}
process.stdout.write(JSON.stringify({ issues: [{ path: "/elements/editor", message: "missing custom catalog" }] }));
process.exit(1);
`
	if err := os.WriteFile(script, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AULA_LUMI_CHECK", script)
	t.Setenv("TEST_EXPECTED_CATALOG", customCatalog)

	filesystem := pageFixture(t, func(d map[string]any) {
		object(d["elements"])["editor"] = map[string]any{"type": "MarkdownEditor", "props": map[string]any{}, "children": []any{}}
	})
	if issues := catalogIssues(t, filesystem, customCatalog); len(issues) != 0 {
		t.Fatalf("expected custom catalog to pass, got %#v", issues)
	}
	if issues := catalogIssues(t, filesystem); !hasIssue(issues, "catalog_validation") {
		t.Fatalf("expected missing custom catalog to report validation issue, got %#v", issues)
	}
}

func TestDrawerResourceCheckLooksThroughPageWrappers(t *testing.T) {
	kit := aula.New().Kit()
	if err := aula.Resource[struct{}](kit, "sample.role", "/roles").Label("Roles", "sample.roles").Page("pages/roles.json").Register(); err != nil {
		t.Fatal(err)
	}
	if err := aula.Resource[struct{}](kit, "sample.department", "/departments").Label("Departments", "sample.departments").Register(); err != nil {
		t.Fatal(err)
	}
	filesystem := pageFixture(t, func(d map[string]any) {
		pageRoot(d)["type"] = "ListPage"
		object(d["elements"])["open"] = map[string]any{"type": "Button", "on": map[string]any{"press": map[string]any{"action": "openDrawer", "params": map[string]any{"src": "pages/roles-create.json"}}}}
	})
	var target map[string]any
	if err := json.Unmarshal(filesystem["pages/roles.json"].Data, &target); err != nil {
		t.Fatal(err)
	}
	pageRoot(target)["type"] = "FormPage"
	object(pageRoot(target)["props"])["resource"] = "departments"
	object(target["elements"])["wrapper"] = map[string]any{"type": "Page", "props": map[string]any{}, "children": []string{"page"}}
	target["root"] = "wrapper"
	data, _ := json.Marshal(target)
	filesystem["pages/roles-create.json"] = &fstest.MapFile{Data: data}
	if issues := InspectPages(filesystem, nil, Options{Kit: kit}); !hasIssue(issues, "drawer_resource") {
		t.Fatalf("wrong wrapped resource passed: %#v", issues)
	}
}

type sampleModule struct {
	register func(*aula.Kit) error
}

func (sampleModule) Name() string { return "sample" }
func (module sampleModule) Register(_ context.Context, kit *aula.Kit) error {
	return module.register(kit)
}

func TestEveryPermissionRuleRejectsItsViolation(t *testing.T) {
	noop := func(*route.Context) error { return nil }
	valid := func(kit *aula.Kit) error {
		roles := kit.Admin().Resource("/roles").Name("sample.role")
		roles.List(noop)
		roles.Post("approve", "/{id}/approve", noop).Meta("labelKey", "sample.action.approve")
		if err := kit.Permissions().Resource("sample.role", "Roles", "sample.roles"); err != nil {
			return err
		}
		if err := kit.Pages().Add(aula.PageRoute{Name: "sample.role.list", Path: "/roles", Page: "pages/roles.json", Title: "Roles", TitleKey: "sample.roles"}); err != nil {
			return err
		}
		return kit.Menus().Add(menu.Dir("sample", "Sample").LabelKey("sample.title").Children(menu.Preset("sample.role.list")))
	}
	locales := func(extra string) fstest.MapFS {
		table := `{"sample.title":"Sample","sample.roles":"Roles","sample.action.approve":"Approve"` + extra + `}`
		return fstest.MapFS{"locales/en-US.json": {Data: []byte(table)}, "locales/zh-CN.json": {Data: []byte(table)}}
	}
	inspect := func(t *testing.T, register func(*aula.Kit) error, filesystem fstest.MapFS) []Issue {
		t.Helper()
		app := aula.New().Use(sampleModule{register: register})
		if err := app.Freeze(context.Background()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
		return InspectPermissions(filesystem, nil, Options{Module: "sample", Kit: app.Kit()})
	}
	if issues := inspect(t, valid, locales("")); len(issues) != 0 {
		t.Fatalf("a valid module failed: %#v", issues)
	}
	for _, test := range []struct {
		code     string
		register func(*aula.Kit) error
		files    fstest.MapFS
	}{
		{"permission_name", func(kit *aula.Kit) error {
			kit.Admin().Get("/other", noop).Name("other.report.list").Meta("module", "sample")
			return valid(kit)
		}, locales("")},
		{"resource_undeclared", func(kit *aula.Kit) error {
			kit.Admin().Resource("/tags").Name("sample.tag").List(noop)
			return valid(kit)
		}, locales("")},
		{"action_label", func(kit *aula.Kit) error {
			kit.Admin().Resource("/roles").Name("sample.role").Post("publish", "/{id}/publish", noop)
			return valid(kit)
		}, locales("")},
		{"action_label", func(kit *aula.Kit) error {
			kit.Admin().Resource("/roles").Name("sample.role").Post("publish", "/{id}/publish", noop).Meta("labelKey", "sample.action.publish")
			return valid(kit)
		}, locales("")},
		{"resource_label", valid, fstest.MapFS{
			"locales/en-US.json": {Data: []byte(`{"sample.title":"Sample","sample.roles":"Roles","sample.action.approve":"Approve"}`)},
			"locales/zh-CN.json": {Data: []byte(`{"sample.title":"Sample","sample.action.approve":"Approve"}`)},
		}},
		{"group_label", func(kit *aula.Kit) error {
			if err := valid(kit); err != nil {
				return err
			}
			return kit.Menus().Add(menu.Dir("sample.more", "More").LabelKey("sample.group.more"))
		}, locales("")},
		{"preset_route", func(kit *aula.Kit) error {
			if err := valid(kit); err != nil {
				return err
			}
			return kit.Menus().Add(menu.Preset("sample.missing.list"))
		}, locales("")},
		{"locale_reserved", valid, locales(`,"aula.action.create":"Create"`)},
	} {
		t.Run(test.code, func(t *testing.T) {
			if issues := inspect(t, test.register, test.files); !hasIssue(issues, test.code) {
				t.Fatalf("violation %s passed: %#v", test.code, issues)
			}
		})
	}
}

func TestInspectStructureUsesNearestModuleAndRelativePath(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"go.mod":                                 "module example.org/outer\n",
		"project/go.mod":                         "module \"example.org/application\" // nearest declaration\n",
		"project/app/billing/admin/register.go":  "package admin\nimport _ \"example.org/application/app/billing\"",
		"project/app/billing/contract/events.go": "package contract\nimport _ \"example.org/application/app/billing/internal/model\"",
		"project/app/billing/contract/other.go":  "package contract\nimport _ \"example.org/application/app/billing_extra/contract\"",
		"project/app/billing/api/register.go":    "package api\nimport _ \"example.org/outer/project/app/billing\"",
	}
	for rel, content := range files {
		file := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	issues := InspectStructure(filepath.Join(root, "project", "app", "billing"))
	if len(issues) != 2 || !hasIssue(issues, "controller_root_import") || !hasIssue(issues, "contract_dependency") {
		t.Fatalf("unexpected nested module diagnostics: %+v", issues)
	}
}

func TestCatalogPackageMatchesEmbeddedAdmin(t *testing.T) {
	b, err := os.ReadFile("../base/VERSION")
	if err != nil {
		t.Fatal(err)
	}
	version, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "@duxweb/lumi-admin ")
	if !ok || catalogPackage != "@duxweb/lumi-check@"+version {
		t.Fatalf("catalog package %q does not match the embedded admin %q", catalogPackage, b)
	}
}
