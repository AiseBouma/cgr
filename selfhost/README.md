# cgrfmt: `cgrc fmt` written in cgr

An experiment in writing a part of `cgrc` in cgr itself. `cgrfmt` is a port of the formatter (`cgrc fmt`) with
everything it needs: the lexer, the parser (which refuses code with syntax errors, as gofmt does) and the formatter. It
must give exactly what `cgrc fmt` gives: the same output byte for byte, the same error messages and the same exit
status.

| cgr          | ported from                      | lines (cgr / Go) |
|--------------|----------------------------------|------------------|
| `lexer.cgr`  | `internal/lexer/lexer.go`        | 967 / 744        |
| `parser.cgr` | `internal/parser/parser.go`      | 1612 / 1781      |
| `format.cgr` | `internal/format/format.go`      | 1122 / 1080      |
| `cgrfmt.cgr` | `fmtMain` in `cmd/cgrc/tools.go` | 109 / 96         |

The cgr parser only checks the syntax: it gives the first error with the message and position of the Go parser, but
does not build the syntax tree (the Go parser also needs `internal/ast`).

```sh
cgrc -o cgrfmt cgrfmt.cgr
./cgrfmt [-l] [-w] [file or directory ...]     # without files: standard input to standard output
./compare.sh                                   # compare with cgrc fmt on every .cgr file of the repository
```

## How it was checked

- **The repository**: `compare.sh` runs both on every `.cgr` file (337): all the same, including the 15 that do not
  parse (snippets of the manual, a template) and are refused with the same message.
- **Errors**: the 116 programs of `tests/lang/testdata/errors.txt`, and about 43,000 mutants of the repository's files
  (a token removed, inserted, swapped or duplicated, or the file cut off), which reach most of the error messages of
  the lexer and the parser: all the same.
- **Tokens**: the tokens of `lexer.cgr` (kind, position, offsets, text) are those of the Go lexer on every file.

## Speed and memory

Formatting all 337 files of the repository (`-l`, one process):

| | time | peak memory |
|-|------|-------------|
| `cgrc fmt` (Go) | 4.2 to 4.7 s | 40 to 77 MB (it varies with the garbage collector) |
| `cgrfmt` (cgr)  | 1.4 s | 54 MB |

The cgr version is faster, for a reason that has little to do with the languages: the formatter rebuilds the list of
code tokens for each `(` after a name (`tupleType` calls `code()`), which makes it quadratic in the size of a file.
In Go most of the time goes to growing those slices and collecting the garbage; a cgr array that grows reallocates
in place and is freed at once (reference counting), so the same algorithm costs much less. (Giving the slice its
size in advance does not change the cgr time.) Both would gain from computing `code()` once.

## What the port showed about cgr

- **Errors with `Result` and `?` instead of panic and recover.** The Go parser reports an error with a panic, and
  recovers from it to go on at the next statement and to try type arguments (`f<T>(...)` against `a < b`). Here every
  function that can find an error gives a `Result` and every call that can fail ends in `?`, which passes the error
  up; trying type arguments turns an `Err` into going back to the `<`. This reads as clearly as the Go code: the
  costs are a `Result` type on most functions (`Result<bool, string>` where Go returns nothing), an `Ok(true)` at
  their end and a `?` after most calls. Going on after an error, as the compiler does to report several, would be a
  loop that records the `Err` of a statement and skips to the next one. (A first version recorded the error in the
  parser and made every later token the end of the file, so that every loop and call ended: that needed a check in
  every loop up to a `}`, and was harder to follow. Both versions are equally fast.)
- **Structs are references.** The Go parser changes a copy of a token (`t.Kind = GTR`); in cgr that changes the
  token in the list for everyone, so the port makes a new token. Easy to get wrong when porting Go.
- **Strings are characters.** `s[i]` is a character and `s.len()` counts characters, so the lexer works on a
  `[]byte`, and a `byte` cannot be compared with a `char` literal (`b == 'a'`): it uses constants (`const SLASH =
  byte('/')`).
- **Small things**: `a.pop()` gives an `Option` (`truncate` to drop the top of a stack), `break` in a `switch`
  leaves the loop around it (which replaces Go's labelled `break scan`), `private` cannot be a variable name.
- **A compiler bug**: a function of the main program named `same` clashed with a function of the runtime in the C
  code (`cgr_fn_same`); fixed in `cgrc` with this experiment.
- **Formatting quirk** (of both formatters): a map literal with several `key: value` pairs per line gets the first
  column of every line aligned, which looks odd; `lexer.cgr` puts one pair per line.

The cgr sources are about as long as the Go ones, and the code reads much the same. Building `cgrfmt` with `cgrc` takes about 16 seconds (most of it the C compiler).
