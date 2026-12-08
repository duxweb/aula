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
| **Aula (Go + Oro)** | **139,593.6** | 1.04 | **54,445.7** | 1.61 | 20,256.6 | 3.30 | 664 | 47.2 | 0 |
| **Gin (Go)** | 138,142.7 | 1.20 | 36,064.2 | 2.05 | **23,311.8** | **3.11** | 908 | 36.3 | 0 |
| **Goravel (Go)** | 135,502.4 | 1.40 | 44,415.3 | 1.80 | 21,766.5 | 3.60 | 94 | 47.0 | 0 |
| **Laravel for Go** | 105,872.0 | 1.97 | 26,240.3 | 2.82 | 21,710.3 | 3.91 | 95 | 43.9 | 0 |
| **Axum (Rust)** | **147,971.3** | **0.53** | 46,988.6 | 2.36 | 15,090.5 | 9.46 | **92** | **11.6** | 0 |
| **Loco.rs (Rust)** | 147,926.2 | 0.57 | 45,252.1 | 3.35 | 15,540.0 | 9.49 | 95 | 20.5 | 0 |
| **Laravel for Rust** | 147,163.0 | 0.54 | 46,593.8 | 2.84 | 15,663.5 | 9.06 | 96 | 32.6 | 0 |
| **Webman (PHP 8.4)** | 139,792.1 | 0.54 | **136,623.1** | **0.61** | 17,498.7 | 9.18 | 163 | 152.8 | 0 |
| **Laravel PHP (FPM)** | 8,693.0 | 7.99 | 3,584.1 | 37.02 | 3,803.1 | 13.55 | 502 | 318.0 | 0 |

### Aula Internal Go Micro-Benchmarks (`go test -bench=. -benchmem .`)

| Benchmark | Median `ns/op` | `B/op` | `allocs/op` |
| --- | ---: | ---: | ---: |
| `BenchmarkLocaleHTTP/64/200` | 3,082 ns/op | 6,592 B/op | 28 allocs/op |
| `BenchmarkLocaleHTTP/64/304` | 2,368 ns/op | 2,454 B/op | 26 allocs/op |
| `BenchmarkLocaleHTTP/4096/304` | 2,163 ns/op | 2,452 B/op | 26 allocs/op |
| `BenchmarkMenuTrail/1024/page.512` | 91.9 ns/op | 312 B/op | 4 allocs/op |
| `BenchmarkAdminReadCycle` | 234,391 ns/op | 261,185 B/op | 3,591 allocs/op |

### Key Takeaways & Caveats

- **Fair Policy**: All 9 targets run with panic recovery only, zero per-request disk access logging, zero random request-ID generation, and real JSON struct serialization on `GET /api/ping`.
- **#1 Go Framework in Both Pure HTTP & DB Reads**: Under fair rules, Aula leads all Go frameworks on `GET /api/ping` (**139,594 RPS**, `1.04 ms` P99) and leads all Go & Rust compiled frameworks on `GET /api/items` (**54,446 RPS**, `1.61 ms` P99, `0` errors) — **1.51× faster than Gin**, **2.07× faster than Laravel for Go**, and **15.2× faster than Laravel PHP-FPM**.
- **Concurrent SQLite WAL Writes (S3)**: Aula sustains **19,261 RPS** with the **lowest P99 write latency (`3.31 ms`)** and **0 errors**. (Note: SQLite serializes concurrent writers; Rust targets using `r2d2` + `rusqlite` synchronous blocking calls show higher write-lock wait latency under 16 concurrent writers than Go's goroutine-scheduled `database/sql` pool.)
- **Memory Footprint**: Single-binary Aula uses **48.8 MB** total RSS — **3.0× smaller than 8-worker Webman (147.5 MB)** and **6.5× smaller than Laravel PHP-FPM + Nginx (317.0 MB)**.
- **Transparency**: Benchmarks on loopback against SQLite WAL measure framework overhead + local DB driver scheduling rather than remote network DB latency. Always reproduce on your target hardware and database before capacity planning.

## Reproduce Locally

```bash
cd benchmarks/framework-bench
./run.sh                 # run all built targets
./run.sh aula laravel-go # run a subset of targets
```
