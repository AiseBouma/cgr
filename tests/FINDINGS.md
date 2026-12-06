# What the extensive tests found

The suites in `tests/lang`, `tests/std` and `tests/sql` and the fuzzers in `tests/fuzz` (see their READMEs) found these
bugs; all are fixed, and the test that found each one stays. Where cgr differs from Go on purpose, the generators of the
vectors say so.

## The language, the compiler and the runtime

1. **Stack overflow** was a segfault that stopped the whole program, also in a coroutine (with its C stack of 256 KB
   that is some thousands of calls). It is now a panic of that coroutine or worker: `stack overflow: too deep a
   recursion` (its deferred calls run, its memory is freed, `done` gets the `Err`); in `main` it stops the program with
   exit code 2. Linux x86-64 and ARM64 (checked under qemu); on Windows it still stops the program.
2. `m.keys()` (and so `range` over a map) gave the map's own struct keys: changing one corrupted the map.
3. A `switch` on a `uint` refused a case above `MAX_INT` (`case 18446744073709551615:`).
4. Any method of a `Result<Option<T>, E>` (`or`, `isOk`, ...), the type of `queryRow` in `sql` and `sqlite`, failed to
   compile with errors inside the standard library; now only `ok()` is refused, with a message that says why.
5. A non-ASCII letter in a name was reported as its first byte in Latin-1 (`'Ã'` for `ö`).
6. `cgrc fmt`: the `}` of a block after a condition over two lines went one tab too far (some files of the standard
   library had it); a function literal on a continued line one tab too little; `func() { ... }()` at the start of a
   statement after a literal became `} ()`; `[](string, int){...}` became `[](string, int) { ... }`.

The fuzzers (4500 broken programs through `cgrc -check`, `cgrc fmt` and the C compiler; 9000 random integer
expressions as constants and at run time) found nothing.

## The standard library

7. **Numbers after a window opened**: GTK sets the locale of the user, after which, under `nl_NL` or `de_DE`,
   `strings.atof("1.5")` was an error and `fmt`, `println` and `json.encode` wrote `1,5` (invalid JSON).
8. `fmt` now follows Go's `fmt` in the details (2700 formats compared): `%+v` of a number has no sign; `%.3v` of a
   float is `%.3g`; `%#g` keeps its zeros (glibc gave `1.e+03` for `%#.3g` of 999.9999); `%.8U`; `%#U` only adds a
   character that can be seen; `%q` writes U+00A0, U+200B, U+FEFF and the like as ` `; zero padding of `%#08x`
   (`0x000000ff`), `%O`, `%#o` and of text (`%05s`, `%05t`, `%05c`); `%+.0d` of 0.
9. `json`: numbers are written as Go and JavaScript write them (`1000000`, not `1e+06`); U+2028 and U+2029 are escaped;
   `-0` reads as -0.
10. `time.parse` with a month or weekday name panicked when a longer name was tried near the end of the text
    (`"2023-11-14 November"` with `MMMM`).
11. `time`: a moment outside 1677–2262 wrapped around silently (`parseUTC("yyyy-MM-dd", "3000-01-01")` gave 1830, a
    database date 9999-12-31 the year 1816). Now `parse` gives an error and the constructors the first or last moment.
12. `strings.atof("1e309")` gave `+Inf`; now an error, as in Go.
13. `strings`: `fields` did not split at non-ASCII white space; `equalFold` thought σ and ς differ; the lower case of
    İ was ı; Ǆ ǅ ǆ (and the other digraphs and some letters of Latin Extended-B, Greek and Cyrillic) had no case.
14. `http`: a panic in a handler closed the connection without an answer (now `500`); a header value with a line
    break was written as it was (two Set-Cookie values joined with `\n` broke the answer; headers could be injected);
    the client took `100 Continue` for the answer, and a space in a URL broke the request line.
15. `url`: a `+` in the user or password became a space; hosts with a space or `<>"{}|\^` and the port `+80` were
    accepted.

## Database (`sql`, the round before)

16. `?` inside `E'...'` strings, `$tag$` bodies and nested comments became a value; MariaDB `TIME(n)` lost its
    fractions; on PostgreSQL a failed statement that `transaction` ignored still gave `Ok` (the server had rolled
    back); a MariaDB `CALL` broke the connection; coroutines that shared a connection mixed up their answers;
    `SELECT ?` with bytes on PostgreSQL; MySQL statements that cannot be prepared; MySQL's JSON columns; the message of
    a connection the server ended; a misleading "certificate is not accepted" on a closed TLS connection; an empty
    `script` on MariaDB.

## Left as they are (by design)

* Untyped integer constants follow the rules of `int` (they wrap), so `var u uint = 1 << 63` is an error: write the
  number.
* `char.isDigit()` and `\pN` are `0`..`9`; letters and case are known in every script for `isLetter`, in Latin, Greek
  and Cyrillic for case.
* `%v` of a `[]byte` inside a struct shows the numbers (as Go); only `println` of a `[]byte` itself shows text.
* `regexp` has no scripts (`\p{Greek}`) and no flag `U`; `path.match` takes `[!a-c]` as a negation (as a shell);
  `path.ext(".hidden")` is `""`; `base64.encodeURL` has no padding; `atou` accepts `+5`.
