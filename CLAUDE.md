# cgr: notes for Claude

cgr is a Go-like language that compiles to C. The compiler `cgrc` is written in Go; the runtime is C (in
`internal/codegen/runtime.h`); the standard library is cgr (`internal/std/lib`). Read `README.md` for the language and
the design; this file is about how to work on it.

## Layout

- `cmd/cgrc`: the command (build, `test`, `fmt`, `doc`, `get`, `app`, `-lsp`, `version`), building in parts
  (`cbuild.go`); its tests are in cgr, in `tests/cgrc`.
- `internal/`: `lexer`, `parser`, `ast`, `check` (the checker, by far the largest), `codegen` (C generation and
  `runtime.h`), `load` (modules, packages, the language version per module), `lang` (language version, reserved
  words), `pkgs` (`cgr.mod`, `cgr.sum`, packages), `lsp`, `format`, `doc`, `std` (embedded standard library and
  templates such as `templates/collections.cgr`, which defines map and set).
- `tests/lang`, `tests/std`: cgr tests (`*_test.cgr`, run with `cgrc test`); `tests/lang/testdata/errors.txt`: programs
  that must give exactly one compile error.
- `examples/`: programs with their expected output (`x.cgr` and `x.out`); the Go tests and the Windows kit run them.
- `designer/`: the GUI Designer (a cgr app) and its tests (`designer/codegen`, `designer/project`).
- `editors/vscode`: the VS Code extension (language client, debug adapter `src/debugAdapter.js`, gdb script
  `debug/cgr_gdb.py`, tests in `test/`).
- `windows/`: the Windows test kit (`makekit.sh` builds it, `run-tests.ps1` runs it on Windows).
- `docs/manual`: the manual (`md/`) and the Designer manual (`designer-md/`); `build.py cgr` and `build.py designer`
  make the PDFs (needs Python `markdown`, Playwright with Chromium, `pdftotext`, and `cgrc` in PATH for the API).
- `.github/workflows`: CI (`ci.yml` on every push, `nightly.yml`).

## Build and test

```sh
go build -o /tmp/cgrc ./cmd/cgrc            # the compiler; put it in PATH for the cgr tests
selfhost/bootstrap.sh /tmp/cgrc             # or the compiler in cgr, from the previous release, without Go (as CI)
gofmt -l cmd internal                       # must print nothing
go vet ./...
go test ./internal/...                      # quick: the compiler itself
(cd tests/lang && cgrc test .)              # the language
(cd tests/std && cgrc test .)               # the standard library
(cd designer/codegen && cgrc test .) && (cd designer/project && cgrc test .)
cgrc test -timeout 90m tests/cgrc          # the command and the runtime: half an hour (examples, webview on Xvfb, ...)
(cd selfhost && cgrc test cbuild_test.cgr app_test.cgr pkgs_test.cgr load_test.cgr)   # inside the compiler in cgr
cgrc fmt -l <files>                         # cgr formatting
```

- Always run `cgrc test tests/cgrc` with a longer `-timeout`; the default is too short.
- The tests with xdotool in `tests/cgrc/webview_test.cgr` depend on timing: if one fails once under load, run it again
  on its own before you look for a bug.
- `CGR_DUMP_INST=<file>` appends the source of every generated module (to compare the C before and after a checker
  change); `CGR_TIME=1` reports the steps of a build and of starting a program.

## Working rules

- One commit per step, with a message that says what and why. Run the relevant tests before committing; run the
  whole suite for changes to the checker, codegen or runtime.
- A bug fix gets a regression test: a cgr test in `tests/`, an entry in `errors.txt`, or a Go test.
- Comments and messages are in English, in full sentences, in the style of the surrounding code.
- The language is versioned (`internal/lang`, `cgr 0.9` in `cgr.mod`). A change that can break existing code is
  marked **Breaking** in `CHANGELOG.md`; where possible it applies only to modules of the version that introduced it
  (see `lang.Since`). Reserved words are in `lang.ReservedWords`.
- Keep the manual in step: a change to the language, the standard library or `cgrc` usually needs `docs/manual/md`
  (the API reference is generated from the doc comments in `internal/std/lib`).
- The runtime has Windows-only code (`#ifdef _WIN32`): MinGW-w64 with GCC (UCRT and msvcrt) and clang. GCC 16
  uses native TLS; top-level `__asm__` must not leave the assembler in another section (that put thread-locals
  outside the TLS block once). Windows can only be tested in CI (the `windows` jobs): read their `results.txt`.

## CI

`ci.yml`: `cgrc` is the compiler in cgr, built without Go from the previous release by `selfhost/bootstrap.sh`
(the release and its checksums are in `selfhost/bootstrap.txt`); Linux quick tests (and, until the Go code is removed,
gofmt, vet, `go test ./internal/...` and the same C from both compilers), and on Windows the bootstrap and the test
kit with three compilers (MSYS2 ucrt64/gcc, mingw64/gcc, clang64/clang). The compiler in `selfhost/` may only use what
that release understands. `nightly.yml`: everything. When a Windows job fails, the job log and the `results-*` artifact
(`results.txt` of the kit) say which example or test failed and how; fix it, test what can be tested on Linux, push,
and check the next run.
