package aulatest

import (
	"encoding/json"
	"testing"
	"testing/fstest"
)

func TestNamedDrawersRequireDeclaredEmbeddedImplementations(t *testing.T) {
	const drawerName = "example.work_order.show"
	const implementation = "ext/work-order-details.js"
	declared := map[string]string{drawerName: implementation}
	for _, test := range []struct {
		name     string
		params   map[string]any
		drawers  map[string]string
		wantCode string
		wantPath string
	}{
		{
			name:    "declared name and embedded implementation",
			params:  map[string]any{"name": drawerName},
			drawers: declared,
		},
		{
			name:     "unknown name",
			params:   map[string]any{"name": "example.work_order.unknown"},
			drawers:  declared,
			wantCode: "drawer_name", wantPath: "/name",
		},
		{
			name:     "no declarations",
			params:   map[string]any{"name": drawerName},
			wantCode: "drawer_name", wantPath: "/name",
		},
		{
			name:     "missing implementation",
			params:   map[string]any{"name": drawerName},
			drawers:  map[string]string{drawerName: "ext/missing.js"},
			wantCode: "drawer_name", wantPath: "/name",
		},
		{
			name:     "dynamic name",
			params:   map[string]any{"name": map[string]any{"$state": "/drawerName"}},
			drawers:  declared,
			wantCode: "drawer_name", wantPath: "/name",
		},
		{
			name:     "empty name even if declared",
			params:   map[string]any{"name": ""},
			drawers:  map[string]string{"": implementation},
			wantCode: "drawer_name", wantPath: "/name",
		},
		{
			name:     "null name",
			params:   map[string]any{"name": nil},
			drawers:  declared,
			wantCode: "drawer_name", wantPath: "/name",
		},
		{
			name:     "empty implementation path",
			params:   map[string]any{"name": drawerName},
			drawers:  map[string]string{drawerName: ""},
			wantCode: "drawer_name", wantPath: "/name",
		},
		{
			name:     "absolute implementation path",
			params:   map[string]any{"name": drawerName},
			drawers:  map[string]string{drawerName: "/" + implementation},
			wantCode: "drawer_name", wantPath: "/name",
		},
		{
			name:     "traversing implementation path",
			params:   map[string]any{"name": drawerName},
			drawers:  map[string]string{drawerName: "ext/../" + implementation},
			wantCode: "drawer_name", wantPath: "/name",
		},
		{
			name:     "directory instead of implementation",
			params:   map[string]any{"name": drawerName},
			drawers:  map[string]string{drawerName: "ext"},
			wantCode: "drawer_name", wantPath: "/name",
		},
		{
			name:     "name and source conflict",
			params:   map[string]any{"name": drawerName, "src": "pages/roles.json"},
			drawers:  declared,
			wantCode: "drawer_source", wantPath: "",
		},
		{
			name:     "name and dynamic source conflict",
			params:   map[string]any{"name": drawerName, "src": map[string]any{"$state": "/source"}},
			drawers:  declared,
			wantCode: "drawer_source", wantPath: "",
		},
		{
			name:     "unknown name cannot fall back to source",
			params:   map[string]any{"name": "example.work_order.unknown", "src": "pages/roles.json"},
			drawers:  declared,
			wantCode: "drawer_source", wantPath: "",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			filesystem := pageFixture(t, func(document map[string]any) {
				object(document["elements"])["open"] = map[string]any{
					"type":  "Button",
					"props": map[string]any{"label": map[string]any{"$t": "sample.create"}},
					"on":    map[string]any{"press": map[string]any{"action": "openDrawer", "params": test.params}},
				}
			})
			filesystem[implementation] = &fstest.MapFile{Data: []byte("export default function WorkOrderDetails() {}")}
			options := Options{NamedDrawers: test.drawers}
			issues := InspectPages(filesystem, nil, options)
			if test.wantCode == "" {
				if len(issues) != 0 {
					t.Fatalf("valid named drawer failed: %#v", issues)
				}
				CheckPages(t, filesystem, nil, options)
				return
			}
			if len(issues) != 1 || issues[0].Code != test.wantCode || issues[0].File != "pages/roles.json" || issues[0].Path != "/elements/open/on/press/params"+test.wantPath {
				t.Fatalf("want one %s issue at params%s, got %#v", test.wantCode, test.wantPath, issues)
			}
		})
	}
}

func TestDrawerSourcesRetainValidationWithNamedDrawers(t *testing.T) {
	for _, test := range []struct {
		name   string
		params map[string]any
		valid  bool
	}{
		{"relative page", map[string]any{"src": "pages/roles.json"}, false},
		{"module asset URL", map[string]any{"src": "/admin/assets/sample/pages/roles.json"}, true},
		{"missing page", map[string]any{"src": "pages/missing.json"}, false},
		{"unavailable module", map[string]any{"src": "/admin/assets/other/pages/roles.json"}, false},
		{"dynamic source", map[string]any{"src": map[string]any{"$state": "/source"}}, false},
		{"missing target", map[string]any{}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			filesystem := pageFixture(t, func(document map[string]any) {
				object(document["elements"])["open"] = map[string]any{
					"type":  "Button",
					"props": map[string]any{"label": map[string]any{"$t": "sample.create"}},
					"on":    map[string]any{"press": map[string]any{"action": "openDrawer", "params": test.params}},
				}
			})
			options := Options{Module: "sample", NamedDrawers: map[string]string{"example.work_order.show": "ext/work-order-details.js"}}
			issues := InspectPages(filesystem, nil, options)
			if test.valid {
				if len(issues) != 0 {
					t.Fatalf("valid drawer source failed: %#v", issues)
				}
				return
			}
			if len(issues) != 1 || issues[0].Code != "drawer_source" || issues[0].Path != "/elements/open/on/press/params/src" {
				t.Fatalf("invalid drawer source passed or changed diagnostics: %#v", issues)
			}
		})
	}
}

func TestModalWithMultilineField(t *testing.T) {
	for _, tc := range []struct {
		mode, widget    string
		reachable, want bool
	}{
		{"modal", "Textarea", true, true}, {"drawer", "Textarea", true, false}, {"modal", "Textarea", false, false}, {"modal", "Input", true, false},
	} {
		files := pageFixture(t, func(doc map[string]any) {
			object(doc["elements"])["open"] = map[string]any{"on": map[string]any{"press": map[string]any{"action": "openDrawer", "params": map[string]any{"mode": tc.mode, "src": "pages/edit.json"}}}}
		})
		children := []string{"form"}
		if tc.reachable {
			children = append(children, "field")
		}
		page := map[string]any{"root": "form", "elements": map[string]any{"form": map[string]any{"type": "Stack", "slots": map[string]any{"default": children}}, "field": map[string]any{"type": "FormField", "props": map[string]any{"widget": tc.widget}}}}
		data, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		files["pages/edit.json"] = &fstest.MapFile{Data: data}
		found := false
		for _, issue := range InspectPages(files, nil, Options{}) {
			if issue.Code == "drawer_mode" && issue.Path == "/elements/open/on/press/params/mode" {
				found = true
			}
		}
		if found != tc.want {
			t.Errorf("%+v: drawer_mode=%t", tc, found)
		}
	}
}

func TestEditDrawerChecksStateAndBoundFields(t *testing.T) {
	for _, tc := range []struct {
		id                  string
		bound               bool
		wantID, wantBinding bool
	}{
		{"/drawer/id", true, false, false}, {"/$drawer/id", true, true, false}, {"/drawer/id", false, false, true},
	} {
		files := pageFixture(t, func(doc map[string]any) {
			object(doc["elements"])["open"] = map[string]any{"on": map[string]any{"press": map[string]any{"action": "openDrawer", "params": map[string]any{"src": "pages/edit.json"}}}}
		})
		target := pageFixture(t, func(doc map[string]any) {
			object(pageRoot(doc)["props"])["id"] = map[string]any{"$state": tc.id}
			if tc.bound {
				object(object(object(doc["elements"])["name"])["props"])["value"] = map[string]any{"$bindState": "/values/name"}
			}
		})
		files["pages/edit.json"] = target["pages/roles.json"]
		issues := InspectPages(files, nil, Options{})
		if hasIssue(issues, "drawer_id") != tc.wantID || hasIssue(issues, "form_binding") != tc.wantBinding {
			t.Errorf("id=%s bound=%t: %v", tc.id, tc.bound, issues)
		}
	}
}

func TestCatalogChecksSettingsFragments(t *testing.T) {
	if _, ok := catalogCommand(); !ok {
		t.Skip("node/lumi-check unavailable")
	}
	files := fstest.MapFS{
		"pages/ok.json":     &fstest.MapFile{Data: []byte(`{"root":"page","elements":{"page":{"type":"Alert","props":{"message":"ok"}}}}`)},
		"settings/bad.json": &fstest.MapFile{Data: []byte(`{"children":["card"],"elements":{"card":{"type":"NonExistentComponent","props":{}}}}`)},
	}
	issues := catalogIssues(t, files)
	if !hasIssue(issues, "catalog_validation") {
		t.Fatalf("expected catalog_validation issue for settings/bad.json, got %v", issues)
	}
}

func TestListPageDriftRules(t *testing.T) {
	baseList := func(props map[string]any, slots map[string]any) fstest.MapFS {
		doc := map[string]any{
			"root": "list",
			"elements": map[string]any{
				"list": map[string]any{
					"type":  "ListPage",
					"props": props,
					"slots": slots,
				},
			},
		}
		data, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		return fstest.MapFS{
			"pages/items.json":   {Data: data},
			"locales/en-US.json": {Data: []byte(`{"sample.items":"Items","sample.all":"All","sample.search":"Search"}`)},
			"locales/zh-CN.json": {Data: []byte(`{"sample.items":"项目","sample.all":"全部","sample.search":"搜索"}`)},
		}
	}

	t.Run("missing activeRow with rowActions", func(t *testing.T) {
		files := baseList(
			map[string]any{"title": map[string]any{"$t": "sample.items"}, "resource": "items"},
			map[string]any{"rowActions": []any{"edit"}},
		)
		issues := InspectPages(files, nil, Options{})
		if !hasIssue(issues, "list_active_row") {
			t.Fatalf("expected list_active_row, got %#v", issues)
		}
	})

	t.Run("duplicate all view", func(t *testing.T) {
		files := baseList(
			map[string]any{
				"title":    map[string]any{"$t": "sample.items"},
				"resource": "items",
				"views":    []any{map[string]any{"name": "all", "label": map[string]any{"$t": "sample.all"}}},
			},
			nil,
		)
		issues := InspectPages(files, nil, Options{})
		if !hasIssue(issues, "list_duplicate_all") {
			t.Fatalf("expected list_duplicate_all, got %#v", issues)
		}
	})

	t.Run("duplicate search filter field", func(t *testing.T) {
		files := baseList(
			map[string]any{
				"title":        map[string]any{"$t": "sample.items"},
				"resource":     "items",
				"filterFields": []any{map[string]any{"name": "keyword", "widget": "search", "label": map[string]any{"$t": "sample.search"}}},
			},
			nil,
		)
		issues := InspectPages(files, nil, Options{})
		if !hasIssue(issues, "list_duplicate_search") {
			t.Fatalf("expected list_duplicate_search, got %#v", issues)
		}
	})

	t.Run("SettingsForm missing id", func(t *testing.T) {
		doc := map[string]any{
			"root": "form",
			"elements": map[string]any{
				"form": map[string]any{
					"type": "SettingsForm",
					"props": map[string]any{
						"resource": "sample/settings",
						"title":    map[string]any{"$t": "sample.items"},
					},
				},
			},
		}
		data, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		files := fstest.MapFS{
			"pages/settings.json": {Data: data},
			"locales/en-US.json":  {Data: []byte(`{"sample.items":"Sample settings"}`)},
			"locales/zh-CN.json":  {Data: []byte(`{"sample.items":"示例设置"}`)},
		}
		issues := InspectPages(files, nil, Options{})
		if !hasIssue(issues, "settings_form_id") {
			t.Fatalf("expected settings_form_id, got %#v", issues)
		}
		if !hasIssue(issues, "settings_page_wrapper") {
			t.Fatalf("expected settings_page_wrapper, got %#v", issues)
		}
	})

	t.Run("FormPage opening related-resource drawer is allowed", func(t *testing.T) {
		parent, err := json.Marshal(map[string]any{
			"root": "page",
			"elements": map[string]any{
				"page": map[string]any{
					"type": "FormPage",
					"props": map[string]any{
						"resource":   "sample/rules",
						"id":         "default",
						"title":      map[string]any{"$t": "sample.items"},
						"valuesPath": "/values",
					},
					"children": []any{"openBtn"},
				},
				"openBtn": map[string]any{
					"type":  "Button",
					"props": map[string]any{"label": map[string]any{"$t": "sample.items"}},
					"on": map[string]any{
						"press": map[string]any{
							"action": "openDrawer",
							"params": map[string]any{
								"src":  "/admin/assets/sample/pages/tpl-edit.json",
								"mode": "drawer",
								"id":   map[string]any{"$state": "/row/code"},
							},
						},
					},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		drawer, err := json.Marshal(map[string]any{
			"root": "form",
			"elements": map[string]any{
				"form": map[string]any{
					"type": "FormPage",
					"props": map[string]any{
						"resource":   "sample/templates",
						"id":         map[string]any{"$state": "/drawer/id"},
						"title":      map[string]any{"$t": "sample.items"},
						"valuesPath": "/values",
					},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		files := fstest.MapFS{
			"pages/rules.json":    {Data: parent},
			"pages/tpl-edit.json": {Data: drawer},
			"locales/en-US.json":  {Data: []byte(`{"sample.items":"Sample"}`)},
			"locales/zh-CN.json":  {Data: []byte(`{"sample.items":"示例"}`)},
		}
		issues := InspectPages(files, nil, Options{})
		if hasIssue(issues, "drawer_resource") {
			t.Fatalf("did not expect drawer_resource for FormPage cross-resource drawer, got %#v", issues)
		}
	})
}

func TestCatalogChecksSharedElements(t *testing.T) {
	if _, ok := catalogCommand(); !ok {
		t.Skip("node/lumi-check unavailable")
	}
	files := fstest.MapFS{
		"pages/create.json":     {Data: []byte(`{"root":"page","sharedElements":"fields.elements","elements":{"page":{"type":"Stack","props":{},"children":["field"]}}}`)},
		"pages/fields.elements": {Data: []byte(`{"field":{"type":"Alert","props":{"message":"Ready"}}}`)},
	}
	if issues := catalogIssues(t, files); len(issues) != 0 {
		t.Fatalf("valid shared elements: %v", issues)
	}
	files["pages/fields.elements"].Data = []byte(`{"field":{"type":"UnknownSharedComponent","props":{}}}`)
	if issues := catalogIssues(t, files); !hasIssue(issues, "catalog_validation") {
		t.Fatalf("missed invalid shared component: %v", issues)
	}
}
