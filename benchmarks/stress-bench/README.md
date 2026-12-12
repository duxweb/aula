# Aula Concurrency Stress & Soak Stability Suite

This isolated Go module (`benchmarks/stress-bench`) measures **Aula** under production-style concurrent load against a real **MySQL 8.4** database, including:

1. **Phase 1 — Concurrency Ladder (`c = 16 → 1024`)**: Authenticated Bearer + RBAC paginated DB reads (`GET /api/admin/items`) and `aula.Cache` singleflight cached reads (`GET /api/admin/dashboard`).
2. **Phase 2 — Mixed Read/Write Workload (`c = 128`, `c = 256`)**: 70% paginated DB read, 20% cached dashboard, 6% validated DB insert (`POST`), 4% DB update (`PUT`).
3. **Phase 3 — 60s Soak & Leak Stability**: Continuous `c = 128` mixed R/W load sampling `/debug/metrics` and OS RSS every 10s, followed by a 5s cooldown + GC check to inspect resource retention and database connection use.
4. **Phase 4 — `-race` Concurrency & Thundering Herd**: 100-goroutine `aula.Cache` singleflight coalescing + 32-worker concurrent R/W under `go test -race -count=1`. A separate synchronized burst exercises 1,024 admin requests against temporary SQLite.

## Concurrent handler checks

Run these commands from this directory with Go and a C compiler. Only Aula uses a local replacement. The other dependencies use published versions.

```bash
GOWORK=off go test -mod=readonly -race -count=5 -v ./...
GOWORK=off go test -mod=readonly -run '^$' -bench '^BenchmarkAdminParallel$' -cpu=1,4,8,14 -benchmem -benchtime=750ms -count=3 ./server
```

The burst test prepares 1,024 workers behind one barrier and checks authenticated responses, 103 distinct committed writes and pool drainage. The handler benchmarks use RunParallel, 2,000 seed rows, eight SQLite connections, warm routes and disabled HTTP logging. Each operation clones a request and records the response. The CPU setting controls GOMAXPROCS and the default worker count. The reported req/s is aggregate throughput. Use the HTTP ladder separately to exercise TCP connection setup.

## Fresh TCP connections

From this directory, run the following on the target host or inside the target network namespace.

```bash
../../scripts/check-http-backlog.sh 1024
AULA_TEST_TCP_BURST=1 GOWORK=off go test -mod=readonly -run '^TestColdConnectionBurst$' -count=3 -v ./server
```

The first command reads the kernel ceiling. It returns 1 below the requested burst size and 2 on invalid input or an unavailable reading. Run the second command even when the ceiling is low to measure actual behavior. Each round starts a Runa listener on loopback with temporary SQLite and releases 1,024 workers together. Each worker opens a fresh connection, with no proxy, connection reuse or application retries. It checks HTTP 200, 20 rows and a total of 1,000 active items. Linux CI runs three rounds. The test needs room for both ends of every socket in one process. Allow at least 4,096 file descriptors. For longer runs, check available client ports and TIME_WAIT sockets before interpreting connection errors.

If the queue fills, follow the [listener capacity checks](../../RELEASE.md#listener-capacity) and restart the process before repeating the same test. The check does not modify the host.

## Historical reference environment

- **Hardware**: Apple M4 Pro (14-core CPU, 64 GB RAM), macOS `darwin/arm64`
- **Go**: `go1.27.4`
- **Database**: MySQL `8.4.13` (`max_connections=151`, Go `database/sql` pool capped at `MaxOpenConns=64`, `MaxIdleConns=64`, 2,000 pre-seeded rows)
- **Load Generators**: `oha 1.17.0` (Phase 1) + custom Go `loadgen` (Phases 2–3)

---

## Phase 1: Concurrency Ladder (`c = 16 → 1024`)

### 1a. Authenticated RBAC + MySQL 8.4 Paginated Read (`GET /api/admin/items?page=1&pageSize=20&status=active`)

| Concurrency | RPS | P50 (ms) | P95 (ms) | P99 (ms) | Request Errors | Goroutines | HeapInuse (MB) | DB Open / WaitCount |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 16 | 21,700.0 | 0.71 | 1.01 | 1.18 | 0 | 23 | 10.4 | 18 / 0 |
| 64 | 24,150.0 | 2.00 | 6.40 | 15.26 | 0 | 26 | 14.0 | 21 / 0 |
| 128 | 23,872.3 | 4.41 | 12.07 | 21.36 | 0 | 34 | 15.3 | 29 / 229,910 |
| 256 | 23,639.2 | 9.48 | 22.57 | 31.23 | 0 | 66 | 20.3 | 61 / 465,771 |
| 512 | 25,395.3 | 17.47 | 44.66 | 61.49 | 0 | 69 | 32.2 | 64 / 718,651 |
| 1024 | 25,901.4 | 34.06 | 90.44 | 124.32 | 922* | 68 | 52.3 | 63 / 975,772 |

> *This historical run recorded 922 errors at 1,024 clients. Lower levels can also fail with a small listen queue. Current reports separate transport errors from HTTP status failures. The current dashboard also invalidates its cached counts on insert, so mixed workload results are not directly comparable.

### 1b. Authenticated RBAC + `aula.Cache` Singleflight Dashboard (`GET /api/admin/dashboard`)

| Concurrency | RPS | P50 (ms) | P95 (ms) | P99 (ms) | Request Errors |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 16 | 85,440.1 | 0.16 | 0.37 | 0.52 | 0 |
| 64 | 96,148.7 | 0.43 | 1.92 | 2.36 | 0 |
| 128 | 122,186.3 | 1.25 | 2.27 | 2.97 | 0 |
| 256 | 136,134.2 | 2.04 | 3.53 | 4.70 | 0 |
| 512 | **138,393.6** | 3.84 | 7.21 | 10.35 | 0 |
| 1024 | 135,218.2 | 8.03 | 12.17 | 18.12 | 0 |

---

## Phase 2: Realistic Mixed Read/Write Workload (MySQL 8.4)

Mix: **70%** `GET /api/admin/items`, **20%** `GET /api/admin/dashboard`, **6%** `POST /api/admin/items`, **4%** `PUT /api/admin/items/:id` (15s per level).

### `c = 128` — 79,105 requests (`5,273.0 RPS`, **0 errors**)

| Endpoint | RPS | P50 (ms) | P95 (ms) | P99 (ms) | Errors |
| --- | ---: | ---: | ---: | ---: | ---: |
| `GET /api/admin/items` | 3,693.7 | 25.16 | 75.29 | 104.30 | 0 |
| `GET /api/admin/dashboard` | 1,049.8 | 0.25 | 1.98 | 4.42 | 0 |
| `POST /api/admin/items` | 313.6 | 28.49 | 67.72 | 99.73 | 0 |
| `PUT /api/admin/items/:id` | 215.8 | 8.70 | 33.16 | 48.35 | 0 |

### `c = 256` — 66,295 requests (`4,419.5 RPS`, **0 errors**)

| Endpoint | RPS | P50 (ms) | P95 (ms) | P99 (ms) | Errors |
| --- | ---: | ---: | ---: | ---: | ---: |
| `GET /api/admin/items` | 3,078.8 | 63.26 | 170.17 | 238.52 | 0 |
| `GET /api/admin/dashboard` | 900.5 | 0.13 | 1.96 | 11.43 | 0 |
| `POST /api/admin/items` | 264.6 | 65.04 | 161.84 | 222.25 | 0 |
| `PUT /api/admin/items/:id` | 175.5 | 20.89 | 92.10 | 142.68 | 0 |

---

## Phase 3: 60s Soak & Leak Stability (`c = 128`, 227,877 requests, **0 errors**)

| Elapsed (s) | Goroutines | HeapInuse (MB) | RSS (MB) | DB Open | DB InUse |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 0 | 215 | 23.85 | 159.25 | 64 | 64 |
| 10 | 330 | 20.49 | 159.25 | 64 | 64 |
| 20 | 325 | 18.64 | 159.25 | 64 | 64 |
| 30 | 326 | 17.55 | 159.25 | 64 | 64 |
| 40 | 325 | 19.85 | 159.25 | 64 | 64 |
| 50 | 325 | 18.05 | 159.25 | 64 | 64 |
| 60 | 310 | 19.51 | 159.25 | 64 | 64 |
| **+65 (cooldown + GC)** | **70** | **15.35** | **159.25** | **63** | **0** |

- **Goroutine sample**: Goroutines stayed flat (`310–330`) during load and dropped cleanly to `70` after cooldown.
- **Memory sample**: `HeapInuse` stayed within `17.5–20.5 MB` throughout and dropped to `15.35 MB` after GC; OS `RSS` remained flat at `159.25 MB`.
- **Connection sample**: `DB InUse` returned to `0` immediately after load stopped.

---

## Phase 4: `-race` Concurrency Stress Test

```bash
cd benchmarks/stress-bench
GOWORK=off go test -race -count=1 ./...
```

- Verified 100-goroutine `aula.Cache` singleflight thundering herd coalesces into **1** DB load with **0 errors**.
- Verified 32-worker concurrent `POST`/`GET`/cached traffic passes with **0 data races** (`PASS ok stress-bench 1.82s`).

## Reproduce Locally

```bash
cd benchmarks/stress-bench
BENCH_DRIVER=mysql BENCH_DSN="$ORO_MYSQL_DSN" ./run.sh  # Supply an empty disposable database
BENCH_DRIVER=sqlite ./run.sh       # Default, temporary SQLite WAL database
SOAK_DURATION=300s ./run.sh        # Extended 5-minute soak test
```

## Release runs

The benchmark server admits database operations in arrival order up to the configured pool limit. A page holds one permit across its count and row queries. Dashboard cache hits, authentication and request validation do not occupy permits. Client latency includes all waiting. This keeps the original SQL workload and the ten-second client deadline while avoiding repeated competition for a randomly assigned database connection.

Read `db_queue_waiting`, `db_queue_wait_count` and `db_queue_wait_ms` alongside the driver's `db_wait_count`. They report pending operations, cumulative waits and total time spent waiting before the driver. A zero driver wait count alone does not mean that there is spare capacity. Both the queue and the connection pool must drain at cooldown.

Set `BENCH_MAX_OPEN_CONNS` to a positive integer to cap the server pool. It defaults to 8 for SQLite and 64 for MySQL. For a laptop, start with 1 or 2 and set `GOMAXPROCS` for Go processes. The pool limits simultaneous database operations, not the number of HTTP clients or total machine CPU usage. Use at least 1,000 seed rows for the update workload.

Use an isolated server and a new results directory. Set BENCH_RESULTS to retain each run. MySQL must be supplied via BENCH_DSN and may contain benchmark rows afterwards. The runner never creates or drops a MySQL database. The default SQLite directory is temporary.

Set RAMP_WORKERS=1024 to include a mixed run that starts workers over five seconds and then holds load for fifteen seconds. The reported duration includes ramp and drain. The connection ladder starts clients simultaneously and reports transport failures separately from the mixed workload. Any transport error or non-2xx response on the ladder fails the run by default. Use STRICT_BURST=0 only for diagnostics. Keep the default for release checks. Do not interpret a successful ramp as evidence that the operating system can accept the same number of simultaneous new connections. Run the ladder on the target platform and proxy. The reference measurements above are historical.

Mixed-load runs require a complete, nonempty HTTP 201 response for a create and HTTP 200 for the other operations. Redirects, timeouts, truncated bodies and failed metric samples fail the run. The JSON report keeps successful responses in `total_req` and all attempts in `total_attempts`. Per-endpoint `failures` separates timeouts, other transport errors, body failures, empty bodies and unexpected HTTP statuses with counts, first and last elapsed seconds and maximum duration. If a write fails at the client, reconcile the database before any retry. When sampling, verify `sample_errors == 0` and `cooldown.db_in_use == 0` in the report. The nearest-rank percentiles count successful requests using fixed-size histograms with 10 µs resolution up to one second and 1 ms resolution through the ten-second request timeout. Memory for the histograms stays constant as the run grows.

Record the connection limit, sample interval, host load and initial and final row counts. This mix creates rows throughout the test. A filtered total count can become more expensive as the table grows. Use matching seeds and time windows for comparisons and separate measurements if the database limits change during a run.

### Apple silicon

Start the [Apple container service](https://github.com/apple/container) and run `./run-apple.sh` on the Mac. Go and Python 3 are required. The first run pulls a pinned Linux ARM64 MySQL 8.4.13 image. The non-root guest defaults to one CPU and receives 1,152 MiB of memory, a read-only mount with two test binaries and the guest script, and only loopback networking. MySQL uses a temporary Unix socket and accepts no network connections. No application settings or database credentials are needed.

Set `BENCH_CPUS=4 ./run-apple.sh` to give the guest four CPUs. The guest checks its CPU quota and applies the same limit to each Go process. The report records the CPU and connection limits. For comparisons, change one setting at a time.

The test uses two database connections, 128 clients, a five-second ramp and a one-minute mixed load. Set `SOAK_DURATION=60m` for a longer run or adjust `BENCH_MAX_OPEN_CONNS` explicitly. Each run creates a unique subdirectory of `BENCH_RESULTS` (default `results`) with the guest log and a JSON report. The test compares successful creates with independent SQL counts, unique codes and dashboard totals, and checks that the pool drains. The temporary database is discarded when the guest exits. This workload measures contention under a resource limit. Run the separate fresh-connection ladder for listener capacity.
