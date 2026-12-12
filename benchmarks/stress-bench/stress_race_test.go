package stressbench

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duxweb/aula"
	oro "github.com/duxweb/oro"
	orosqlite "github.com/duxweb/oro/driver/sqlite"
	"github.com/duxweb/runa/route"
	_ "github.com/mattn/go-sqlite3"
)

type raceItem struct {
	ID     uint64 `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Price  int64  `json:"price"`
}

func (raceItem) Define(s *oro.SchemaBuilder) {
	s.Table("race_items")
	s.Field("ID").UnsignedBigInt().Primary()
	s.Field("Code").String().Unique()
	s.Field("Name").String()
	s.Field("Status").String()
	s.Field("Price").BigInt()
}

type raceModule struct {
	db    *oro.DB
	cache *aula.Cache[string, int64]
	loads atomic.Int64
	seq   atomic.Uint64
}

func (*raceModule) Name() string { return "race" }

func (m *raceModule) Register(_ context.Context, kit *aula.Kit) error {
	api := kit.RouteRegistry().Group("/api/race")
	api.Get("/cached", func(c *route.Context) error {
		v, err := m.cache.GetOrLoad(c.Request().Context(), "count", func(ctx context.Context) (int64, error) {
			m.loads.Add(1)
			time.Sleep(15 * time.Millisecond)
			return m.db.Use[raceItem]().Count(ctx)
		})
		if err != nil {
			return err
		}
		return c.JSON(map[string]any{"count": v})
	})
	api.Get("/items", func(c *route.Context) error {
		items, err := m.db.Use[raceItem]().OrderByDesc("ID").Limit(10).Get(c.Request().Context())
		if err != nil {
			return err
		}
		return c.JSON(items)
	})
	api.Post("/items", func(c *route.Context) error {
		var body struct {
			Name  string `json:"name"`
			Price int64  `json:"price"`
		}
		if err := json.NewDecoder(c.Request().Body).Decode(&body); err != nil {
			return c.Status(http.StatusBadRequest).JSON(map[string]string{"error": "bad json"})
		}
		created, err := m.db.Use[raceItem]().Create(c.Request().Context(), &raceItem{
			Code:   fmt.Sprintf("RC-%d-%d", time.Now().UnixNano(), m.seq.Add(1)),
			Name:   body.Name,
			Status: "active",
			Price:  body.Price,
		})
		if err != nil {
			return err
		}
		m.cache.Delete("count")
		return c.Status(http.StatusCreated).JSON(created)
	})
	return nil
}

func TestAulaConcurrencyAndSingleflightRace(t *testing.T) {
	ctx := context.Background()
	dbPath := t.TempDir() + "/race.db"
	sqlDB, err := sql.Open("sqlite3", dbPath+"?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(4)
	defer sqlDB.Close()

	db, err := oro.Open(oro.Config{
		SkipDefaultTransaction: true,
		Connections: map[string]oro.ConnectionConfig{
			"default": {Driver: orosqlite.Wrap(sqlDB)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	if err := db.Register(raceItem{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	mod := &raceModule{
		db:    db,
		cache: aula.NewCache[string, int64](32, 0),
	}
	app := aula.New().AutoSync(false).Module(mod)
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(ctx)
	handler := app.Kit().RouteRegistry().Handler()

	// Use a non-expiring key so slow race builds do not introduce a second load.
	var herdWG sync.WaitGroup
	var herdErrs atomic.Int64
	for i := 0; i < 100; i++ {
		herdWG.Add(1)
		go func() {
			defer herdWG.Done()
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/race/cached", nil)
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				herdErrs.Add(1)
			}
		}()
	}
	herdWG.Wait()
	if herdErrs.Load() != 0 {
		t.Fatalf("expected 0 errors in thundering herd, got %d", herdErrs.Load())
	}
	if loads := mod.loads.Load(); loads != 1 {
		t.Fatalf("expected singleflight to coalesce 100 concurrent loads into 1, got %d", loads)
	}

	// Mix reads and writes with explicit cache invalidation.
	const workers, iterations = 32, 15
	var rwWG sync.WaitGroup
	var rwErrs atomic.Int64
	for w := range workers {
		rwWG.Add(1)
		go func(id int) {
			defer rwWG.Done()
			for i := range iterations {
				rec := httptest.NewRecorder()
				switch (id + i) % 3 {
				case 0:
					payload := bytes.NewReader([]byte(`{"name":"race-item","price":100}`))
					req := httptest.NewRequest(http.MethodPost, "/api/race/items", payload)
					handler.ServeHTTP(rec, req)
					if rec.Code != http.StatusCreated {
						rwErrs.Add(1)
					}
				case 1:
					req := httptest.NewRequest(http.MethodGet, "/api/race/items", nil)
					handler.ServeHTTP(rec, req)
					if rec.Code != http.StatusOK {
						rwErrs.Add(1)
					}
				default:
					req := httptest.NewRequest(http.MethodGet, "/api/race/cached", nil)
					handler.ServeHTTP(rec, req)
					if rec.Code != http.StatusOK {
						rwErrs.Add(1)
					}
				}
			}
		}(w)
	}
	rwWG.Wait()
	if rwErrs.Load() != 0 {
		t.Fatalf("expected 0 errors in concurrent R/W race stress, got %d", rwErrs.Load())
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/race/cached", nil))
	var result struct{ Count int64 }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.Count != workers*iterations/3 {
		t.Fatalf("unexpected count after writes: status=%d body=%s", rec.Code, rec.Body)
	}
}
