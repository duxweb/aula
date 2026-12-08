package main

import (
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	contractsconfig "github.com/goravel/framework/contracts/config"
	contractshttp "github.com/goravel/framework/contracts/http"
	goravelgin "github.com/goravel/gin"
	_ "github.com/mattn/go-sqlite3"
)

type benchConfig struct {
	contractsconfig.Config
}

func (benchConfig) GetBool(path string, defaultValue ...bool) bool {
	if path == "app.debug" {
		return false
	}
	if len(defaultValue) > 0 {
		return defaultValue[0]
	}
	return false
}
func (benchConfig) GetInt(path string, defaultValue ...int) int {
	if len(defaultValue) > 0 {
		return defaultValue[0]
	}
	return 0
}
func (benchConfig) GetString(path string, defaultValue ...string) string {
	if path == "http.default" {
		return "gin"
	}
	if len(defaultValue) > 0 {
		return defaultValue[0]
	}
	return ""
}
func (benchConfig) Get(path string, defaultValue ...any) any {
	if len(defaultValue) > 0 {
		return defaultValue[0]
	}
	return nil
}
func (benchConfig) GetStringSlice(path string, defaultValue ...[]string) []string {
	if len(defaultValue) > 0 {
		return defaultValue[0]
	}
	return nil
}

type itemRow struct {
	ID        int64  `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Price     int64  `json:"price"`
	CreatedAt string `json:"created_at"`
}

type createReq struct {
	Name   string `json:"name"`
	Price  int64  `json:"price"`
	Status string `json:"status"`
}

var writeSeq atomic.Uint64

func main() {
	port := os.Getenv("BENCH_PORT")
	if port == "" {
		port = "18080"
	}
	dbPath := os.Getenv("BENCH_DB")
	if dbPath == "" {
		log.Fatal("BENCH_DB is required")
	}

	db, err := sql.Open("sqlite3", dbPath+"?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000")
	if err != nil {
		log.Fatal(err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(8)
	defer db.Close()

	cfg := benchConfig{}
	goravelgin.ConfigFacade = cfg
	route, err := goravelgin.NewRoute(cfg, map[string]any{"driver": "gin"})
	if err != nil {
		log.Fatal(err)
	}

	route.Get("/api/ping", func(ctx contractshttp.Context) contractshttp.Response {
		return ctx.Response().Json(http.StatusOK, contractshttp.Json{"ok": true, "framework": "goravel"})
	})

	route.Get("/api/items", func(ctx contractshttp.Context) contractshttp.Response {
		page, _ := strconv.Atoi(ctx.Request().Query("page", "1"))
		if page < 1 {
			page = 1
		}
		pageSize, _ := strconv.Atoi(ctx.Request().Query("pageSize", "20"))
		if pageSize < 1 || pageSize > 100 {
			pageSize = 20
		}
		status := strings.TrimSpace(ctx.Request().Query("status", ""))

		var total int64
		var rows *sql.Rows
		var err error
		if status != "" {
			if err = db.QueryRowContext(ctx.Context(), "SELECT COUNT(*) FROM items WHERE status = ?", status).Scan(&total); err != nil {
				return ctx.Response().Status(http.StatusInternalServerError).String("db error")
			}
			rows, err = db.QueryContext(ctx.Context(),
				"SELECT id, code, name, status, price, created_at FROM items WHERE status = ? ORDER BY id DESC LIMIT ? OFFSET ?",
				status, pageSize, (page-1)*pageSize)
		} else {
			if err = db.QueryRowContext(ctx.Context(), "SELECT COUNT(*) FROM items").Scan(&total); err != nil {
				return ctx.Response().Status(http.StatusInternalServerError).String("db error")
			}
			rows, err = db.QueryContext(ctx.Context(),
				"SELECT id, code, name, status, price, created_at FROM items ORDER BY id DESC LIMIT ? OFFSET ?",
				pageSize, (page-1)*pageSize)
		}
		if err != nil {
			return ctx.Response().Status(http.StatusInternalServerError).String("db error")
		}
		defer rows.Close()

		items := make([]itemRow, 0, pageSize)
		for rows.Next() {
			var it itemRow
			if err := rows.Scan(&it.ID, &it.Code, &it.Name, &it.Status, &it.Price, &it.CreatedAt); err != nil {
				return ctx.Response().Status(http.StatusInternalServerError).String("db error")
			}
			items = append(items, it)
		}
		return ctx.Response().Json(http.StatusOK, contractshttp.Json{
			"data":     items,
			"total":    total,
			"page":     page,
			"pageSize": pageSize,
		})
	})

	route.Post("/api/items", func(ctx contractshttp.Context) contractshttp.Response {
		var req createReq
		if err := ctx.Request().Bind(&req); err != nil {
			return ctx.Response().Json(http.StatusBadRequest, contractshttp.Json{"error": "invalid json"})
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" || len(req.Name) > 100 || req.Price < 0 || (req.Status != "active" && req.Status != "archived") {
			return ctx.Response().Json(http.StatusUnprocessableEntity, contractshttp.Json{"error": "validation failed"})
		}
		code := fmt.Sprintf("GRV-%d-%d", time.Now().UnixNano(), writeSeq.Add(1))
		createdAt := time.Now().UTC().Format(time.RFC3339)
		res, err := db.ExecContext(ctx.Context(),
			"INSERT INTO items (code, name, status, price, created_at) VALUES (?, ?, ?, ?, ?)",
			code, req.Name, req.Status, req.Price, createdAt)
		if err != nil {
			return ctx.Response().Status(http.StatusInternalServerError).String("db error")
		}
		id, _ := res.LastInsertId()
		return ctx.Response().Json(http.StatusCreated, itemRow{
			ID:        id,
			Code:      code,
			Name:      req.Name,
			Status:    req.Status,
			Price:     req.Price,
			CreatedAt: createdAt,
		})
	})

	srv := &http.Server{
		Addr:    "127.0.0.1:" + port,
		Handler: route,
	}
	log.Fatal(srv.ListenAndServe())
}
