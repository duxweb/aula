# Installation database preparation

The standalone installer tests a database connection before persisting its
configuration. SQLite creates its project-local file automatically.

For MySQL and PostgreSQL, if the server specifically reports that the selected
database does not exist, the installer attempts to create it with the same
account and connection settings:

- MySQL connects without selecting a database and uses an escaped identifier
  with `CREATE DATABASE IF NOT EXISTS` and `utf8mb4`.
- PostgreSQL connects to `postgres`, or `template1` when the first maintenance
  database cannot be reached, and creates the quoted database outside a
  transaction. Concurrent creation by another installer is handled by retrying
  the target connection.
- A successful creation is followed by another connection test against the
  original database. Only then is `config/database.toml` saved.
- If creation is denied or fails, the installer retains the original connection
  error. No configuration is saved. The operator can create the database
  manually and retry with the same settings.

Authentication, network and other connection errors do not trigger creation.
Existing databases are used as they are. Database names are quoted and checked
against engine length limits; they are never treated as executable SQL.

This behavior belongs to `aula.PrepareDatabase`, used only by the installer.
Normal startup and `db:sync` use `aula.OpenDatabase` and do not automatically
create a missing database.

The required server privileges follow the engine's own rules:
[MySQL CREATE DATABASE](https://dev.mysql.com/doc/refman/8.0/en/create-database.html)
and [PostgreSQL CREATE DATABASE](https://www.postgresql.org/docs/current/sql-createdatabase.html).

Regression tests accept `AULA_TEST_MYSQL_DSN` and `AULA_TEST_POSTGRES_DSN` pointing
to owned disposable servers. They create uniquely named databases and restricted
accounts to verify permission denial, quoted names, existing databases and
preservation of the original error. They do not use a running project's database.
