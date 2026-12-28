# Tests of the module sql against real servers

These tests run only on request: `cgrc test tests/cgrc` does not run them, and without a server in the environment every
test here is skipped. They need a PostgreSQL and/or MariaDB (or MySQL) server with a user that may create and drop
tables in a database of its own (the tables are called `cgrt_...`).

```sh
export CGR_TEST_POSTGRES=postgres://cgr:secret@localhost/cgrtest
export CGR_TEST_MARIADB=mariadb://cgr:secret@localhost/cgrtest      # or mysql://...:3306/... for MySQL
cgrc test tests/sql                    # everything (a few minutes)
cgrc test -v -run Times tests/sql      # one test, with what it logs
```

Optional:

| Variable | For |
|---|---|
| `CGR_TEST_POSTGRES_CA`, `CGR_TEST_MARIADB_CA` | a PEM file with the CA of the server's certificate: `tls=verify` with it must work, without it must fail |
| `CGR_TEST_SQL_MORE` | more addresses, separated by spaces, that must sign in and work: other sign-in methods (PostgreSQL md5 or `password`, MySQL 8 `caching_sha2_password` with `tls=require` and then without, `mysql_native_password`), other servers or versions |

`testPacketBoundaries` (values around 16 MB on MariaDB/MySQL) needs `max_allowed_packet` of 64M or more on the server,
`testLargeBytes` uses values up to 40 MB when the server allows them.

| File | Tests |
|---|---|
| `types_test.cgr` | integers at their limits (also MariaDB's unsigned ones and YEAR), real numbers, NUMERIC, PostgreSQL's infinity and NaN, text (Unicode, quotes, backslashes, 5 MB), bytes (all 256 values, 3 MB), booleans, times (microseconds, before 1970, after 2038, other zones, DATE), the session's time zone, JSON, other types as text (interval, uuid, arrays, ENUM, SET, TIME, BIT), NULL of every kind, `sql.Value` and the `...Values` methods |
| `params_test.cgr` | `?` inside strings, quoted names, comments (nested), `$$` and `$tag$` bodies, `E'...'` strings, `??` for the jsonb operator, `$1` written by hand; too few and too many values; 5000 values; no SQL injection; `?` in LIMIT, LIKE, expressions |
| `rows_test.cgr` | 50000 rows, 20000 queries after each other, 500 columns, no rows, column names (case, spaces, duplicates), every getter on every kind, `scan` into a struct with fields of every kind, `scanRow` |
| `tx_test.cgr` | commit, rollback on `Err` and on errors of the server, an error that `f` ignores, nesting, `SAVEPOINT` by hand, a lock that makes another connection wait |
| `conn_test.cgr` | sign-in errors, escapes in the URL, network errors and timeouts, a server that is no database, TLS modes (`disable`, `prefer`, `require`, `verify`), errors of the server with their codes, scripts (also with an error in the middle), notices, procedures, statement time limits, a connection the server ends, closing |
| `conc_test.cgr` | 20 coroutines with a connection each, a slow query that does not hold up the other coroutines, 6 workers, coroutines that share one connection |
| `big_test.cgr` | bytes and text of 1 to 40 MB, values and statements around the 16 MB packets of MariaDB |
| `more_test.cgr` | the addresses of `CGR_TEST_SQL_MORE` |

`srv/srv.cgr` has the helpers: the servers of the environment, `srv.each` (runs a test on each, with a connection),
and tables with the types of each server (`STAMP`, `BLOB`, `TEXT`, `DOUBLE`).

The Windows test kit runs these tests too, as `sqltests`, when `CGR_TEST_POSTGRES` or `CGR_TEST_MARIADB` is set.

## Tested with

PostgreSQL 16.15, MariaDB 10.11.14 and MySQL 8.0.46 on Linux; sign-in with SCRAM-SHA-256, md5 and `password`
(PostgreSQL), `mysql_native_password` and `caching_sha2_password` (MySQL 8, over TLS and from its cache without);
TLS with a certificate of a test CA (`verify`).
