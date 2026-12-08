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

	"github.com/gin-gonic/gin"
	_ "github.com/mattn/go-sqlite3"
)

type itemRow struct {
	ID        int64  `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Price     int64  `json:"price"`
	CreatedAt string `json:"created_at"`
}

type pingResp struct {
	OK        bool   `json:"ok"`
	Framework string `json:"framework"`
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

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())

	r.GET("/api/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, pingResp{OK: true, Framework: "gin"})
	})

	r.GET("/api/items", func(c *gin.Context) {
		page, _ := strconv.Atoi(c.Query("page"))
		if page < 1 {
			page = 1
		}
		pageSize, _ := strconv.Atoi(c.Query("pageSize"))
		if pageSize < 1 || pageSize > 100 {
			pageSize = 20
		}
		status := strings.TrimSpace(c.Query("status"))

		var total int64
		var rows *sql.Rows
		var err error
		if status != "" {
			if err = db.QueryRowContext(c.Request.Context(), "SELECT COUNT(*) FROM items WHERE status = ?", status).Scan(&total); err != nil {
				c.Status(http.StatusInternalServerError)
				return
			}
			rows, err = db.QueryContext(c.Request.Context(),
				"SELECT id, code, name, status, price, created_at FROM items WHERE status = ? ORDER BY id DESC LIMIT ? OFFSET ?",
				status, pageSize, (page-1)*pageSize)
		} else {
			if err = db.QueryRowContext(c.Request.Context(), "SELECT COUNT(*) FROM items").Scan(&total); err != nil {
				c.Status(http.StatusInternalServerError)
				return
			}
			rows, err = db.QueryContext(c.Request.Context(),
				"SELECT id, code, name, status, price, created_at FROM items ORDER BY id DESC LIMIT ? OFFSET ?",
				pageSize, (page-1)*pageSize)
		}
		if err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		items := make([]itemRow, 0, pageSize)
		for rows.Next() {
			var it itemRow
			if err := rows.Scan(&it.ID, &it.Code, &it.Name, &it.Status, &it.Price, &it.CreatedAt); err != nil {
				c.Status(http.StatusInternalServerError)
				return
			}
			items = append(items, it)
		}
		c.JSON(http.StatusOK, gin.H{
			"data":     items,
			"total":    total,
			"page":     page,
			"pageSize": pageSize,
		})
	})

	r.POST("/api/items", func(c *gin.Context) {
		var req createReq
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" || len(req.Name) > 100 || req.Price < 0 || (req.Status != "active" && req.Status != "archived") {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "validation failed"})
			return
		}
		code := fmt.Sprintf("GIN-%d-%d", time.Now().UnixNano(), writeSeq.Add(1))
		createdAt := time.Now().UTC().Format(time.RFC3339)
		res, err := db.ExecContext(c.Request.Context(),
			"INSERT INTO items (code, name, status, price, created_at) VALUES (?, ?, ?, ?, ?)",
			code, req.Name, req.Status, req.Price, createdAt)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		id, _ := res.LastInsertId()
		c.JSON(http.StatusCreated, itemRow{
			ID:        id,
			Code:      code,
			Name:      req.Name,
			Status:    req.Status,
			Price:     req.Price,
			CreatedAt: createdAt,
		})
	})

	log.Fatal(r.Run("127.0.0.1:" + port))
}
