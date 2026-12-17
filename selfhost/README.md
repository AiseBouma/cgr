# selfhost: parts of `cgrc` written in cgr

An experiment in writing `cgrc` in cgr itself, one part at a time. Every part is a port of the Go code that gives
exactly the same result, checked against the Go version on the whole repository and on many thousands of broken
files. So far:

1. **`cgrfmt`**: the formatter (`cgrc fmt`), with the lexer and the parser it needs: the same output byte for byte,
   the same error messages and the same exit status.
2. **The syntax tree**: the parser builds the tree of `internal/ast` as the Go parser does (with its desugarings: the
   short forms `x := e else { ... }`, multiple declarations, destructuring), and goes on after an error to report up to
   12 errors, at the same places. `astdump` prints it, so it can be compared with the Go parser's tree.

| cgr           | ported from                                   | lines (cgr / Go) |
|---------------|-----------------------------------------------|------------------|
| `lexer.cgr`   | `internal/lexer/lexer.go`                     | 967 / 744        |
| `ast.cgr`     | `internal/ast` (only what the parser fills in) | 967 / 963       |
| `parser.cgr`  | `internal/parser/parser.go`                   | 2123 / 1781      |
| `format.cgr`  | `internal/format/format.go`                   | 1124 / 1080      |
| `cgrfmt.cgr`  | `fmtMain` in `cmd/cgrc/tools.go`              | 109 / 96         |
| `astdump.cgr` | (a test tool; `godump/main.go` is its Go twin) | 494 / 165       |

```sh
cgrc -o cgrfmt cgrfmt.cgr
./cgrfmt [-l] [-w] [file or directory ...]     # without files: standard input to standard output
./compare.sh                                   # compare with cgrc fmt on every .cgr file of the repository
./compare-ast.sh [file ...]                    # compare the trees and errors with those of the Go parser
```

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

## Speed and memory

All 338 files of the repository, one process:

| | time | peak memory |
|-|------|-------------|
| `cgrc fmt -l` (Go) | 0.64 s | 36 to 40 MB |
| `cgrfmt -l` (cgr) | 1.2 s | 63 MB |
| `godump` (Go: lexer, parser, dump) | 0.40 s | 22 to 24 MB |
| `astdump` (cgr: lexer, parser, dump) | 0.90 s | 30 MB |

The cgr versions take about twice as long; they have not been tuned. When `cgrfmt` was first ported it was faster than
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

## Next

The checker (`internal/check` and `internal/types`, about 11,000 lines, by far the largest part) and the code
generator (`internal/codegen`, about 4,500 lines; the runtime stays in C) remain. The tree is ready for them: the next step is to add the fields the
checker fills in and port the checker in parts, starting with the declarations and the types (`internal/types`),
compared again with the Go version (the types it gives every expression, and its error messages).
