#!/usr/bin/env bash
set -euo pipefail

DB_PATH="${1:-/tmp/framework-bench.db}"
rm -f "${DB_PATH}" "${DB_PATH}-wal" "${DB_PATH}-shm"

sqlite3 "${DB_PATH}" <<'SQL'
PRAGMA journal_mode=WAL;
PRAGMA synchronous=NORMAL;
PRAGMA busy_timeout=5000;

CREATE TABLE items (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  code TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  status TEXT NOT NULL,
  price INTEGER NOT NULL,
  created_at TEXT NOT NULL
);

CREATE INDEX idx_items_status_id ON items(status, id DESC);

WITH RECURSIVE cnt(x) AS (
  SELECT 1
  UNION ALL
  SELECT x + 1 FROM cnt WHERE x < 1000
)
INSERT INTO items (code, name, status, price, created_at)
SELECT
  printf('ITEM-%04d', x),
  printf('Benchmark Item %04d', x),
  CASE WHEN x % 2 = 0 THEN 'active' ELSE 'archived' END,
  100 + (x % 1000),
  '2026-12-01T00:00:00Z'
FROM cnt;
SQL
