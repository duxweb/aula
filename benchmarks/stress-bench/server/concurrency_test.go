package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/duxweb/aula"
	runalog "github.com/duxweb/runa/log"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/runtime"
)

const (
	listPath      = "/api/admin/items?page=1&pageSize=20&status=active"
	dashboardPath = "/api/admin/dashboard"
	seedRows      = 2000
)

func stressRoutes(t testing.TB) (*route.Registry, *sql.DB) {
	t.Helper()
	t.Setenv("AULA_DEV", "false")
	ctx := t.Context()
	db, pool, err := openDB(ctx, "sqlite", filepath.Join(t.TempDir(), "stress.db"), 8)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	if err := seedItems(ctx, db, seedRows); err != nil {
		t.Fatal(err)
	}
	app := aula.New().AutoSync(false).Module(newStressModule(db, pool, "sqlite"))
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
	runtime.MustInvoke[*runalog.Registry](app.Runa()).Set(runalog.HTTP, runalog.Discard())
	return app.Kit().RouteRegistry(), pool
}

func TestConcurrentAdminBurst(t *testing.T) {
	routes, pool := stressRoutes(t)
	handler := routes.Handler()
	const workers = 1024
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	start := make(chan struct{})
	var ready, done sync.WaitGroup
	ready.Add(workers)
	for i := range workers {
		done.Go(func() {
			var req *http.Request
			var want int
			name := fmt.Sprintf("writer-%d", i)
			switch i % 10 {
			case 0:
				req = httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/admin/items", strings.NewReader(fmt.Sprintf(`{"name":%q,"price":100,"status":"active"}`, name)))
				req.Header.Set("Content-Type", "application/json")
				want = http.StatusCreated
			case 1, 2:
				req = httptest.NewRequestWithContext(ctx, http.MethodGet, dashboardPath, nil)
				want = http.StatusOK
			default:
				req = httptest.NewRequestWithContext(ctx, http.MethodGet, listPath, nil)
				want = http.StatusOK
			}
			req.Header.Set("Authorization", "Bearer "+stressToken)
			rec := httptest.NewRecorder()
			ready.Done()
			<-start
			handler.ServeHTTP(rec, req)
			if rec.Code != want {
				t.Errorf("worker %d: status %d, want %d", i, rec.Code, want)
				return
			}
			switch i % 10 {
			case 0:
				var item StressItem
				if json.Unmarshal(rec.Body.Bytes(), &item) != nil || item.Name != name || item.ID == 0 {
					t.Errorf("worker %d: unexpected write response", i)
				}
			case 1, 2:
				var summary dashboardSummary
				if json.Unmarshal(rec.Body.Bytes(), &summary) != nil || summary.Driver != "sqlite" || summary.TotalItems < seedRows || summary.ArchivedItems != seedRows/2 || summary.ActiveItems+summary.ArchivedItems != summary.TotalItems {
					t.Errorf("worker %d: invalid dashboard", i)
				}
			default:
				var page struct{ Data []StressItem }
				if json.Unmarshal(rec.Body.Bytes(), &page) != nil || len(page.Data) != 20 {
					t.Errorf("worker %d: invalid page", i)
					return
				}
				for _, item := range page.Data {
					if item.Status != "active" {
						t.Errorf("worker %d: unexpected status %q", i, item.Status)
						return
					}
				}
			}
		})
	}
	ready.Wait()
	close(start)
	done.Wait()
	const writes = (workers + 9) / 10
	var rows, names int
	if err := pool.QueryRowContext(ctx, "SELECT COUNT(*), COUNT(DISTINCT name) FROM stress_items WHERE name LIKE 'writer-%'").Scan(&rows, &names); err != nil {
		t.Fatal(err)
	}
	if rows != writes || names != writes {
		t.Fatalf("got %d rows and %d unique names, want %d of each", rows, names, writes)
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, dashboardPath, nil)
	req.Header.Set("Authorization", "Bearer "+stressToken)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var final dashboardSummary
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &final) != nil || final.TotalItems != seedRows+writes || final.ActiveItems != seedRows/2+writes {
		t.Fatalf("stale dashboard after writes: status=%d body=%s", rec.Code, rec.Body)
	}
	stats := pool.Stats()
	if stats.InUse != 0 || stats.OpenConnections > stats.MaxOpenConnections {
		t.Fatalf("pool did not drain: %+v", stats)
	}
	t.Logf("%d workers, %d committed writes, %d DB waits, %d connections in use", workers, rows, stats.WaitCount, stats.InUse)
}

// TestColdConnectionBurst exercises the Runa listener with one new socket per request.
func TestColdConnectionBurst(t *testing.T) {
	if os.Getenv("AULA_TEST_TCP_BURST") != "1" {
		t.Skip("set AULA_TEST_TCP_BURST=1 to exercise the host TCP backlog")
	}
	routes, _ := stressRoutes(t)
	server := routes.Server(route.ServerConfig{Addr: "127.0.0.1:0"})
	if err := server.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := server.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})

	const workers = 1024
	transport := &http.Transport{DisableKeepAlives: true}
	url := "http://" + server.Addr() + listPath
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	template, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	template.Header.Set("Authorization", "Bearer "+stressToken)

	var ready, done sync.WaitGroup
	start := make(chan struct{})
	ready.Add(workers)
	failures := make([]error, workers)
	for i := range workers {
		done.Go(func() {
			req := template.Clone(ctx)
			ready.Done()
			<-start
			resp, err := transport.RoundTrip(req)
			if err != nil {
				failures[i] = err
				return
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				failures[i] = err
				return
			}
			var page struct {
				Data  []StressItem
				Total int
			}
			if resp.StatusCode != http.StatusOK || json.Unmarshal(body, &page) != nil || len(page.Data) != 20 || page.Total != seedRows/2 {
				failures[i] = fmt.Errorf("status %d, rows %d, total %d", resp.StatusCode, len(page.Data), page.Total)
			}
		})
	}
	ready.Wait()
	close(start)
	done.Wait()
	var failed int
	for _, err := range failures {
		if err != nil {
			if failed < 3 {
				t.Log(err)
			}
			failed++
		}
	}
	if failed > 0 {
		t.Fatalf("%d of %d cold requests failed", failed, workers)
	}
	t.Logf("%d cold requests passed", workers)
}

// BenchmarkAdminParallel excludes socket creation and database setup.
func BenchmarkAdminParallel(b *testing.B) {
	routes, _ := stressRoutes(b)
	handler := routes.Handler()
	for _, tc := range []struct{ name, path string }{{"Dashboard", dashboardPath}, {"Items", listPath}} {
		b.Run(tc.name, func(b *testing.B) {
			template := httptest.NewRequest(http.MethodGet, tc.path, nil)
			template.Header.Set("Authorization", "Bearer "+stressToken)
			warm := httptest.NewRecorder()
			handler.ServeHTTP(warm, template.Clone(b.Context()))
			if warm.Code != http.StatusOK {
				b.Fatalf("warmup returned %d", warm.Code)
			}
			b.ReportAllocs()
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					rec := httptest.NewRecorder()
					handler.ServeHTTP(rec, template.Clone(b.Context()))
					if rec.Code != http.StatusOK {
						b.Errorf("status %d", rec.Code)
						return
					}
				}
			})
			b.StopTimer()
			b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "req/s")
		})
	}
}

func TestDatabasePoolLimit(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "limited.db")
	for _, limit := range []int{0, -1} {
		if _, _, err := openDB(ctx, "sqlite", path, limit); err == nil {
			t.Fatalf("connection limit %d was accepted", limit)
		}
	}
	if _, _, err := openDB(ctx, "unknown", path, 1); err == nil {
		t.Fatal("unexpected fallback to SQLite")
	}
	db, pool, err := openDB(ctx, "sqlite", path, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	if got := pool.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("unexpected connection limit %d", got)
	}
}

func TestDatabaseQueueOrderAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newDBQueue(1)
		if !q.slots.TryAcquire(1) {
			t.Fatal("could not occupy the test slot")
		}
		canceled, cancel := context.WithCancel(context.Background())
		defer cancel()
		var order []int
		errQuery := errors.New("query failed")
		for i := range 4 {
			ctx := context.Background()
			if i == 1 {
				ctx = canceled
			}
			go func() {
				_, err := withDBSlot(ctx, q, func(context.Context) (int, error) {
					order = append(order, i)
					if i == 2 {
						return 0, errQuery
					}
					return i, nil
				})
				want := []error{nil, context.Canceled, errQuery, nil}
				if !errors.Is(err, want[i]) {
					t.Errorf("request %d returned %v", i, err)
				}
			}()
			synctest.Wait()
		}
		cancel()
		synctest.Wait()
		if q.waiting.Load() != 3 || q.waitCount.Load() != 4 {
			t.Fatal("canceled waiter did not leave the queue")
		}
		q.slots.Release(1)
		synctest.Wait()
		if !slices.Equal(order, []int{0, 2, 3}) || q.waiting.Load() != 0 || !q.slots.TryAcquire(1) {
			t.Fatalf("queue reordered or leaked requests: %v", order)
		}
		q.slots.Release(1)
	})
}
