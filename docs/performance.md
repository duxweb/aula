# Aula Performance, Benchmarks & Concurrency Stress Guide

This guide consolidates all reproducible performance measurements for **Aula** on **Apple M4 Pro (14-core CPU, 64 GB RAM, macOS arm64, Go 1.27.4)**:

1. [Cross-Framework HTTP Comparison (9 Frameworks across Go, Rust, PHP)](#1-cross-framework-http-comparison-9-frameworks)
2. [MySQL 8.4 Concurrency Stress Ladder, Mixed R/W & 60s Soak Stability](#2-mysql-84-concurrency-stress--soak-stability)
3. [Aula Core Go Micro-Benchmarks (`-benchmem`)](#3-aula-core-go-micro-benchmarks--benchmem)

---

## 1. Cross-Framework HTTP Comparison (9 Frameworks)

Measured with `oha 1.17.0` against an identical 1,000-row SQLite WAL database (`PRAGMA journal_mode=WAL; synchronous=NORMAL; busy_timeout=5000`), 3-round medians per scenario. Full harness & one-command runner live in [`benchmarks/framework-bench/README.md`](../benchmarks/framework-bench/README.md).

| Framework | Runtime | `GET /api/ping` RPS | `GET /api/items` RPS (P99) | `POST /api/items` RPS (P99) | Total RSS (MB) | HTTP Errors |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| **Aula (Go + Oro)** | Go 1.27.4 | 95,849 | **47,624** (1.78 ms) | 19,261 (**3.31 ms**) | 48.8 | 0 |
| **Goravel** | Go 1.27.4 | **136,153** | 46,817 (**1.66 ms**) | **22,065** (3.53 ms) | 45.8 | 2 |
| **Laravel for Go** | Go 1.27.4 | 107,809 | 26,516 (2.76 ms) | 21,909 (3.96 ms) | 42.0 | 0 |
| **Gin** | Go 1.27.4 | 95,245 | 22,528 (6.14 ms) | 20,068 (4.07 ms) | 59.5 | 0 |
| **Axum** | Rust 1.100 | 105,609 | 42,089 (5.49 ms) | 7,371 (39.27 ms) | **10.5** | 0 |
| **Loco.rs** | Rust 1.100 | 103,541 | 42,420 (4.90 ms) | 6,610 (39.27 ms) | 18.8 | 0 |
| **Laravel for Rust** | Rust 1.100 | 81,602 | 28,092 (11.70 ms) | 5,455 (44.35 ms) | 34.3 | 0 |
| **Webman** | PHP 8.4 (8w) | 90,312 | 23,465 (35.67 ms) | 11,895 (20.53 ms) | 147.5 | 0 |
| **Laravel PHP** | PHP 8.4 FPM+Nginx | 5,965 | 3,402 (18.49 ms) | 2,087 (32.93 ms) | 317.0 | 0 |

---

## 2. MySQL 8.4 Concurrency Stress & Soak Stability

Measured with Bearer auth, RBAC checks, `aula.Cache` singleflight, and a 64-connection **MySQL 8.4.13** pool (`benchmarks/stress-bench`). Full 4-phase report & runner live in [`benchmarks/stress-bench/README.md`](../benchmarks/stress-bench/README.md).

### Concurrency Ladder (`c = 16 → 1024`)

| Concurrency | Cached Dashboard RPS (P99) | Cached Errors | MySQL 8.4 Paginated Read RPS (P99) | MySQL Errors | Goroutines | HeapInuse (MB) |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 16 | 85,440 (0.52 ms) | 0 | 21,700 (1.18 ms) | 0 | 23 | 10.4 |
| 64 | 96,149 (2.36 ms) | 0 | 24,150 (15.26 ms) | 0 | 26 | 14.0 |
| 128 | 122,186 (2.97 ms) | 0 | 23,872 (21.36 ms) | 0 | 34 | 15.3 |
| 256 | 136,134 (4.70 ms) | 0 | 23,639 (31.23 ms) | 0 | 66 | 20.3 |
| 512 | **138,394** (10.35 ms) | 0 | 25,395 (61.49 ms) | 0 | 69 | 32.2 |
| 1024 | 135,218 (18.12 ms) | 0 | 25,901 (124.32 ms) | 922* | 68 | 52.3 |

> *At `c = 1024`, ~0.7% loopback socket errors occur under macOS default socket queuing while the 64-connection MySQL pool remains capped at `63/64`. Up through `c = 512`, error rate is strictly **0.00%**.

### Mixed 70/20/10 R/W & 60s Soak Verification

- **Mixed Workload (`c = 128`, 15s)**: **5,273.0 RPS** (79,105 requests, **0 errors**).
- **Mixed Workload (`c = 256`, 15s)**: **4,419.5 RPS** (66,295 requests, **0 errors**).
- **60s Soak (`c = 128`)**: **227,877 requests**, **0 errors**; after 5s cooldown + GC, Goroutines returned to `70`, `HeapInuse` to `15.35 MB`, `RSS` remained flat at `159.25 MB`, and `DB InUse` returned to `0`.
- **Race Stress (`go test -race -count=1 ./...`)**: 100-goroutine `aula.Cache` singleflight thundering herd coalesced into 1 DB load; 32-worker concurrent R/W passed with 0 data races.

---

## 3. Aula Core Go Micro-Benchmarks (`-benchmem`)

Command:

```bash
go test -bench=. -benchmem -run '^$' -benchtime=500ms -count=3 .
```

| Benchmark | Median Latency (`ns/op`) | Memory (`B/op`) | Allocations (`allocs/op`) | What It Measures |
| --- | ---: | ---: | ---: | --- |
| `BenchmarkMenuTrail/1024/page.512` | **99.6 ns/op** | 312 B/op | 4 allocs/op | Deep breadcrumb resolution across 1,024 menu nodes |
| `BenchmarkLocaleHTTP/4096/304` | **2,548 ns/op** | 3,068 B/op | 32 allocs/op | Conditional `304 Not Modified` locale bundle response (4,096 keys) |
| `BenchmarkLocaleHTTP/64/304` | **2,606 ns/op** | 3,069 B/op | 32 allocs/op | Conditional `304 Not Modified` locale bundle response (64 keys) |
| `BenchmarkLocaleHTTP/64/200` | **3,078 ns/op** | 5,795 B/op | 34 allocs/op | Full `200 OK` JSON locale payload (64 keys) |
| `BenchmarkLocaleHTTP/4096/200` | **17,807 ns/op** | 150,740 B/op | 34 allocs/op | Full `200 OK` JSON locale payload (4,096 keys) |
| `BenchmarkAdminReadCycle` | **241,651 ns/op** | 260,258 B/op | 3,614 allocs/op | End-to-end admin bootstrap (`manifest` + `menus` + `locale` + page spec) |

## Reproducing Locally

```bash
# Cross-framework HTTP benchmark (9 frameworks)
cd benchmarks/framework-bench && ./run.sh

# MySQL 8.4 concurrency stress, soak & -race suite
cd benchmarks/stress-bench && BENCH_DRIVER=mysql ./run.sh

# Aula Go micro-benchmarks (-benchmem)
go test -bench=. -benchmem -run '^$' -benchtime=500ms -count=3 .
```
