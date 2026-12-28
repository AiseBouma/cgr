# SQLite, bundled

`sqlite3.c.gz` is the amalgamation of SQLite 3.54.1 (source id `2026-10-16 14:45:20 555e07ef33…`), which is in the
public domain: <https://sqlite.org/copyright.html>. It comes from the npm package `better-sqlite3` 13.2.0
(`deps/sqlite3/sqlite3.c`), which generates it from the official source with the options in `sqlite3.go` and applies
one patch (two constants written as numbers). To update it, take a newer amalgamation generated with the same
`SQLITE_OMIT_` options (they change the generated parser) and change `Version`.
