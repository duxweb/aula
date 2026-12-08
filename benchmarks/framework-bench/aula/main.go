package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/duxweb/aula"
	oro "github.com/duxweb/oro"
	orosqlite "github.com/duxweb/oro/driver/sqlite"
	"github.com/duxweb/runa/route"
	_ "github.com/mattn/go-sqlite3"
)

type BenchItem struct {
	ID        uint64 `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Price     int64  `json:"price"`
	CreatedAt string `json:"created_at"`
}

func (BenchItem) Define(s *oro.SchemaBuilder) {
	s.Table("items")
	s.Field("ID").UnsignedBigInt().Primary()
	s.Field("Code").String().Unique()
	s.Field("Name").String()
	s.Field("Status").String()
	s.Field("Price").BigInt()
	s.Field("CreatedAt").String()
}

type pingResp struct {
	OK        bool   `json:"ok"`
	Framework string `json:"framework"`
}

type createItemReq struct {
	Name   string `json:"name"`
	Price  int64  `json:"price"`
	Status string `json:"status"`
}

var writeSeq atomic.Uint64

type benchModule struct {
	db *oro.DB
}

func (benchModule) Name() string { return "bench" }

func (m benchModule) Register(_ context.Context, kit *aula.Kit) error {
	api := kit.RouteRegistry().Group("/api")

	api.Get("/ping", func(c *route.Context) error {
		return c.JSON(pingResp{OK: true, Framework: "aula"})
	})

	api.Get("/items", func(c *route.Context) error {
		r := c.Request()
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		if page < 1 {
			page = 1
		}
		pageSize, _ := strconv.Atoi(q.Get("pageSize"))
		if pageSize < 1 || pageSize > 100 {
			pageSize = 20
		}
		status := strings.TrimSpace(q.Get("status"))

		query := m.db.Use[BenchItem]()
		if status != "" {
			query = query.Where("Status", status)
		}
		total, err := query.Count(r.Context())
		if err != nil {
			return err
		}
		listQuery := m.db.Use[BenchItem]()
		if status != "" {
			listQuery = listQuery.Where("Status", status)
		}
		items, err := listQuery.OrderByDesc("ID").Limit(pageSize).Offset((page - 1) * pageSize).Get(r.Context())
		if err != nil {
			return err
		}

		return c.JSON(map[string]any{
			"data":     items,
			"total":    total,
			"page":     page,
			"pageSize": pageSize,
		})
	})

	api.Post("/items", func(c *route.Context) error {
		r := c.Request()
		var req createItemReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return c.Status(http.StatusBadRequest).JSON(map[string]string{"error": "invalid json"})
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" || len(req.Name) > 100 || req.Price < 0 || (req.Status != "active" && req.Status != "archived") {
			return c.Status(http.StatusUnprocessableEntity).JSON(map[string]string{"error": "validation failed"})
		}
		item := &BenchItem{
			Code:      fmt.Sprintf("AULA-%d-%d", time.Now().UnixNano(), writeSeq.Add(1)),
			Name:      req.Name,
			Status:    req.Status,
			Price:     req.Price,
			CreatedAt: time.Now().UTC().Format(time.RFC3339),
		}
		created, err := m.db.Use[BenchItem]().Create(r.Context(), item)
		if err != nil {
			return err
		}
		return c.Status(http.StatusCreated).JSON(created)
	})

	return nil
}

func main() {
	port := os.Getenv("BENCH_PORT")
	if port == "" {
		port = "18080"
	}
	dbPath := os.Getenv("BENCH_DB")
	if dbPath == "" {
		log.Fatal("BENCH_DB is required")
	}

	sqlDB, err := sql.Open("sqlite3", dbPath+"?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000")
	if err != nil {
		log.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(8)
	sqlDB.SetMaxIdleConns(8)

	db, err := oro.Open(oro.Config{
		SkipDefaultTransaction: true,
		Connections: map[string]oro.ConnectionConfig{
			"default": {Driver: orosqlite.Wrap(sqlDB)},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close(context.Background())

	if err := db.Register(BenchItem{}); err != nil {
		log.Fatal(err)
	}

	app := aula.New().AutoSync(false).AccessLog(false).RequestID(false).Module(benchModule{db: db})
	if err := app.Freeze(context.Background()); err != nil {
		log.Fatal(err)
	}

	srv := &http.Server{
		Addr:    "127.0.0.1:" + port,
		Handler: app.Kit().RouteRegistry().Handler(),
	}
	log.Fatal(srv.ListenAndServe())
}
