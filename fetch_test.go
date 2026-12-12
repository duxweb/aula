package aula

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duxweb/runa/core"
)

func TestFetchBytesBoundedRetries(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		if r.URL.Path == "/missing" {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("ok"))
	}))
	defer srv.Close()
	opts := FetchOptions{MaxBytes: 2, Client: srv.Client(), Attempts: 3, Backoff: time.Millisecond}
	data, ct, err := FetchBytes(t.Context(), srv.URL, opts)
	if err != nil || string(data) != "ok" || ct != "text/plain" || calls.Load() != 2 {
		t.Fatalf("GET %q %q %v", data, ct, err)
	}
	opts.MaxBytes = 1
	if _, _, err := FetchBytes(t.Context(), srv.URL, opts); !errors.Is(err, core.ErrTooLarge) || calls.Load() != 3 {
		t.Fatalf("oversize %v", err)
	}
	if _, _, err := FetchBytes(t.Context(), srv.URL+"/missing", opts); err == nil || calls.Load() != 4 {
		t.Fatalf("missing %v", err)
	}
}
