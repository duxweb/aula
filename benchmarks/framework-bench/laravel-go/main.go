package main

import (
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

	_ "github.com/mattn/go-sqlite3"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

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

	app, err := laravel.New(laravel.Options{
		Routes: laravel.Routes{
			API: func(route *routing.Router, cfg *config.Config) {
				route.Get("/ping", func(r *web.Request) *web.Response {
					return web.JSON(map[string]any{"ok": true, "framework": "laravel-go"})
				})

				route.Get("/items", func(r *web.Request) *web.Response {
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

					var total int64
					var rows *sql.Rows
					var err error
					if status != "" {
						if err = db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM items WHERE status = ?", status).Scan(&total); err != nil {
							return web.Abort(http.StatusInternalServerError)
						}
						rows, err = db.QueryContext(r.Context(),
							"SELECT id, code, name, status, price, created_at FROM items WHERE status = ? ORDER BY id DESC LIMIT ? OFFSET ?",
							status, pageSize, (page-1)*pageSize)
					} else {
						if err = db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM items").Scan(&total); err != nil {
							return web.Abort(http.StatusInternalServerError)
						}
						rows, err = db.QueryContext(r.Context(),
							"SELECT id, code, name, status, price, created_at FROM items ORDER BY id DESC LIMIT ? OFFSET ?",
							pageSize, (page-1)*pageSize)
					}
					if err != nil {
						return web.Abort(http.StatusInternalServerError)
					}
					defer rows.Close()

					items := make([]itemRow, 0, pageSize)
					for rows.Next() {
						var it itemRow
						if err := rows.Scan(&it.ID, &it.Code, &it.Name, &it.Status, &it.Price, &it.CreatedAt); err != nil {
							return web.Abort(http.StatusInternalServerError)
						}
						items = append(items, it)
					}
					return web.JSON(map[string]any{
						"data":     items,
						"total":    total,
						"page":     page,
						"pageSize": pageSize,
					})
				})

				route.Post("/items", func(r *web.Request) *web.Response {
					var req createReq
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						resp := web.JSON(map[string]string{"error": "invalid json"})
						resp.Status = http.StatusBadRequest
						return resp
					}
					req.Name = strings.TrimSpace(req.Name)
					if req.Name == "" || len(req.Name) > 100 || req.Price < 0 || (req.Status != "active" && req.Status != "archived") {
						resp := web.JSON(map[string]string{"error": "validation failed"})
						resp.Status = http.StatusUnprocessableEntity
						return resp
					}
					code := fmt.Sprintf("LGO-%d-%d", time.Now().UnixNano(), writeSeq.Add(1))
					createdAt := time.Now().UTC().Format(time.RFC3339)
					res, err := db.ExecContext(r.Context(),
						"INSERT INTO items (code, name, status, price, created_at) VALUES (?, ?, ?, ?, ?)",
						code, req.Name, req.Status, req.Price, createdAt)
					if err != nil {
						return web.Abort(http.StatusInternalServerError)
					}
					id, _ := res.LastInsertId()
					resp := web.JSON(itemRow{
						ID:        id,
						Code:      code,
						Name:      req.Name,
						Status:    req.Status,
						Price:     req.Price,
						CreatedAt: createdAt,
					})
					resp.Status = http.StatusCreated
					return resp
				})
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}

	srv := &http.Server{
		Addr:    "127.0.0.1:" + port,
		Handler: app,
	}
	log.Fatal(srv.ListenAndServe())
}
