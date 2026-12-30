package aula

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/route"
)

func TestAdminAPIResponseRecorderBoundsWrites(t *testing.T) {
	for _, firstWrite := range []int{adminAPIMaxBodyBytes - 1, adminAPIMaxBodyBytes * 4} {
		rec := &adminAPIResponseRecorder{ResponseRecorder: httptest.NewRecorder()}
		chunk := bytes.Repeat([]byte{'a'}, firstWrite)
		if n, err := rec.Write(chunk); err != nil || n != len(chunk) {
			t.Fatalf("initial Write = %d, %v", n, err)
		}
		if rec.Body.Len() != min(len(chunk), adminAPIMaxBodyBytes) || rec.Body.Cap() > adminAPIMaxBodyBytes || rec.truncated != (len(chunk) > adminAPIMaxBodyBytes) {
			t.Fatalf("initial Write kept %d bytes with capacity %d, truncated=%t", rec.Body.Len(), rec.Body.Cap(), rec.truncated)
		}
		if n, err := io.WriteString(rec, "b"); n != 1 || err != nil {
			t.Fatalf("WriteString at boundary = %d, %v", n, err)
		}
		if firstWrite < adminAPIMaxBodyBytes && rec.truncated {
			t.Fatal("exactly 64 KiB was reported as truncated")
		}
		more := strings.Repeat("c", 3*adminAPIMaxBodyBytes)
		if n, err := io.WriteString(rec, more); n != len(more) || err != nil {
			t.Fatalf("overflow WriteString = %d, %v", n, err)
		}
		if rec.Body.Len() != adminAPIMaxBodyBytes || rec.Body.Cap() > adminAPIMaxBodyBytes || !rec.truncated || strings.Contains(rec.Body.String(), "c") {
			t.Fatalf("overflow kept %d bytes with capacity %d, truncated=%t", rec.Body.Len(), rec.Body.Cap(), rec.truncated)
		}
	}
}

func TestDispatchAdminAPITruncatesStreamedResponse(t *testing.T) {
	app := New()
	chunk := strings.Repeat("a", adminAPIMaxBodyBytes/2)
	app.Kit().Admin().Get("/large", func(c *route.Context) error {
		w := c.Response()
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusAccepted)
		for range 4 {
			if _, err := io.WriteString(w, chunk); err != nil {
				return err
			}
			if err := http.NewResponseController(w).Flush(); err != nil {
				return err
			}
		}
		return nil
	}).Name("test.large")
	if err := app.Freeze(t.Context()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)
	ctx := auth.WithInfo(t.Context(), &auth.Info{Data: map[string]any{"permissions": []string{"test.large"}}})
	out, err := app.Kit().dispatchAdminAPI(ctx, http.MethodGet, "/api/admin/large", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != http.StatusAccepted || !out.OK || out.ContentType != "text/plain" || !out.Truncated || out.Body != chunk+chunk {
		t.Fatalf("status=%d OK=%t content type=%q truncated=%t body type=%T", out.Status, out.OK, out.ContentType, out.Truncated, out.Body)
	}
}

func TestDispatchAdminAPIPreservesEscapedPathSegments(t *testing.T) {
	app := New()
	type response struct {
		ID      string `json:"id"`
		Escaped string `json:"escaped"`
		Query   string `json:"query"`
	}
	app.Kit().Admin().Put("/escaped/{id}", func(c *route.Context) error {
		return c.JSON(response{
			ID: c.Param[string]("id"), Escaped: c.Request().URL.EscapedPath(), Query: c.Request().URL.Query().Get("q"),
		})
	}).Name("test.escaped").Meta(AdminAPIRequireApproval, true)
	if err := app.Freeze(t.Context()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)
	ctx := auth.WithInfo(t.Context(), &auth.Info{Data: map[string]any{"permissions": []string{"test.escaped"}}})
	for _, tt := range []struct{ input, escaped, id string }{
		{"/api/admin/escaped/report%20Q%3F%23%25?q=old", "/api/admin/escaped/report%20Q%3F%23%25", "report Q?#%"},
		{"/api/%61dmin/escaped/with%2Fslash", "/api/%61dmin/escaped/with%2Fslash", "with/slash"},
		{"/api/admin/escaped/%252F", "/api/admin/escaped/%252F", "%2F"},
		{"/api/admin/escaped/汉 字", "/api/admin/escaped/%E6%B1%89%20%E5%AD%97", "汉 字"},
	} {
		t.Run(tt.id, func(t *testing.T) {
			args, err := json.Marshal(AdminAPIWriteInput{Method: http.MethodPut, Path: tt.input})
			if err != nil {
				t.Fatal(err)
			}
			if !app.Kit().ToolRequiresApproval("admin.api.write", args) {
				t.Fatal("approval did not match the same escaped route as dispatch")
			}
			out, err := app.Kit().dispatchAdminAPI(ctx, http.MethodPut, tt.input, map[string]string{"q": "x+y"}, nil)
			if err != nil || !out.OK {
				t.Fatalf("dispatch = %+v, %v", out, err)
			}
			body, ok := out.Body.(json.RawMessage)
			var got response
			if !ok || json.Unmarshal(body, &got) != nil || got != (response{ID: tt.id, Escaped: tt.escaped, Query: "x+y"}) {
				t.Fatalf("response body = %s (%+v), want id %q and escaped path %q", body, got, tt.id, tt.escaped)
			}
		})
	}
	for _, path := range []string{"/api%2Fadmin/escaped/id", "/api/admin/%65vents", "/api/admin/escaped/%2e%2e/id"} {
		if _, _, err := normalizeAdminAPIPath(path, nil); err == nil {
			t.Errorf("unsafe path %s was accepted", path)
		}
	}
}
