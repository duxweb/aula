# Local verification

Run the core tests against the dependency checkouts under development.

```sh
./scripts/dev-go.sh ../runa ../dux-orm -- test -race ./...
./scripts/dev-go.sh ../runa ../dux-orm -- vet ./...
```

For database integration, set `AULA_TEST_MYSQL_DSN` and `AULA_TEST_POSTGRES_DSN` to disposable databases. The tests create databases and restricted accounts. The PostgreSQL suite also builds and runs a signed plugin subprocess.

[Core measurements and failure recovery](core-review.zh-CN.md) · [Published dependency check](development.md)
