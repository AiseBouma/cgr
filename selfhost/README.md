# selfhost: `cgrc` written in cgr

An experiment in writing `cgrc` in cgr itself, one part at a time. Every part is a port of the Go code that gives
exactly the same result, checked against the Go version on the whole repository and on many thousands of broken
files. A program can now be built from start to end with the cgr parts alone (`cgrc.cgr`, see 6), with its packages
and tests (see 7), and that compiler compiles itself; it also serves an editor (see 8) and has the other commands of
`cgrc` (see 9 and 10). So far:

1. **`cgrfmt`**: the formatter (`cgrc fmt`), with the lexer and the parser it needs: the same output byte for byte,
   the same error messages and the same exit status.
2. **The syntax tree**: the parser builds the tree of `internal/ast` as the Go parser does (with its desugarings: the
   short forms `x := e else { ... }`, multiple declarations, destructuring), and goes on after an error to report up to
   12 errors, at the same places. `astdump` prints it, so it can be compared with the Go parser's tree.
3. **The declarations**: the loader (the whole program with the standard library, folder modules, the same errors)
   and the first phases of the checker: the names of all modules, then the fields of the structs, the interfaces and
   the signatures of the functions and methods, with the types (`internal/types`), the instances of generic structs,
   `map<K, V>`, `set<T>` and tuples made from their templates, and the constraints of type parameters. `decldump`
   prints what was declared (every struct with its fields and methods, every function with its C name and types), so
   it can be compared with the Go checker.
4. **The bodies of functions**: constants (evaluated at compile time or at start-up), scopes and
   variables, all statements (switch on values, patterns and enums, range over arrays, strings, maps, sets, channels
   and iterators, select, run, defer) and most expressions and calls (function values, closures with their cells,
   calls of generic functions with the inference of their type arguments, the methods of arrays from `slices`,
   sorting, the methods of Result and of interfaces, type switches and assertions, operators through methods (`+`
   and `<` on `bigint.Int`), methods as values, == on every type, `embed`) and the functions the compiler writes
   for a type (printing with `println` and `%v`, `json.encode` and `json.decode`, ==), and `fmt.sprintf`, `printf`
   and `sscanf` with their formats checked, `db.exec` and the other methods of `sqlite` and `sql` with values for
   their `?`, `w.bindAll`, `hashOf` and `keyCopy`. Then the instances: the bodies of generic functions and of the
   used methods of generic structs (`map<K, V>` and `set<T>` included) for each combination of types, the bodies of
   generics checked against their constraints (`T: Number` with float), and the modules the checker writes, until no
   new ones appear. Last what the code generator needs to know of the whole program: the dispatchers of interface
   methods and the helpers of function values get their callees, impurity spreads through the call graph, the
   pattern switches learn which bound variables may borrow from their subject (`borrow.go`), the functions reached
   from `main` are marked, and the constants computed at start-up are put in order; string literals with a
   translation in a table of the program became calls of `text.literal` on the way. That is the whole checking of
   `cgrc` (the information for an editor is in 8). Then the warnings about translations: a string that is
   translated in one place and used as data in another, and for `-translations` the translations of strings the
   program uses only as data or not at all, and the strings a table has no translation for.
   `bodydump` prints the trace of checking: per function and constant, the kind and type of every expression in the
   order the checker checks them, and the errors where they are found; a function with a construct that is not ported
   yet says so, and is left out of the comparison.
5. **The code generator**: the C of the whole program (`internal/codegen` without the post-processing of `split.go`):
   the declarations of all types, the default values, the functions with their shadow stack and gc checks, every
   statement and expression, run and select with their starters, defer, the wrappers of C functions, the embedded
   files and the start-up. `cgen` loads, checks and generates a program with the cgr parts alone and prints the C with
   the markers of its sections and functions, as `gocgen` does for `cgrc`. The C is the same byte for byte; compiled
   with gcc, `cgen` writes the same C for itself again (see below).
6. **Building**: the line directives, the build settings of extern blocks and the libraries of a program, and the
   build in parts (`split.go`: the C cut into parts that are compiled separately, each part with the declarations it
   needs). `cgrc.cgr` is the compiler command: it loads, checks and generates a program, writes the C file, and
   compiles it in one piece or in parts (at the same time, as many as there are cores), with `-S`, `-run`, `-check`,
   `-g`, `-parts`, `-incremental`, `-o` and `-cc` as `cgrc` has them, and SQLite compiled once into the cache. Its
   caches are those of `cgrc`, with the same keys: a program or part that one of the two compiled, the other one takes
   from the cache. It reports the warnings about translations (with `-translations` also those about the tables) and
   writes the table of a language with `-strings`, as `cgrc` does. The build itself (the C compiler, the caches,
   building in parts, SQLite) is the module `cbuild.cgr`, which `cgrc app` uses too, with the hints of a failed
   build as `cgrc` gives them: on Windows gcc by default, and for OpenSSL and zlib the MSYS2 package of the compiler's
   own environment, or where another MSYS2 environment has the library and how to use its gcc. With `-run` the
   program gets the input and output of `cgrc`, as in Go (with `os.Command.inherit`, which the standard library got for
   this).
7. **Packages and tests**: `pkgs.cgr` is the package manager (`internal/pkgs`): `cgr.mod` and `cgr.sum`, versions and
   minimal version selection, fetching with git into the cache of `cgrc` (with the same hash of the files), replaces,
   and the language versions of `internal/lang`. The loader finds the modules of packages and gives every module the
   language version of its project or package (the reserved words). `cgrc.cgr` has the commands `get` (also `-u`,
   `@version`, `@branch`, `@commit` and `@none`), `test` (as `cgrc test`: `-v`, `-run`, `-timeout`, `-asan`, `-cc`,
   `dir/...`; a test file joins its module, its folder module or its main program, and every test runs in a process of
   its own, stopped after the timeout) and `version`.
8. **The editor**: `check/info.cgr` is `info.go`: while it checks, the checker records every name it resolves (where
   it is used, where it is declared, what it is: the text for hover), at the same places in the checker as the Go
   one, and for completion the names that fit where the editor put a placeholder. `lsp/` is the language server
   (`internal/lsp`), `cgrc.cgr -lsp`: JSON-RPC over stdin and stdout, the diagnostics while you type (a file in its
   program, with the unsaved text of the open files: the loader reads those from an overlay), hover with the comments
   of a declaration, go to definition (also into the standard library), references, highlights, rename, completion,
   the outline, formatting and the code lenses of tests. Reading stdin blocks the thread, so a worker reads the
   messages and passes them on over a link; the main loop takes them in a `select`, together with the timers of the
   checks (a coroutine per timer: a check waits 250 ms after the last change). The checks run in the main loop, so a
   request waits for one, where the Go server answers it meanwhile.
9. **Documentation and bindings**: `doc.cgr` is `internal/doc`: the documentation of a module read from its source
   (the comment at the top, the comment above every declaration, its signature and its whole source). `tools.cgr` has
   the commands `cgrc doc` (`cmd/cgrc/doc.go`: the list of the standard library, a module, a declaration or a method,
   a name looked up in every module, files and folder modules of your own, `-all`, `-src`, `-u`, `-raw`, and `-json`
   written as Go's `json.MarshalIndent` writes it, with the functions the compiler writes itself from
   `check.compilerFuncs`) and `cgrc bindings` (`cmd/cgrc/bindings.go`: `bindings.js` with JSDoc, or `-ts`
   `bindings.d.ts`, from what the checker records for `w.bindAll`). `cgrc fmt` (`-l`, `-w`, `-d`, standard input,
   directories) is there too, with the formatter of `format.cgr`.
10. **Apps**: `app.cgr` is `cgrc app` (`cmd/cgrc/app.go` and `frontend.go`): `new` (both templates, which it takes
   from the repository, the icon drawn and written as PNG, `cgr.mod` and `bindings.js`), `dev` (a build in parts with
   `-O0 -g` into a temporary folder, the app started with the variables of the runtime for the frontend, a scan of
   the files every 300 ms: a change in a `.cgr` file builds and restarts it, one in the frontend makes the page
   reload; with a frontend that has a dev server, that server is installed, started and asked for its address), `build`
   (the frontend first, then the program with `-O2 -s`; for Linux a desktop entry and the icon, for Windows with a
   MinGW-w64 compiler the resources: the icon made into an `.ico` with four sizes, the version information and the
   manifest, compiled with `windres`) and `doctor`. The standard library has no PNG, so `app.cgr` writes it (no
   filter, compressed with `gzip.compress` in the zlib format) and reads it (8 bits per channel, not interlaced: the
   PNG files the templates and image programs make). Ctrl+C and a request to end are caught as in Go, with
   `os.stopSignals()`, which the standard library got for this (SIGINT and SIGTERM on Unix, the console events on
   Windows): `cgrc app dev` stops the app and the dev server and says "stopped". The app has the input and output of
   `cgrc app dev`, as in Go (`os.Command.inherit`); on Unix the dev server also runs under a small shell that stops it
   when `cgrc app dev` has gone in another way (killed).

| cgr           | ported from                                   | lines (cgr / Go) |
|---------------|-----------------------------------------------|------------------|
| `lexer.cgr`   | `internal/lexer/lexer.go`                     | 968 / 744        |
| `diag.cgr`    | `internal/diag` (the positions)               | 14 / 120         |
| `ast.cgr`     | `internal/ast`                                | 1083 / 963       |
| `parser.cgr`  | `internal/parser/parser.go`                   | 2124 / 1781      |
| `format.cgr`  | `internal/format/format.go`                   | 1124 / 1080      |
| `cgrfmt.cgr`  | `fmtMain` in `cmd/cgrc/tools.go`              | 109 / 96         |
| `astdump.cgr` | (a test tool; `godump/main.go` is its Go twin) | 495 / 165       |
| `types.cgr`   | `internal/types`                              | 806 / 709        |
| `load.cgr`    | `internal/load/load.go` and the tables of `internal/std` | 1003 / 632 |
| `pkgs.cgr`    | `internal/pkgs/pkgs.go` and `internal/lang`   | 867 / 754 + 100  |
| `check/`      | `internal/check`: the declaring phases, the bodies of functions, the instances, the finishing of the program and the information for an editor (all but the test aids of `selfhost.go`) | 12290 / about 10,800 |
| `decldump.cgr`| (a test tool; `check.DeclDump` and `godecl/main.go` are its Go twin) | 184 / 237 |
| `bodydump.cgr`, `cmptrace.py` | (test tools; `check.BodyDump` and `gobody/main.go` are the Go twin) | 41 + 92 / 110 |
| `codegen/`    | `internal/codegen`: `codegen.go`, `foreign.go`, `primitive.go` (not `split.go`) | 4132 / 3828 |
| `cgen.cgr`, `cmpc.py` | (test tools; `gocgen/main.go` is the Go twin) | 42 + 98 / 39 |
| `codegen/split.cgr` | `internal/codegen/split.go`, `LineDirectives`, `LibsFor` and `ForeignBuild` | 1184 / about 870 |
| `cgrc.cgr`    | the command in `cmd/cgrc` (`main.go`), `cgrc get` and `cgrc test` (`tools.go`) | 922 / about 600 |
| `csplit.cgr`  | (a test tool; `gosplit/main.go` is its Go twin) | 37 / 38 |
| `check/info.cgr` | `internal/check/info.go` (and the hooks in the checker) | 664 / 518 |
| `lsp/`        | `internal/lsp` (`server.go`, `analyze.go`, `features.go`, `document.go`) | 1274 / 1138 |
| `infodump.cgr`, `compare-lsp.py` | (test tools; `goinfo/main.go` is the Go twin of `infodump`) | 66 + 232 / 57 |
| `doc.cgr`     | `internal/doc/doc.go`                          | 414 / 372        |
| `tools.cgr`   | `cmd/cgrc/doc.go`, `cmd/cgrc/bindings.go` and `cgrc fmt` (`tools.go`) | 878 / 589 + 130 |
| `cbuild.cgr`  | `cmd/cgrc/cbuild.go` (with the hints for Windows) and `internal/sqlite3.Object` | 701 / about 540 |
| `cbuild_test.cgr` | (tests of the hints for Windows with MSYS2, on a made-up Windows host; of the build cache, of builds in parts (also of extern blocks) and of every example in parts, with AddressSanitizer; run by the nightly) | 336 / - |
| `app_test.cgr` | (tests of `cgrc app` inside: what `dev` counts as a change, the icon and version of a Windows program; run by the nightly) | 49 / - |
| `pkgs_test.cgr` | (tests of `pkgs.cgr` inside: language versions, comparing versions, reading and writing `cgr.mod`; run by the nightly) | 105 / - |
| `load_test.cgr` | (tests of `load.cgr` inside: the message tables of the standard library and the ids it uses, filling the module `text`, the language version of a project; run by the nightly) | 123 / - |
| `types_test.cgr` | (tests of `types.cgr` inside: every shape has its own row of rules; run by the nightly) | 19 / - |
| `app.cgr`     | `cmd/cgrc/app.go` and `frontend.go` (with PNG and ICO, which Go takes from its library) | 1492 / 1088 |
| `compare-app.sh`, `peresources.py` | (test tools) | 242 + 72 / - |

```sh
cgrc -o cgrfmt cgrfmt.cgr
./cgrfmt [-l] [-w] [file or directory ...]     # without files: standard input to standard output
./compare.sh                                   # compare with cgrc fmt on every .cgr file of the repository
./compare-ast.sh [file ...]                    # compare the trees and errors with those of the Go parser
./compare-decl.sh [file ...]                   # compare the declarations and errors with those of the Go checker
./compare-body.sh [file ...]                   # compare the checking of the bodies with that of the Go checker
./compare-c.sh [file ...]                      # compare the C with that of the Go code generator
./compare-split.sh [file ...]                  # compare the line directives, build settings and parts
./compare-pkgs.sh                              # compare cgrc get and builds with packages (git repositories on disk)
./compare-test.sh [directory ...]              # compare cgrc test on testdata/cgrtest and the directories
./compare-strings.sh [program ...]             # compare the warnings about translations and -strings
./compare-info.sh [file ...]                   # compare the names the checkers record for an editor
./compare-lsp.py [-edit] cgrc scgrc file ...   # compare the answers of the two language servers
./compare-doc.sh                               # compare cgrc doc and cgrc bindings (CGRC=, SCGRC=)
./compare-app.sh [-dev]                        # compare cgrc fmt and cgrc app (-dev: also app dev, on Xvfb)
cgrc -o scgrc cgrc.cgr                         # the compiler in cgr; then: ./scgrc [-run] program.cgr
```

## Building without Go

The port needs no checkout of the repository: the standard library, `runtime.h`, SQLite and the templates of `cgrc
app` are embedded in it (the files that `cmd/cgrc` embeds with `go:embed`) and written once into the cache, in
`root/<hash>` (`CGR_ROOT` still takes them from a checkout, to work on them without building the compiler again).

`bootstrap.sh` builds it without Go, from the release named in `bootstrap.txt` (now 0.9.1), as Go and Rust build
themselves with their previous release:

```sh
selfhost/bootstrap.sh [output]       # default: selfhost/cgrc; CGRC0=<cgrc> instead of the download
```

1. It downloads that release once (the bundle for Linux or Windows), checks its SHA-256 against `bootstrap.txt`, and
   its `cgrc` builds `cgrc.cgr`: stage 1, compiled with the standard library and the compiler of the release.
2. Stage 1 builds `cgrc.cgr` again: stage 2, the result, with the standard library of the checkout embedded and the
   fixes since the release.
3. Stage 1 and stage 2 must write the same C for `cgrc.cgr`: a compiler that compiles itself right reaches this
   fixed point at stage 2. (Stage 3, built by stage 2, is the same program, byte for byte.)

With `-incremental` it takes 2.5 minutes on 4 cores. CI (`ci.yml`) builds its `cgrc` this way on every push: on Linux
for the tests of the language and the standard library, and on Windows with each of the three compilers for the test
kit (`windows/makekit.sh` with `CGRC=`). Go is still used there for its own code (gofmt, vet, its unit tests) and to
check that the compiler in cgr writes the same C for itself as the compiler in Go, until the Go code is removed.

**The rule this brings:** the compiler (`selfhost/`) may only use what the release in `bootstrap.txt` understands. A
new feature of the language, a new function of the standard library or a fix in the compiler can be used in the
compiler itself only after a release has it and `bootstrap.txt` names that release. (A program from the build cache
gets the right to run with the command `chmod`, because 0.9.1 has no `os.chmod`.) The rest of the repository, the
standard library included, can use what the checkout has: stage 2 compiles it.

## How it was checked

- **The repository**: `compare.sh` and `compare-ast.sh` run both versions on every `.cgr` file (338): all the same,
  including the 16 that do not parse (snippets of the manual, a template).
- **Errors**: the 118 programs of `tests/lang/testdata/errors.txt`, and about 105,000 mutants of the repository's files
  (a token removed, inserted, swapped, duplicated or replaced, or the file cut off), which reach most of the error
  messages of the lexer and the parser, and the recovery after an error (one in seven has more than one error):
  the same trees, the same errors.
- **The tree**: `godump` prints every field of every node that the Go parser fills in, by reflection, so a field the
  port forgets or fills in differently shows up as a difference.
- **Tokens**: the tokens of `lexer.cgr` (kind, position, offsets, text) are those of the Go lexer on every file.
- **Declarations**: `compare-decl.sh` takes every `.cgr` file of the repository as the main file of a program (366,
  with the whole standard library each time; a test file without `main` gives an error, which is compared too): all
  the same. Also the programs of `errors.txt`, 38 small programs written to reach the errors of the declaring
  phases and the loader (map keys, constraints, unions that contain themselves, cycles of imports, folder modules, C
  functions, ...), and 15,000 of the mutants (k1, m1, k4). The Go side is `check.DeclDump`, which runs the same phases of
  the Go checker and prints its result in the same form.
- **Bodies**: `compare-body.sh` compares the traces of the two checkers per function and constant (the Go checker
  writes its trace when `check.BodyDump` turns it on; otherwise it costs one test of a nil pointer per expression). On
  the 366 files of the repository (each with the whole standard library, the instances of generics and the modules
  the checker writes) 271,000 functions and constants are compared, all the same, none skipped. The same on the
  programs of `errors.txt`, the 118 error programs written earlier and the test programs of the port (226,300
  compared), errors included. (What `w.bindAll` records for `cgrc bindings` is not in the trace: see below.) A program without
  errors ends its trace with what finishing it decided: per function its C name, impurity, reachability and callees,
  the methods behind each dispatcher, the borrowing in each pattern switch, the order of the constants computed at
  start-up and the string literals that a table can translate.
- **C**: `compare-c.sh` compares the C of the two code generators per function and per section (except the runtime,
  which is `runtime.h` itself, and the absolute paths of the first line). On the 369 files of the repository 11,502
  functions and sections are compared, and on the 256 test programs of the port 1,017: all the same, none skipped.
  Then the bootstrap: `cgen` compiled by `cgrc` writes the C of `cgen.cgr` (12 MB); gcc compiles that C into a
  second `cgen`, which writes exactly the same C for itself, and the same C as Go for the other programs. Programs
  compiled from its C (`basics`, `closures`, `generics`, `workers`, `defer`) give the expected output.
- **Building**: `compare-split.sh` gives the C of a program (from `gocgen`) to `gosplit` and `csplit`, which print the
  C with its line directives, the build settings and every part of a build in parts: the same for all 374 programs of
  the repository and the 19 test programs with embedded files. Then the compiler `cgrc.cgr` (`scgrc`, without the
  build cache): all 70 examples with an `.out` give that output with nothing left alive, built in one piece and in
  parts (the webview examples on Xvfb); `scgrc -check` gives the same messages and exit status as `cgrc -check` on
  249 error programs. The keys of its caches are those of `cgrc`, which also shows that the C files it writes are the
  same. And the bootstrap: `scgrc` built by `cgrc` compiles `cgrc.cgr` (in parts) into a second `scgrc`, which writes
  exactly the same C for itself, the C that `cgrc` writes too; the third one built that way compiles and runs programs.
- **Packages and tests**: `compare-pkgs.sh` runs the scenario of `testPackages` (tests/cgrc) and more with both compilers, with git
  repositories on disk standing in for `example.com` and fixed commit dates (so both get the same commits): `cgrc get`
  of a tag, a commit (also by a short hash), a branch, `-u` and `@none`, minimal version selection between two
  packages, a build into an empty cache, a moved tag, a replace by a directory, the files of a package that import each
  other, the errors (no `cgr.mod`, a package that is not required, a missing file, a bad version or path, a repository
  that is not there) and the language versions (`try` as a name in a `cgr 0.8` project, a project too new): the same
  output, exit codes, `cgr.mod` and `cgr.sum` (with the hashes of the files) in all 27 steps. `compare-test.sh` runs
  `cgrc test` of both on `testdata/cgrtest` (tests that pass, fail, panic, exit, are skipped or time out, a module, a
  folder module, a main program, a test file on its own, wrong signatures, compile and syntax errors) with several
  flags, and on `tests/lang`, `tests/std`, `designer/codegen` and `designer/project`: the same output, times aside.
- **Translations**: `compare-strings.sh` runs `-check`, `-translations` and `-strings` for four languages on
  `testdata/translations` (the program of `TestTranslations` with more cases: strings used as data, a translation
  that is not used, escapes and non-ASCII text in the table), `examples/i18n` and the login example of the Designer:
  all 18 runs give the same output. `-check` of both on the 82 examples and main programs of the repository and on 237
  error programs: the same warnings and errors.
- **The editor**: `compare-info.sh` compares the names the two checkers record (place, declaration, kind and the
  text for hover) for every `.cgr` file of the repository, a file with `main` as a program and another one as a module
  on its own: all 395 the same, 26,000 names for a small program with the standard library. `compare-lsp.py` starts
  `cgrc -lsp` and `scgrc -lsp` side by side, opens a file in both and asks the same questions at many places (at the
  start, in the middle and after names): hover, definition, references, highlights, prepareRename, rename (also to an
  invalid name), completion, the outline, formatting and code lenses, and compares the answers and the diagnostics.
  On the 334 files of the repository (outside `selfhost`) 54,092 answers, on 237 error programs 8,460, and with
  `-edit` (each file changed without saving into four broken versions, with the diagnostics and answers after each)
  14,406 on 98 examples and Designer files: all the same. `compare-lsp-project.py` runs a session on a project
  (`testdata/lsp`) with a new unsaved file in a folder module, errors in other files, a file the program does not
  import and closing a file: the same diagnostics after every step, and the same answers at every name. Not the same:
  the files of the standard library that go to definition writes are not made read-only (the standard library cannot
  yet change the permissions of a file), and Go's `%q` in the hover of a string constant knows from the Unicode
  tables which characters are printable, where the port knows the usual ones that are not.
- **Documentation and bindings**: `compare-doc.sh` runs `cgrc doc` and `cgrc bindings` of both and compares standard
  output, standard error and the exit code: every module of the standard library (as such, `-all`, `-all -u`, `-src`,
  `-raw` and `-json`), every declaration and method in it (also with `-src`), the whole `-json` of the standard
  library, names without a module, in another case or misspelt (the suggestions), every `.cgr` file of the examples,
  the Designer and the port, folder modules, and `cgrc bindings` (JavaScript and TypeScript) of the 7 programs that
  use `w.bindAll`, with mistakes and `-h`: all 2,155 the same. Not compared: a program that does not exist, which the
  loader reports in the words of cgr's `os`.
- **fmt and apps**: `compare-app.sh` runs `cgrc fmt` of both on every `.cgr` file of the repository (formatted, `-l`,
  `-d` and from standard input), on directories, with `-w` on a copy of the examples with an unformatted and a broken
  file, and `cgrc app`: `new` with both templates, a title, wrong names and flags (the projects the same file for
  file, the icon pixel for pixel: the PNG files differ, since the compression does), `build` for Linux (the files in
  `build/`), for Windows with `x86_64-w64-mingw32-gcc` (the resources of the program read back from it: the icons by
  their pixels, the icon group, the version information and the manifest), of a Vite project (`npm install`, the
  build of the frontend and its `dist/`), `doctor` (also for MinGW and a missing compiler), and `dev` on Xvfb: the
  first build, a change in a `.cgr` file, a change in the frontend, a syntax error and its fix, and that the app has
  stopped after `cgrc app dev` was stopped; and the hints of a failed build (a compiler that is not there, a program
  with OpenSSL and zlib built with the MinGW-w64 cross compiler, which has neither). All 1,675 the same (and the dev
  session, up to "stopped" after SIGTERM). The hints that depend on MSYS2 on
  Windows are tested in `cbuild_test.cgr` (`cgrc test cbuild_test.cgr`) with MSYS2 installations in a temporary
  folder. Porting them showed that the port named the compiler as given where `cgrc` names its full path.
- **On Windows** (the workflow `selfhost`, before CI built the port with `bootstrap.sh`): with the three compilers of the
  Windows CI (MSYS2 ucrt64 and mingw64 with gcc, clang64 with clang), the `cgrc.exe` of the test kit compiles
  `cgrc.cgr` into `scgrc.exe` (1.5 minutes with clang, 4.5 and 7 with gcc), which compiles `cgrc.cgr` in 3 to 4
  seconds into the same C as `cgrc.exe` (619,094 lines, apart from `#line`); then the whole Windows test kit runs with
  `scgrc.exe` in the place of `cgrc.exe`: the examples, `wintest`, `cgrc test`, `cgrc app` (new, doctor, a release
  build with the icon and the version information, a Vite project), the GUI Designer's tests and its app build, builds
  in parts, C libraries, `cgrc fmt` and `cgrc doc`. 100 passed, 0 failed, with each compiler. The first runs showed
  that Go's `cgrc` writes the files of the program with `\` on Windows (`lsp\server.cgr` in the file table of runtime
  messages and in comments; the std files stay `std/os.cgr`): the port keeps `/` inside and shows the names as Go does.
  It also takes the paths from the command line and `CGR_ROOT` with `\`, puts its cache in `%LocalAppData%\cgr` and
  counts the cores with `NUMBER_OF_PROCESSORS`.
- **Derived functions**: printing, JSON and == are cgr code that the checker writes per type (one module per type,
  with a function per type it contains), so the port writes the same text as cgrc, character for character; since
  `check.BodyDump` runs the instance phases too, the comparison covers the bodies of those modules.
- **A bug found on the way**: porting the pre-pass that moves captured variables into cells showed that cgrc
  forgot the cells of a function literal inside the initial value of a variable that goes into a cell itself
  (`unknown name '#cell4_y'`); fixed in cgrc for 0.9.1, and the port does the same.
- **And a second one**: porting the check of generics against their constraints showed that cgrc mostly skipped it
  in a module with several generics. With `go 1.21` in `go.mod` a Go loop variable is shared by the closures made in
  the loop, so each closure saw the last generic of a Go map, which one depending on the run. The port (where a
  closure captures the value) found the error that cgrc missed; the fix for cgrc is on its own branch, for 0.9.1.
- **Two more in the code generator**: compiling `cgen` stopped with an error of the C compiler (`_t66 undeclared`):
  in a function without calls of the standard library cgrc left out every line of C that contained `_ucF`, also the
  line that made the string literal `"cgr_ucall = _ucF;"` of the port. And the comparison showed that the first
  statement of a function sometimes got a superfluous `cgr_gc()`: the flag for it was left set by the code written
  before the function, so a function's C depended on what came before it. Both are fixed in cgrc for 0.9.1.

## Speed and memory

All 338 files of the repository, one process:

| | time | peak memory |
|-|------|-------------|
| `cgrc fmt -l` (Go) | 0.64 s | 36 to 40 MB |
| `cgrfmt -l` (cgr) | 1.2 s | 63 MB |
| `godump` (Go: lexer, parser, dump) | 0.40 s | 22 to 24 MB |
| `astdump` (cgr: lexer, parser, dump) | 0.90 s | 30 MB |

One program (`examples/basics.cgr` with the whole standard library, about 14,000 lines), loading and declaring:

| | time | peak memory |
|-|------|-------------|
| `godecl` (Go) | 0.06 s | 19 MB |
| `decldump` (cgr) | 0.18 s | 37 MB |

The whole compiler on itself (`cgrc.cgr` with the standard library, `CGR_TIME=1` shows the steps; the best of five runs,
taken in turns on the same machine):

| | `-check` | `-S` (31 MB of C) | peak memory (`-check`) | peak memory (`-S`) |
|-|----------|-------------------|------------------------|--------------------|
| `cgrc` (Go) | 0.33 s | 0.71 s | 75 MB | 215 to 250 MB |
| the port, before tuning | 2.6 s | 3.7 s | | 520 MB |
| the port, now | 0.36 s | 0.61 s | 107 MB | 217 MB |

(The first two rows were measured when the C was 27 MB.) The port loads (reads and parses) in 0.13 s where `cgrc`
takes 0.11 s, and checks in 0.22 s against 0.21 s; it generates the C in 0.17 s against 0.21 s, and writes it in
0.08 s against 0.13 s.

What the tuning was, measured with callgrind (`valgrind --tool=callgrind`, and the port's C compiled with `-O2 -g` for
the lines): about two thirds of the time went to the memory manager, the flush most of all. Each of these changes made
the same C and helped every cgr program, not only the port:

- `strings.index`, `split`, `count`, `hasPrefix` and the like searched character by character; they now search the
  bytes in C, and `strings.indexFrom` (new) goes through a long text without cutting it up (a quarter less time).
- Every evaluation of a string literal made a new string, as did every zero value of string: a quarter of all 8.4
  million objects. A literal is now made once per thread and kept (19% fewer instructions).
- When an object went away, the objects it supported were detached and examined again with everything below them,
  also when another array held them; now they try that other parent first.
- Four comments of the runtime had letters outside ASCII, so the C was not ASCII and every `s[i]` in the port's
  `lineDirectives` walked a cursor through the 27 MB.
- The port no longer frees the program and the checker object by object at the end (as `cgrc` does not): it ends
  with `os.exit(0)`, which saved a fifth of the time of `-check`.
- The checker's stack is mostly 32 to 128 entries deep, too deep for the direct free (which scans the stack), so most
  objects that went away waited for the flush and went through all of it: detached, looked for from anchors, buried.
  The flush now frees at once a candidate that has neither a root (it has just marked them all) nor a parent; the scan
  of the direct free stops at 16 entries instead of 32, as a deeper scan cost more than the flush it saved; and the
  function every such drop goes through no longer has the rare paths inlined (14% fewer instructions, 6% less time:
  the rest is memory traffic).
- Fewer objects: nodes share one `types.NO_TYPE` until they are checked (it was an empty `types.Type` with two empty
  arrays per node); a field selector no longer tries `strings.atoi` on the name, whose failure made a translated
  message; tokens of one character share their text. Three changes to the compiler itself, which every cgr program
  gets: `string(b[i..j])` makes the string without the array `b[i..j]`, `x == E.V` for a variant without fields
  compares the tag without making `E.V`, and a chain of `+` on strings makes one string instead of one per `+`; also
  `text.fill` (the messages of the standard library) makes one string, not two per character, and `strings.itoa` is
  written in C (one string, not two arrays and a string). Then a block shares one empty scope until it declares a
  name, and a string literal without escapes is made straight from the source.
- The default value of an enum whose first variant holds nothing that can change is one shared object per thread
  (a change to the compiler): every `ast.Ident` and `ast.Selector` gave its `lit` and `bound` a new `Expr.Nil`, and so
  on through the tree (9% fewer instructions, 14% less memory).
- A token is a primitive (a value): the tokens of a file are one array, with their texts in a second one
  (`lexer.Tokens`), instead of an object per token (5% fewer instructions for `-check`). On the way this showed that
  the hash index of the parents of an object made adding and removing slow when one array held the same object in
  many elements (all those entries were equal): filling an array with one string literal took quadratic time. The
  index now keeps such entries in a chain (a change to the runtime).
- `s += t[i..j]` appends from `t` without making the string `t[i..j]` (a change to the compiler; `lineDirectives`
  copies the C line by line that way), and the removal of the unused bookkeeping (`_ucF`, `_spF`) from the C of a
  function looks only at the lines that name it, instead of splitting every function into lines and joining them
  again (5% fewer instructions for `-S`). And `E.V` for the first variant without fields of such an enum is the
  shared default too (a change to the compiler; `ast.Expr.Nil` is returned everywhere, 2% fewer instructions).
- Objects made for nothing in the checker and the parser: `c.try(c.stmt(s))` boxed the result of every statement to
  pass it (now a switch on it), `var t types.Type` made an empty Type that was assigned right after (now the shared
  `types.NO_TYPE`), `hasOperators` made an array of six names per call, and `validUint` checked every integer
  literal with bigints (now in a uint): 5% fewer instructions for `-check`.
- The C is written into a `strings.Builder` (new in the standard library): `Gen.line` adds the indentation, the line
  and its end to it, and `lineDirectives` copies the lines into one with `addPart`, instead of a string per line and
  a join at the end (4% fewer instructions for `-S`, 23 MB less memory); the line markers are read in place.
- A change to the runtime: when an object lost its support and only an older array or object still held it (levels
  count down with the allocations, so an older holder has a higher level), the object and its whole subtree were
  detached and attached again. Each switch of the checker to another module rebuilt that module's syntax tree, a
  third of the work of the flush. The runtime now checks the holder's chain of supports and links the object at once
  (28% fewer instructions for `-check`, 20% for `-S`). Together 8.7 to 3.8 billion instructions for `-S`.
- A new object stored in a field of an older one is linked to it at once, instead of when the variable that held it
  lets go (a change to the runtime, 4% fewer instructions); the basic types of the port are constants, so they are
  shared and kept instead of made per use.
- A value of an enum holds only the objects of its own variant, and the fields of the variants share their memory (a
  C union; changes to the compiler): a syntax tree node is one variant of dozens, so the memory manager visits fewer
  fields and the tree takes 30% less memory (152 to 107 MB for `-check`, 16% less time).
- The structs of the port that hold only numbers (`ast.FmtVerb`, `ast.Break`, `ast.Continue`, `pkgs.Lang`,
  `lsp.Position`) are primitives, values without an object each. That showed a bug in the checker (an `Option<P>`
  above the declaration of the primitive `P` made C that did not compile), fixed in 0.9.1.
- The lexer looks up the text of a kind of token in an array instead of a map, and reads names, comments and spaces
  without a call per byte (3.2% fewer instructions for `-check`). For `-check` of itself the port now runs 1.46
  billion instructions, from 1.95 before the last four changes.

In the port itself, `lineDirectives` and the indentation of the C lines make fewer strings. What is left is spread
more evenly: the flush and freeing objects (a quarter), allocating them (a tenth), and the program itself.

The smaller programs above take about twice as long in cgr; they have not been tuned. When `cgrfmt` was first ported it was faster than
`cgrc fmt` (1.4 s against 4.5 s), for a reason that had little to do with the languages: the formatter rebuilt the list
of code tokens for each `(` after a name, which made it quadratic in the size of a file. In Go most of that time went
to growing slices and collecting the garbage; a cgr array that grows reallocates in place and is freed at once
(reference counting). The port showed the problem, and both formatters now compute the list once (`cgrc fmt` in 0.9.1).

## What the port showed about cgr

- **Errors with `Result` and `?` instead of panic and recover.** The Go parser reports an error with a panic, and
  recovers from it to go on at the next statement and to try type arguments (`f<T>(...)` against `a < b`). Here every
  function that can find an error gives a `Result` and every call that can fail ends in `?`, which passes the error
  up. Going on after an error is a function `recover` that takes the `Result` of a statement or declaration, records
  its error and skips to the next one; trying type arguments turns an `Err` into going back to the `<`. When there are
  too many errors, a special error passes up through everything, as Go's `TooMany` panic does. This reads as clearly
  as the Go code: the costs are a `Result` on most functions and a `?` after most calls.
- **A syntax tree as enums of structs.** Go has an interface `Expr` with a pointer type per node, and a type switch to
  look inside. In cgr an `enum Expr` has one variant per node, `Binary(n Binary)`, and a `switch` binds the struct:
  `case Binary(b): ... b.x ...`. As structs are references, the checker can fill in a node wherever it is, as in Go.
  The first variant is `Nil` (no expression), which is also the default value; a missing type or block is an
  `Option`. The switch must name every variant or have a `default`, so a forgotten kind of node is a compile error,
  where Go gives nil or a panic at run time. The cost is a `switch` where Go writes `x.(*ast.Call)`, and functions
  that Go does by reflection (copying a tree, finding a name in it) are written out per node (150 lines).
- **Structs are references.** The Go parser changes a copy of a token (`t.Kind = GTR`); in cgr that changes the
  token in the list for everyone, so the port makes a new token. Easy to get wrong when porting Go.
- **Strings are characters.** `s[i]` is a character and `s.len()` counts characters, so the lexer works on a
  `[]byte`, and a `byte` cannot be compared with a `char` literal (`b == 'a'`): it uses constants (`const SLASH =
  byte('/')`).
- **Small things**: `a.pop()` gives an `Option` (`truncate` to drop the top of a stack); `break` in a `switch`
  leaves the loop around it (which replaces Go's labelled `break scan`); keywords cannot be names (`private`, `worker`,
  `type`: the fields are `priv`, `isWorker`, `typ`), nor can the names of standard modules (`flag`, `bytes`) for a
  function; `Option<T>.None` is not an expression (write `var x Option<T>`); there is no `?:` (the Go code has none
  either); `int(u)` of a large `uint` saturates, so the bits of a literal above 2^63 are computed in an `int`, which
  wraps.
- **Two compiler bugs**: a function of the main program named `same` clashed with a function of the runtime in the C
  code (`cgr_fn_same`); fuzzing `cgrc -check` with the mutants found that assigning to a function (`f = 1`) crashed
  the checker. Both are fixed in `cgrc` (0.9.1).
- **Formatting quirk** (of both formatters): a struct literal with several `key: value` pairs per line gets the first
  column of every line aligned, which looks odd (`body:  x` after `value: y` on the line before); the code here is
  written so that it does not happen.

The cgr sources are about as long as the Go ones, and the code reads much the same. Building `cgrfmt` or `astdump` with
`cgrc` takes about 40 seconds, most of it the C compiler (half that before the parser built the tree).

## The checker in cgr

- **No global variables.** Go's `internal/types` keeps the instances of `Option<T>`, `[]T` and the other composite
  types in package variables, so that every type exists once and types can be compared with `==`. cgr has no globals,
  and `==` compares contents, so a `Universe` holds those tables (the checker passes it around), and every type gets
  a number when it is made: two types are the same type when their numbers are (`t.is(u)`). Maps that Go keys by a
  pointer (the instances of a generic, the methods of a struct) are keyed by those numbers.
- **`any` and pointers to the checker's own types** become numbers or indexes: a module's scope is found by the module's
  number, an instance of a generic struct names its generic by number.
- **Fields the checker fills in** are ordinary fields of the tree (`Param.t`, `FuncDecl.cName`, ...): their default
  value (a type with number 0) stands for Go's nil.
- **Copying a declaration** for an instance of a generic is the built-in `clone()`, where Go needs a reflection-based
  `ast.Clone`.
- **`Pos` has a file number**, so that a position is still a value of three numbers; the names of the files are in a
  list of the loader.
- **`panic` and `recover` become `Result` again**, as in the parser: `try` takes the `Result` of a declaration and
  records its error. Where Go restores the checker's state in a `defer`, the cgr code saves it, runs the step,
  restores, and then passes the error on.

- **The checker changes the tree as it goes** (a method call becomes a call with the receiver as its first argument,
  `{...}` becomes a literal of the expected type, `a == b` on an enum compares the tags). In cgr the nodes are structs,
  which are references, so that works the same way: `e.args = ...` on the `Call` inside an `Expr` changes the tree.
  An `Expr` gets its type in a field `t` of every kind of node (`typeOf`, `setType`), where Go has a `Base` struct.
- **Rewriting the tree** (the cells of captured variables): Go's `ast.Rewrite` walks every node by reflection and
  keys the uses to replace by their pointers; the port has a `Rewriter` that knows the fields of every kind of node,
  and marks the uses (`Ident.cell`) and declarations (`VarDecl.boxed`) to replace on the nodes themselves. Note that
  `clone()` copies deeply: moving the statements of a block takes a loop, not `list.clone()`.
- **A constant's value** is an enum (`CInt`, `CFloat`, `CBool`, `CChar`, `CStr`) where Go uses `any`; a set of them
  (duplicate keys in a map literal) is keyed by a text per value.

## Next

`cgrc` is complete in cgr: the compiler, packages, `cgrc test`, the translation options, the language server, and the
commands `fmt`, `doc`, `bindings` and `app`, with the hints that `cgrc` gives on Windows, and the port passes the whole
Windows test kit with all three compilers. Ctrl+C in `cgrc app dev` stops the app and the dev server on Windows too,
with `os.stopSignals()`, new in the standard library; a `cgrc app dev` killed outright (`taskkill /F`) still leaves
them running there, as Go's does. With `-run` and in `cgrc app dev` the program has the input and output of `cgrc`
(`os.Command.inherit`, also new), so the port now behaves as `cgrc` in these too. The port is now about as fast as
`cgrc` on itself: 10% slower for `-check`, 15% faster for `-S` (see "Speed and memory"). The shadow stack turned out not to be the cost it seemed:
it was the flush that the deep stack sent every object through; and fewer objects helped most (several of the changes
for that were to the compiler itself, so every cgr program has them). The runtime stays in C.
