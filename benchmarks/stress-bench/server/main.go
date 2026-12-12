package main

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/duxweb/aula"
	oro "github.com/duxweb/oro"
	oromysql "github.com/duxweb/oro/driver/mysql"
	orosqlite "github.com/duxweb/oro/driver/sqlite"
	"github.com/duxweb/runa/route"
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/mattn/go-sqlite3"
)

const dashboardKey = "dashboard:summary"
const stressToken = "aula-stress-bearer-token-v1"

type StressItem struct {
	ID        uint64 `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Price     int64  `json:"price"`
	CreatedAt string `json:"created_at"`
}

func (StressItem) Define(s *oro.SchemaBuilder) {
	s.Table("stress_items")
	s.Field("ID").UnsignedBigInt().Primary()
	s.Field("Code").String().Unique()
	s.Field("Name").String()
	s.Field("Status").String().Index()
	s.Field("Price").BigInt()
	s.Field("CreatedAt").String()
}

type dashboardSummary struct {
	TotalItems    int64  `json:"total_items"`
	ActiveItems   int64  `json:"active_items"`
	ArchivedItems int64  `json:"archived_items"`
	Driver        string `json:"driver"`
	CachedAt      string `json:"cached_at"`
}

type createItemReq struct {
	Name   string `json:"name"`
	Price  int64  `json:"price"`
	Status string `json:"status"`
}

type stressModule struct {
	db      *oro.DB
	sqlDB   *sql.DB
	queries *dbQueue
	driver  string
	cache   *aula.Cache[string, dashboardSummary]
	seq     atomic.Uint64
	perms   map[string]bool
}

func (*stressModule) Name() string { return "stress" }

func (m *stressModule) authorize(c *route.Context, perm string) bool {
	hdr := c.Request().Header.Get("Authorization")
	if !strings.HasPrefix(hdr, "Bearer ") {
		_ = c.Status(http.StatusUnauthorized).JSON(map[string]string{"error": "unauthorized"})
		return false
	}
	token := strings.TrimPrefix(hdr, "Bearer ")
	if subtle.ConstantTimeCompare([]byte(token), []byte(stressToken)) != 1 {
		_ = c.Status(http.StatusUnauthorized).JSON(map[string]string{"error": "invalid token"})
		return false
	}
	if !m.perms[perm] {
		_ = c.Status(http.StatusForbidden).JSON(map[string]string{"error": "forbidden"})
		return false
	}
	return true
}

func (m *stressModule) Register(_ context.Context, kit *aula.Kit) error {
	root := kit.RouteRegistry()

	root.Get("/healthz", func(c *route.Context) error {
		return c.JSON(map[string]any{"ok": true, "driver": m.driver})
	})

	root.Get("/debug/metrics", func(c *route.Context) error {
		if c.Query[string]("gc") == "1" {
			runtime.GC()
		}
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		dbStats := m.sqlDB.Stats()
		return c.JSON(map[string]any{
			"goroutines":          runtime.NumGoroutine(),
			"heap_alloc_mb":       float64(ms.HeapAlloc) / (1024 * 1024),
			"heap_inuse_mb":       float64(ms.HeapInuse) / (1024 * 1024),
			"sys_mb":              float64(ms.Sys) / (1024 * 1024),
			"num_gc":              ms.NumGC,
			"gc_pause_ms":         float64(ms.PauseTotalNs) / 1e6,
			"db_open":             dbStats.OpenConnections,
			"db_in_use":           dbStats.InUse,
			"db_idle":             dbStats.Idle,
			"db_wait_count":       dbStats.WaitCount,
			"db_wait_ms":          float64(dbStats.WaitDuration.Microseconds()) / 1000.0,
			"db_queue_waiting":    m.queries.waiting.Load(),
			"db_queue_wait_count": m.queries.waitCount.Load(),
			"db_queue_wait_ms":    float64(m.queries.waitNanos.Load()) / 1e6,
		})
	})

	admin := root.Group("/api/admin")

	admin.Get("/dashboard", func(c *route.Context) error {
		if !m.authorize(c, "stress.dashboard.view") {
			return nil
		}
		summary, err := m.cache.GetOrLoad(c.Request().Context(), dashboardKey, func(ctx context.Context) (dashboardSummary, error) {
			// Read both counts from one snapshot while inserts are running.
			query := m.db.Table("stress_items").Select(
				oro.Raw("COUNT(*) AS total_items"),
				oro.Raw("COUNT(CASE WHEN status = 'active' THEN 1 END) AS active_items"),
			).MapTo[dashboardSummary]()
			summary, err := withDBSlot(ctx, m.queries, query.First)
			if err != nil {
				return dashboardSummary{}, err
			}
			summary.ArchivedItems = summary.TotalItems - summary.ActiveItems
			summary.Driver = m.driver
			summary.CachedAt = time.Now().UTC().Format(time.RFC3339)
			return *summary, nil
		})
		if err != nil {
			return c.Status(http.StatusInternalServerError).JSON(map[string]string{"error": err.Error()})
		}
		return c.JSON(summary)
	})

	admin.Get("/items", func(c *route.Context) error {
		if !m.authorize(c, "stress.items.list") {
			return nil
		}
		r := c.Request()
		page := c.Query[int]("page", 1)
		if page < 1 {
			page = 1
		}
		pageSize := c.Query[int]("pageSize", 20)
		if pageSize < 1 || pageSize > 100 {
			pageSize = 20
		}
		status := strings.TrimSpace(c.Query[string]("status"))

		query := m.db.Use[StressItem]()
		if status != "" {
			query = query.Where("Status", status)
		}
		result, err := withDBSlot(r.Context(), m.queries, func(ctx context.Context) (*oro.Page[*StressItem], error) {
			return query.OrderByDesc("ID").Paginate(pageSize).Page(ctx, page)
		})
		if err != nil {
			return c.Status(http.StatusInternalServerError).JSON(map[string]string{"error": err.Error()})
		}
		return c.JSON(map[string]any{
			"data":     result.Items,
			"total":    result.Total,
			"page":     page,
			"pageSize": pageSize,
		})
	})

	admin.Post("/items", func(c *route.Context) error {
		if !m.authorize(c, "stress.items.create") {
			return nil
		}
		r := c.Request()
		var req createItemReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return c.Status(http.StatusBadRequest).JSON(map[string]string{"error": "invalid json"})
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" || len(req.Name) > 100 || req.Price < 0 || (req.Status != "active" && req.Status != "archived") {
			return c.Status(http.StatusUnprocessableEntity).JSON(map[string]string{"error": "validation failed"})
		}
		item := &StressItem{
			Code:      fmt.Sprintf("STR-%d-%d", time.Now().UnixNano(), m.seq.Add(1)),
			Name:      req.Name,
			Status:    req.Status,
			Price:     req.Price,
			CreatedAt: time.Now().UTC().Format(time.RFC3339),
		}
		created, err := withDBSlot(r.Context(), m.queries, func(ctx context.Context) (*StressItem, error) {
			return m.db.Use[StressItem]().Create(ctx, item)
		})
		if err != nil {
			return c.Status(http.StatusInternalServerError).JSON(map[string]string{"error": err.Error()})
		}
		m.cache.Delete(dashboardKey)
		return c.Status(http.StatusCreated).JSON(created)
	})

	admin.Put("/items/{id}", func(c *route.Context) error {
		if !m.authorize(c, "stress.items.update") {
			return nil
		}
		id, err := strconv.ParseUint(c.Param[string]("id"), 10, 64)
		if err != nil || id == 0 {
			return c.Status(http.StatusBadRequest).JSON(map[string]string{"error": "invalid id"})
		}
		var req createItemReq
		if err := json.NewDecoder(c.Request().Body).Decode(&req); err != nil {
			return c.Status(http.StatusBadRequest).JSON(map[string]string{"error": "invalid json"})
		}
		if req.Price < 0 {
			return c.Status(http.StatusUnprocessableEntity).JSON(map[string]string{"error": "invalid price"})
		}
		affected, err := withDBSlot(c.Request().Context(), m.queries, func(ctx context.Context) (int64, error) {
			return m.db.Use[StressItem]().Where("ID", id).Update(ctx, oro.Map{"Price": req.Price})
		})
		if err != nil {
			return c.Status(http.StatusInternalServerError).JSON(map[string]string{"error": err.Error()})
		}
		return c.JSON(map[string]any{"updated": affected})
	})

	return nil
}

func openDB(ctx context.Context, driverName, dsn string, maxOpen int) (*oro.DB, *sql.DB, error) {
	if maxOpen <= 0 {
		return nil, nil, fmt.Errorf("BENCH_MAX_OPEN_CONNS must be a positive integer")
	}
	var (
		sqlDB  *sql.DB
		driver oro.Driver
		err    error
	)
	switch driverName {
	case "mysql":
		sqlDB, err = sql.Open("mysql", dsn)
		if err != nil {
			return nil, nil, err
		}
		sqlDB.SetConnMaxLifetime(5 * time.Minute)
		driver = oromysql.Wrap(sqlDB)
	case "sqlite":
		sqlDB, err = sql.Open("sqlite3", dsn+"?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000")
		if err != nil {
			return nil, nil, err
		}
		driver = orosqlite.Wrap(sqlDB)
	default:
		return nil, nil, fmt.Errorf("unsupported BENCH_DRIVER %q", driverName)
	}
	sqlDB.SetMaxOpenConns(maxOpen)
	sqlDB.SetMaxIdleConns(maxOpen)
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, nil, err
	}
	db, err := oro.Open(oro.Config{
		SkipDefaultTransaction: true,
		Connections: map[string]oro.ConnectionConfig{
			"default": {Driver: driver},
		},
	})
	if err != nil {
		_ = sqlDB.Close()
		return nil, nil, err
	}
	if err := db.Register(StressItem{}); err != nil {
		_ = db.Close(ctx)
		return nil, nil, err
	}
	if err := db.Sync(ctx); err != nil {
		_ = db.Close(ctx)
		return nil, nil, err
	}
	return db, sqlDB, nil
}

func seedItems(ctx context.Context, db *oro.DB, count int) error {
	existing, err := db.Use[StressItem]().Count(ctx)
	if err != nil {
		return err
	}
	if existing >= int64(count) {
		return nil
	}
	const batchSize = 200
	now := time.Now().UTC().Format(time.RFC3339)
	for offset := int(existing); offset < count; offset += batchSize {
		end := min(offset+batchSize, count)
		batch := make([]*StressItem, 0, end-offset)
		for i := offset + 1; i <= end; i++ {
			status := "archived"
			if i%2 == 0 {
				status = "active"
			}
			batch = append(batch, &StressItem{
				Code:      fmt.Sprintf("SEED-%05d", i),
				Name:      fmt.Sprintf("Stress Item %05d", i),
				Status:    status,
				Price:     int64(100 + (i % 1000)),
				CreatedAt: now,
			})
		}
		if _, err := db.Use[StressItem]().CreateMany(ctx, batch); err != nil {
			return err
		}
	}
	return nil
}

func newStressModule(db *oro.DB, sqlDB *sql.DB, driver string) *stressModule {
	return &stressModule{
		db:      db,
		sqlDB:   sqlDB,
		queries: newDBQueue(sqlDB.Stats().MaxOpenConnections),
		driver:  driver,
		cache:   aula.NewCache[string, dashboardSummary](64, 5*time.Second),
		perms: map[string]bool{
			"stress.dashboard.view": true,
			"stress.items.list":     true,
			"stress.items.create":   true,
			"stress.items.update":   true,
		},
	}
}

func main() {
	port := envOr("BENCH_PORT", "18380")
	driver := envOr("BENCH_DRIVER", "sqlite")
	dsn := os.Getenv("BENCH_DSN")
	if dsn == "" {
		log.Fatal("BENCH_DSN must specify a disposable database")
	}
	seedCount, err := strconv.Atoi(envOr("BENCH_SEED", "2000"))
	if err != nil || seedCount < 0 {
		log.Fatal("BENCH_SEED must be a non-negative integer")
	}
	defaultOpen := "8"
	if driver == "mysql" {
		defaultOpen = "64"
	}
	maxOpen, err := strconv.Atoi(envOr("BENCH_MAX_OPEN_CONNS", defaultOpen))
	if err != nil {
		log.Fatal("BENCH_MAX_OPEN_CONNS must be a positive integer")
	}

	ctx := context.Background()
	db, sqlDB, err := openDB(ctx, driver, dsn, maxOpen)
	if err != nil {
		log.Fatalf("open db (%s): %v", driver, err)
	}
	defer db.Close(ctx)

	if err := seedItems(ctx, db, seedCount); err != nil {
		log.Fatalf("seed items: %v", err)
	}

	mod := newStressModule(db, sqlDB, driver)
	app := aula.New().AutoSync(false).Module(mod)
	if err := app.Freeze(ctx); err != nil {
		log.Fatalf("freeze aula: %v", err)
	}

	srv := &http.Server{
		Addr:              "127.0.0.1:" + port,
		Handler:           app.Kit().RouteRegistry().Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
