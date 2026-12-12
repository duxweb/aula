# Release and recovery

## Compatibility and order

Treat exported Go contracts, event names and payloads, permission keys, error codes, JSON fields, CLI flags, queue names and job keys as consumer interfaces. Keep compatible additions optional. For a rename, accept the former form, document its replacement and test both paths before removing it in a declared breaking release. Record the last compatible application and schema in the release notes. Avoid rolling deployment with incompatible jobs or migrations.

1. Verify Oro and its driver matrix. Pin a reachable Git revision or version. Verify Runa's independent modules in dependency order. Keep a pseudo-version reachable from the default branch. Do not squash or rebase a commit already referenced by a downstream go.mod.
2. Verify Lumi using the pinned package manager. Include the generated third-party notices with its base. Check the UI budget, package isolation, visual assets and release license review.
3. Check Aula with scripts/check-release.sh, then each official module independently, then Starter and the application. Check an empty Go module cache in CI. A local go.work can hide missing releases.
4. Record source revisions, the Go and JS lockfiles, binary checksums, tested OS and architecture, DB engine versions and migration plan. Archive license evidence alongside the binaries. Do not package local secrets or initialized databases.

Run these from the Aula checkout. The application tests use a temporary SQLite database. Set AULA_TEST_MYSQL_DSN and AULA_TEST_PGSQL_DSN only for separate, empty disposable test databases. Never point these at production.

```sh
scripts/check-application.sh ../aula-starter
scripts/check-application.sh ../sailry-create-api
python3 scripts/smoke-release.py /path/to/candidate --previous /path/to/previous
python3 scripts/go-notices.py /path/to/candidate /new/notices --strict
```

The smoke test starts isolated loopback services and checks installer restarts, setup completion, schema preview, two syncs, probes and restore. Use a trusted binary with the standard installer. It does not exercise external billing, object stores or live models. Rehearse those separately in staging with test accounts. Review every missing license, dual-license choice and native asset before distributing a binary. See [inventory](scripts/go-notices.md).

## Installation and monitoring

Keep the first-run installer on an isolated management network. Mount persistent config, storage and plugins directories. Set AULA_ROOT, AULA_ADDR and AULA_RESTART_MODE=supervisor for a process manager that restarts after installer changes. Boot only one installer. Complete the administrator setup before routing traffic. Use a stable secret and the same key material across replicas. Do not copy the installer lock into an unconfigured environment.

Starter and Sailry enable Runa Observe when AULA_MONITOR_TOKEN is nonblank. Use a random deployment secret. Keep /_ops internal and debug disabled. Use TLS at the proxy. GET /_ops/health checks the process. GET /_ops/ready returns 503 until setup and DB ping succeed. These two routes are unauthenticated. GET /_ops/metrics requires the bearer token. The readiness probe does not certify a queue, payment provider or AI endpoint. Correlate access logs with the response X-Request-Id.

Scrape runa_http_requests_total, runa_http_errors_total, runa_http_request_duration_seconds_bucket, runa_queue_jobs and runa_runtime_goroutines. Compare latency and failure rates against the service's tested goals. Alert on sustained unready replicas, failed jobs, growing backlog and missing scrapes. Inspect the worker heartbeat, lease expiry, message ID and the last committed business state before replay. Isolate a failing upstream and check for partial streamed output before retry. Configure shared quota, rate, cache and lock drivers for multi-replica deployments. Validate failover with independent clients. Acknowledged broker delivery does not make a database commit and an external message atomic.

## Listener capacity

Run `scripts/check-http-backlog.sh 1024` with the expected simultaneous new connection count in each listener's network namespace. The kernel ceiling is an upper bound. Check the proxy's configured backlog and open file limits separately. A full accept queue can reset new connections before HTTP middleware runs. Changing SQL pool sizes or worker counts cannot enlarge that queue.

For a 1,024-connection burst, a starting point with headroom is 4,096. Have the host operator record the original value and review the impact on other listeners before tuning `net.core.somaxconn` on Linux or `kern.ipc.somaxconn` on macOS. Check the Linux SYN queue separately if handshakes drop. Restart the Go process after a change because Go can cache the ceiling and existing sockets retain their queue settings. Reload or restart the proxy as appropriate. Repeat the [fresh connection test](benchmarks/stress-bench/README.md#fresh-tcp-connections) and verify the deployed proxy path separately. Record the validated setting in deployment configuration. To roll back, restore the recorded value and recreate listeners.

## Upgrade and rollback

1. Drain traffic, stop new scheduled work and allow active requests and workers to finish. Record unsettled payments and queue positions. Pause all writers before a consistent snapshot. Back up configuration including keys, database, plugin versions, uploads, external object versions and the previous executable. Encrypt the backup and verify it can be restored to a separate root.
2. Use the candidate's db:sync --plan against a restored copy first. Inspect unsafe changes and expected row counts. Check knowledge cleanup, pending chunk indexes and statistics validity. Rebuild previously inconsistent knowledge indexes. Repeat db:sync and confirm no drift. Keep the old database snapshot even after success.
3. With production still drained, run the reviewed plan from one migration process. Start one instance. Verify probes, authenticated reads, permissions, a controlled background job and idempotent processing. Roll out in stages. Stop on persistent errors, unexplained ledger differences or schema drift.
4. On failure drain again. If the prior application cannot read the new schema, restore the matched database, uploads, configuration and application into a separate environment. Reconcile writes and external payments since the snapshot before switching traffic. Do not assume DDL is reversible or blindly replay charges. Verify service readiness and queue ownership before re-enabling workers.
