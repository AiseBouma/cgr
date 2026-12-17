# Part III · The standard library {.part}

# Overview of the standard library {#stdlib}

The standard library is built into the compiler and needs no import. It is mostly written in cgr itself; functions
that need the operating system or the C library are implemented in the runtime. Functions that can fail return a
`Result` whose error is a message in the language of the user (English by default, see [text](#mod-text)).

| Module | Contents |
|--------|----------|
| [base64](#mod-base64) | base64 encoding and decoding |
| [bigint](#mod-bigint) | integers of any size |
| [crypto](#mod-crypto) | encryption (AES-256-GCM), signatures (Ed25519), password hashing (scrypt) |
| [csv](#mod-csv) | comma-separated values (RFC 4180) |
| [embed](#mod-embed) | files that are part of the program (read when it is compiled) |
| [flag](#mod-flag) | command-line options |
| [fmt](#mod-fmt) | formatted output, as Go's `Printf` and `Sprintf` |
| [grid](#mod-grid) | a 2D grid with points, directions and neighbours |
| [gzip](#mod-gzip) | gzip and zlib compression |
| [hash](#mod-hash) | MD5, SHA-1, SHA-2, HMAC, CRC-32, FNV-1a, hex |
| [heap](#mod-heap) | a priority queue |
| [http](#mod-http) | an HTTP/1.1 client (cookies, redirects, streaming) and server, also https and WebSockets |
| [json](#mod-json) | JSON for any type, and a dynamic JSON value |
| [logging](#mod-logging) | log messages with a time and a level |
| [math](#mod-math) | integer helpers, floating-point functions, constants |
| [net](#mod-net) | TCP, UDP, TLS and name lookup |
| [os](#mod-os) | files, directories (walk, glob), streams, command-line arguments, environment, running programs |
| [path](#mod-path) | file paths: join, clean, dir, base, ext, shell patterns |
| [random](#mod-random) | random numbers, shuffling, secure random bytes |
| [regexp](#mod-regexp) | regular expressions (Go/RE2 syntax), in linear time |
| [slices](#mod-slices) | generic helpers for arrays (also their methods: `a.contains(x)`, `a.sum()`, ...) |
| [sql](#mod-sql) | PostgreSQL and MariaDB (MySQL) servers, without client libraries |
| [sqlite](#mod-sqlite) | databases with SQL (SQLite, part of cgr) |
| [strings](#mod-strings) | searching, splitting, joining, case, trimming, padding, parsing input, numbers as text and back |
| [template](#mod-template) | text templates (Go's `text/template` syntax), also for HTML |
| [testing](#tests) | tests, run with `cgrc test` |
| [text](#mod-text) | the language of messages, translations, placeholders |
| [time](#mod-time) | moments, durations, formatting and parsing dates, sleeping |
| [url](#mod-url) | parsing and building web addresses and queries |
| [watch](#mod-watch) | watching files and folders for changes |
| [webview](#mod-webview) | windows with a web page (WebKitGTK on Linux, WebView2 on Windows) |
| [zip](#mod-zip) | zip archives |

Besides the modules, these work everywhere: `print`, `println`, `make`, the conversions, `Some`/`None`/`Ok`/`Err`,
`yield`, and the built-in methods of strings, arrays, maps, channels and `Option`.

In the reference sections below, every entry shows the declaration as it is in the library. A method is shown with
its receiver: `func (t Time) year() int` is called as `t.year()`.
