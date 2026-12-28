# Tests of cgrc and the runtime

These tests build programs with the `cgrc` under test (`$CGRC`, or `cgrc` on the `PATH`; skipped without one) and run
them: the panics of the runtime, the examples and other programs under AddressSanitizer and in the stress modes of
the memory manager.
They replaced the tests of the compiler in Go (`cmd/cgrc/*_test.go`, since removed). They take a while: run them with a longer time
limit.

```sh
cgrc test -timeout 60m tests/cgrc          # all (the examples: about 7 minutes on 4 cores)
cgrc test -v -run Panics tests/cgrc        # one test
```

`harness.cgr` has what the tests share: finding `cgrc`, building a program (`cgrc -asan`, `-cflags`), running it, the
cases of a data file in the format of `tests/lang/testdata/errors.txt`, and running cases in parallel (one per core;
each case waits for its programs in a coroutine of its own).

| File | Tests |
|---|---|
| `panics_test.cgr` | `testdata/panics.txt`: programs that stop with a panic of the runtime (exit code 2, the message or the place), built with AddressSanitizer |
| `examples_test.cgr` | every `examples/*.cgr` against its `.out`, and the examples of several modules (`modules`, `i18n`, `tls`, `folders`) against `main.out`: with AddressSanitizer, at `-O2`, and with `CGR_BATCH=0`, `CGR_FASTFREE=0` and both; nothing may stay alive |
| `runtime_test.cgr` | the runtime built in other ways: examples as on Windows x64 (`-DCGR_WJMP`, at `-O0` and `-O2`) and with AddressSanitizer's check of frames used after their function returned; `testing.catch` without fork, as on Windows (`-DCGR_NO_FORK`, `testdata/catchdeadlock.cgr`); the switch of coroutines, also with `-DCGR_UCONTEXT`; workers and a mixed select under ThreadSanitizer (skipped without it); a server still busy at the end of a test under `cgrc test -asan`; the fuzz test of the support forest (`tests/runtime_fuzz.c`, with the sanitizers, without direct freeing, with a hub, with the pool); `runtime.h` is ASCII |
| `stdlib_test.cgr` | modules that need more than a program with its output: `os` (arguments, input, exit code 7, the data folder in the output), `zip` (reads a zip made by Go, `testdata/go.zip`; `unzip -t` checks the zip it writes) `net` with `poll()` instead of epoll (`progs/network` built with `-DCGR_NET_POLL`), extern blocks (`testdata/foreign`: zlib and a C file with a handle type, with AddressSanitizer and optimized), and `sql` with real servers (`testdata/sqlservers.cgr` and `examples/sql`, only when `CGR_TEST_POSTGRES` or `CGR_TEST_MARIADB` gives an address) |
| `cfile_test.cgr` | the C file of `cgrc -S`: its `#line` directives, and stable names: the functions of a module have the same names and code in a bigger program (`testdata/_projects/stablenames`); a function that releases nothing has no gc check |
| `commands_test.cgr` | the commands, on the projects in `testdata/_projects` (copied first; the `_` keeps `cgrc test dir/...` out of their failing tests): `cgrc test` (also `-v`, `-run`, `-asan`, panics in tests, `t.tempDir`), `cgrc fmt`, `cgrc doc` (also `-json`: everything documented), translations (`-translations`, `-strings`), the build cache as `CGR_TIME=1` reports it (also `CGR_NOCACHE=1`), the language of a new project (`cgrc app new`, the template of the Designer), the hint for a missing library, the compile errors of `embed`, `cgrc bindings` (`testdata/webview`, also with `-ts`), and the language server on standard input and output |
| `progs_test.cgr` | every `progs/x.cgr` (or `progs/x/main.cgr`, a program of several modules) against `progs/x.out`, in the same ways as the examples, with `progs/x.in` as input and `progs/x.env` (lines `NAME=value`) as environment variables when they exist; each run is in a new empty folder, where the program may write files |
| `modules_test.cgr` | `testdata/modules.txt`: programs of several files (each after a line `-- path --`: modules, translation tables) that must not compile, with a text the errors must contain |
| `packages_test.cgr` | packages end to end with `cgrc get` and builds, with git repositories on disk standing in for `https://example.com/...` (git's `insteadOf`) |
| `cross_test.cgr` | the Windows port with a MinGW-w64 cross compiler (skipped without one): every example and `windows/wintest.cgr` build with `-Wall` and no warnings, and run when Wine runs `.exe` files here |
| `apps_test.cgr` | `cgrc app`: `new`, `build` (for Linux with WebKitGTK; for Windows with a cross compiler: version information, manifest, icon, an `appicon.ico` of its own), `doctor`, `dev` on Xvfb (a reload after a change of the frontend, a new build after a change of `main.cgr`), the same with a Vite frontend (npm and the registry), and the end-to-end test of the Designer (`designer/e2e.cgr`) |
| `webview_test.cgr` | windows with WebKitGTK on Xvfb: the programs in `testdata/webview` and the examples with a window that test themselves, the dialogs, a menu with shortcuts, message boxes and a context menu (with `xdotool`), the tray and a notification (on a private session bus), and the error without a display |
| `format_test.cgr` | `cgrc fmt`: the cases of `testdata/format.txt` (the source and what it must become), a syntax error, and every example and module of the standard library, which formatting a second time does not change |
| `lsp_test.cgr` | the language server (`cgrc -lsp`, between two named pipes): diagnostics while typing, hover, definition, references, highlights, rename, completion, the outline, formatting, the lenses of tests, enums, folder modules, and that `exit` ends it |

`progs/hashes`, `progs/base64Text`, `progs/jsonDocuments`, `progs/times` and `progs/randomNumbers` were generated by the
tests of the Go code, from a fixed random seed: their outputs were checked against Go's packages (crypto,
encoding/base64, encoding/json, time with the time zone Europe/Amsterdam, and an implementation of xoshiro256** in Go)
and are kept as references. `progs/cryptoAgainstGo` opens what Go's AES-GCM sealed and checks Go's Ed25519 signature and
a scrypt test vector; the Go test also had Go open what cgr sealed, which the program now opens itself.
`progs/httpClient` and `progs/webSocket` have servers or clients of their own on `net` that write the bytes as Go's
net/http and the Go test did.

The error messages of the compiler are in `tests/lang`: `testdata/errors.txt` (the first error, or `OK`),
`testdata/messages.txt` (a text the errors contain) and `testdata/many` (all errors of a program, exactly).
