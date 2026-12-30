package aula_test

import (
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/duxweb/aula"
)

func TestFrontendServesCustomBuildAtConfiguredURL(t *testing.T) {
	files := fstest.MapFS{
		"lumi-admin.js":   {Data: []byte(`import("./chunks/chart.js")`)},
		"lumi-admin.css":  {Data: []byte("body { color: blue }")},
		"chunks/chart.js": {Data: []byte("export const chart = true")},
	}
	for _, item := range []struct {
		name   string
		url    string
		prefix string
	}{
		{name: "default path", prefix: "/admin/lumi"},
		{name: "custom admin path", url: "/admin/project-ui/", prefix: "/admin/project-ui"},
		{name: "path outside admin", url: "/project-ui/v1/", prefix: "/project-ui/v1"},
	} {
		t.Run(item.name, func(t *testing.T) {
			app := aula.New().Frontend(aula.FrontendConfig{Base: files, BaseURL: item.url})
			if err := app.Freeze(context.Background()); err != nil {
				t.Fatal(err)
			}
			cleanupTestApp(t, app)
			handler, err := app.Kit().RouteRegistry().Build()
			if err != nil {
				t.Fatal(err)
			}
			for _, page := range []string{"/admin/", "/admin/users/42"} {
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, page, nil))
				if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `src="`+item.prefix+`/lumi-admin.js"`) || !strings.Contains(response.Body.String(), `href="`+item.prefix+`/lumi-admin.css"`) || !strings.Contains(response.Body.String(), `data-config="/admin/config.json"`) {
					t.Fatalf("page %s: status=%d body=%s", page, response.Code, response.Body.String())
				}
			}
			for name, file := range files {
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, item.prefix+"/"+name, nil))
				if response.Code != http.StatusOK || response.Body.String() != string(file.Data) || response.Header().Get("Cache-Control") != "no-cache" {
					t.Fatalf("asset %s: status=%d body=%s", name, response.Code, response.Body.String())
				}
			}
			for _, name := range []string{"LICENSE.txt", "chunks/missing.js", "chunks/missing", "chunks/"} {
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, item.prefix+"/"+name, nil))
				if response.Code != http.StatusNotFound {
					t.Fatalf("missing asset %s returned %d: %s", name, response.Code, response.Body.String())
				}
			}
			if item.url != "" {
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/admin/lumi/lumi-admin.js", nil))
				if response.Code != http.StatusNotFound {
					t.Fatalf("old asset path returned %d", response.Code)
				}
			}
		})
	}
}

func TestFrontendLoadsExternalBuildWithoutMountingLocalAssets(t *testing.T) {
	app := aula.New().Frontend(aula.FrontendConfig{BaseURL: "https://cdn.example.com/project-ui/v1/"})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)
	handler := app.Kit().RouteRegistry().Handler()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/admin/reports", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `src="https://cdn.example.com/project-ui/v1/lumi-admin.js"`) || !strings.Contains(response.Body.String(), `href="https://cdn.example.com/project-ui/v1/lumi-admin.css"`) {
		t.Fatalf("external build page: status=%d body=%s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/admin/lumi/lumi-admin.js", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("local asset path returned %d", response.Code)
	}
}

func TestFrontendRejectsInvalidBuildBeforeBoot(t *testing.T) {
	for _, item := range []struct {
		name   string
		config aula.FrontendConfig
		want   string
	}{
		{name: "missing script", config: aula.FrontendConfig{Base: fstest.MapFS{}}, want: "lumi-admin.js"},
		{name: "missing stylesheet", config: aula.FrontendConfig{Base: fstest.MapFS{"lumi-admin.js": {Data: []byte("export {}")}}}, want: "lumi-admin.css"},
		{name: "directory entry", config: aula.FrontendConfig{Base: fstest.MapFS{"lumi-admin.js": {Mode: fs.ModeDir | 0o755}}}, want: "must be a regular file"},
		{name: "external and local", config: aula.FrontendConfig{Base: fstest.MapFS{}, BaseURL: "https://cdn.example.com/ui"}, want: "cannot be used together"},
	} {
		t.Run(item.name, func(t *testing.T) {
			app := aula.New().Frontend(item.config)
			if err := app.Freeze(context.Background()); err == nil || !strings.Contains(err.Error(), item.want) {
				t.Fatalf("boot error = %v, want %q", err, item.want)
			}
		})
	}
	for _, baseURL := range []string{"dist/base", "//cdn.example.com/ui", "file:///tmp/base", "javascript:alert(1)", "https:/missing-host", "/", "/admin", "/admin/assets", "/admin/i18n/custom", "/api/admin/custom", "/admin/config.json", "/project-ui/../other", "/ui/{file...}", "/ui%2Fassets", "/ui?build=1", "/ui#fragment"} {
		t.Run(baseURL, func(t *testing.T) {
			app := aula.New().Frontend(aula.FrontendConfig{BaseURL: baseURL})
			if err := app.Freeze(context.Background()); err == nil {
				t.Fatalf("invalid BaseURL %q was accepted", baseURL)
			}
		})
	}
}
