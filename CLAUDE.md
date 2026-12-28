# cgr: notes for Claude

cgr is a Go-like language that compiles to C. The compiler `cgrc` is written in cgr (`selfhost/`) and built from the
previous release (`selfhost/bootstrap.sh`); the runtime is C (in `internal/codegen/runtime.h`); the standard library is
cgr (`internal/std/lib`). Read `README.md` for the language and the design; this file is about how to work on it.

## Layout

- `selfhost/`: the compiler. `cgrc.cgr` is the command (build, `test`, `get`, `-lsp`, `version`; the others in
  `tools.cgr` (`fmt`, `doc`, `bindings`) and `app.cgr`), `cbuild.cgr` builds the C (cache, parts, hints for Windows);
  `lexer`, `parser`, `ast`, `types`, `load` (modules, the language version per module, reserved words in `RESERVED`),
  `pkgs` (`cgr.mod`, `cgr.sum`, packages, `VERSION`), `check/` (the checker, by far the largest), `codegen/` (C
  generation, `split.cgr`: building in parts), `lsp/`, `format`, `doc`. Its tests are in `tests/cgrc` and the
  `*_test.cgr` files in `selfhost/`. `selfhost/README.md` tells how it was ported from the compiler in Go (removed).
- Files the compiler embeds, by their old paths: `internal/codegen/runtime.h`, `internal/std` (the standard library
  `lib/`, templates such as `templates/collections.cgr`, which defines map and set, and the message tables `lang/`),
  `internal/sqlite3/sqlite3.c.gz`, and the templates of `cgrc app` in `cmd/cgrc/apptemplate*`.
- `tests/lang`, `tests/std`: cgr tests (`*_test.cgr`, run with `cgrc test`); `tests/lang/testdata/errors.txt`: programs
  that must give exactly one compile error. `tests/lang/gen` and `tests/std/gen` are Go programs that make test vectors
  from Go's packages (`go run ./gen`), and `bench/vsgo` compares speed with Go (`go.mod`); not part of the compiler.
- `examples/`: programs with their expected output (`x.cgr` and `x.out`); `tests/cgrc` and the Windows kit run them.
- `designer/`: the GUI Designer (a cgr app) and its tests (`designer/codegen`, `designer/project`).
- `editors/vscode`: the VS Code extension (language client, debug adapter `src/debugAdapter.js`, gdb script
  `debug/cgr_gdb.py`, tests in `test/`).
- `windows/`: the Windows test kit (`makekit.sh` builds it, `run-tests.ps1` runs it on Windows).
- `docs/manual`: the manual (`md/`) and the Designer manual (`designer-md/`); `build.py cgr` and `build.py designer`
  make the PDFs (needs Python `markdown`, Playwright with Chromium, `pdftotext`, and `cgrc` in PATH for the API).
- `.github/workflows`: CI (`ci.yml` on every push, `nightly.yml`).

## Build and test

```sh
selfhost/bootstrap.sh /tmp/cgrc             # the compiler, from the previous release (as CI); put it in PATH
(cd selfhost && cgrc -incremental -o /tmp/cgrc2 cgrc.cgr)   # then: the compiler of the checkout, built by that one
(cd tests/lang && cgrc test .)              # the language
(cd tests/std && cgrc test .)               # the standard library
(cd designer/codegen && cgrc test .) && (cd designer/project && cgrc test .)
cgrc test -timeout 90m tests/cgrc          # the command and the runtime: half an hour (examples, webview on Xvfb, ...)
(cd selfhost && cgrc test cbuild_test.cgr app_test.cgr pkgs_test.cgr load_test.cgr types_test.cgr)   # inside the compiler in cgr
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
- A bug fix gets a regression test: a cgr test in `tests/` or `selfhost/`, or an entry in `errors.txt`.
- Comments and messages are in English, in full sentences, in the style of the surrounding code.
- The language is versioned (`VERSION` in `selfhost/pkgs.cgr`, `cgr 0.9` in `cgr.mod`). A change that can break existing code is
  marked **Breaking** in `CHANGELOG.md`; where possible it applies only to modules of the version that introduced it
  (see `since` in `selfhost/pkgs.cgr`). Reserved words are in `RESERVED` in `selfhost/load.cgr`.
- Keep the manual in step: a change to the language, the standard library or `cgrc` usually needs `docs/manual/md`
  (the API reference is generated from the doc comments in `internal/std/lib`).
- The runtime has Windows-only code (`#ifdef _WIN32`): MinGW-w64 with GCC (UCRT and msvcrt) and clang. GCC 16
  uses native TLS; top-level `__asm__` must not leave the assembler in another section (that put thread-locals
  outside the TLS block once). Windows can only be tested in CI (the `windows` jobs): read their `results.txt`.

## CI

`ci.yml`: `cgrc` is the compiler in cgr, built from the previous release by `selfhost/bootstrap.sh` (the release and
its checksums are in `selfhost/bootstrap.txt`); Linux formatting and quick tests, and on Windows the bootstrap and the test
kit with three compilers (MSYS2 ucrt64/gcc, mingw64/gcc, clang64/clang). The compiler in `selfhost/` may only use what
that release understands. `nightly.yml`: everything. When a Windows job fails, the job log and the `results-*` artifact
(`results.txt` of the kit) say which example or test failed and how; fix it, test what can be tested on Linux, push,
and check the next run.
