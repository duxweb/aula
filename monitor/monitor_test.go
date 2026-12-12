package monitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/cache"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/lock"
	runalog "github.com/duxweb/runa/log"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/runtime"
	"github.com/duxweb/runa/storage"
)

func TestMonitoring(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		root := t.TempDir()
		db, err := aula.OpenDatabase(t.Context(), root, setup.DatabaseConfig{Driver: "sqlite", DSN: "test.db"})
		if err != nil {
			t.Fatal(err)
		}
		app := runa.New(runa.BasePath(root))
		app.Install(runalog.Provider(runalog.Register(runalog.DefaultName, runalog.Discard())), auth.Provider(), event.Provider(), cache.Provider(), lock.Provider(), storage.Provider(), route.Provider(), aula.Provider(aula.WithDatabase(db)))
		token := " "
		if enabled {
			token = "test-only"
		}
		Install(app, token)
		if err := app.Freeze(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer app.Shutdown(context.Background())
		handler := runtime.MustInvoke[*route.Registry](app).Handler()
		check := func(path, credential string, want int) string {
			t.Helper()
			req := httptest.NewRequest(http.MethodGet, "/_ops/"+path, nil)
			if credential != "" {
				req.Header.Set("Authorization", "Bearer "+credential)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != want {
				t.Fatalf("%s: got %d, want %d: %s", path, w.Code, want, w.Body)
			}
			return w.Body.String()
		}
		if enabled {
			check("health", "", 200)
			check("ready", "", 200)
			check("metrics", "", 401)
			check("metrics", "invalid", 401)
			if body := check("metrics", token, 200); !strings.Contains(body, "runa_runtime_goroutines") {
				t.Fatal("missing runtime metrics")
			}
		} else {
			check("health", "", 404)
		}
		if err := db.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		if enabled {
			if body := check("ready", "", 503); strings.Contains(body, "test.db") {
				t.Fatal("readiness leaked database details")
			}
			check("health", "", 200)
		}
	}
}
