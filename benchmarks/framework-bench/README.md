# Aula Cross-Framework Benchmarks

This directory is an isolated, reproducible cross-framework benchmark suite comparing **Aula** (Go, built on Runa + Oro) against full-stack and lightweight web frameworks across **Go**, **Rust**, and **PHP**.

All benchmark targets live in independent sub-modules so benchmark dependencies never pollute the root `github.com/duxweb/aula` module.

## Compared Frameworks

| Target | Language / Runtime | Framework & Version | Serving Model |
| --- | --- | --- | --- |
| **Aula** | Go `1.27.4` | `github.com/duxweb/aula` + `runa` + `oro` (local) | Go `net/http` + `mattn/go-sqlite3` (8-conn WAL pool) |
| **Laravel for Go** | Go `1.27.4` | `go.laravel.com` `v0.2.0` | Go `net/http` + `mattn/go-sqlite3` (8-conn WAL pool) |
| **Goravel** | Go `1.27.4` | `github.com/goravel/framework` `v1.17.2` + `goravel/gin` `v1.17.0` | Go `net/http` + `mattn/go-sqlite3` (8-conn WAL pool) |
| **Gin** | Go `1.27.4` | `github.com/gin-gonic/gin` `v1.10.1` (Release) | Go `net/http` + `mattn/go-sqlite3` (8-conn WAL pool) |
| **Laravel for Rust** | Rust `1.100.1` | `laravel-rust` `v0.2.0` (`--release`, `mimalloc`) | Tokio + Axum + `rusqlite`/`r2d2` WAL pool |
| **Loco.rs** | Rust `1.100.1` | `loco-rs` `v1.4.0` (`--release`) | Tokio + Axum + `rusqlite`/`r2d2` WAL pool |
| **Axum** | Rust `1.100.1` | `axum` `v0.8.9` (`--release`) | Tokio + Axum + `rusqlite`/`r2d2` WAL pool |
| **Webman** | PHP `8.4.28` | `workerman/webman-framework` `v2.2.5` + `workerman` `v5.2.4` | Long-running 8-worker event loop + persistent `PDO_SQLITE` WAL |
| **Laravel (PHP)** | PHP `8.4.28` | `laravel/framework` `v13.45.0` (cached config/routes) | `php-fpm` (8 static workers, OPcache) + `nginx` + `PDO_SQLITE` WAL |

> **Note on Laravel Octane (Swoole)**: Local PECL compilation of `swoole 6.3.1` on macOS arm64 PHP 8.4 requires `pkg-config` + OpenSSL/Brotli headers that were not pre-installed in the test environment, so Swoole was omitted rather than estimated. Long-running PHP performance is represented by **Webman** (Workerman 5, 8 workers).

## Standardized Scenarios

Every target serves the exact same HTTP contract against a freshly seeded 1,000-row SQLite WAL database (`PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA busy_timeout=5000;`):

1. **S1 — JSON Health / Routing (`GET /api/ping`)**: Returns `{"ok":true,"framework":"<name>"}`. Run with `oha -z 3s -c 64` (3 rounds).
2. **S2 — Paginated DB Read (`GET /api/items?page=1&pageSize=20&status=active`)**: Runs `COUNT(*)` + filtered `ORDER BY id DESC LIMIT 20 OFFSET 0` on the clean 1,000-row table (always executed **before** S3 writes so every round queries the same dataset). Run with `oha -z 3s -c 32` (3 rounds).
3. **S3 — Validated JSON Write (`POST /api/items`)**: Validates JSON fields (`name`, `price`, `status`), inserts a new row into SQLite WAL, and returns `201 Created`. Run with `oha -z 3s -c 16` (3 rounds).
4. **S4 — Operational Footprint**: Cold start time to first HTTP `200` (`ms`) and total process-tree resident memory (`RSS MB`, summing master + all child workers for multi-process servers) measured after warmup.

## Reference Results (Apple M4 Pro)

- **Hardware**: Apple M4 Pro (14-core CPU, 64 GB RAM), macOS `darwin/arm64`
- **Load Generator**: `oha 1.17.0` (`--no-tui --output-format json`)
- **Aggregation**: Median of 3 timed rounds per scenario after warmup

| Framework | S1 `/ping` RPS | S1 P99 (ms) | S2 `/items` RPS | S2 P99 (ms) | S3 `POST` RPS | S3 P99 (ms) | Cold Start (ms) | RSS (MB) | HTTP Errors |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| **Aula (Go + Oro)** | 95,849.0 | 2.43 | **47,624.4** | 1.78 | 19,261.4 | **3.31** | 663 | 48.8 | 0 |
| **Goravel (Go)** | **136,153.0** | 1.39 | 46,817.0 | **1.66** | **22,064.6** | 3.53 | 635 | 45.8 | 2 |
| **Laravel for Go** | 107,809.0 | 1.95 | 26,515.9 | 2.76 | 21,909.3 | 3.96 | 641 | 42.0 | 0 |
| **Gin (Go)** | 95,245.4 | 7.83 | 22,527.7 | 6.14 | 20,067.5 | 4.07 | 124 | 59.5 | 0 |
| **Axum (Rust)** | 105,608.7 | 7.54 | 42,089.0 | 5.49 | 7,371.0 | 39.27 | 134 | **10.5** | 0 |
| **Loco.rs (Rust)** | 103,540.7 | 4.10 | 42,420.0 | 4.90 | 6,610.0 | 39.27 | **85** | 18.8 | 0 |
| **Laravel for Rust** | 81,602.1 | 9.06 | 28,092.4 | 11.70 | 5,455.3 | 44.35 | 150 | 34.3 | 0 |
| **Webman (PHP 8.4)** | 90,311.9 | 8.80 | 23,465.0 | 35.67 | 11,894.7 | 20.53 | 203 | 147.5 | 0 |
| **Laravel PHP (FPM)** | 5,964.8 | 18.59 | 3,401.9 | 18.49 | 2,087.1 | 32.93 | 512 | 317.0 | 0 |

### Aula Internal Go Micro-Benchmarks (`go test -bench=. -benchmem .`)

| Benchmark | Median `ns/op` | `B/op` | `allocs/op` |
| --- | ---: | ---: | ---: |
| `BenchmarkLocaleHTTP/64/200` | 3,078 ns/op | 5,795 B/op | 34 allocs/op |
| `BenchmarkLocaleHTTP/64/304` | 2,606 ns/op | 3,069 B/op | 32 allocs/op |
| `BenchmarkLocaleHTTP/4096/304` | 2,548 ns/op | 3,068 B/op | 32 allocs/op |
| `BenchmarkMenuTrail/1024/page.512` | 99.6 ns/op | 312 B/op | 4 allocs/op |
| `BenchmarkAdminReadCycle` | 241,651 ns/op | 260,258 B/op | 3,614 allocs/op |

### Key Takeaways & Caveats

- **Real DB-Backed Read Throughput (S2)**: Aula + Oro leads the suite at **47,624 RPS** with **1.78 ms P99** and **0 errors** — **1.80× faster than Laravel for Go**, **1.70× faster than Laravel for Rust**, **2.03× faster than Webman**, and **14.0× faster than Laravel PHP-FPM**.
- **Concurrent SQLite WAL Writes (S3)**: Aula sustains **19,261 RPS** with the **lowest P99 write latency (`3.31 ms`)** and **0 errors**. (Note: SQLite serializes concurrent writers; Rust targets using `r2d2` + `rusqlite` synchronous blocking calls show higher write-lock wait latency under 16 concurrent writers than Go's goroutine-scheduled `database/sql` pool.)
- **Memory Footprint**: Single-binary Aula uses **48.8 MB** total RSS — **3.0× smaller than 8-worker Webman (147.5 MB)** and **6.5× smaller than Laravel PHP-FPM + Nginx (317.0 MB)**.
- **Transparency**: Benchmarks on loopback against SQLite WAL measure framework overhead + local DB driver scheduling rather than remote network DB latency. Always reproduce on your target hardware and database before capacity planning.

## Reproduce Locally

```bash
cd benchmarks/framework-bench
./run.sh                 # run all built targets
./run.sh aula laravel-go # run a subset of targets
```
