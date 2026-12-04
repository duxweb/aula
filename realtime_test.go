package aula_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

func TestRealtimeLivePermissionsAndRaceFreePublish(t *testing.T) {
	var permAllowed atomic.Bool
	permAllowed.Store(true)
	var sessionActive atomic.Bool
	sessionActive.Store(true)

	app := aula.New()
	app.Kit().Auth().Auth("default", auth.AuthFunc(func(value any) (*auth.Info, error) {
		if !sessionActive.Load() {
			return nil, auth.ErrNoCredentials{}
		}
		perms := []string{}
		if permAllowed.Load() {
			perms = []string{"orders.view"}
		}
		return &auth.Info{Data: core.Map{"id": "1", "permissions": perms}}, nil
	}))
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(context.Background())

	streamCtx, cancelStream := context.WithCancel(context.Background())
	defer cancelStream()
	req := httptest.NewRequest(http.MethodGet, "/api/admin/realtime", nil).WithContext(streamCtx)
	req.Header.Set("Authorization", "Bearer valid")
	rec := httptest.NewRecorder()
	var mu sync.Mutex
	safeRec := &syncResponseWriter{ResponseWriter: rec, mu: &mu}

	done := make(chan struct{})
	go func() {
		defer close(done)
		app.Kit().RouteRegistry().Handler().ServeHTTP(safeRec, req)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for !app.Kit().Connected("1") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !app.Kit().Connected("1") {
		t.Fatal("realtime client did not connect")
	}

	if err := app.Kit().Publish(context.Background(), aula.RealtimeMessage{
		Channel:    "orders",
		Type:       "updated",
		Permission: "orders.view",
		Payload:    "first",
	}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)

	permAllowed.Store(false)
	if err := app.Kit().Publish(context.Background(), aula.RealtimeMessage{
		Channel:    "orders",
		Type:       "updated",
		Permission: "orders.view",
		Payload:    "second-hidden",
	}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)

	sessionActive.Store(false)
	_ = app.Kit().Publish(context.Background(), aula.RealtimeMessage{
		Channel: "orders",
		Type:    "updated",
		Payload: "after-revoke",
	})

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("revoked session stream did not close")
	}

	mu.Lock()
	body := rec.Body.String()
	mu.Unlock()
	if !strings.Contains(body, `"first"`) {
		t.Fatalf("expected initial authorized message, body = %s", body)
	}
	if strings.Contains(body, "second-hidden") || strings.Contains(body, "after-revoke") {
		t.Fatalf("stale permission or revoked session received disallowed frame: %s", body)
	}
}

type syncResponseWriter struct {
	http.ResponseWriter
	mu *sync.Mutex
}

func (w *syncResponseWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ResponseWriter.Write(p)
}

func (w *syncResponseWriter) WriteHeader(statusCode int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ResponseWriter.WriteHeader(statusCode)
}

func (w *syncResponseWriter) Header() http.Header {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ResponseWriter.Header()
}

func (w *syncResponseWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}
