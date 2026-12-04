package aulatest

import (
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
		{"relative page", map[string]any{"src": "pages/roles.json"}, true},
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
