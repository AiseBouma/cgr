# Tests of the standard library

These tests run only on request (`cgrc test tests/cgrc` does not run them):

```sh
cgrc test tests/std                      # all, a few minutes (fmtgen_test compiles for about a minute)
cgrc test -v -run Regexp tests/std       # one test
```

Most of them compare cgr with Go's own packages: `go run ./gen` (in `tests/std`) writes the vectors in `testdata`
and the generated test `fmtgen_test.cgr`. Where cgr counts positions in characters, the generator converts Go's byte
positions; where cgr differs from Go on purpose, the generator writes what cgr does and says why.

| File | Tests |
|---|---|
| `fmtgen_test.cgr` | 2700 calls of `fmt.sprintf` with random flags, widths and precisions on every type, against `fmt.Sprintf` (generated) |
| `vectors_test.cgr` | `strings.atoi`, `atou`, `atof` against `strconv` (also 400 random decimal texts of up to 80 digits), `strings` (4700 cases, also non-ASCII), `regexp` (55 patterns on 17 texts: find, findIndex, findAll, groups, groupsAll, replace, split), `base64`, `csv`, `path`, `json` (227 documents, valid and invalid, and the text of strings and numbers) |
| `modules_test.cgr` | `bigint` (1500 operations on numbers of up to 140 digits against `math/big`), `hash` (md5, sha1, sha256, sha512, hmac, crc32, fnv1a), `crypto` (AES-GCM sealed by Go, Ed25519 signatures equal to Go's, passwords), `gzip` (Go's output at every level, two members, broken data), `zip` (an archive made by Go, round trip, a limit, broken archives), `math`, `time` (113 moments between 1685 and 2255: fields, weekday, format and parse with names, addDate; the range of a Time) |
| `system_test.cgr` | `template` (text/template on the same data), `url` (`net/url`), `os` (lines with \r\n, a line of 1 MB, binary data, directories, errors, a closed file, running programs), `flag`, `random` (seeds, uniformity, the normal distribution), `heap` (20000 steps against a sorted model), `grid`, `text`, `slices`, `logging`, `watch` (also of the folder `"."`, `progs/watching.cgr`), and numbers after a window opened under a Dutch locale |
| `net_test.cgr` | an http server spoken to with raw requests (pipelining, chunked bodies, HTTP/1.0, HEAD, 11 bad requests, a handler that panics), the client (send, large bodies, time limits, redirects, cookies, 50 requests at once, chunked, close-delimited and broken answers, 100 Continue, streams, header injection), WebSockets (messages of 0 bytes to 3 MB as text and binary, ping, close; raw frames: fragments with a ping between them, an unmasked frame) |
| `sqlite_test.cgr` | values of every kind (also MIN_INT, NUL in text, 1 MB of text), scan, a file with two connections, transactions, read-only, errors, a file that is no database, four workers that write to one file |

`testLocaleAfterWindow` needs cgrc on the `PATH`, the locale `nl_NL.UTF-8` and a display or `xvfb-run`; it is
skipped otherwise. Under `-asan`, `net_test` reports the connections its server still holds when the test ends
(LeakSanitizer); that is the test, not a leak of the library. The tests of `sql` (PostgreSQL and MariaDB) are in
`tests/sql`, those of the language in `tests/lang`.
