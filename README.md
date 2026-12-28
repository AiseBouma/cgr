<img src="logo/cgr-128.png" alt="cgr logo" width="96" align="right">

# cgr

A Go-like programming language for beginning and seasoned programmers alike: simple enough to learn in a few
evenings, complete enough for real programs (files, networking, databases, desktop apps, workers on every core).
The name is pronounced "cigar": cgr is inspired by **C**, **G**o and **R**ust (C's speed and target, Go's syntax and
simplicity, Rust's safety without a garbage collector: no nil, `Option`/`Result`, enums with data).
The compiler (`cgrc`) is written in cgr itself and generates C, which you build into an executable with an ordinary C
compiler.

```
source.cgr → lexer → parser → checker → codegen → source.c → cc → executable
```

**Version.** This is cgr 0.9 (`cgrc version`). Until 1.0 the language may still change: see [CHANGELOG.md](CHANGELOG.md)
for every change, and *Compatibility* in the manual for how `cgr 0.9` in `cgr.mod` keeps older code compiling.

## Usage

Take `cgrc` from a release, or build it from this checkout: `selfhost/bootstrap.sh` downloads the previous release
(once, its checksum checked) and builds the compiler with it (see `selfhost/README.md`; it needs `gcc`, OpenSSL and zlib).

```sh
selfhost/bootstrap.sh ./cgrc

./cgrc examples/structs.cgr        # creates structs.c and the executable ./examples/structs
./cgrc -run examples/basics.cgr    # compile and run right away
./cgrc -S examples/basics.cgr      # only generate the C code
./cgrc -run examples/modules/main.cgr   # a program with its own modules (searched from the directory of main.cgr)
CGR_TRACE=1 ./examples/structs      # reports at the end how many heap objects are still alive
./cgrc -strings nl examples/i18n/main.cgr   # the translation table for Dutch, with every translatable string
./cgrc -translations examples/i18n/main.cgr # also warn about missing and unused translations
./cgrc -check examples/basics.cgr  # only check: report the errors, do not compile
./cgrc -g examples/basics.cgr      # a build for a debugger (-g -O0)
./cgrc test ./...                  # run the tests in every *_test.cgr file (see Tests)
./cgrc fmt -w examples             # format the source code (see Formatting)
./cgrc doc strings.split           # documentation, as go doc (see Documentation)
./cgrc bindings main.cgr           # bindings.js for the structs bound with w.bindAll (see the module webview)
./cgrc app new myapp               # a desktop app; also cgrc app dev, cgrc app build, cgrc app doctor
./cgrc get github.com/ann/geom     # use a package of another project (see Packages)
./cgrc -lsp                        # the language server, for an editor (see Editor support)
```

The generated C file is self-contained (the runtime is included) and needs a C11 compiler (gcc/clang) with pthreads; `cgrc` compiles
with `-pthread` and `-lm`. To compile the C code yourself: `cc -O2 -pthread -fno-strict-aliasing file.c -lm`. A program with modules
becomes one C file, with only the functions that are reachable from `main`.

**Stable C names** (the first step towards compiling modules separately). The C code of a module is the same in every
program that uses it, whatever the rest of the program is: its names start with a tag of the module (`s_strings__`
for the standard library, `u_lib_calc__` for `lib/calc.cgr`, `i_map_<hash>__` for an instance of a template, made
from its types; `ast.Module.Tag`), variables, temporaries and labels are numbered within their function, function
literals and starters are named after the function they are in, type numbers are used through names
(`#define CGR_TID_...`), and locations in messages use fixed numbers for the files of the standard library and a hash
of the path for the program's own files. `testStableCNames` in `tests/cgrc` checks it.

**In parts** (`cgrc app dev`, `cgrc -parts`). `codegen.Split` takes the C file apart: the runtime (its functions and
variables get external linkage; the other parts get a header made from it: types, macros, inline functions,
prototypes, `extern` variables), one part per module of the standard library and of the program, the generic
instances (`inst`), the interface dispatch, and `main` (computed constants, tables, C's `main`). Each part gets the
declarations of the program it uses (found by following identifiers), and type numbers are variables outside `main`
and `dispatch`, so the text of a part only changes when its module does. Every part is compiled into an object file
cached by a hash of its text, compiler and options (`objs` in the cache, the last 400), the missing ones at the same
time, and then linked. Login example: 3.8 s from scratch, 0.7 s after a change in `main.cgr`, 1.4 s after one in its GUI
module, 0.4 s unchanged (single file at `-O0 -g`: 4.7 s). `cgrc -run` (with `-O2`) and `cgrc -g` (`-O0 -g`, so also
the debugger of VS Code) build in parts as well; `CGR_PARTS=0` turns it off. A small puzzle program: 2 s the first
time (the parts of the standard library at `-O2`), then 0.1–0.3 s per change. `testBuildParts` and
`testExamplesInParts` (every example, with AddressSanitizer) in `selfhost/cbuild_test.cgr` check it.

**Build cache.** Most of a build is the C compiler. `cgrc` keeps the last 12 programs it built (`builds` in the cache
directory: `CGR_CACHE`, or `cgr/builds` in that of the system), keyed by a hash of the C code, the compiler (path,
size, time) and the options; the same build again is a copy from there. `CGR_NOCACHE=1` turns it off. `cgrc app dev`
compiles with `-O0 -g` (about three times as fast as `-O1`; the Designer's login example: 12.5 s → 4.6 s, and 0.2 s
from the cache).

**Debugging.** The generated C has `#line` directives: gdb, lldb, AddressSanitizer and the C compiler itself refer to
the line in the `.cgr` file (`cgr_fn_boom (...) at crash.cgr:2`). Every C line of a statement gets the line of that
statement; after a function the numbering returns to the C file, so the runtime and the generated helpers point at
the C code. `cgrc -g` builds with `-g -O0` for a debugger: `gdb ./prog`, `break crash.cgr:2`. Functions of the
standard library refer to `std/<module>.cgr`.

**Errors.** The compiler does not stop at the first error: it reports up to 12 at once, one per line
(`file:line:column: message`), and then stops with `too many errors (stopped after 12)`. After a syntax error the parser
skips to the end of that statement (or, at the top level, to the next `func`, `type` or `const` at the start of a line) and
reads on, in every file of the program. Types are only checked when the syntax of all files is right. The checker goes
on with the next statement after an error; a variable whose declaration had an error still exists, but its uses do not
give errors of their own (`x := missing(1)` gives one error, not one for every line that uses `x`). An error in the
declarations (types, fields, signatures, imports) stops checking after that round of declarations, because the bodies
would mostly give follow-up errors.

**Editor support.** `editors/vscode` is an extension for Visual Studio Code: colours, editor behaviour, snippets, and
everything the compiler knows, through the compiler as a language server (`cgrc -lsp`, the Language Server Protocol over
stdin/stdout, in `internal/lsp`):

* **errors while you type**, a moment after every change, also with files that have not been saved yet;
* **hover**: the type of a variable, the signature of a function or method, the fields of a struct, the value of a
  constant, with the comment above the declaration (also for the standard library);
* **go to definition** (F12), also into a module or the standard library (opened read-only);
* **find all references** (Shift+F12) and highlighting of the other places of the name under the cursor;
* **rename** (F2) of a variable, function, method, field, type or constant, in every file of the project that uses it
  (not of something in the standard library);
* **completion**: after a `.` the fields and methods of the value (or what a module offers), otherwise the
  variables, functions, types, constants, modules and keywords that can be used there;
* **outline** of a file (constants, types with their fields, functions and methods);
* **formatting** (Format Document, and on save), the same as `cgrc fmt`;
* **run test** lenses above the tests of a `_test.cgr` file (they run `cgrc test -v -run` in the terminal).

The checker records, when the server asks for it (`check.CheckInfo`), every name it resolves: where it is used, where it
is declared and what it is. For completion the server puts a placeholder name at the cursor, and the checker reports what
fits where it meets it. Other editors that speak LSP (Neovim, Helix, Emacs, Sublime) can use the same server. **Debugging**
in VS Code (F5) builds the program with `cgrc -g` and runs it under gdb, through a debug adapter in the extension:
breakpoints (also with conditions in cgr), stepping that skips the runtime, panics as exceptions, the call stack with
cgr names and variables as cgr values (`Point{x: 3, name: "ann"}`, `Some(5)`, `{"one": 1}`). Run Without Debugging
(Ctrl+F5) needs no gdb: it builds the program next to its source and runs it in the terminal. Install the
extension with `code --install-extension cgr-0.9.1.vsix` and put `cgrc` in your `PATH` (or set `cgr.compilerPath`); see
`editors/vscode/README.md`.

**Windows.** cgr also runs on Windows (64-bit): `cgrc.exe` (from a release, or `selfhost/bootstrap.sh` in the shell of MSYS2) uses the
`gcc` of MinGW-w64 (for example from MSYS2: `pacman -S mingw-w64-ucrt-x86_64-gcc mingw-w64-ucrt-x86_64-openssl
mingw-w64-ucrt-x86_64-zlib`) and makes a static `.exe` that needs no DLLs. The generated C is the same on every system:
the runtime chooses with `#ifdef _WIN32`, so `cgrc -cc x86_64-w64-mingw32-gcc-posix -o app main.cgr` on Linux makes
`app.exe` too (a compiler with `mingw` in its name builds for Windows: `.exe`, and the Windows libraries
`-lws2_32 -lshell32 -lbcrypt -lwinmm`, plus `-lcrypt32` for TLS). What the port does:

* coroutines switch with a routine of their own for the Windows x64 calling convention (also rdi, rsi and
  xmm6–xmm15, and the stack bounds in the TEB); their stacks come from `VirtualAlloc` with a guard page, and a panic
  jumps back with `__builtin_longjmp` (no unwinding through the coroutine stacks). The main stack is 8 MB, as on Linux;
* sockets are Winsock sockets, waited on with `WSAPoll`; the internal pipes of the runtime (waking a worker, a name
  lookup, running a program) are pairs of connected loopback sockets, so the poller waits on them like on a connection;
  socket errors become the same errno values as on Linux;
* files, directories, the working directory, the command line and environment variables go through the wide-character
  API (cgr strings are UTF-8): `os.workingDir()` gives `C:/Users/you` (with `/`), `path.isAbs("C:/x")` is true;
  files are binary (no `\r\n` translation); `rename` replaces an existing file, as on Linux;
* `os.Command` uses `CreateProcessW`, with the arguments quoted the way the C runtime splits them again, the
  environment as a UTF-16 block, and threads that write the input and read stderr; `os.shell` uses `cmd /c`;
  `os.platform()` says `"windows"` (otherwise `"linux"`, `"macos"` or `"unix"`);
* random numbers from `BCryptGenRandom`, sleeping with a timer resolution of 1 ms (`timeBeginPeriod`), TLS with the
  trusted certificates of the Windows certificate store, console output in UTF-8;
* `testing.catch` (so `t.panics`) runs the function in a coroutine of its own instead of in a forked process: its
  panic stops only that coroutine and is stored instead of printed;
* not available: `net.listenShared` (Windows cannot share a port), and the AddressSanitizer build of `cgrc test -asan`;
* **OpenSSL and zlib belong to one gcc**: MSYS2's packages are found only by MSYS2's gcc of the same environment
  (`C:\msys64\ucrt64\bin`). When a program needs one that the gcc in use lacks, the failed build adds which library
  and what to do (`cgrc: the program uses zlib, which the C compiler ...\gcc.exe cannot find (zlib.h): it is installed
  for MSYS2's gcc in C:\msys64\ucrt64, not for this one. Use that gcc: put C:\msys64\ucrt64\bin first in PATH, ...`);
  `cgrc app doctor` gives the same advice, with the package name of the gcc's own MSYS2 environment when it is one.

`windows/` is a test kit for a Windows machine: `run-tests.cmd` compiles every example and compares its output,
runs `windows/wintest.cgr` (files with non-ASCII names, quoting of arguments, programs, time, 10000 coroutines, workers,
300 TCP connections at once, UDP, http, TLS, gzip) and `cgrc test` (see `windows/README-windows.md`). On Linux,
`testWindowsCross` (`tests/cgrc/cross_test.cgr`) builds every example with the MinGW-w64 cross compiler, and runs
them (and wintest) when Wine can run `.exe` files.

All messages of the compiler and the runtime (compile errors, panics) are in English. The standard library can also give its
messages in another language: see [Languages](#languages-the-module-text).

## What the language can do now

| Part        | Syntax |
|-------------|--------|
| Types       | `int` (64 bit, wraps on overflow), `uint` (64 bit, unsigned, wraps), `byte` (8 bit), `float` (64-bit IEEE 754), `bool`, `char` (one Unicode character), `string` (UTF-8), arrays `[]T`, structs, `Option<T>`, `Result<T, E>` |
| Integers    | `+ - * / %`, unary `-`, conversions `int(x)`, `uint(x)`, `byte(x)`, `float(x)`; see uint below |
| Bits        | `& \| ^ &^ << >>` and unary `^x` (like Go), `&= \|= ^= &^= <<= >>=`; see below |
| Constants   | `const MAX = 10`, `const NAME string = "x"`, blocks with `iota`: `const ( A = 1 << iota; B; C )`; also structs, arrays, maps and function results, computed at start-up and frozen: `const MONTHS = []string{"jan", "feb"}`; see below |
| Floats      | `1.5`, `2e10`, `1.5e-3`; `+ - * /` (no `%`), unary `-`, comparison; see below |
| Booleans    | `true`, `false`, `! && \|\|` (short-circuit), `== != < <= > >=` |
| Variables   | `var x int` (gets a default value right away), `var x int = 5`, `x := 5`; several at once: `var a, b int`, `x, y := 1, 2` |
| Assignment  | `x = 1`, `p.field = 1`, `b[i] = 1`, `x += 1`, `-= *= /= %=` (and the bit operators), `x++`, `x--`; several at once: `a, b = b, a` (see below) |
| Structs     | `type P struct { x, y int; next Option<P> }`, literal `P{x: 1}` (fields that are left out get their default value), field access `p.x`, `p == q` (same object), `p.copy()` (shallow), `p.clone()` (deep) |
| Enums       | `type Shape enum { Circle(r float); Rect(w, h float) }`, `Shape.Circle(1.0)`, `switch s { case Circle(r): ... case Rect(w, h): ... }` (complete); see below |
| Option      | `Some(x)`, `None`; unpack with `switch` or with `?`; `o.isSome()`, `o.isNone()`, `o.or(d)`; `o == Some(3)`, `o == None` |
| Result      | `Ok(x)`, `Err(e)`; unpack with `switch` or with `?`; `r.isOk()`, `r.isErr()`, `r.or(d)`, `r.ok()`, `r.err()`; `r == Ok(1)` |
| Switch      | on `Option`/`Result`: `case Some(x):`, `case None:`, `case Ok(v):`, `case Err(e):` (complete, like `match` in Rust); on `int`, `byte`, `char`, `bool`, `string`: `case 1, 2:`, `case 'a':`, `case "yes", "y":`, `default:` (case values are literals or constants) |
| Arrays      | `[]T` for every type `T`, literal `[]int{1, 2, 3}`, `var a []int(100)` (expected size), `a.append(x, y)`, `a.pop()`, `a.truncate(n)`, `a.contains(x)`, `a.sum()`, `a.max()`, `a.unique()` (see slices), `make([]T, n)`, `a[i]`, `a.len()`, `a.size()`, slices (copies) `a[i..j]`, `a[i..]`, `a[..j]`; see below |
| Sorting     | `a.sort()`, `a.sort(f)`, `a.sort(true)` (stable), `a.sort(f, true)`; `strings.lessFold` for case-insensitive; `a.shuffle()` for a random order; see below |
| Maps        | `var m map<string, int>`, literal `map<string, int>{"a": 1}`, `m[k] = v`, `m[k]`, `m[k] += 1`, `m.get(k)`, `m.has(k)`, `m.delete(k)`, `m.len()`, `m.keys()`, `m.values()`, `for k, v := range m`; keys may also be structs (`map<Point, int>`); see below |
| Sets        | `var s set<int>`, literal `set<int>{1, 2}`, `s.add(x)`, `s.has(x)`, `s.delete(x)`, `s.len()`, `s.values()`, `s.sorted()`, `s.union(o)`, `s.intersect(o)`, `s.difference(o)`, `a.toSet()`, `for x := range s`; see below |
| Strings     | `"text"`, `` `raw\d` `` (no escapes, may span lines), `'é'` (a `char`, `c.digit()` the value of a digit, `c.isLetter()`, `c.upper()`, ...), `s.len()` (characters), `s.size()` (bytes), `s[i]` (a `char`), `s[i..j]` (characters i up to j), `s + t`, `s += c` (cheap, see below), `a.join(sep)` for a `[]string`, `==` and `<` on content, `string(...)`, `[]byte(s)`, `[]char(s)`; see below |
| Functions   | `func f(a, b int) int { ... }`, recursion, `return`, optional result, `defer f(x)`, `panic("message")` (see below) |
| Tuples      | `func f() (int, string) { return 1, "a" }`, `a, b := f()` (`_` skips), `t.0`, `(1, "a")`, `==`, map keys; errors stay a `Result` (see below) |
| Coroutines  | `run f(x)`, `chan T`, `make(chan T, n)`, `c <- v`, `<-c`, `c.close()`, `for v := range c`, `select`, `yield()`; a panic stops only its coroutine; see below |
| Workers     | `worker f(x)`, `link T`, `make(link T, n)`, the same operations as `chan` (also in one `select` with channels); values are copied; see below |
| Methods     | `func (p P) name(a int) int { ... }` on a struct, call `x.name(1)`; a keyword can be a method name (`w.run()`); see below |
| Interfaces  | `type Shape interface { area() float }`, every struct with those methods fits in it; `v.area()`, type switch `switch c := v.(type) { case Circle: ... }`, `v.(Circle)` gives `Option<Circle>`; see below |
| Generics    | `type Stack<T> struct { items []T }`, `func (s Stack<T>) push(x T)`, `func max<T>(a, b T) T`; `Stack<int>{}`, `max(3, 7)` (inferred), `max<float>(1, 2)`; constraints `func max<T: Ordered>`, `<T: int | string>`, `<S: Shape>`; see below |
| Function values | `var f func(int) int = double`, `f(3)`, functions as parameter, result, field, array or map element (`strings.upper` too); function literals (closures) `func(x int) int { return x + n }`; see below |
| Control flow| `if` / `else if` / `else` (also with init: `if x := f(); x > 0 {`), `for {}`, `for cond {}`, `for init; cond; post {}`, `for x := range a {}` (the values), `for i, x := range a {}` (position and value; string, array or map; also your own iterators, see below), `break`, `continue`; with an Option or Result: `if x := o {}`, `x := o else {}`, `for x := o {}` |
| Output      | `print(...)`, `println(...)` for every value: numbers, text, arrays (`[1 2 3]`), structs (`{1 ann}`), `Some(3)`/`None`, `Ok`/`Err`, maps (`map[a:1]`), `toString()` if a struct has it; `fmt.printf("%5d %s\n", n, s)` and `fmt.sprintf(...)` as in Go |
| Modules     | `import "geometry/shape"`, `shape.area(x)`, `strings.split(s, ",")` (without import), `shape.Circle{r: 1}`, `private func`/`private type`; see below |
| Other       | blocks `{ }` with their own scope, `//` comments, semicolons optional as in Go |

### float

`float` is a 64-bit floating-point number (IEEE 754, `double` in C).

* **Literals**: a number with a point or an exponent is a `float`: `1.5`, `0.25`, `2e10`, `1.5e-3`, `.9` (a digit must follow the point).
  An integer constant may be used wherever a `float` is expected: `var f float = 1`, `f * 2`, `f < 10`, `f++`.
  `x := 1.0` gives a `float`, `x := 1` an `int`.
* **No implicit conversion** between variables: `f * i` with `i int` is an error; write `f * float(i)`.
  `int(f)` and `byte(f)` round to the nearest integer, halfway away from zero (`int(.9)` is `1`, `int(2.5)` is `3`,
  `int(-2.5)` is `-3`). Outside the range of `int`, `int(f)` saturates at the limit, and
  `NaN` becomes `0` (a bare C cast would be undefined behaviour there). `byte(f)` is `byte(int(f))`, so it wraps like every `byte` conversion.
* **Arithmetic** follows IEEE 754: division by zero gives `+Inf`, `-Inf` or `NaN` and **no** panic (only division by a constant `0` is
  rejected by the compiler). `%` does not exist for `float`. `NaN == NaN` is `false`.
* **Printing** works like `fmt.Println` in Go: the shortest representation that reads back exactly (`0.1`, `0.30000000000000004`, `3`, `1e+06`,
  `1.5e-07`, `+Inf`, `NaN`).
* `float` can be used in structs, as parameter/result, in `Option<float>` (a value without heap) and in `Result`. A `switch` on a
  `float` is not possible. The default value is `0`.

### Constants

```go
const MAX_SIZE = 100                     // an untyped integer constant: adapts itself (int, byte or float)
const GREETING string = "hello " + NAME  // with a type; may refer to constants further on or from a module
const (
    READ = 1 << iota                     // iota is the number of the line in the block: 0, 1, 2, ...
    WRITE                                // a line without a value repeats the previous expression: 1 << 1
    EXECUTE                              // 1 << 2
)

// computed when the program starts (any type, also with function calls), then frozen
const MONTHS = []string{"jan", "feb", "mar"}
const PRICES = map<string, int>{"apple": 2, "pear": 3}
const ORIGIN = Point{x: 0, y: 0}
const SQUARES = squares(100)
const ROOT2 = math.sqrt(2.0)
```

* **Names in capitals.** Write the name of a constant preferably in capitals, with `_` between the words (`MAX_SIZE`,
  `DEFAULT_PORTS`). Then you see at once where a constant is used, and a line like `PRICES["apple"] = 5` or
  `ORIGIN.x = 1` stands out as an attempt to change one. The compiler does not enforce it; the standard library follows
  it (`math.PI`, `math.MAX_INT`, `time.SECOND`, `time.MILLISECOND`).
* **Two kinds, one keyword.** A constant of type `int`, `byte`, `float`, `bool`, `char` or `string` whose value can be
  computed from literals, other such constants, `iota`, operators and `int()`/`byte()`/`float()` is computed **at compile
  time**: it can be used in a `case`, an untyped one adapts itself like a literal, and the computation works exactly as at
  run time (an `int` wraps, `int(2.5)` is `3`; division by zero and a negative shift count are rejected already). Any other
  constant at the top of a module (a struct, array or map, or a value that needs a function call) is computed **once, when
  the program starts**, before `main`. The compiler decides which kind it is; you write `const` for both.
* **Order.** Constants that are computed at start-up are computed in the order of what they need: `const TOTAL =
  sum(SQUARES)` comes after `SQUARES`, wherever it is in the file, also when the need is hidden in a function. A constant
  that needs itself (`const A = f()` with `f` reading `A`) is a compile error.
* **Frozen.** The value of a constant never changes, also not its fields or elements. A direct change is a compile error:
  `MONTHS[0] = "x"`, `MONTHS.append("apr")`, `ORIGIN.x = 1`, `PRICES["kiwi"] = 4`, `PRICES.delete("apple")`,
  `MONTHS.sort()`. A change the compiler cannot see, through a function that gets the value as a parameter (or through
  a variable that refers to it), is stopped at run time: `panic: cannot change the value of a constant (line 12)`. Every
  object in the value is marked as frozen when it is computed, and every change of an object first looks at that mark.
  Reading, copying into a variable of your own (`mine.append(MONTHS)`), sharing it in a struct (`Config{ports: PORTS}`),
  passing it on and sorting a copy are all fine.
* **Workers** each get a copy of the constants (made when the worker starts, from the worker that starts it): the same
  value, just as frozen. That is why a constant cannot hold a channel, link or interface (those cannot be copied to another
  worker), nor a `Result` (unpack it first).
* At the top of a file constants are public, like functions, unless `private`, and can be used from another module as
  `module.NAME`. Inside a function a constant must be known at compile time; it applies from its declaration to the end of
  the block.
* A constant cannot be assigned (`X = ...`, `X++`, `X += ...` are errors).
* **Cost.** A frozen check is one test of a bit in the header of the object, at every write to a field or an element.
  The benchmarks with many field writes became 0 to 6% slower (bst, linkstore, list); the others did not change.

### Bit operators

| Operator | Meaning | | Operator | Meaning |
|----------|-----------|-|----------|-----------|
| `a & b`  | and       | | `a << n` | shift left |
| `a \| b` | or        | | `a >> n` | shift right (the sign is shifted along) |
| `a ^ b`  | exclusive or | | `^a`  | all bits inverted |
| `a &^ b` | and not (clear the bits of `b` in `a`) | | | |

* They work on `int` and `byte` (both sides the same type, or a constant). With shifts the left side determines the type and
  the count may be an `int` or a `byte`; `1 << n` (a constant on the left, a variable on the right) is an `int`.
* Precedence as in Go: `<< >> & &^` bind like `*`, and `| ^` like `+`. So `x & 1 == 0` is `(x & 1) == 0`, and `a | b << 2` is
  `a | (b << 2)`.
* **No undefined behaviour**: a negative shift count is a panic (or a compile error if it is a constant); shifting 64 or more
  (8 or more for a `byte`) to the left gives `0`, to the right `0` or `-1` (for a negative number). Shifting left wraps, like
  `*`; `byte` results stay in 0..255 (`^byte(15)` is `240`).
* `>>` also closes two types at once: `Option<[]Option<int>>` just works.

### Several assignments at once

```go
a, b = b, a                          // swap
a, b = b, a % b                      // one step of Euclid's algorithm
x, y := 1, 2                         // two new variables
var lo, hi int                       // two variables of one type
var name, city string = "Ann", "Oslo"
for i, j := 0, n - 1; i < j; i, j = i + 1, j - 1 {
	xs[i], xs[j] = xs[j], xs[i]
}
```

* As in Go: **first** the values on the right and the indexes on the left are computed (from left to right), **then**
  the assignments happen from left to right. So `a, b = b, a` swaps, and `i, a[i] = 1, 2` sets the element at the old
  `i`. The targets are variables, fields and elements (also of maps); `+=` and friends work on one target only.
* `x, y := e1, e2` declares new variables (none of them may exist in the same block or in an outer block of the same
  function, see below). The number of names and values must be
  equal, unless the right side is one tuple: `q, r := divmod(7, 2)` takes apart the tuple a function returns (see
  Tuples).
* In memory nothing changes: the compiler uses temporaries (rooted when they are references) only for values that the
  assignments could change in between; `a[i], a[j] = a[j], a[i]` needs two, `x, y = 1, 2` none.

### One name per function

A name can be declared only once in a function: an inner block (a loop, an `if`, a function literal) may not declare
a name that an outer block of the same function already has. Blocks next to each other may use the same name.

```cgr
total := 0
for _, x := range values {
	total := total + x // error: 'total' is already declared at line 1; use = to change it, or choose another name
}
```

Without this rule the loop would make a new `total` each round and the outer one would stay 0. It covers `:=`, `var`,
local constants, the names of `for` and `if`, and the parameters of function literals and workers. `_` may be used
again, and a local name may be that of a constant at the top of the module.

### defer

`defer f(x)` postpones a call until the function returns, as in Go:

```go
func read(name string) Result<int, string> {
    b := open(name)
    defer b.close()                 // at every return, also at an early return through ?
    if name == "" {
        return Err("no name")
    }
    return Ok(b.content.len())
}
```

* The arguments (and the receiver) are evaluated **right away**; the call happens at every `return`, at an early return through `?`
  and at the end of the function. Several defers run in reverse order (the last one first); a `defer` in a loop adds one per
  iteration.
* The return value is determined first, then the defers run (as in Go; named results do not exist in cgr).
* What can be deferred: your own functions and methods, `print`/`println` and `x.close()` of a channel or link.
* A panic in a coroutine or worker runs the defers of that coroutine and stops it (see Panics below); a panic in
  `main` stops the program at once, without its defers. There is no `recover`. Coroutines that are still waiting when
  `main` is done do not run their defers anymore (as in Go).
* In memory a deferred call is a record with the arguments on a defer stack per coroutine. Heap arguments in those
  records are roots: they live until the call happens, even if the block in which `defer` appeared is already closed.

### Primitives: structs that are values

```cgr
type Point primitive {
	x, y int
}
```

* A primitive is stored inline, as a C struct: in variables, fields, array elements and maps, passed and returned by
  value. No allocation, no header, no memory management; `b := a` is a copy, `==` compares the fields (a generated
  `_eq` function in C). Fields: numbers, `bool`, `char` and other primitives.
* `p.x = v` changes the primitive in a variable, a field or an array element (`a[i].x = v` writes in the array); in a
  map value or a function result that would change a copy and is an error. A variable whose field is assigned in a
  closure is moved into a cell, as for any assigned captured variable.
* Methods, operators, `toString`, `equals`/`hash`, map keys, JSON, `println`, workers and links work as for structs;
  interface values, `sameObject`, `copy`/`clone` and type parameters do not. `grid.Point` is a primitive: a BFS over
  a 1000x1000 grid went from 245 ms to 63 ms, `g.get(grid.pt(x, y))` from 28 to 3 ns.

### Operators through methods

```cgr
func (a Vec) add(b Vec) Vec { ... }      // a + b
func (a Vec) mul(k float) Vec { ... }    // v * 2.5
func (a Money) cmp(b Money) int { ... }  // a < b, <=, >, >=
```

* `+ - * / %` call `add`, `sub`, `mul`, `div`, `rem`; unary `-` calls `neg`; `< <= > >=` call `cmp` (compared with 0);
  `a += b`, `a++` and friends assign the result. The method's parameter decides what may stand on the right, its
  result the type of the expression. `==`/`!=` stay equality (`equals` decides, as everywhere).
* An int on either side becomes a value of the type when its module has `func of(n int) T`; that is all `bigint.Int`
  needed: its operators are no special case in the compiler any more (`internal/check/bigops.go`).
* `Ordered`, `Number` and `Integer` accept types with these methods, so generic code with `<` and `+` works on them.

### Function values

```go
func double(x int) int { return x * 2 }
func apply(a []int, f func(int) int) []int { ... f(x) ... }

var f func(int) int = double          // a function in a variable
println(f(21), apply(numbers, double))
ops := map<string, func(int, int) int>{"+": plus, "*": times}
println(ops["*"](6, 7))               // call a function from a map
b := Button{label: "ok", action: strings.upper}
println(b.action("yes"))              // p.f(x): the function in field f
```

* You write the type as `func(int, string) bool`, or `func(int)` without a result. Every named function can be a value, also from
  a module or the standard library (`strings.upper`, `math.sqrt`).
* **Methods as values**: `p.m` without parentheses is a function value of the method's type (`w.close` is a `func()`,
  `p.dist` a `func(Point) float`). The receiver is taken at that moment: `f := p.show` keeps that `p`, even when the
  variable `p` gets another value later (as in Go). It also works on an interface value (`s.area` calls the method of
  the value inside), and the compiler turns it into a small closure (`examples/methodvalues.cgr`).
* **Function literals** (closures) are anonymous functions that use the variables around them; see below.
* **No default value** (there is no nil), just like an interface: `var f func(int) int` needs a value, a struct field of
  a function type must be in the literal, a `[]func(...)` only grows with `append`/literals or at the end, `make([]func(...), n)`
  and `chan func(...)` are not possible. Use `Option<func(int) int>` for "maybe no function".
* Function values cannot be compared (`println` shows only the type). `defer`, `run` and `worker` work with a named
  function and with a function value or literal (`defer func() { ... }()`, `run f(x)`).
* With `f(x)` through a value the compiler does not know which function it is. The analysis of impure functions therefore takes all functions
  of that type that are used as a value somewhere: if one of them is impure, the caller passes its arguments rooted
  (see `examples/funcvalues.cgr`).

### Function literals (closures)

```go
add := func(x, y int) int { return x + y }
people.sort(func(a, b Person) bool { return a.age < b.age })

func counter() func() int {
	n := 0
	return func() int {            // uses n of counter: a closure
		n++                        // also after counter has returned; every counter() has its own n
		return n
	}
}

defer func() { log.append("done") }()
run func() { results <- work(job) }()
t.panicsWith(func() { divide(1, 0) }, "division by zero")
```

* A literal is written as a function without a name; it may stand anywhere a function value can (and be called
  right away: `func() { ... }()`). It uses the variables of the functions around it, also of literals around it.
* **Captured variables are shared, as in Go**: a change by the closure is seen by the function around it and the other
  way round, also after that function has returned (`counter` above). A variable of `for i := 0; ...; i++` that a
  closure uses is **a new one in every round** (as in Go 1.22): `for i := 0; i < 3; i++ { fs.append(func() int {
  return i }) }` gives closures that return 0, 1 and 2. Range variables and bound names are new per round anyway.
* `return`, `?`, `defer` and loops inside a literal belong to the literal. A recursive literal needs a variable that
  exists first: `visit := func(n Node) {}` and then `visit = func(n Node) { ... visit(k) ... }`.
* A closure can go to a worker (as an argument or over a link): it is copied with the values it captured, like any
  value. A captured channel cannot go along (a panic, as for a channel in a struct).

**How it works.** A function value is a heap object: a field `call` with the C function, and for a closure one field
per captured variable (`examples/closures.cgr`). A named function as a value is such an object without fields, whose
`call` is a small wrapper. A call through a value passes the object as an extra first argument; a closure copies its
fields into local variables (rooted when they are references) when it starts. The checker checks the body of a literal
as a function of its own; a name from outside becomes a captured variable. Copying is only correct for a variable that
never changes after the closure is made, so before checking, a syntactic pass (`check/closures.go`) moves every
variable that is captured and also assigned into a **cell**, a small heap object with one field: `n := 0` becomes a cell
and every use of `n` the field of the cell, so the closure copies the reference to the cell and both sides share it.
A loop variable gets a cell per round, whose value goes back to the loop variable at the end of the round and before
`continue`. Cells and closure objects are ordinary structs for the memory management (a recursive closure is a cycle,
which the flush frees like any other). Variables that are only read are copied, which costs nothing extra.

### Interfaces

```go
type Shape interface {
    area() float
    name() string
}

type Circle struct { r float }
func (c Circle) area() float  { return 3.14 * c.r * c.r }
func (c Circle) name() string { return "circle" }

var v Shape = Circle{r: 1}             // Circle has all methods of Shape, so it fits
shapes := []Shape{Circle{r: 2}, Rectangle{w: 1, h: 3}}
for v := range shapes {
    println(v.name(), v.area())        // the method of the real type
    switch x := v.(type) {             // back to the real type
    case Circle:
        println("radius", x.r)         // x is a Circle here
    case Rectangle, Square:
        println(x.name())              // several types: x stays a Shape
    default:
    }
}
switch v.(Circle) {                    // x.(T) gives an Option<T>, never a panic
case Some(c): println(c.r)
case None:
}
```

* **Belonging is implicit**, as in Go: a struct belongs to an interface if it has all its methods, with the same parameter
  and result types. The compiler checks that where you use the struct as the interface, and names the method that is missing or does not fit.
  An interface with fewer methods accepts an interface with more methods (`var n Named = v`).
* **An interface value is a reference** to the object, like a struct variable: `v.scale(2)` through the interface changes the
  object itself, and `==` compares whether it is the same object (also between an interface and a struct).
* **There is no nil**, so an interface has no default value. `var v Shape` without a value is an error; use `Option<Shape>` for
  "maybe nothing". It follows that:
  * a struct with an interface field has no default value either: that field must be in the struct literal;
  * a `[]Shape` grows with `append` or a literal, and `vs[i] = x` is possible up to and including the end (not further: that would create a gap without
    a value); `make([]Shape, n)` is not possible;
  * `chan Shape` is not possible (a closed channel gives the default value): use `chan Option<Shape>`.
* Interfaces can be in variables, fields, arrays, maps, `Option` and `Result`, as parameter and as result, and can come from another
  module (`animal.Animal`, also `case zoo.Lion:`). An interface cannot go over a link to another worker: the object behind it
  could be of any type.
* **How it works**: the object knows its own type (the type number in the header). `v.m(x)` calls a small generated function that
  picks the method of the real type based on that number; only the structs that are really used as that interface are in it. A type
  switch is a comparison of type numbers, and so is `v.(T)`. The analysis of impure functions looks through the interface: if one of the
  methods is impure, the caller passes its arguments rooted.

### Generics

A struct or function can have type parameters. It is written once and used with any type that fits:

```go
type Stack<T> struct {
	items []T
}

func (s Stack<T>) push(x T) { s.items.append(x) }

type Pair<A, B> struct {
	first A
	second B
}

func max<T>(a, b T) T {
	if a < b {
		return b
	}
	return a
}

func transform<T, U>(xs []T, f func(T) U) []U { ... }

s := Stack<string>{}
s.push("a")
p := Pair<int, string>{first: 1, second: "one"}
println(max(3, 7), max("x", "b"), max(1, 2.5))   // 7 x 2.5
var m map<string, Stack<int>>
```

* **Type arguments** are written after the name: `Stack<int>`, `Pair<string, []int>`, `coll.List<P>` (from a module).
  For a call they are inferred from the arguments: `max(3, 7)` is `max<int>`, `max(1, 2.5)` is `max<float>` (a constant
  adapts, as everywhere), `transform(xs, label)` finds `T` and `U` from `[]int` and `func(int) string`. When a type
  parameter does not occur in the arguments, write it: `empty<int>()`. In a call you can give the first type argument
  (`max<float>(1, 2)`); the others are then inferred. In a struct literal they are always written
  (`Pair<int, string>{...}`), except for `{...}` without a type, which takes the type from its place.
* **Methods** of a generic struct name the type parameters in the receiver: `func (s Stack<T>) push(x T)`. A method
  has no type parameters of its own.
* **A method is checked when it is used.** The body of a method of an instance is checked (and compiled) only when
  the program calls it, so a generic struct can have methods that only some type arguments allow:
  `func (b Box<T>) total() T` with `s = s + x` is fine for `Box<P>` as long as `total` is not called on it; a call
  gives the error, with the call: `operator + cannot be applied to P and P (in Box<P>.total, called at main.cgr:19:11)`.
  Maps and sets use this too: `m.sortedKeys()` and `s.sorted()` need keys with an order only when they are called.
  (With a constraint whose types are known, every method is still checked for each of those types.)
* **How it works**: for every combination of type arguments the compiler makes a copy (an *instance*) of the struct or
  function, in the module where it is declared, and checks it with the types filled in. `Stack<int>` and
  `Stack<string>` are then two ordinary, unrelated types; an instance can be used everywhere: in arrays and maps, in an
  interface (`case Box<int>:` in a type switch), with `json`, `sort` and over a link. There is no extra cost at run time.
* **Checked per instance** (as templates in C++): `max` needs `<` on `T`, so `max(p, q)` with structs is an error.
  The message points at the line in `max` and says for which instance and from where:
  `operator < cannot be applied to P and P (in max<P>, used at main.cgr:12:9)`. A generic that is never used is
  only parsed, not checked, unless its type parameters have constraints (below).
* **Recursion** in types is fine (`type Tree<T> struct { value T; kids []Tree<T> }`, with an `Option` for a direct
  reference), and so is a generic function that calls itself. A type or function that would use itself with an ever
  larger type (`next S<[]T>`) stops at 100 instances with an error.
* A generic function can be a function value where the function type is known: `var f func(int, int) int = math.max`,
  `apply(math.min, 2.5, 1.5)`, a value in a `map<string, func(int, int) int>`. The parameter and result types bind its
  type parameters. Without a known type (`f := math.max`) it is an error.
* `private type` and `private func` work as usual; the instance of a generic from a module may use the private names
  of that module.

The example `examples/generics.cgr` shows a queue, a key/value pair, `largest`, `transform` and `filter`.

#### Constraints

```go
func max<T: Ordered>(a, b T) T { ... }            // built-in: Ordered, Number, Integer, Comparable, Key
func describe<T: int | string | bool>(x T) string  // a union of types
func report<S: Shape>(shapes []S) { ... }          // an interface: S has its methods (S stays the concrete type)
type Real interface { int | float }                // a named constraint (a list of types, no methods)
type Counter<K: Key> struct { counts map<K, int> }  // also on a generic struct (its methods write Counter<K>)
```

* A constraint after `T:` says which type arguments are allowed: one of the terms separated by `|`, each a type, an
  interface (the type has its methods), a named constraint or a built-in one:

  | Constraint   | Allows |
  |--------------|--------|
  | `Number`     | `int`, `byte`, `uint`, `float`, and types with the methods `add`, `sub`, `mul`, `div` and `cmp` (`bigint.Int`) |
  | `Integer`    | `int`, `byte`, `uint`, and types with `add`, `sub`, `mul`, `div`, `rem` and `cmp` (`bigint.Int`) |
  | `Ordered`    | the numbers, `char`, `string`, and types with a method `cmp` (the types with `<`) |
  | `Comparable` | the types with `==`: everything except function values and links (directly or in an `Option`, `Result` or tuple) |
  | `Key`        | the types of map keys: `int`, `uint`, `byte`, `char`, `bool`, `string`, arrays, `Option`s, tuples, structs and enums of those, and types with `hash` and `equals` |

* **At the use**: `max(p, q)` with structs is an error at the call, not in the body of `max`:
  `max: P does not satisfy the constraint T: Ordered: Ordered allows the types with < and >: ...`.
* **At the declaration**: when every type parameter has a constraint with a known set of types (the built-in ones and
  unions of types, not interfaces), the compiler also checks the body with each of those types, also when the generic
  is not used (yet). `func half<T: Number>(x T) T { return x % 2 }` is an error even if only `half(4)` is called:
  `operator % cannot be applied to float (in half<float>: T: Number allows float)`. That is the guarantee of Go and
  Rust: a type argument that satisfies the constraint compiles. (`bigint.Int` is not part of that check; with an
  interface in a constraint, the body is checked per instance, as without a constraint.)
* A type parameter without a constraint allows every type, as before. The names of the built-in constraints are not
  reserved: a type with the same name in the module takes precedence. A constraint cannot use a type parameter
  (`<T, U: []T>`), and a named constraint is not a type (`var x Real` is an error).

### Tuples: several results

```go
func divmod(a, b int) (int, int) {
    return a / b, a % b                // a tuple of two ints
}

q, r := divmod(17, 5)                  // 3 2
_, r2 := divmod(9, 4)                  // _ skips an element
t := divmod(7, 2)
println(t, t.0, t.1)                   // (3, 1) 3 1

func parsePoint(s string) Result<(int, int), string> {   // several values that can fail: a Result of a tuple
    xs := strings.split(s, ",")
    if xs.len() != 2 { return Err("expected x,y") }
    return Ok((strings.atoi(xs[0])?, strings.atoi(xs[1])?))
}
```

* A tuple `(A, B, ...)` has two or more elements: `(a, b)` makes one, `t.0`, `t.1` read them (also `t.1.0`), and
  `a, b := t` (or `a, b = f()`) takes one apart, with `_` for an element you do not need. The number of names must
  equal the number of elements.
* A tuple **cannot change** (`t.0 = 1` is an error), so it behaves as a value. `==` compares the elements, so a tuple can
  be a map key. It works everywhere a type can: arrays, `Option`, `Result`, channels, links to workers, fields,
  generics (`func swap<A, B>(t (A, B)) (B, A)` infers `A` and `B`). `println` shows `(1, a)`; JSON writes an array.
* **Errors are a `Result`, never a tuple**: cgr has no `(value, error)` as Go does. Only a `Result` works with `?`,
  `else err { }` and a checked `switch`, and it never holds a value and an error at once. For several values that can
  fail, return a `Result` of a tuple, as `parsePoint` does. When the values have meanings worth naming, a struct is
  clearer than `t.0` and `t.1`.
* How it works: a tuple type is a struct made from a template (as `map<K, V>`), with fields `e0`, `e1`, ... and a
  function for `==`; `t.0` is a field access, `a, b := f()` a hidden variable and one declaration per element.

### Methods

A struct can have methods, as in Go:

```go
type Point struct { x, y float }

func (p Point) plus(q Point) Point { return Point{x: p.x + q.x, y: p.y + q.y} }
func (p Point) scale(f float)      { p.x *= f; p.y *= f }

a := Point{x: 1, y: 2}
a.scale(2)                       // a is now {2, 4}
println(a.plus(a).x)             // 4
```

* **Copying**: `b := a` is the same struct. `a.copy()` is a shallow copy (a new struct with the same field values; a field
  that is a reference still points to the same object), `a.clone()` a deep one: everything it refers to is copied too,
  with shared objects and cycles kept as they are (it copies what a link would copy: a value that can go to another
  worker can be cloned; a channel or interface gives a compile error; strings, which cannot change, are shared). Both also work on arrays and maps (`copy` gives a map its
  own tables), `clone` also on `Option`, `Result` and enums. A method or field of your own named `copy` or `clone` wins.
* **A keyword can be a method name**: `func (w Worker) run()`, called as `w.run()`, also `select`, `type`, `range`,
  ... (a method is always written after a dot, so there is no confusion). In an interface too: `run() int`.
* A struct is a reference, so the receiver is one too: a method can change the fields of `p`. There is no difference between
  `P` and `*P` (`*` does not exist in cgr). Assigning `p` itself again (`p = Point{}`) only changes the local name, just like with a parameter.
* The receiver can be any expression of the type: a variable, `a[i].name()`, `q.child.name()`, `f().name()`, `(P{x: 1}).name()`.
* You can only define your own methods on structs (not on `int`, `Option<P>`, strings or arrays; the last two have the
  built-in methods `len`, `size` and `append`, see Arrays). A method may not have the same name as a field of its struct;
  the same name on another type, or as an ordinary function, is fine. A method can be a value: `f := p.name` (see Function values).
* In memory a method is an ordinary function with the receiver as its first parameter; the same rules apply for the shadow stack, the purity analysis
  and borrowing. If you call a method on a field or array element (`a[i].m()`) and that method can overwrite a
  reference, the receiver is rooted first, so that `a[0]` can be replaced inside the method while `p`
  stays usable.

### Sorting

```go
numbers.sort()                        // with <: int, byte, float, char
words.sort()                          // strings: case-insensitive ("ape", "Apple", "banana")
numbers.sort(descending)              // with your own comparison: func(a, b int) bool, "is a less than b?"
people.sort()                         // with the method less(other Person) bool of the struct
people.sort(byAge, true)              // true: stable (equal ages keep their order)
words.sort(strings.less)              // strings by code point ("Apple", "ape", "banana")
keys := m.keys()
keys.sort()                           // the keys of a map in order
```

* `a.sort` sorts the array itself, and gives it back (`top := scores.sort().reverse()`; `reverse` gives the array back too).
  Without a comparison: `<` for numbers and characters; the method `less(other T) bool` if the
  element type is a struct that has one (public); and for **strings case-insensitively** (A counts as a, É as é).
  If two strings differ only in case, the upper case comes first (`"Ape"` before `"ape"`): that way the order is always
  fixed, also with unstable sorting. Sorting by code point (`"Z"` before `"a"`, like `<`) is done with `a.sort(strings.less)`. For other types you pass a
  function, also for an interface as the element type.
* **Not stable (default)**: introsort, in place and without extra memory. Quicksort with the median of three as the pivot (equal
  values are spread over both sides), insertion sort for pieces up to 16, and heapsort when the recursion gets too deep. Always
  O(n log n), also for already sorted, reversed or equal input.
* **Stable (`true`)**: merge sort with a helper array of n/2; elements that are equal according to the comparison keep their order.
  Already sorted runs are skipped, so sorted input costs O(n).
* **Case**: `strings.lessFold(a, b)` compares case-insensitively, character by character and without creating new strings
  (`"Ape"` and `"ape"` are then equal, so with `true` their order stays); `strings.equalFold(a, b)` is the equality. Like
  `upper`/`lower` and `a.sort()` they only fold A-Z (not `É`/`é`). The operators `<` and `==` on strings stay by code point.
* The sorting code is written in cgr itself (`internal/std/templates/sort.cgr`); the compiler makes a version of it for each element type, with the
  comparison inlined (no call through a function pointer with `a.sort()`). Sorting 2 million ints (unstable and stable) plus
  300 000 strings takes 0.6 s; in Go 1.15 s (`sort.Ints`, `sort.SliceStable`, `sort.Strings`).

### Array and map literals

```go
primes := []int{2, 3, 5, 7}
empty := []string{}
number := map<string, int>{"one": 1, "two": 2}
matrix := [][]int{
    {1, 2, 3},                          // the element type may be left out inside a literal
    {4, 5, 6},
}
class := []Student{
    {name: "Ann", grades: {8, 7, 9}},   // also for a struct field: grades is an []int
    Student{name: "Bob"},
}
neighbours := map<string, []string>{"nl": {"be", "de"}}
```

* A literal creates a new array or map every time, with the elements in the given order (for a map that is also the order
  of `range`). The elements are evaluated from left to right and may be ordinary expressions.
* **`{...}` without a type** is allowed as an element of an array or map literal and as the value of a struct field: it gets the type that
  is expected there (an array, map or struct). Elsewhere (`x := {1, 2}`) it is an error: then the type is not known.
* A key that appears twice in a map literal (as a constant) is an error. Spanning several lines is fine, with a comma after every
  element; `for x := range []int{1, 2} {` and `f([]int{1, 2})` just work (see `examples/literals.cgr`).

### Equality: == compares content

cgr has no pointers, so `==` asks whether two values are the same value, also for references: structs (all fields,
nested values too), enums (the variant and its values), arrays (length and elements), maps (the same keys with equal
values, in any order), sets (the same elements), interface values (the same struct type with equal content) and
`Option`/`Result`/tuples of those. Channels and function values compare as the same channel or function.
`sameObject(a, b)` is identity, for the rare case that needs it.
A struct or enum with a method `equals(o T) bool` compares itself: `==` calls it, also inside other values (a
field, an element, a map value); `==` on its own type inside that `equals` is a compile error.

* **How**: `x == y` on such a type becomes a call of a function the checker generates per type
  (`internal/check/equal.go`, as `show.go` does for `println` and `jsoncodec.go` for JSON; the three share the walk
  over the types a value contains, `internal/check/derive.go`). A struct type that can reach itself through its fields
  (a tree with a parent link) can form cycles; its function records the pair it is comparing in a small per-thread
  hash table (`cgr_eq_enter`/`cgr_eq_leave` in the runtime) and counts a pair it meets again as equal, so the
  comparison of cyclic values ends (bisimulation). Other types need no table.
* `sameObject` compares the pointers; for function values it also counts two uses of the same named function as the
  same (each use makes an object of its own).
* The generic constraint `Comparable` allows every type with `==`: all but function values and links (directly or in
  an `Option`, `Result` or tuple).

### Arrays

`[]T` is an array with elements of type `T`: numbers, `bool`, structs, `Option`, `Result` and also arrays again (`[][]int`).
An array is a reference, just like a struct: `b := a` gives a second name for the same array, and a function that gets an array
works on the caller's (`a.copy()` and `a.clone()` make a copy, see Copying under Methods). The program manages the memory itself: an array grows by itself, with `append` or by
writing past the end.

```go
var a []int(100)     // empty, with room for about 100 elements (the hint is optional)
var b []P            // empty
a.append(1, 2, 3)    // appends to a itself; a grows when needed
a[0] = 10
a[5] = 6             // writing past the end extends a (a[3] and a[4] become 0)
println(a.len(), a)  // 6 [10 2 3 0 0 6]
m := make([]P, 5)    // 5 elements with their default value (here: 5 new P's)
```

* **Expected size**: `var a []T(n)` creates an empty array with room for `n` elements, so that the first `n` calls of `append` do not
  have to move anything. It is only a hint: `a.len()` is `0` and the array just keeps growing. `n` may be an expression
  (negative gives a panic) and cannot be combined with an initial value (`= ...`).
* **`a.append(x, ...)`** appends one or more values to `a` itself and gives `a` back, the same array (not a copy: unlike
  `a = append(a, x)` in Go, `b := a.append(x)` makes `b` the same array as `a`). So it can be chained: `a.append(1).append(2)`.
  An argument of the same type as `a` (an `[]int` for an `[]int`) appends all its elements; elements and arrays may be
  mixed (`a.append(1, b, 2)`). That is never ambiguous: with `rows [][]int`, `rows.append(row)` is one new row and
  `rows.append(otherRows)` appends all rows. The length of the argument at the start counts, so `a.append(a)` doubles `a`.
  Everyone who refers to the same array sees the new elements.
* **Writing past the end** (`a[i] = x` or `a[i] += x` with `i >= a.len()`) extends the array to `i + 1`; the elements in between
  get their default value (0, `false`, `None`, or a new object for a struct, array or `Result`). With `a[i] += x` the new
  element therefore starts as 0. The right side is computed first: `a[a.len()] = a[0]` works, `a[5] = a[5]` on a short array is a panic.
* **Also through a path**: in `a[i].x = v`, `a[i][j] = v`, `a[i].b[j] += v` and `a[i].append(v)`, `a[i]` is written, so then too
  `a` is extended and `a[i]` itself gets its default value (a new struct or an empty array).
* **Limit of automatic growth**: the new length may be at most 256, or at most twice the current length, or at most
  the expected size from the declaration. On an empty array `a[255] = x` is fine and `a[256] = x` is not; with length 300
  `a[599] = x` is fine. Beyond that is a panic, so that a wrong index like `a[1000000000] = 1` does not create a gigantic array.
  `append` and `make` are not subject to this.
* **Reading** outside `0 <= i < a.len()` gives a panic, as does a negative index.
* **`make([]T, n)`** creates an array with `n` elements with their default value (0, `false`, `None`, or a new object for a struct,
  array or `Result`). `var a []T` is an empty array.
* `[]byte` is just `[]T` with `T = byte` (separate bytes, not text); `[]byte(s)` gives the UTF-8 bytes of a string.
* A struct may contain itself through an array (`type Tree struct { children []Tree }`): the default value is an empty array.
* `a == b` compares the elements, just like `==` on structs compares the fields; `sameObject(a, b)` asks whether it is the same array.
* **Slices are copies.** `a[i..j]` is a **new** array with the elements `i` up to (not including) `j`; `a[i..]` goes to the
  end, `a[..j]` starts at 0 and `a[..]` is a copy of the whole array. Changing or extending the slice leaves `a` alone,
  and the other way round (unlike Go, where a slice is a view on the same memory, so `append` on a slice can overwrite
  elements of the original). The elements themselves are copied as values: for structs and arrays that means the
  reference, just as with `b := a[0]`, so `a[1..][0].x = 5` changes the struct that is also `a[1]`. Outside
  `0 <= i <= j <= a.len()` it is a panic: `slice [1..9] out of range for an array of length 5`. A slice of a constant is an
  ordinary array that may change. Copying costs time proportional to the length of the slice.

```go
a := []int{10, 20, 30, 40, 50}
println(a[1..3], a[..2], a[3..])   // [20 30] [10 20] [40 50]
b := a[1..]
b[0] = 99                          // a is still [10 20 30 40 50]
```

**`len`, `size` and `append` are methods**, not functions: `a.len()`, `s.size()`, `a.append(x)`. So they are not reserved
names either: your own function, variable or field may have that name. The old form `len(a)` gives an error message with a hint.

* `x.len()`: the number of elements of an array, or the number of characters of a string.
* `x.size()`: the number of bytes. For a string the UTF-8 bytes; for an array of values (`int`, `float`, `byte`, `char`, `bool`,
  `Option<int>`, ...) the length times the size of one element (so `[]byte(s).size()` is `s.size()`, and `[]char(s).size()` is 4 per character).
  For an array of references (structs, strings, arrays) it is not possible: counting only the pointers says little, and the size of what
  they point to is not well defined, because objects can be shared or form cycles.
* `a.append(x, ...)`: only for arrays (a string is immutable); an argument can also be a whole array of the same type.
* `a.shuffle()`: puts the elements of an array in a random order (see Random numbers).
* `a.join(sep)`, for a `[]string`: the strings with `sep` between them (the separator may be left out; see Strings).

### Maps

```go
var age map<string, int>             // starts empty (as every variable has a default value)
age["ann"] = 31                      // add or overwrite
age["ann"]++                         // also +=, -= etc.
println(age["ann"])                  // a panic if the key is missing
switch age.get("bob") {              // Option<int>: Some(v) or None
case Some(y):
    println("bob is", y)
case None:
}
for name, y := range age {           // in insertion order
    println(name, y)
}
```

| Operation | Meaning |
|-----------|-----------|
| `m[k] = v`, `m.set(k, v)` | `k` gets value `v`; a new key goes at the end, an existing one keeps its place |
| `m[k]` | the value for `k`; a panic ("key not found in map") if `k` is not in it |
| `m.get(k)` | `Option<V>`: `Some(v)` or `None` |
| `m.has(k)`, `m.len()` | is `k` in it; the number of keys |
| `m.delete(k)` | removes `k`; `true` if `k` was in it |
| `m.keys()`, `m.values()` | new arrays, in insertion order |
| `m.clear()` | empties the map |
| `for k, v := range m` | also `for v := range m` (only the values) and `for k, _ := range m` (only the keys) |

* **Keys** are `int`, `uint`, `byte`, `char`, `bool` or `string` (a string by content), or **a struct** whose fields are
  of those types (or are such structs again): `map<Point, int>`, `map<State, bool>` with `State` holding a `Point`, a
  `byte` and a `string`. **Values** can be of any type, also structs, arrays and maps, except an `Option`
  (`m.get(k)` already gives an `Option`).
* **A struct key counts by its content**, not as the object: `m[Point{x: 1, y: 2}]` finds what was stored with another
  `Point` that has the same fields (as `==` on structs does). The map keeps **a copy** of the key,
  so changing the struct afterwards does not change the key in the map. In a literal a struct key can be written as
  `{...}`: `map<Point, string>{{x: 0, y: 0}: "start"}`.
* **Keys can also be arrays, `Option`s, tuples and enums** (with data), and structs that contain those:
  `map<[]int, string>`, `set<(string, []int)>`. Not a key: `float`, maps and sets, interfaces, channels, functions,
  links, and a struct that contains itself (the compiler says which field). Simple keys (numbers, strings, structs of
  those) are hashed by code inline in the map; the others by `hashOf`, `==` and `clone()` (`internal/check/hash.go`,
  on the same walk as `==` and `println`).
* **Your own `hash() int` and `equals(o T) bool`** make any struct or enum a key, also with fields that could not be
  part of one (a cache, text compared without case). Both are needed; `hashOf(x)` gives the hash of any value that can
  be a key, for writing `hash`. `grid.Point` has both.
* **Counting** with a default: `m[k] = m.get(k).or(0) + 1` (`m[k] += 1` needs the key to be there already).
* **Order**: `range`, `keys()` and `values()` follow the insertion order, so the output of a program is fixed.
* A map is, like a struct or array, a heap object: `m2 := m` gives a second name for the same map, and a function that gets a
  map can change it. `m == n` compares whether it is the same map. Over a link a copy goes to the other worker.
  `m.copy()` is a new map with the same entries, `m.clone()` a deep copy.
* `m[k].x = 1` and `m[k][i] = 1` change the struct or array in the map (the key must already be in it).
  `m[k] += v` reads the old value (a panic if `k` is missing) and writes the new one; `m` and `k` are evaluated only once.
* **The map may change during `range`**: the loop goes over the keys of the start; a key that has been deleted in the meantime
  is skipped, a new one is not visited, and a changed value is seen.
* **How it works**: `map<K, V>` is the generic struct `Map<K, V>`, written in cgr itself with ordinary methods
  (`internal/std/templates/collections.cgr`); the compiler makes an instance per `K` and `V`, as for any generic struct.
  Keys and values are in arrays in insertion order, with a hash table (open addressing) next to them; a key is hashed
  with `hashOf`, compared with `==` and kept as a copy, which for simple keys are short functions the C compiler inlines. Memory management, workers and the checks therefore work without anything special. Adding, looking up and deleting cost
  O(1) on average; adding and looking up 2 million int keys and deleting half of them, plus 300 000 string keys, takes about as
  long as in Go (0.5 s).
* `map` is a reserved name. You cannot define your own methods on a map. `println(m)` shows `map[a:1 b:2]`.

### Sets

```go
var seen set<string>                 // starts empty
seen.add("apple")                    // true: it was new; false the second time
primes := set<int>{2, 3, 5, 7}       // a literal
println(primes.has(5), primes.len()) // true 4
for p := range primes {              // in insertion order
    println(p)
}
words := []string{"b", "a", "b"}.toSet() // set[b a]
```

| Operation | Meaning |
|-----------|-----------|
| `s.add(x)`, `s.addAll(xs)` | adds `x` (`true` if it was new), or every element of an array (gives `s` back) |
| `s.has(x)`, `s.len()` | is `x` in it; the number of elements |
| `s.delete(x)` | removes `x`; `true` if it was in it |
| `s.values()`, `s.sorted()` | new arrays: in insertion order, or in the natural order |
| `s.sort()`, `s.sort(less)` | puts the elements of the set itself in order; gives `s` back |
| `s.union(o)`, `s.intersect(o)`, `s.difference(o)` | new sets |
| `s.isSubset(o)`, `s.equals(o)` | every element of `s` in `o`; the same elements in any order (as `==`) |
| `s.clear()` | empties the set |
| `for x := range s` | the elements, in insertion order |

* **Elements** are what a map key can be, structs by content (the set keeps a copy).
* It is the map without values: the generic struct `Set<K>` in `internal/std/templates/collections.cgr`. Adding, looking up and deleting cost O(1) on
  average; the order is the insertion order, as with maps.
* `s[x]` is not possible (use `s.has(x)`). `println(s)` shows `set[1 2 3]`; JSON writes a set as an array.
* `set` is a reserved name (a method may still be called `set`, as `m.set(k, v)`).

### Tests (cgrc test)

As with `go test`: a test is in a file whose name ends in `_test.cgr`, next to the module it tests, and is a function
whose name starts with `test` and a capital letter, with one parameter `t testing.T`:

```go
// shapes_test.cgr, next to shapes.cgr
func testArea(t testing.T) {
	if got := area(2, 3); got != 6 {
		t.errorf("area(2, 3) = %d, want 6", got)
	}
}
```

```sh
cgrc test                 # the tests in this directory
cgrc test ./...           # ... and in every directory below it
cgrc test -v -run Area lib/shapes_test.cgr
```

```text
--- FAIL: testArea (0.00s)
    shapes_test.cgr:4: area(2, 3) = 5, want 6
FAIL
FAIL	lib/shapes	0.412s
ok  	main	0.398s
```

* **The test file belongs to the module it tests** (`shapes_test.cgr` to `shapes.cgr`, `main_test.cgr` to the main
  program), so it can use private functions and types as well. A test file without a module next to it is a program
  on its own. The `func main` of a tested main program is replaced by the test runner.
* `t.error(msg)` and `t.errorf(format, ...)` (checked like `fmt.sprintf`) report a failure and go on; `t.fatal`/`t.fatalf`
  stop the test; `t.skip`/`t.skipf` skip it; `t.log`/`t.logf` write a line that is shown with `-v` or when the test
  fails. Every message gets the place of the call (`shapes_test.cgr:4`). `t.fail()`, `t.failed()`, `t.name()`.
* **Checking that something panics**: `t.panics(f)` fails the test if `f` does not panic, `t.panicsWith(f, text)` also
  if the message does not contain `text`; `testing.catch(f)` gives the message (`Some("division by zero (line 2)")`)
  or `None`. `f` is a function without parameters, usually a literal. It runs in a copy of the process (`fork`): what
  it prints is shown, what it changes is gone afterwards, and it should not start workers.

  ```go
  func testDivide(t testing.T) {
  	t.panicsWith(func() { println(divide(1, 0)) }, "division by zero")
  }
  ```
* **Every test runs in a process of its own**: a panic fails only that test (`panic: index out of range ...` in its
  output), and `-timeout` (default 10m) stops a test that hangs. The program is built once per test file.
* Flags: `-v` (every test, with its output), `-run regexp` (only matching tests), `-timeout d`, `-asan` (build with
  AddressSanitizer), `-cc`. The exit code is 1 if a test failed or a test file did not compile.
* How it works: `cgrc test` reads the test functions, writes a runner (a `main` that calls the test named by its first
  argument), loads the test file as part of its module (`load.Tests`), and runs the program once per test.

### Documentation (cgrc doc)

`cgrc doc` shows documentation as `go doc` does: the comment at the top of a module and the comment right above every
declaration, for the standard library and for your own modules.

```sh
cgrc doc                        # the modules of the standard library, each with one line
cgrc doc strings                # a module: its comment and its declarations (types with their methods)
cgrc doc strings.split          # one declaration with its comment (also: cgrc doc strings split)
cgrc doc net.Conn               # a type with its methods; net.Conn.readLine: one method
cgrc doc readLine               # look a name up in every module (here: net and os)
cgrc doc geometry/shape         # a module of your own: geometry/shape.cgr from the current directory
cgrc doc main.cgr area          # a declaration in a file
cgrc doc builtin                # println, make, ..., and the methods of built-in types (a.len(), o.or(x), ...)
```

```
$ cgrc doc strings.split
module strings

func split(s, sep string) []string
    split splits s at every sep: split("a,b,,c", ",") is ["a" "b" "" "c"]. With an empty sep: every character separately.
```

* `-all` shows every declaration of a module with its comment, `-src` the source (a whole function or module), `-u`
  also private declarations. Case is ignored when nothing matches exactly; a typo gets a suggestion.
* Write documentation as in Go: a comment right above a declaration (no empty line in between) that starts with the
  name (`// split splits s at every sep ...`), and a comment at the top of the file, followed by an empty line, for the
  module (`// strings: working with text.`). Lines that start with a tab after `//` are code examples.
* The functions the compiler writes itself (`fmt.printf`, `fmt.sscanf`, `json.encode`, ...) are listed too; fields of
  types whose fields are for the module itself (`net.Conn`, `os.File`, ...) show as `{ ... }`.
* `cgrc doc -json` writes the documentation of the standard library (or of the modules you name) as JSON: the API
  reference of the manual is made from it. A test checks that every public function and type of the standard library
  has a comment.
* The language server shows the same comments when you hover over a name.

### Formatting (cgrc fmt)

As `gofmt`: one fixed style, so nobody has to think about it.

```sh
cgrc fmt file.cgr          # the formatted file on stdout
cgrc fmt -w .              # format every .cgr file in this directory and below it, in place
cgrc fmt -l .              # list the files that are not formatted
cgrc fmt -d file.cgr       # show the changes as a diff
```

* Tabs for indentation: one level per block or bracket that stays open at the end of a line, `case` at the level of
  its `switch`, one extra level for a line that continues an expression after an operator.
* Spaces around binary operators, `:=` and `=`, after commas and keywords; none inside brackets, around `.` and `..`,
  between a function and its arguments, or around the `< >` of a generic type (`Option<int>`, `map<string, []int>`).
* Alignment with spaces of struct field types, the `=` of constants in a block, the values of a literal over several
  lines (`"key": value`), the bodies of consecutive one-line functions and comments at the end of consecutive lines.
* At most one empty line in a row, none at the start or end of a block; no `;` at the end of a line.
* The line breaks and comments stay where they are. A file with a syntax error is not formatted. The formatter works
  on the tokens (`internal/format`) and checks that the result has exactly the same tokens.
* In VS Code formatting happens on save (and with Format Document); see Editor support.

### Modules and the standard library

A program can consist of several files. Every file is a **module** with its own namespace; you bring in a module of your own
with `import` at the top of the file. The modules of the standard library (`strings`, `fmt`, `math`, `time`, `os`, `json`, `sqlite`, `http`, ... : all of them in the table below) are always
there, without import:

```go
import "geometry/shape"      // geometry/shape.cgr, from the directory of the main program
import m "math"              // allowed: an extra name of your own for a module (also from the standard library)

func main() {
    c := shape.Circle{r: 2}              // a type from a module
    println(c.area())                    // methods come along with their type
    println(shape.square(3).area(), m.sqrt(2.0))
    parts := strings.split("a,b,c", ",")
}
```

* **Finding**: an import path is a path from the directory of the main program, without `.cgr` (`"geometry/shape"` is
  `geometry/shape.cgr`). The module name is the last part of the path; with `import name "path"` you give it a name of your own
  (needed if two modules have the same last part, or if that is not a valid name).
* **Names of the standard library are taken**, because they work everywhere without import:
  * a file in the directory of the main program may not have such a name (`strings.cgr` next to `main.cgr` is an error);
  * a module of your own in a subdirectory with such a name is allowed, but gets another name when importing it:
    `import t "util/strings"`;
  * your own function, type or import name may not be called like a module of the standard library either (`strings`, `fmt`, `grid`, ...). A local variable may;
    it then hides the module within its scope.
* **Using**: functions and types of a module with `module.name`: `shape.area(x)`, `var c shape.Circle`, `shape.Circle{r: 1}`,
  `[]shape.Circle`. Inside a module you just use its own names without a prefix. Two modules may have a type or function
  with the same name.
* **Visibility**: everything is public by default. With `private` in front (`private func`, `private type`, also on a method) it can only
  be used inside its own module. Fields of a public struct are public.
* **Methods** can only be defined on a struct of the same module.
* **No cycles**: modules may not import each other (directly or through others); the error message names the whole cycle.
* **A folder can be one module**: when there is no `shapes.cgr` but a folder `shapes/` with `.cgr` files,
  `import "shapes"` takes all its files (not the `_test.cgr` ones) as one module. They share one namespace: a file uses
  what another declares, also `private` names, and can add **methods** to the structs of another file. The imports of
  one file count for all files of the module. A file and a folder with the same name is an error, and so is importing
  a file of a folder module on its own. `cgrc test` counts a test file in such a folder to the whole module (when there
  is no `x.cgr` next to `x_test.cgr`, or when a program imports the folder); `cgrc doc shapes` shows the whole module.
  Modules of one file work as before, also in a subfolder. See `examples/folders`.
* `main` is in the main program. Errors and panics in a module name the file (`panic: division by zero (lib/calc.cgr line 2)`).
  A panic inside the standard library also names the place in the program that called it: `panic: index out of range in
  strings.substr (called at line 3)`, `panic: math.mod: division by zero (std/math.cgr line 86, called at line 14)`.
  (The runtime keeps the place of the last call from the program into the library, `cgr_ucall`, per coroutine; a
  function of the program gives it back when it returns, so the calls of a callback do not stay behind.)
* Everything becomes one C file, with only the functions that are reachable from `main`: an unused function from a module or
  the standard library does not end up in it.

**The standard library** is part of the compiler (`internal/std/lib/*.cgr`, one file per module) and is mostly written in cgr
itself. What needs C (`math.sqrt`, `strings.ftoa`, ...) is a function without a body there: `func sqrt(x float) float`. The
compiler connects it to the runtime; in your own code a function without a body gives the error "function f has no body".
Besides that, `print`, `println`, `make`, the conversions (`int(x)`, `string(x)`, ...), `Some`/`None`/`Ok`/`Err` and `yield` work everywhere.

| Module    | Functions |
|-----------|----------|
| `strings` | `contains`, `index`, `lastIndex` (positions in characters, or -1), `count`, `hasPrefix`, `hasSuffix`, `substr`, `split`, `splitN`, `cut`, `join`, `repeat`, `trim`, `trimLeft`, `trimRight`, `trimPrefix`, `trimSuffix`, `trimChars`, `removeChars`, `padLeft`, `padRight`, `upper`, `lower`, `title`, `reverse`, `replace`, `less`, `lessFold`, `equalFold`; with a function: `fieldsFunc`, `indexFunc`, `mapChars`; for parsing input: `lines`, `fields`, `ints` (see below); numbers as text and back: `itoa(n) string`, `atoi(s) Result<int, string>`, `utoa(u) string`, `atou(s) Result<uint, string>`, `ftoa(f) string`, `atof(s) Result<float, string>` |
| `regexp`  | regular expressions (RE2/Go syntax): `compile`, `mustCompile`, `matches`, `escape`; `Regexp` with `matches`, `find`, `findIndex`, `findAll`, `groups`, `groupsAll`, `named`, `replace` (`$1`, `${name}`), `replaceFunc`, `replaceGroups`, `split` (see below) |
| `path`    | file paths: `join`, `joinAll`, `clean`, `dir`, `base`, `ext`, `stem`, `isAbs`, `split`, `rel`, `match` (`*`, `?`, `[a-z]`) |
| `csv`     | `parse`, `parseWith(text, ';')`, `records` (maps by the names in the first row), `format`, `formatWith` (RFC 4180) |
| `url`     | `parse` gives a `URL` (`scheme`, `user`, `host`, `port`, `path`, `query`, `fragment`) with `param`, `values`, `params`, `hostPort`, `toString`; `parseQuery`, `encodeQuery`, `escape`, `escapePath`, `unescape` |
| `gzip`    | `compress`, `compressLevel`, `decompress` (also zlib), `compressText`, `decompressText` (with zlib; linked only when used) |
| `template`| text templates as in Go's text/template: `parse`, `parseHTML` (escaped), `render(text, data)`; `Template` with `render(data)`; data as a `json.Value` (see below) |
| `zip`     | zip archives in memory: `write([]File) []byte`, `read(b)`, `readLimit(b, maxSize)`, `find(files, name)`; `File` with `name`, `data`, `modified` (with zlib) |
| `fmt`     | `printf(format, ...)`, `sprintf(format, ...) string`, `sscanf(text, format, vars...)`, `scanf(format, vars...)`: Go-style verbs (`%v %d %s %q %f %x %c %t %T ...`, flags, width, precision), checked at compile time (see below) |
| `heap`    | a priority queue: `heap.of(less)` gives a `Heap<T>` with `push`, `pop` (an `Option`, the smallest first), `peek`, `len`, `isEmpty`, `clear` |
| `grid`    | `Point` (`pt`, `add`, `sub`, `mul`, `equals`, `turnLeft`, `turnRight`, `manhattan`; `up`, `down`, `left`, `right`, `dirs4`, `dirs8`, `dir(c)`), `Grid<T>` (`new`, `parse`, `ofLines`, `show`; `width`, `height`, `inside`, `at`, `get`, `set`, `neighbors4`, `neighbors8`, `find`, `findAll`, `count`, `points`, `row`, `col`, `copy`) |
| `bigint`  | `Int` of any size, with the operators `+ - * / %`, `-x`, comparisons, `+=`: `of`, `parse`, `zero`; `add`, `sub`, `mul`, `div`, `rem`, `mod`, `pow`, `gcd`, `cmp`, `equals`, `sign`, `isZero`, `neg`, `abs`, `toString`, `toInt` |
| `slices`  | generic: `contains`, `index`, `count`, `equals`, `reverse`, `sum`, `min`, `max`, `unique`, `sortedKeys`; also methods of every array (`a.contains(x)`) and map (`m.sortedKeys()`) |
| `math`    | `abs` (int), `min`, `max` (of any ordered type: int, float, string, ...), `round` (halves away from zero), `trunc`, `sqrt`, `pow`, `floor`, `ceil`, `sin`, `cos`, `exp`, `log`; constants `PI`, `E`, `MAX_INT`, `MIN_INT` |
| `time`    | `now`, `date`, `dateUTC`, `unix`, `parse`, `parseUTC`, `since`, `until`, `sleep`, `formatDuration`; `Time` with `year`...`second`, `weekday`, `yearDay`, `format`, `add`, `addDate`, `sub`, `before`, `after`, `equal`, `utc`, `local`; constants `SECOND`, `MINUTE`, ... |
| `text`    | `language()`, `languages()`, `setLanguage(code)`, `translate(s)`, `fill(s, args)`; `get(id)`, `format(id, args)` for the messages of the standard library |
| `os`      | files (`readFile`, `writeFile`, `appendFile`, `readBytes`, `writeBytes`), directories (`stat`, `exists`, `isDir`, `isLink`, `listDir`, `walk`, `glob`, `mkdir`, `mkdirAll`, `remove`, `rename`, `workingDir`, `removeAll`, `copy`, `tempDir`, `makeTempDir`), streams (`File` from `open`, `create`, `openAppend`, `stdin`, `stdout`, `stderr`; `Reader`, `Writer`), the process (`args`, `getenv`, `exit`), other programs (`exec`, `shell`, `lookPath`, `Command` with `output()` and `start()`, which gives a `Process` with `readLine`, `wait`, `kill`; see below) |
| `random`  | `below(n)`, `between(lo, hi)`, `fraction()`, `chance(p)`, `normal(mean, stddev)`, `perm(n)`, `seed(n)`, `new(seed)` (an `Rng` with the same methods), `secureBytes(n)`, `secureBelow(n)` |
| `json`    | `encode(x)`, `pretty(x)`, `decode<T>(s)`, `toValue(x)`, `fromValue<T>(v)` for any type; `parse(s)`, `Value` with `encode()`, `pretty()`, `get(key)`, `at(i)`, `has`, `len`, `keys`, `items`, `kind`, `as...()` and `...Or(def)`; building with `object()`, `array()`, `str`, `integer`, `unsigned`, `number`, `boolean`, `null`, `set`, `add`, `remove` |
| `hash`    | `md5`, `sha1`, `sha256`, `sha512` (hex text) and `...Bytes`, `hmacSha256`, `hmacSha512`, `crc32`, `fnv1a`, `hex`, `fromHex`, `equal` |
| `base64`  | `encode`, `decode`, `encodeURL`, `decodeURL`, `encodeText`, `decodeText` |
| `net`     | TCP (`dial`, `dialTimeout`, `listen`, `listenShared`; `Listener` with `accept`, `addr`, `port`, `close`; `Conn` with `read`, `readFull`, `readLine`, `readAll`, `write`, `writeLine`, `writeBytes`, `closeWrite`, `setTimeout`, `close`), UDP (`udp`; `sendTo`, `receive`), `lookup`, `splitHostPort`, `joinHostPort` |
| `http`    | client (`get`, `post`, `send`; `newClient()` keeps cookies and follows redirects; `stream` reads a body as it comes), WebSockets (`websocket(url)`, `upgrade(r)`; `WebSocket` with `send`, `sendBytes`, `receive`, `ping`, `close`), server (`serve`, `serveOn`, `Handler`, `handlerOf`, `reply`, `replyType`), `Request` with `header`, `param`; `Response`; `escape`, `unescape`, `statusText` |
| `sql`     | PostgreSQL and MariaDB (MySQL) over the network, without client libraries: `open(url)`, `openWith`, `parseAddress`; `DB` and `Row` as in `sqlite` (plus `ping`, `driver`, `serverVersion`, `getTime`), `scan<T>` |
| `sqlite`  | databases with SQL (SQLite, part of cgr): `open`, `openReadOnly`; `DB` with `script`, `exec`, `insert`, `query`, `queryRow` (values for the `?` as arguments), `transaction`, `close`; `Row` with `getInt`, `getFloat`, `getString`, `getBool`, `getBytes`, `isNull`, `get`; `scan<T>(rows)`, `scanRow<T>` (see below) |
| `crypto`  | `seal`/`open` (AES-256-GCM), `sealText`/`openText`, `newKey`; Ed25519 `generateKey`, `keyFromSeed`, `sign`, `verify`; `hashPassword`/`checkPassword` (scrypt); `equal` in constant time (with OpenSSL; linked only when used) |
| `flag`    | command-line options: `integer`, `number`, `str`, `boolean` declare them, `parse(args, flags)` gives `Flags` with the same getters, `isSet`, `args`, `usage` |
| `logging` | `debug`, `info`, `warn`, `error`, `fatal` with a time and a level; `setLevel` (also `CGR_LOG`), `level`, `enabled`, `toFile`, `toStderr` |
| `watch`   | file watching: `paths(roots, intervalMs)` gives a `Watcher` with `next()` (an `Event`: `created`, `changed`, `removed` and the path), `events()`, `stop()` |
| `testing` | tests for `cgrc test` (see Tests); `t.tempDir()` gives a fresh folder that is removed after the test |
| `embed`   | files that are part of the program: `file`, `text`, `dir` (see below) |
| `webview` | windows with a web page (see below) |

**Packages: modules of other projects.** A project lists the packages it uses in `cgr.mod` (next to its main file,
or in a directory above it); `cgrc get` writes it, and `cgr.sum` with the commit and a hash of the files of every
package:

```sh
cgrc get github.com/ann/geom            # the newest version tag; also @v1.2.0, @main (a branch), @3f2a9c1 (a commit)
cgrc get -u                             # every package to its newest version
cgrc get github.com/ann/geom@none       # remove it
cgrc get                                # fetch what cgr.mod needs (a fresh checkout does this by itself)
```

```go
import "github.com/ann/geom"            // geom.cgr in the repository github.com/ann/geom
import "github.com/ann/geom/shape"      // shape.cgr in it

func main() {
    println(shape.area(geom.Point{x: 3, y: 4}))
}
```

```text
// cgr.mod
module example.com/notes                // optional: the path of this project, for others
require github.com/ann/geom v1.2.0
replace github.com/ann/geom => ../geom  // work on both at once (or => another git URL)
```

* An import path whose first part contains a dot is a package; the files of a package import each other with paths
  without a dot, from the root of the package. A package is a git repository: `https://<path>`, fetched with git (so
  git's credentials and `url.<base>.insteadOf` settings apply, also for private repositories).
* A version is a tag `vX.Y.Z`, or `v0.0.0-<12 hex digits>` for a commit without a tag. When packages require other
  packages (their own `cgr.mod`), the highest version that anything requires is used, as Go's minimal version
  selection does.
* Packages are kept in the cache: `CGR_CACHE`, or `cgr/pkg/<path>@<version>` in the cache directory of the system.
  A build (`cgrc`, `cgrc test`, `cgrc app`) fetches what is missing, as `cgr.sum` describes it: a tag that now points
  to another commit, or files with another hash, are an error (`cgrc get path@version` accepts the new state). The
  language server never fetches; it says `run cgrc get`.
* `testPackages` (in `tests/cgrc`) makes git repositories on disk that stand in for `https://example.com/...` (with
  `insteadOf`) and goes through `cgrc get`, a commit without a tag, `-u`, version selection between two packages, a
  fresh cache, a moved tag, a replace and the errors.

### Time (the module time)

```go
now := time.now()                                  // local time
println(now.format("EEEE d MMMM yyyy, HH:mm"))     // "Thursday 19 November 2026, 14:03"
t := time.dateUTC(2024, 2, 29, 13, 5, 9)
println(t.weekday(), t.addDate(0, 1, 0).string())  // 4 (Thursday), "2024-03-29 13:05:09 +0000"
switch time.parse("dd-MM-yyyy HH:mm", "05-11-2026 08:30") {
case Ok(p): println(p.sub(now) / time.HOUR, "hours")
case Err(e): println(e)                            // "day 31 does not exist in February 2026 (in ...)"
}
time.sleep(250 * time.MILLISECOND)                 // other coroutines keep running meanwhile
println(time.formatDuration(time.since(now)))      // "250.3ms"
```

* **A moment** (`time.Time`) is a fixed point in time in nanoseconds since 1970 UTC (so the range is 1677-2262, as in Go). You view
  it in the **local time** of the computer (with daylight saving time) or in **UTC**: `t.local()` and `t.utc()` give the same moment in the other
  view. `now()`, `date(...)`, `unix(...)` and `parse(...)` give local time; `dateUTC(...)` and `parseUTC(...)` UTC. `t.equal(u)`
  compares the moment (`==` compares whether it is the same object).
* **A duration** is an `int` in nanoseconds, with the constants `NANOSECOND`, `MICROSECOND`, `MILLISECOND`, `SECOND`, `MINUTE` and
  `HOUR`: `2 * time.SECOND`, `t2.sub(t1) / time.MINUTE`. `time.formatDuration(d)` gives `"1h30m0s"`, `"2.5s"`, `"150ms"`.
* **Arithmetic**: `t.add(d)`, `t.sub(u)`, `t.before(u)`, `t.after(u)`, `since(t)`, `until(t)`; `t.addDate(years, months, days)`
  keeps the clock time the same (also across a daylight saving change). Values outside their range carry over: `dateUTC(2026, 13, 1, ...)` is
  1 January 2027, day 0 is the last day of the previous month.
* **Components**: `year()`, `month()`, `day()`, `hour()`, `minute()`, `second()`, `nanosecond()`, `weekday()` (1 = Monday ... 7 =
  Sunday), `yearDay()`, `unix()`, `unixNano()`, `offset()` (seconds ahead of UTC).
* **Layout** (`t.format(layout)`, `parse(layout, text)`) with letters. Month and day names are in the current language of the module
  `text` (English by default); when parsing, case in names does not matter. Text between `'...'` is literal (`''` is a quote).

  | Letters | Meaning | | Letters | Meaning |
  |---------|-----------|-|---------|-----------|
  | `yyyy`, `yy` | year, 2 digits (`jjjj`, `jj` work too) | | `HH`, `H` | hour 00-23 |
  | `MM`, `M` | month 01-12, without leading zero | | `mm`, `m` | minute |
  | `MMM`, `MMMM` | `Mar`, `March` | | `ss`, `s` | second |
  | `dd`, `d` | day | | `S`...`SSSSSSSSS` | fraction of a second (`SSS` = ms) |
  | `EEE`, `EEEE` | `Thu`, `Thursday` | | `Z`, `ZZ` | time zone `+0100`, `+01:00` (parsing also accepts `Z` for UTC) |

  `parse` checks the date (no 31 February) and otherwise gives an `Err` with the position in the text. Without `Z` in the layout
  the times count as local time (`parse`) or UTC (`parseUTC`); with `Z` the time zone from the text applies.
* **`time.sleep(d)`** only lets the current coroutine sleep: the other coroutines of that worker keep running, and they wake up
  in the order of their wake times. A worker in which only sleeping is going on waits without using the processor, and does not count
  as stuck (sleeping is not a deadlock). Because something else can happen during the sleep, `sleep` counts as
  waiting for the compiler (like a channel operation): arguments from fields are kept alive.
* The library is written in cgr (`internal/std/lib/time.cgr`); only the clock, the local time zone (`localtime_r`, `mktime`) and
  sleeping are C. A test compares 400 random moments (layout, weekday, day of the year, parsing back; UTC and
  Europe/Amsterdam with daylight saving time) and `addDate` with Go's `time` package.

### Languages (the module text)

Everything the programmer sees from the compiler and the runtime (compile errors, panics, `CGR_TRACE` output) is English. What
the **standard library** says to the *user* of a program (the error in a `Result` from `strings.atoi` or `time.parse`, month and
day names) comes from a table per language, and can therefore be shown in the user's language:

```go
println(text.language(), text.languages())   // en [en nl]
text.setLanguage("nl")                       // or "nl_BE.UTF-8"; false if there is no table
println(t.format("EEEE d MMMM yyyy"))        // donderdag 29 februari 2024
switch strings.atoi("12x") {
case Ok(n): println(n)
case Err(e): println(e)                      // geen geheel getal: "12x"
}
```

* **The tables** are text files in the compiler, one per language: `internal/std/lang/en.txt`, `nl.txt`. Each line is
  `id = text`, with `{name}` placeholders and `#` comments:

  ```
  strings.notInteger  = not an integer: "{text}"
  time.badDay         = day {day} does not exist in {month} {year} (in "{text}")
  time.month.3        = March
  ```

  Adding a language is adding a file; the compiler turns all tables into code in the module `text`.
* **English is the default** and the fallback: a language without a table, or an id that a table leaves out, gives the English
  text. Every id must exist in `en.txt`; a test checks that every other table only uses those ids, with the same placeholders,
  and that every id the library asks for exists.
* **The language** comes from the environment (`LC_ALL`, `LC_MESSAGES` or `LANG`, e.g. `nl_NL.UTF-8`), or from
  `text.setLanguage(code)`. It applies to the whole program, all workers included.
* **In the library** a message is asked for by id: `text.get("time.month.3")`, or with values for the placeholders:
  `text.format("strings.notInteger", map<string, string>{"text": s})`.

### Translating a program

The programmer writes the strings that suit him, in any language. Translations go into tables next to the main file,
`translations/<language>.txt`, one line per string, `"source" = "translation"` (strings as in cgr, with the same escapes;
`#` starts a comment line):

```
# translations/nl.txt
"Hello, " = "Hallo, "
"{n} items, total {total} cents" = "{n} artikelen, totaal {total} cent"
```

The compiler builds the tables into the program. **Every string literal that is text and that has a translation in some
table** is replaced by a lookup in the current language (the same language as the standard library: from the environment,
or `text.setLanguage`). If the current language has no translation for it, the English table is used, and otherwise the
string stays as it is. A string without any translation costs nothing. The language codes of the tables are added to `text.languages()`, so `text.setLanguage("de")` works
for a program with `translations/de.txt`, even though the standard library has no German table (its messages then stay English).

**The English table.** A program is written in English (the same default as the standard library), so English needs no
translation and `translations/en.txt` is usually empty or absent. It is useful when the same English word has two meanings that
other languages translate differently. The programmer writes two different strings and lets the English table turn both into
the word itself:

```
# translations/en.txt                # translations/nl.txt
"string(text)" = "string"            "string(text)" = "tekenreeks"
"string(rope)" = "string"            "string(rope)" = "touw"
```

Because every language falls back to English, a language that lacks `"string(text)"` shows `string`, not `string(text)`.

**Data is not translated**, because that would change what the program does. A string literal is data when it is:

* compared (`==`, `!=`, `<`, ...) or a case value of a `switch`: `if answer == "yes"`, `case "add":`;
* a map key: `m["bread"]`, `map<string, int>{"bread": 1}`, `m.get("bread")`, `m.has(...)`, `m.set(k, v)` (the value is text),
  `m.delete(...)`;
* an argument of a function or method of the standard library: `strings.split(s, ",")`, `t.format("dd-MM-yyyy")`,
  `strings.atoi("12")`; except the first argument of `text.fill`;
* the receiver of a method (`"abc".len()`) or converted to bytes or chars (`[]byte("abc")`);
* the value of a constant (use `text.translate(name)` where it is shown);
* a string without letters (`", "`, `"\n"`, `"-->"`);
* written between **backquotes**: `` `en` `` is a raw string (as in Go: no escapes, it may span lines), and never translated. Use them for data the compiler
  cannot recognize by itself, such as `` []string{`en`, `nl`} `` or a value that is stored now and compared later.

**Warnings.** The compiler always warns about a string that is translated in one place but used as data in another
(`x := "yes"` and later `x == "yes"`: with a translation, x is `"ja"` and the comparison fails; write `` `yes` `` in both places),
because that is a bug in the program. The warnings about the tables themselves are off by default, because translating is
often the last step; `cgrc -translations` turns them on:

* a string of the program without a translation into a language that has a table (English excepted: it is the language of the
  program);
* a translation of a string that does not occur as text in the program (a typo, or a string that was changed or removed).

These are warnings, not errors; mistakes in the format of a table are errors.

* **A translation is made when the string is evaluated**: a string stored before `text.setLanguage` keeps its language. Normally
  a program gets its language once, from the environment, before it does anything.
* **Sentences with values** are the programmer's responsibility. `"Found " + n + " files"` has two strings that are translated
  separately. Better is one string with placeholders, so that a translation can change the word order:
  `text.fill("{n} files found", map<string, string>{"n": strings.itoa(n)})`.
* `text.translate(s)` translates a string that does not come from a literal (a constant, a value read from somewhere).
* **`cgrc -strings nl main.cgr`** prints the table for Dutch with every translatable string of the program in order of
  appearance, each with its place in the source: existing translations are filled in, missing ones are `""` (an empty translation
  is not used), and translations of strings that no longer occur are kept as comments at the end. It is a starting point for
  `translations/nl.txt`, also after the program has changed.

See `examples/i18n/` (a program in English with Dutch and German tables, and an English table for a word with two meanings).

### Files, streams and the process (the module os)

```go
func copyUpper(from, to string) Result<int, string> {
    in := os.open(from)?                       // a stream; every error is passed on with ?
    defer in.close()
    out := os.create(to)?
    defer out.close()
    n := 0
    for {
        switch in.readLine() {                 // the next line, without "\n" or "\r\n"; None at the end
        case Some(line):
            out.writeLine(strings.upper(line))?
            n++
        case None:
            switch in.error() {                // the end of the file, or an error?
            case Some(e): return Err(e)
            case None:
            }
            return Ok(n)
        }
    }
}

notes := os.readFile("notes.txt")?             // or a whole file at once
os.writeFile("copy.txt", notes)?
print("name? ")
switch os.stdin().readLine() { ... }           // stdin: what was printed appears first
```

* **Errors** are a `Result` with a message in the language of the user (see Languages): `cannot open "notes.txt": the file or
  directory does not exist`, in Dutch `kan "notes.txt" niet openen: het bestand of de map bestaat niet`. The common reasons
  (missing, no permission, already exists, a directory, not empty, disk full, ...) have a text in the tables; others get the text of
  the system. Functions that can only fail return `Result<bool, string>` (`Ok(true)`); writing returns the number of bytes.
* **Whole files**: `readFile(path)` (text; invalid UTF-8 becomes U+FFFD), `readBytes(path)`, `writeFile(path, s)` and
  `writeBytes(path, b)` (a new file, or an existing one emptied first), `appendFile(path, s)`.
* **Directories and information**: `stat(path)` gives a `FileInfo` (`name`, `size`, `isDir`, `modified` as a `time.Time`);
  `exists`, `isDir`, `listDir` (the names, sorted, without `.` and `..`), `mkdir`, `mkdirAll` (with the directories above it; one
  that exists is fine), `remove` (a file or an empty directory), `removeAll` (a directory with everything in it; a path that
  does not exist is fine), `rename`, `copy(from, to)` (a file), `workingDir()`.
* **Temporary files**: `tempDir()` is the folder for them (`TMPDIR`, on Windows `TEMP`/`TMP`, with `/`; otherwise `/tmp`),
  `makeTempDir("prefix-")` makes a new folder with a random name in it. In tests, `t.tempDir()` gives a fresh folder that
  `cgrc test` removes after the test.
* **Streams**: an `os.File` comes from `open` (reading), `create` (writing, emptied first), `openAppend` (writing at the end), or is
  one of `stdin()`, `stdout()`, `stderr()`. Methods: `readLine()`, `readAll()`, `read(n)` (at most n bytes; empty at the end),
  `write(s)`, `writeLine(s)`, `writeBytes(b)`, `flush()`, `close()` and `error()` (the error of the last `readLine`). `stdout()` is
  the same stream as `print`/`println`, so their output stays in order. Reading from `stdin` first writes out what was printed, so
  a question appears before the answer is read.
* **`os.Reader` and `os.Writer`** are interfaces (`readLine() Option<string>` and `write(s string) Result<int, string>`). A `File`
  has those methods, and so can a type of your own: a function that takes an `os.Writer` can write to a file, to stdout, or to
  something that collects the text in memory.
* **Closing**: close a file you opened when you are done (`defer f.close()`). A closed `File` cannot be used anymore, also not
  through another variable that refers to the same object (that gives the error "the file is not open"). At the end of the program
  everything that was written is saved, also for files that were not closed. Closing a standard stream only flushes it.
* **The process**: `args()` (the command-line arguments; `args()[0]` is the program), `getenv(name)` (`Option<string>`), and
  `exit(code)`, which stops the program at once with that exit code (output is written first; defers do not run).
* **Waiting**: reading and writing block the thread, so the other coroutines of that worker wait too (they are cooperative, see
  Coroutines). A program that must keep working while it waits for input can read in a worker of its own and send the lines over a
  link. A `File` belongs to one worker: do not use the same file from two workers.
* The module is written in cgr (`internal/std/lib/os.cgr`); the system calls (`fopen`, `getline`, `stat`, `opendir`, ...) are C.
  See `examples/files.cgr`.

### Networking (the modules net and http)

`net` has TCP connections, UDP packets and name lookups; `http` is a simple HTTP/1.1 client and server on top of it.
**Waiting for the network does not stop the worker**: a coroutine that waits for data, a connection or a name lets the
other coroutines run, as in Go. A server therefore handles every connection in a coroutine of its own:

```go
func handle(c net.Conn) {
	defer c.close()
	for {
		switch c.readLine() {
		case Some(line):
			c.writeLine("echo: " + line)
		case None:
			return            // the client closed the connection (c.error() says whether something went wrong)
		}
	}
}

func serve() Result<bool, string> {
	l := net.listen(":7000")?
	for {
		c := l.accept()?
		run handle(c)
	}
}
```

* **Addresses** are `"host:port"`: `"example.com:80"`, `"127.0.0.1:8080"`, `"[::1]:8080"`, `":8080"` (when listening: every
  interface, IPv6 and IPv4; when connecting: this machine). Port 0 gives a free port: `l.port()` tells which one.
* **TCP**: `net.dial(addr)` and `net.dialTimeout(addr, ms)` give a `Conn`; `net.listen(addr)` a `Listener` with
  `accept()`. A `Conn` reads through a buffer, so `readLine()` (an `Option`, as for a file), `read(n)` (what has arrived,
  at most n bytes; empty at the end), `readFull(n)` (exactly n) and `readAll()` can be mixed. `write`, `writeLine` and
  `writeBytes` wait until everything has been handed over. `closeWrite()` tells the other side that nothing more comes.
  A `Conn` is an `os.Reader` and an `os.Writer`.
* **Time limits**: `c.setTimeout(ms)` applies to every following read and write, `l.setTimeout(ms)` to `accept`;
  when it passes, the operation returns an error ("the time limit has passed").
* **Closing** a connection or listener wakes a coroutine that waits for it with an error: that is how a server is
  stopped (`l.close()` from another coroutine; `http.serveOn` then returns `Ok(true)`).
* **UDP**: `net.udp(":0")` (or `":5000"` to receive on a fixed port) gives a `UDPConn` with `sendTo(data, addr)` and
  `receive()`, which gives a `Packet` (`data`, `from`).
* **Names**: `net.lookup("example.com")` gives the IP addresses. A name is looked up in a separate thread (getaddrinfo
  blocks), so that too lets the other coroutines go on.
* **Errors** are a `Result` with a message in the language of the user: `cannot connect to 127.0.0.1:1: the connection
  was refused (nothing listens there)`.
* **Workers**: a `Conn` may be passed to a worker (`worker handle(c)`), which then uses it. A connection belongs to one
  worker at a time; in it, one coroutine may read while another writes, but two cannot both read (that is an error).
  `net.listenShared(addr)` lets several workers listen on the same port (SO_REUSEPORT): the system divides the
  connections, so a server uses every core.

**TLS** (encrypted connections, with OpenSSL):

```go
c := net.dialTLS("example.com:443")?                         // checks the certificate and the name
c = net.dialTLSConfig("localhost:8443", net.TLSConfig{caFile: "cert.pem"})?   // trust your own certificate
l := net.listenTLS(":8443", "cert.pem", "key.pem")?          // a server with a certificate and its key
```

* A TLS connection is an ordinary `Conn`: `readLine`, `write`, `setTimeout`, ... work as without TLS, and waiting (also
  during the handshake) lets the other coroutines run. `c.isTLS()` tells which kind it is.
* The client checks the certificate against the trusted certificates of the system, and the host name of the address
  (or `serverName`). `TLSConfig` has `serverName`, `caFile` (trust only those certificates), `insecure` (no check, only
  for tests) and `timeout` (ms, connecting and handshake together). A rejected certificate is an error such as `TLS with
  localhost:8443 failed: TLS handshake: the certificate is not accepted: self-signed certificate`.
* A server does the handshake of a connection with its first read or write, in the coroutine that handles it.
* TLS 1.2 and 1.3. A program that uses TLS is linked with OpenSSL (`-lssl -lcrypto`; on Debian/Ubuntu the package
  `libssl-dev`); the compiler only does that when the program uses it. `examples/tls` has a test certificate for
  `localhost`, an echo server and https.

**HTTP** (`http://` and `https://`):

```go
r := http.get("http://localhost:8080/hello?name=" + http.escape("Ann"))?
println(r.status, r.body, r.headers["content-type"])
r = http.post(url, "application/json", json.encode(order))?
r = http.send("PUT", url, map<string, string>{"Authorization": "Bearer x"}, body, 5000)?   // 5 s time limit

type Store struct { values map<string, string> }

func (s Store) handle(r http.Request) http.Response {       // a Store is an http.Handler
	switch r.param("key") {                                   // from ?key=... or a form in the body
	case Some(k):
		if r.method == "POST" {
			s.values[k] = r.body
			return http.reply(201, "stored")
		}
		...
	}
	return http.reply(404, "not found")
}

http.serve(":8080", Store{})?                                 // or http.handlerOf(f) for a function
http.serveTLS(":8443", "cert.pem", "key.pem", Store{})?       // https
```

* A **handler** is anything with a method `handle(r Request) Response`: a struct keeps the state of the server in its
  fields (cgr has no global variables). A plain function becomes a handler with `http.handlerOf(f)`.
* The server gives every connection a coroutine, keeps it open for following requests (keep-alive) until the client
  closes it or is quiet for a minute, and always sends `Content-Length`. It reads bodies with `Content-Length` or in chunks.
* The client sends `Connection: close` and reads answers with `Content-Length`, in chunks, or up to the end. A status
  like 404 is no error, that is an answer too. `http.get` and `send` do not follow redirects (the new address is in
  `r.header("location")`); a **Client** does.
* **A Client** (`c := http.newClient()`) keeps the cookies servers set and sends them back, follows up to `c.redirects`
  redirects (301, 302 and 303 continue with GET; 307 and 308 keep the method and body), sends `c.headers` with every
  request (not `Authorization` or `Cookie` to another host) and has a time limit `c.timeout`. `r.url` is the address
  the answer finally came from; `c.cookie(url, name)` and `c.setCookie` read and set cookies. Cookies are kept per host;
  `Domain`, `Path` and `Expires` are not looked at, `Max-Age=0` deletes one.
* **Streaming**: `http.stream(method, url, headers, body, ms)` (or `c.stream(...)`) returns when the headers are in;
  the `Stream` gives the body as it arrives with `next()` (pieces of bytes) or `readLine()` (server-sent events, logs,
  JSON lines), `readAll()`, and `close()`.
* **WebSockets** (RFC 6455): `ws := http.websocket("ws://host/path")?` (also `wss://`; `websocketWith` for headers and
  TLS settings), and in a handler `ws := http.upgrade(r)?`, after which the connection belongs to the WebSocket (the
  handler may also give it to a coroutine and return). `send(text)`, `sendBytes(b)`, `receive()` (an
  `Option<Message>`: `None` when closed, `error()` says why if it was not a normal close), `ping()`, `close()`,
  `setTimeout`. Pings are answered and fragmented messages joined by `receive`; one coroutine may receive while another
  sends. Messages are limited to 64 MB. `tests/cgrc/progs/webSocket` also talks to the server with frames written by hand.
* Header names are stored in lower case; `r.header(name)` accepts any case. Bodies are text (invalid UTF-8 becomes U+FFFD).
* **https**: `http.get("https://...")` and the others use TLS with the trusted certificates of the system (port 443
  by default); `http.sendTLS(method, url, headers, body, ms, net.TLSConfig{caFile: "cert.pem"})` with settings of your
  own. `http.serveTLS(addr, certFile, keyFile, handler)` serves https.
* `examples/webserver.cgr` is a key/value store as a web service that talks to itself.

**How it works.** Every socket is non-blocking. An operation that would wait registers the coroutine with the
socket and parks it; the worker's poller (epoll with edge triggering on Linux, `poll()` elsewhere or with
`-DCGR_NET_POLL`) wakes it when the socket is ready. The poller runs when the worker has nothing else to do (then it
sleeps in epoll until a socket is ready, a time limit or a `time.sleep` passes, or another worker wakes it through an
eventfd), and every 61 switches in between, so a busy coroutine does not starve the connections. A worker that waits for
the network is not idle, so that is no deadlock. Data to write is copied before waiting (another coroutine could change
the array meanwhile), and arrays and strings are only made after the last wait. A small HTTP server with one worker
answers about 65,000 requests per second over 50 keep-alive connections; Go's `net/http` with `GOMAXPROCS=1` about
74,000 on the same machine (2 cores, the load generator included).

### Command-line options, logging, file watching and templates

```go
flags := flag.parse(os.args()[1..], []flag.Flag{
    flag.integer("port", 8080, "the port to listen on"),
    flag.boolean("v", false, "verbose output"),
}) else usage {
    println(usage)                          // also for -h: the usage text, as Go's flag package writes it
    os.exit(2)
    return                                  // (an else block must end with return, break or continue)
}
port := flags.integer("port")               // and flags.args(): the arguments after the options

logging.info("listening on " + strings.itoa(port))   // 2026-11-23 17:40:01.123 INFO  listening on 8080
logging.setLevel("debug")?                  // or CGR_LOG=debug in the environment; toFile("app.log")? writes to a file

w := watch.paths([]string{"src"}, 200)      // looks every 200 ms
for {
    ev := w.next() else { break }           // None after w.stop()
    println(ev.kind, ev.path)               // "created", "changed" or "removed"
}

page := template.parseHTML("<h1>{{.title}}</h1>{{range .items}}<li>{{.name}}</li>{{else}}none{{end}}")?
html := page.render(json.toValue(data))?
```

* **flag**: options as `-name value`, `-name=value`, `--name` (a bool needs no value: `-v`, `-v=false`); `--` or the
  first argument that is not an option ends them. An unknown option, a missing or invalid value, or `-h` gives `Err`
  with a message and the usage text. The flags are a list you pass to `parse`, not globals (cgr has none).
* **logging** (not `log`: that is `math.log`): one line per message with the time and the level (`DEBUG`, `INFO`,
  `WARN`, `ERROR`) on stderr or in a file (appended); `fatal` logs and stops with exit code 1. The level comes from
  `CGR_LOG` (default `info`); `setLevel("off")` silences everything. Safe from several workers.
* **watch** polls: every interval it compares the size and modification time of the files under the roots (not in
  folders whose name starts with a dot, `node_modules` and `build`). That works the same everywhere and needs no system
  API; it is meant for tools such as reloaders, not for millions of files.
* **template** has the syntax of Go's `text/template`: `{{.a.b}}`, `{{$}}`, `{{if}}`/`{{else if}}`/`{{else}}`,
  `{{range}}` (with `$index` and `$key`; objects by sorted key) and `{{with}}`, each with `{{end}}`; `{{define "x"}}` and
  `{{template "x" .}}`; the functions `len`, `upper`, `lower`, `json`, `eq`, `ne`, `not`, `and`, `or`, `join`, `raw`;
  pipes (`{{.name | upper}}`), comments and `{{-`/`-}}`. The data is a `json.Value` (cgr has no reflection;
  `json.toValue(x)` turns any value into one). Errors name the line. `parseHTML` escapes `& < > " '` in what the actions
  write, except with `raw`.

### Encryption, signatures and passwords (the module crypto)

```go
key := crypto.newKey()                          // 32 random bytes
sealed := crypto.seal(key, []byte("secret"))?   // AES-256-GCM: nonce + cipher text + tag
plain := crypto.open(key, sealed)?              // Err when the key is wrong or the data was changed

keys := crypto.generateKey()                    // Ed25519: keys.public, keys.secret
sig := crypto.sign(keys.secret, msg)?
println(crypto.verify(keys.public, msg, sig))

stored := crypto.hashPassword(password)?        // "$scrypt$15$8$1$<salt>$<hash>"
if crypto.checkPassword(attempt, stored) { ... }
```

* `sealWith`/`openWith` add data that is checked but not encrypted (such as a record id); `sealText`/`openText` give
  base64 for cookies and JSON. `keyFromSeed` makes the key pair of a stored secret key; `equal` compares in constant time.
* The field is `secret`, not `private` (a keyword). Passwords use scrypt with N=2^15, r=8, p=1 (about 0.1 s and 32 MB);
  `checkPassword` reads the parameters from the stored hash.
* It uses OpenSSL's libcrypto, so a program with `crypto` is linked like one with TLS (`-lssl -lcrypto`; on Windows
  MSYS2's openssl). `TestCrypto` checks against Go: Go opens what cgr sealed and verifies its signatures, and the
  other way around, plus the scrypt vector of RFC 7914.

### Windows with a web page (the module webview)

```go
w := webview.open("Notes", 800, 600)?            // or openWith(webview.Options{title, width, height, fixedSize, devTools})
w.loadFile("ui/index.html")?                      // also navigate(url) and setHtml(html): they return when the page has loaded
println(w.pageTitle()?)                           // the <title> of the page
w.setTitle("Notes (2)")?
w.bind("save", func(args json.Value) Result<json.Value, string> {   // in the page: await save(text)
	os.writeFile("notes.txt", args.at(0).stringOr(""))?
	return Ok(json.str("saved"))
})?
n := w.eval("document.querySelectorAll('li').length")?.intOr(0)    // JavaScript in the page, its value as JSON
w.wait()                                          // until the user closes the window (or close() in another coroutine)
```

**The page and the program talk to each other.** `w.bind(name, f)` makes `f` callable from JavaScript as `name`
(`a.b.c` makes nested objects), in the page that is shown and every page loaded later. A call returns a Promise: it is
resolved with the `json.Value` of `Ok`, or rejected with an `Error` whose message is the text of `Err`. `w.eval(js)`
runs JavaScript in the page and gives its value as a `json.Value`; an exception is an `Err` with its message.

* A small bridge script is put into every page (`window.__cgr`): a call posts `{id, name, args}` as JSON
  (`window.webkit.messageHandlers.cgr.postMessage`, `window.chrome.webview.postMessage`) and keeps the Promise; the
  answer comes back as a script `window.__cgr.done(id, ok, value)`. Binding adds the script for future pages
  (`WebKitUserContentManager`, `AddScriptToExecuteOnDocumentCreated`) and runs it in the current page.
* The GUI thread puts the messages of a window in its inbox; the first `bind` starts a coroutine (in the worker that
  called it) that takes them one by one, and runs **every call in a coroutine of its own**: a slow function does not hold
  up the others, and a function may use the window itself (`eval` inside a bound function works). A panic in a bound
  function stops only its coroutine; the Promise is rejected with `panic: <message>` (and the panic is printed).
* `eval` wraps the script so that both engines give the same thing: `JSON.stringify({ok, v})` or `{ok: false, e}`, so
  values are JSON, `undefined` is `null`, and exceptions are errors (WebView2 would otherwise give `null`). A Promise is
  not waited for.
* Every page in the window can call the bound functions: be careful with `navigate` to pages you do not control.

**Binding a whole struct: `w.bindAll(app)`.** Every public method of the struct becomes callable as
`App.method(...)` in the page (the name of the struct; `w.bindAllAs("Notes", app)` for another name), and
`cgrc bindings main.cgr` writes `bindings.js`, which describes them with JSDoc:

```go
type App struct { notes []Note }
func (a App) add(title string, tags []string) Note { ... }
func (a App) find(id int) Result<Note, string> { ... }    // Err rejects the Promise with its message
func (a App) reset() { ... }                              // resolves to null
w.bindAll(app)?
```

```js
// bindings.js (generated)
/**
 * @typedef {Object} Note
 * @property {number} id
 * @property {string} title
 * @property {Array<string>} tags
 */
/**
 * find gives the note with this id.          (the comment above the method)
 * @param {number} id
 * @returns {Promise<Note>}
 */
App.find = App.find || function (id) { return window.__cgr.call("App.find", [id]); };
```

* cgr has no reflection, so **the compiler writes the glue**, as for `json.encode`: per struct a module from a template
  with one `w.bind` per method. The bound function checks the number of arguments, reads each one with
  `json.fromValue<T>` (an argument of the wrong type rejects the Promise with `App.add: argument tags[0]: expected a
  string, found a number`), calls the method, and gives the result with `json.toValue`; a `Result<T, string>` gives the
  value of `Ok` or rejects with the error, a method without a result gives `null`.
* The types of the parameters and results must be types JSON can carry; otherwise it is a compile error that names the
  method (`bindAll: parameter c of App.f: chan int cannot be converted to JSON`). A `Result` needs a string error.
  Private methods stay out; a generic struct cannot be bound, nor a struct whose name would replace an object of the
  page (`Window`, `Object`, `JSON`, ...: use `bindAllAs`).
* `bindings.js` defines the functions too (`App.find = App.find || ...`), so a page works the same whether or not it
  loads the file; its job is to tell the editor the parameters, results and object types (VS Code reads JSDoc in `.js`
  files). The checker keeps a description of what is bound (`ast.Module.Bound`, `JSTypes`) for `cgrc bindings`.

The first step of a Wails-like toolkit: a native window with a web view, on Linux with GTK 3 and WebKitGTK (building needs
`libwebkit2gtk-4.1-dev`; `cgrc` adds the flags of `pkg-config webkit2gtk-4.1`), on Windows with WebView2, the Edge engine
of Windows 10 and 11. It is written in C in the runtime (`CGR_WEBVIEW`, only compiled when a program uses the module):

* **A GUI thread of its own.** All windows live on one thread that runs the event loop of the system (`gtk_main`, or a
  Windows message loop). A call from cgr becomes a command that is handed to that thread (`g_idle_add_full`,
  `PostMessage` to its message-only window, which also works while a dialog runs); the coroutine waits on a pipe until it has been carried out, as for a name lookup or a program
  that runs. So only that coroutine waits: the scheduler, the other coroutines and the workers go on, and windows can be
  used from any coroutine and any worker. Commands that finish later (a page that loads, `wait` until the window is
  closed, `open` on Windows until WebView2 is ready) are kept by the window and finished by its events (`load-changed`,
  `NavigationCompleted`, `destroy`, `WM_DESTROY`).
* **WebView2 from C**, without the SDK header and without `WebView2Loader.dll`: the methods are called by their place
  in the COM vtable, the handler objects are small C structs with a vtable, and the runtime is found as the loader of the
  SDK finds it (the registry key of the Edge WebView2 Runtime, `EmbeddedBrowserWebView.dll`). Its data goes to
  `%LOCALAPPDATA%\cgr\webview\<program>`. The window is DPI-aware.
* `pageTitle` asks the document itself (a script), because the browser engine reports a new title only a moment after
  the page has loaded. Only the events of the page that a command started count, not the end of an earlier one.

**Events, embedded files and dialogs.**

```go
w.on("changed", func(text json.Value) { ... })          // in the page: cgr.emit("changed", textarea.value)
w.emit("status", json.str("saved"))?                     // in the page: cgr.on("status", msg => ...)

webview.setAssets(embed.dir("frontend"))                 // the frontend inside the executable
w.loadAsset("index.html")?                               // cgr://app/index.html (Linux), https://cgr.localhost/index.html (Windows)

file := w.openFile("Open a note", []string{"*.txt"}) else { return }   // Option<string>
w.saveFile("Save as", "note.txt")    w.chooseFolder("Export to")    w.message("Done", "Saved.")    w.confirm("Quit", "Sure?")
```

* **Events** go both ways. `cgr.emit(name, data)` in the page reaches every function registered with `w.on(name, f)`,
  each call in a coroutine of its own; `w.emit(name, data)` calls the listeners of `cgr.on(name, f)` in the page
  (`cgr.off`, `w.off` remove them). The bridge (with `window.cgr`) is now in every page from the start.
* **Assets**: `webview.setAssets(files)` copies files into the runtime, and the pages load them from the program
  itself: on Linux through a URI scheme of its own (`cgr://app/...`, registered as secure and CORS-enabled, so
  `fetch` and modules work), on Windows through `https://cgr.localhost/...`, which WebView2 hands to the program
  (`AddWebResourceRequestedFilter`, `WebResourceRequested`, a memory stream). The GUI thread answers the requests
  from that copy, with the MIME type by extension; a missing file is a 404.
* **Dialogs**: `openFile` (with patterns), `saveFile` (with a suggested name, confirming an existing file),
  `chooseFolder`, `message`, `warning` and `confirm`, modal for the window: GTK's file chooser and message dialogs, or
  `GetOpenFileNameW`, `GetSaveFileNameW`, `SHBrowseForFolderW` and `MessageBoxW`. A cancelled dialog is `None`;
  paths have `/` on every system. While a dialog is open the GUI thread runs its event loop inside it: the other windows
  and calls go on (on Windows the commands therefore go to a message-only window, whose messages a dialog's loop also
  delivers).
* **The end of the program**: the GUI thread is stopped first; on Linux the program then ends without the clean-ups of
  WebKit, which may only run on the thread that started it (they aborted the program on the main thread).
* Commands now reach the GTK thread with `g_idle_add_full`: `g_main_context_invoke` ran a command on the calling thread
  when nobody held the main context at that moment (just after the GUI thread had started), which WebKit does not allow.

**The window, its life, menus and the desktop.**

```go
w := webview.openWith(webview.Options{title: "Notes", width: 900, height: 600, minWidth: 400, minHeight: 300,
	frameless: false, alwaysOnTop: false, hidden: false})?
w.center()    w.setPosition(100, 80)    w.setMinSize(400, 300)    w.setMaxSize(1600, 1200)
w.maximize()  w.minimize()  w.restore()  w.toggleMaximize()  w.setFullscreen(true)  w.setAlwaysOnTop(true)
w.hide()  w.show()  w.focus()  w.bounds()? (x, y, width, height)  w.state()? ("normal", "maximized", ...)

w.onClose(func() bool { return !dirty || w.confirm("Notes", "Close without saving?") })
w.onDomReady(func(url string) { ... })
w.onFileDrop(func(paths []string) { ... })

w.setMenu([]webview.MenuItem{
	webview.submenu("&File", []webview.MenuItem{
		webview.item("&Open…", "Ctrl+O", open), webview.separator(), webview.item("&Quit", "Ctrl+Q", quit),
	}),
})?
w.shortcut("F5", reload)?

w.setClipboardText("copied")?    text := w.clipboardText()    webview.openURL("https://example.com")?
files := w.openFilesWith(webview.FileDialog{title: "Add photos", dir: home,
	filters: []webview.FileFilter{webview.FileFilter{name: "Images", patterns: []string{"*.png", "*.jpg"}}}})
```

* **From the page** the same through `cgr.window`: `setTitle`, `setSize`, `setPosition`, `center`, `maximize`,
  `minimize`, `restore`, `toggleMaximize`, `setFullscreen`, `setAlwaysOnTop`, `hide`, `show`, `close` (as the close
  button: `onClose` applies) and `startDrag`. An element with `data-cgr-drag` moves the window when it is dragged (a
  double click maximizes): the title bar of a `frameless` window. These messages are handled by the GUI thread itself
  (`\u0001op|a|b`), without the program.
* **onClose** turns the close button, Alt+F4 and `cgr.window.close()` into the event `cgr:close` (GTK `delete-event`,
  `WM_CLOSE`); the window only closes when the function gives true. `w.close()` always closes.
* **Menus**: `setMenu` gives a menu bar (GTK `GtkMenuBar` above the page, or a Win32 menu) with mnemonics (`&File`)
  and shortcuts shown next to the items; `shortcut` adds a key without an item. The keys work while the page has the
  focus: GTK's `key-press-event` of the window comes before the page, and on Windows WebView2's
  `AcceleratorKeyPressed` hands them over (keys outside the page go through the message loop). The runtime gets the
  menu as lines with numbers; a chosen item comes back as the event `cgr:menu` and runs its function in a coroutine.
* **File drop**: on Linux the GTK signal `drag-data-received` of the web view (before WebKit opens the file); on
  Windows the page posts the `File` objects of the drop with `postMessageWithAdditionalObjects` and the runtime takes
  their paths (`ICoreWebView2File`, WebView2 runtime 113 and later). The page cannot fake the events of the runtime
  (`cgr:menu`, `cgr:close`, `cgr:drop`): those from the page are dropped.
* **Clipboard** through GTK's clipboard or the Win32 clipboard (text); **openURL** with `xdg-open`, `open` or
  `url.dll,FileProtocolHandler` (only `https:`, `http:`, `mailto:` and `vscode://`).
* **File dialogs**: `openFileWith`, `openFilesWith` (several files) and `saveFileWith` take a `FileDialog` with a
  starting directory and named filters.
* `cgrc bindings -ts` writes TypeScript declarations (`bindings.d.ts`: interfaces for the structs, the bound objects
  and `cgr` with `cgr.window`); `cgrc app dev` and `build` keep a `frontend/bindings.d.ts` up to date when there is one.

`examples/notes` now has a menu with shortcuts, asks before closing with unsaved changes, and opens a dropped file.
`tests/cgrc/webview_test.cgr` checks the window operations, `onClose` and the clipboard (`windowing.cgr`), the menu and
shortcuts with `xdotool` (`keys.cgr`) and several files in a dialog; `testBindings` also the `.d.ts` (with `tsc` if
there is one). File drop is not tested automatically (`xdotool` cannot drag files).

**The tray, notifications and the rest of the desktop.**

```go
if !webview.singleInstance("org.example.notes")? { return }      // a second start hands its arguments to the first
w.onSecondInstance(func(args []string, dir string) { w.show() })

w.setTray(webview.Tray{icon: embed.file("icon.png"), tooltip: "Notes", menu: []webview.MenuItem{
	webview.item("&Show", "", func() { w.show() }), webview.item("&Quit", "", quit)}})?
w.onTrayClick(func() { w.show() })
webview.notify("Notes", "Saved")?

answer := w.ask(webview.MessageDialog{kind: "question", title: "Notes", message: "Save the changes?",
	buttons: []string{"Save", "Don't save", "Cancel"}, cancelButton: "Cancel"})?   // the label of the chosen button
w.onContextMenu(func(target string) []webview.MenuItem { ... })   // <li data-cgr-menu="note:12">: right click

w.setAssetHandler(func(r webview.AssetRequest) webview.AssetResponse { ... })   // fetch("api/notes") without a server
w.onConsole(func(level, text string) { ... })   // console.log of the page (cgrc app dev shows it in the terminal)
w.once("loaded", f)    w.onMultiple("tick", 3, f)    // also cgr.once / cgr.onMultiple in the page

webview.screens()?   w.screen()?   webview.darkMode()   w.onThemeChange(func(dark bool) { ... })
w.setZoom(1.25)?   w.setBackground("#1e1e1e")?
webview.openWith(webview.Options{background: "#1e1e1e", theme: "dark", translucent: true, backdrop: "mica"})
```

* **Tray**: on Linux a *StatusNotifierItem* with its menu as `com.canonical.dbusmenu` on the session bus, written with
  GDBus (no extra library): KDE, the GNOME of Ubuntu (plain GNOME needs the AppIndicator extension), XFCE and others
  show it. Without such a host it falls back to GTK's icon in an X11 tray. On Windows `Shell_NotifyIcon`, with the
  window receiving its messages (a hidden window is fine: a program that lives in the tray); after a restart of
  Explorer the icon comes back. The icon is a PNG.
* **Notifications**: Linux through `org.freedesktop.Notifications`; Windows as the balloon of a tray icon (that of a
  window, or one of its own for the moment), which Windows 10 and 11 show as a notification. (WinRT toasts would need
  an app registration with an AppUserModelID and a shortcut, which a plain .exe does not have.)
* **One instance**: Linux an abstract Unix socket `cgr-<uid>-<id>`, Windows a named mutex and a named pipe; the
  arguments and working directory of a later start arrive as the event `cgr:second` (queued until `onSecondInstance`).
* **ask**: 1 to 3 buttons of your own. GTK: a `GtkMessageDialog` with those buttons; Windows: a `MessageBox` of a
  standard set whose buttons get the labels (a CBT hook), so keep them short. (Wails has custom buttons on macOS only.)
* **Context menus**: the bridge catches `contextmenu` on an element with `data-cgr-menu`, the program builds the menu
  at that moment (so it can depend on what was clicked), and the GUI thread shows it (`gtk_menu_popup_at_rect`,
  `TrackPopupMenu`). Other elements keep the menu of the browser engine.
* **Asset handler**: requests for assets that `setAssets` lacks wait in the GUI thread (a `WebKitURISchemeRequest`, a
  WebView2 deferral) until the handler has answered, with method, path, query and body (POST).
* **Console**: the bridge wraps `console.log` and friends and reports uncaught errors and rejected Promises.
* **Screens and theme**: `GdkMonitor` and `EnumDisplayMonitors` (sizes in the pixels of the page, with the scale);
  dark mode from the desktop's `color-scheme` (the settings portal) or the GTK theme, and on Windows from
  `AppsUseLightTheme`, with an event when it changes. `theme` sets GTK's dark preference or the title bar of Windows
  (`DWMWA_USE_IMMERSIVE_DARK_MODE`); `backdrop` is Mica, Acrylic or Tabbed on Windows 11 (`DWMWA_SYSTEMBACKDROP_TYPE`
  behind a translucent window); on Linux `translucent` gives the window an alpha channel.

`examples/desktop` puts it together: a task list that lives in the tray, runs once, has a context menu per task, asks
with its own buttons, notifies, fetches from its own asset handler and follows the theme. `tests/cgrc/webview_test.cgr`
checks screens, zoom, the console, `once`/`onMultiple`, the asset handler and one instance (`features.cgr`), the theme
event (`theme.cgr`), `ask` and the context menu with `xdotool` (`ask.cgr`), and the tray and a notification on a private
session bus, where `tests/cgrc/testdata/webview/sniwatcher.c` plays the desktop: it reads the item, its icon and menu,
clicks it and its first menu item (`tray.cgr`).

**Tools for apps: `cgrc app`.**

```sh
cgrc app new notes            # a project: main.cgr, app.json, appicon.png, frontend/ (index.html, style.css, app.js, bindings.js)
cgrc app new -template vite notes   # the same with a Vite project as the frontend (npm)
cd notes && cgrc app dev      # run it; a change in a .cgr file rebuilds and restarts it, a change in frontend/ reloads the page
cgrc app build                # build/notes (with notes.desktop and the icon), or build/notes.exe for Windows
cgrc app doctor               # is everything there: C compiler, WebKitGTK or windres and WebView2, OpenSSL, zlib
```

* **new** fills a directory from a template (embedded in cgrc): an `App` struct bound with `bindAll`, an embedded
  frontend that calls it and listens to an event, `app.json` (name, title, version, description, company, copyright),
  a generated icon and a `README.md`; it writes `frontend/bindings.js` right away.
* **dev** builds into a temporary directory and runs the program with `CGR_DEV_ASSETS` (the frontend directory) and
  `CGR_DEV_VERSION` (a file with a counter). With those the runtime serves the assets from disk instead of the embedded
  copy, puts a script into the pages of the assets that asks for the counter every 400 ms and reloads the page when it
  changes, turns on the developer tools, writes the output line by line, and passes the console of the page on to
  stderr (`[page log] ...`, with uncaught errors). cgrc watches the files: a change in
  `frontend/` raises the counter (no build), a change in a `.cgr` file writes `bindings.js` again and rebuilds; when that
  works the program is restarted, otherwise the errors are shown and the old one keeps running. A subfolder with an
  `app.json` of its own is another app and is not watched (a project made with the designer inside its folder). It
  compiles with `-O0 -g`, and takes an unchanged program from the build cache. When the app ends,
  `cgrc app dev` ends too; Ctrl+C stops both.
* **A frontend with its own tools** (Vite, and with it React, Vue, Svelte, ...): `app.json` gets a section `frontend`, as
  the `frontend:*` keys of Wails:

  ```json
  "frontend": {"dir": "frontend", "install": "npm install", "dev": "npm run dev", "devServer": "auto",
               "build": "npm run build", "dist": "frontend/dist", "bindings": "frontend/src"}
  ```

  `cgrc app dev` runs `install` when there is no `node_modules`, starts `dev` (its output as `[frontend] ...`), reads
  the address from its output (`devServer: "auto"`, or give it), waits until it answers (on 127.0.0.1 or ::1), and
  runs the app with `CGR_DEV_SERVER`. The runtime then sends every asset request to `webview.cgr`, which asks the dev
  server with a small HTTP/1.1 client on `net` (not the module `http`, which would bring OpenSSL into every app) and
  answers with its type and body; a 404 goes on to `setAssetHandler`. So the page keeps the address of the app
  (`cgr://app/`, `https://cgr.localhost/`), and the bindings, events and the asset handler work as in the release
  build. The hot reload of Vite connects to the dev server directly (the template's `vite.config.js` sets `hmr` for
  that). `.cgr` changes rebuild and restart as before; when the app ends or `cgrc app dev` stops, the dev server is
  ended with all its processes. `cgrc app build` runs `build` first, so that `embed.dir("frontend/dist")` embeds
  fresh output; `dist` gets a placeholder page when it does not exist yet, so the program compiles before the first
  build. `bindings` says where `bindings.js` (and `bindings.d.ts`) go. `cgrc app new -template vite` makes such a
  project (plain JavaScript with Vite 6).
* **build** makes the release build (`-O2 -s`) in `build/`. For Windows it turns `appicon.png` into an `.ico` (256, 48,
  32 and 16 pixels, as PNG; an `appicon.ico` next to it, with sizes drawn by hand, is used as it is instead), and compiles it with `windres` together with the version information from `app.json` and a
  manifest (per-monitor DPI awareness, the common controls 6 for the dialogs, UTF-8 as the code page); the program is a
  GUI program (`-mwindows`: no console window; `-console` keeps it). On Linux there is a `.desktop` file next to it.
  `-cc x86_64-w64-mingw32-gcc-posix` builds the Windows version on Linux (with `x86_64-w64-mingw32-windres`).
* The VS Code extension has *cgr: Run the app in development mode* and *cgr: Build the app for release*.

`testAppVite` (`tests/cgrc/apps_test.cgr`) makes a Vite project, runs `npm install` (skipped without npm or the
registry), and runs `cgrc app dev` under Xvfb: the page comes through the proxy with the address `cgr:`, a CSS change
goes to the page over Vite's hot reload, a change in `main.cgr` restarts the app, and the dev server is gone when the
app ends; then `cgrc app build` builds the frontend and embeds it.

`examples/notes` is a small app with all of it: the frontend embedded with `embed.dir`, a struct `App` bound with
`bindAll` (`frontend/bindings.js`), events for the text, the numbers and a clock, and opening and saving with the file
dialogs; it runs once (a second `cgrc -run main.cgr other.txt` opens that file in the first).
`tests/cgrc/webview_test.cgr` also answers the dialogs of `tests/cgrc/testdata/webview/dialogs.cgr` with `xdotool`.

`examples/webview` shows a local page with a button that calls a method of the struct `App` (bound with `bindAll`,
described by its `bindings.js`), a page from a string, and a coroutine
that keeps changing the page (`eval`) and the title while the program waits for the window. `tests/cgrc/testdata/webview/bridge.cgr`
tests the calls: results, errors and panics in bound functions, a slow call next to a quick one, a bound function that
uses `eval`, binding after the page has loaded, bindings that stay for a new page, and a window of a worker with its own
bindings. `tests/cgrc/webview_test.cgr` runs it and `tests/cgrc/testdata/webview/wt.cgr` (two windows, a page that
loads while other coroutines go on, errors, a window of a worker, `wait` that wakes up when another coroutine closes the
window) on a virtual display (Xvfb); the Windows test kit runs both on Windows.

### A GUI designer (designer/)

`designer/` is **cgr GUI Designer**: a drag-and-drop designer for the GUI of a cgr desktop app (components, GUI,
object tree and properties, as in Delphi and Visual Basic), itself a cgr app with a Svelte frontend. It is the Wails
GUI Designer moved to cgr: the same editor, with its backend (projects, the code generator, running `cgrc app`)
rewritten in cgr. `cd designer && cgrc app dev` runs it; see `designer/README.md`.

* **New** makes a complete `cgrc app` project with Vite; **Save** stores the design in `<name>.gui` (a zip with
  `gui.json`, so designs of the Wails version open as they are) and generates `frontend/src/gui.js` and `gui.css`
  (the GUI in the page) and `gui/gui.cgr` (the type `GUI`, an item type per kind with setters and getters, and a copy
  of the state), and appends missing handlers to `gui/handlers.cgr`, which is yours. `gui/` is a folder module, so
  the handlers are methods of the generated `GUI`. **Run** and
  **Build** run `cgrc app dev` and `cgrc app build` and show their output; Stop ends them with what they started.
* A handler is a method of `GUI`; what the program keeps between events goes in `App` (yours, in the same file),
  which the handlers reach as `g.app`:

  ```go
  func (g GUI) ButtonOKClick(values map<string, json.Value>) Result<bool, string> {
  	if g.EditPassword.getText() == "" {
  		g.LabelMessage.setCaption("Enter your password")
  	}
  	return Ok(true)
  }
  ```

* `main.cgr` makes the GUI and attaches it: `g := gui.new(gui.App{w: w})`, `g.attach(w)?`. The page calls one bound
  function, `GUI.dispatch`, which records the state of the inputs and runs the handler; setters send `gui:set`
  events, the page reports changes as `gui:changed`.
* The generator gives the same `gui.js` and `gui.css` as the Go generator of the Wails version (checked on a set of
  designs with every item type, border, flexbox, grid and theme property). `cgrc test ./...` in `designer/` runs its
  tests; `testDesignerEndToEnd` in `tests/cgrc/apps_test.cgr` runs `designer/e2e.cgr`, which drives the designer in a
  window: it opens a project, saves it with Ctrl+S and builds it with Ctrl+B.
* It needed four things from cgr that are now in the standard library: `os.Command.start` (output as lines while
  the program runs, and `kill` of the whole process tree), `os.lookPath`, the module `zip`, and `vscode://` links in
  `webview.openURL`.

### Showing values, and helpers for arrays

**`println` and `%v` show every value**, as Go's `%v`; for types the runtime does not know itself the compiler writes
the conversion (`internal/check/show.go`, as for `json.encode`):

```go
println(p)                          // {ann 31 [a b] {1 2} Some({bob 0 [] {0 0} None})}
fmt.printf("%+v\n", Point{x: 3})    // {x:3 y:0}
println(o, n, strings.atoi("x"))       // Some(3) None Err(not an integer: "x")
println(map<string, int>{"a": 1})   // map[a:1]
println(shapes)                     // [{1} {2}]: the struct inside an interface
println(bigint.of(2).pow(70))       // 1180591620717411303424: toString()
```

* A struct with a method `toString() string` shows as its result (Go's `String()`): `bigint.Int`, `time.Time`
  (`2026-11-21 14:03:05 +01:00`), `json.Value` (JSON text) and your own types.
* Maps show in their own order; functions as `<func(int) int>`; a struct that contains itself is cut off from 20
  levels deep (`{...}`).

**Arrays have generic helpers** (the module `slices`, as Go's package slices; `a.contains(x)` is
`slices.contains(a, x)`):

```go
a := []int{3, 1, 2, 3}
a.contains(2), a.index(3), a.count(3)    // true 0 2
a.sum(), a.min(), a.max()                // 9 Some(1) Some(3)
a.unique()                               // [3 1 2]
a.reverse()                              // a itself: [3 2 1 3]
a.equals([]int{3, 2, 1, 3})              // true (the same as ==)
m.sortedKeys()                           // the keys of a map, sorted
```

* `contains`, `index`, `count` and `equals` use `==`, so they compare content, also of structs. `sum` works on numbers, `min`
  and `max` on numbers, char and string (`None` for an empty array).

### Formatted output (the module fmt)

```go
fmt.printf("%-10s %5d %8.2f\n", name, count, price)   // as Go's fmt.Printf
line := fmt.sprintf("stack: %d of %d", a, b)
fmt.printf("%x %#x %08b %q %v %T\n", 255, 255, 5, "a\"b", []int{1, 2}, 2.5)   // ff 0xff 00000101 "a\"b" [1 2] float
```

* The verbs, flags, widths and precisions are those of Go: `%v %d %b %o %O %x %X %c %q %U %e %E %f %F %g %G %s %t %T %%`,
  flags `- + space 0 #`, `%8.3f`, `%.2s`. A width or precision can come from an `int` argument (`%*d`, `%-*s`,
  `%.*f`; a negative width aligns left, a negative precision is none), and `[n]` takes argument n (from 1) for the next
  verb or `*`, as in Go: `fmt.printf("%[2]s %[1]s", a, b)`, `%[1]d %[1]x`. With `[n]` every argument must be used.
  The arguments are evaluated once, from left to right, whatever order the format uses them in. `%v` of an array gives `[a b c]` with the flags applied to every element.
* **The format must be a constant** (a literal or `const`): the compiler checks every verb against the type of its
  argument and the number of arguments, so `fmt.printf("%d", "x")` is a compile error instead of `%!d(string=x)` in the
  output. `%v` shows every value (see above), `%+v` with the names of struct fields.
* Differences from Go: `%v` of a `char` shows the character (Go shows the number), and `%v`/`%g` of a `float` give the
  shortest form that `println` writes.
* How it works: the compiler splits the format into text and verbs (`internal/check/format.go`); each verb becomes a call
  of a `cgr_fmt_*` function in the runtime that writes into a byte buffer, and the parts are joined with `+`.

### Reading values from text: sscanf and scanf

```go
if fmt.sscanf(line, "move %d from %d to %d", count, from, to) { ... }   // as a bool: true when it matched
fmt.sscanf(line, "Sensor %s at x=%d, y=%d", s.name, s.x, s.y) else err {  // as a statement with else
	println("bad line:", err)
	continue
}
fmt.sscanf(line, "%d-%d %c: %s", lo, hi, c, pw)?    // Result<int, string>: the number of values, or the error
for fmt.scanf("%d %d", a, b) { ... }                 // the same for lines of standard input, until one does not match
```

* The opposite of `sprintf`: the variables after the format are **filled in place** (as `&x` in C or Go). A target is
  a variable, a field (`s.x`) or an array element (`a[i]`); not a map element, a character of a string, a constant
  or an expression.
* The format must be a constant. Verbs: `%d` (int, byte, uint), `%x` (hexadecimal int or uint), `%f` (float), `%s` (a
  word: up to the next whitespace), `%c` (one character), `%t` (`true`/`false`), `%v` (any of those) and `%%`. The
  compiler checks every verb against the type of its variable and the number of variables; flags, widths and
  precisions are refused.
* A space in the format matches any amount of whitespace (also none); numbers, words and bools skip whitespace before
  them; other text must match exactly; the whole text must be used.
* **As a bool** (the condition of `if` and `for`, an operand of `!`, `&&` and `||`) the call is `true` when the text
  matched. **As a statement with `else`** (`fmt.sscanf(...) else err { ... }`, `err` optional) the block runs when it
  did not match; this works for every call that gives an `Option` or a `Result` (`f() else { return }`, the same as
  `_ := f() else { return }`).
* Otherwise the result is `Result<int, string>`: `Ok(number of values)` or `Err("expected \"from\" at column 8, found
  \"form 1 to 2\"")`, also for a number that does not fit (`300` in a `byte`). The variables only change when the
  whole text matched. `fmt.scanf` reads one line from standard input; at the end of the input it gives
  `Err("end of input")`.

### Regular expressions (the module regexp)

```go
re := regexp.compile(`(\d+)-(\d+) (\w): (\w+)`)?           // a pattern between backquotes: no \\ needed
g := re.groups("1-3 a: abcde")                             // Some(["1-3 a: abcde" "1" "3" "a" "abcde"])
println(regexp.mustCompile(`\d+`).findAll("a1 b22 c333"))  // [1 22 333]
date := regexp.mustCompile(`(?P<year>\d{4})-(?P<month>\d\d)`)
println(date.replace("2026-11", "${month}/${year}"))       // 11/2026
println(date.named("on 2026-11"))                          // Some(map[year:2026 month:11])
words := regexp.mustCompile(`\s*,\s*`).split("a , b,c")    // [a b c]
title := regexp.mustCompile(`\b\w`).replaceFunc(s, func(m string) string { return strings.upper(m) })
```

* The syntax of Go (RE2): `.`, `[a-z]`, `[^0-9]`, `[[:alpha:]]`, `\d \w \s \D \W \S` (ASCII, as in Go), `\pL \p{Lu}
  \p{Ll} \pN \pP` (any script), `^ $ \A \z \b \B`, groups `(...)`, `(?:...)`, `(?P<name>...)`, alternatives `a|b`,
  repetition `* + ? {n} {n,} {n,m}` and the lazy forms `*? +? ?? {n,m}?`, flags `(?i)` (case does not matter), `(?s)`
  (`.` matches `\n`), `(?m)` (`^` and `$` at every line), also `(?i:...)`.
* `groups` gives the match and its groups (`""` for a group that did not take part), `groupsAll` that of every match,
  `named` the named groups. `replace` knows `$1`, `${1}`, `${name}`, `$0` and `$$`. Positions (`findIndex`) count in
  characters. A wrong pattern is an `Err` with the place: ``regexp: missing ) at position 4 in `(a|b` ``.
* **Linear time**: the module is written in cgr itself (`internal/std/lib/regexp.cgr`): the pattern becomes a small
  program that a Pike VM runs for every possibility at the same time, with the priorities of Perl (leftmost match;
  greedy or lazy; the first alternative first). There is no exponential backtracking: `(a*)*b` on 5000 a's takes 2 ms.
  A test compares the matches, groups, `split` and `replace` with Go's `regexp` on 62 patterns. It is not as fast as a
  native engine: about 5 MB of text per second for `findAll` of `\w+`.

### Files inside the program (the module embed)

```go
logo := embed.file("logo.png")          // []byte
help := embed.text("help.txt")          // string (the file must be UTF-8)
site := embed.dir("frontend")           // map<string, []byte>: "index.html", "css/app.css", ...
```

The compiler reads the files (paths are string constants, relative to the source file; `embed.dir` takes every file
below the directory, sorted, except names that start with a dot) and writes them into the C file as static arrays
(string literals with octal escapes, before the runtime); `embed.sysBlob(k)` makes a `[]byte` of number `k`, and every
call becomes a small function made from a template (a map with one entry per file for `dir`). A missing file, a file
that is not UTF-8 for `text`, or a path that is not a constant is a compile error. `examples/embedding.cgr` shows it.

### Paths, CSV, URLs, gzip and zip

```go
path.join("docs", "intro.md")            // "docs/intro.md"; also clean, dir, base, ext, stem, rel, split
path.match("t?st_[0-9]*.txt", name)      // shell patterns
files := os.walk("src")?                 // every file and directory below src, sorted
sources := os.glob("src/*/*.cgr")        // the paths that match, sorted

rows := csv.parse("name,age\nAnn,42\n\"Bo, Jr.\",7\n")?    // [[name age] [Ann 42] [Bo, Jr. 7]]
for _, r := range csv.records(text)? { println(r["name"]) }  // maps by the names in the first row
out := csv.format(rows)                  // quotes what needs it

u := url.parse("https://example.com:8443/search?q=cgr+lang#top")?
println(u.host, u.port, u.path, u.param("q"))   // example.com 8443 /search Some(cgr lang)
q := url.encodeQuery(map<string, string>{"q": "a b"})   // "q=a+b"

packed := gzip.compressText(text)        // []byte in the gzip format (readable by gunzip)
text2 := gzip.decompressText(packed)?

archive := zip.write([]zip.File{zip.File{name: "docs/a.txt", data: []byte("hello")}})   // a .zip in memory
for _, f := range zip.read(os.readBytes("x.zip")?)? { println(f.name, f.data.len(), f.modified) }
```

* `os.walk` does not follow symbolic links to directories (`os.isLink`); `os.glob` matches per part of the path, and
  `*` does not match a name that starts with a dot.
* Paths use `/` on every system; on Windows a path may start with a drive (`C:/Users`), which `path.clean`, `dir`,
  `isAbs` and `os.glob` understand. A `\` is not a separator.
* `csv` reads quoted fields with `""` and line breaks inside, `\r\n` line ends, and skips empty lines; an error names
  the line. `csv.parseWith(text, ';')` for another separator.
* `gzip` uses zlib; a program that uses it is linked with `-lz` (the package `zlib1g-dev`), others are not.
* `zip` writes each file deflated (stored when that is not smaller), with UTF-8 names and the CRC-32 of the data;
  reading accepts stored and deflated files (also with data descriptors, as Go's `archive/zip` and Java write them),
  checks every CRC-32 and names what is wrong (`zip: a.txt: the checksum does not match`). `readLimit` refuses files
  that would unpack larger than a limit. Not supported: encryption, zip64 (4 GB and more) and spanned archives.
  `TestZip` reads an archive from Go's `archive/zip` and lets Go check one from cgr.

### Running programs

```go
o := os.exec("git", []string{"status", "--short"})?   // Output: stdout, stderr, code
if !o.ok() { println("git failed:", o.stderr) }
o = os.shell("ls *.cgr | wc -l")?                     // with sh -c: pipes, *, $HOME, ... (cmd /c on Windows)
o = os.Command{name: "sort", args: []string{"-r"}, input: "b\na\nc\n", dir: "/tmp",
	env: map<string, string>{"LC_ALL": "C"}}.output()?
```

* `output()` starts the program, gives it its input, collects standard output and error, and waits until it has
  finished. It is an `Err` only when the program cannot be started (`cannot run "gti": the file or directory does not
  exist`); a program that fails is `Ok` with an exit code other than 0 (128 + n when it was stopped by signal n).
* **The other coroutines go on** while the program runs: a thread of its own starts it (`posix_spawnp`), writes its
  input and reads both outputs at the same time (so a program that writes a lot to stderr does not get stuck), and the
  waiting coroutine wakes up when it is done.
* Use `exec` with separate arguments for text from outside; `shell` interprets the whole line.
* **A program that runs alongside**: `Command.start()` starts it and returns at once with a `Process`. Its standard
  output and error come in as one stream of lines: `p.readLine()` (an `Option`, `None` at the end) or
  `for line := range p` (a `Process` is an iterator); `p.wait()` gives the exit code; `p.kill()` stops it **and
  everything it started** (on Unix the program gets a process group of its own, which gets SIGTERM and three seconds
  later SIGKILL; on Windows `taskkill /T /F`). `unset` leaves environment variables out. A thread of its own reads the
  output into a buffer and wakes the reading coroutine, so the worker goes on; when the program has ended but a child
  keeps the output open, reading stops two seconds later.
* `os.lookPath("git")` finds a program in the PATH (on Windows with the extensions of `PATHEXT`), as a shell would.

```go
p := os.Command{name: "cgrc", args: []string{"app", "dev"}, dir: project, unset: []string{"CGR_DEV_SERVER"}}.start()?
run func() {
	for line := range p { log(line) }   // until the program ends
	println("exit code", p.wait())
}()
...
p.kill()?                               // stops cgrc, Vite and the app it started
```

### Grids, big integers, stacks and digits (for puzzles)

```go
g := grid.parse(input)                           // a Grid<char>, one row per line
start := g.find('S').or(grid.pt(0, 0))
seen := grid.new(g.width(), g.height(), false)   // a Grid<bool> of the same size
for _, n := range g.neighbors4(start) {          // only the neighbours on the grid
	if g.get(n) != '#' && !seen.get(n) { ... }
}
d := grid.up().turnRight()                       // directions are points: right

big := bigint.of(9223372036854775807)
println(big * big + 1)                           // 85070591730234615847396907784232501250

stack := []int{1, 2, 3}
for x := stack.pop() { ... }                     // 3, 2, 1
stack.truncate(0)
n := '7'.digit()                                   // 7 ('a'..'z' give 10..35, others -1)
```

* **`grid`**: `Grid<T>` is a generic struct (written in cgr, `internal/std/lib/grid.cgr`); `get`/`set` outside the grid
  are a panic with the point and the size, `at` gives an `Option`. A `Point` is a struct: compare with `p.equals(q)`
  (`==` compares the coordinates too); as a map key it is compared by content. `y` grows downwards, so `grid.up()` is (0, -1).
* **`bigint`**: an `Int` never changes; `div`/`rem` round towards zero as with `int`; `mod` is the remainder after rounding down, with the sign of `b` (as `math.mod`).
  **Operators**: `+ - * / %`, unary `-`, `< <= > >= == !=` (by value, not identity), `+=` etc. and `++`/`--`; an `int`
  (or a constant, or a `byte`) on one side becomes `bigint.of(n)`: `f *= i`, `a == 0`, `1 - a`. The checker turns the
  operator into a call of the method (`a + b` is `a.add(b)`, `a < b` is `a.cmp(b) < 0`; `internal/check/bigops.go`). The digits are
  stored in base 10^9 (`internal/std/lib/bigint.cgr`); division is long division with a binary search per digit.
* **Dividing whole numbers**: `a / b` and `a % b` round towards zero, as in Go. `math.divFloor(a, b)`,
  `math.divCeil(a, b)` and `math.divRound(a, b)` (halves away from zero) round down, up and to the nearest, exactly (no
  float in between); `math.mod(a, b)` is the remainder of `divFloor`, with the sign of `b`: `math.mod(-1, n)` is
  `n - 1`, for wrapping around.
* **`a.pop()`** removes the last element and gives it as an `Option` (`None` for an empty array; not on an array of
  `Option`s); **`a.truncate(n)`** keeps the first `n` elements. For an array of references the array lets go of the
  removed elements; a popped element is put in a rooted temporary first, so it stays alive.
* **`c.digit()`** gives the value of a digit: `'0'..'9'` → 0..9, `'a'..'z'` and `'A'..'Z'` → 10..35 (base 36, so hex
  works too), otherwise -1. `int(c)` is still the code point.
* **Tests and case of a char**: `c.isDigit()` (`0`..`9` only), `c.isLetter()`, `c.isSpace()`, `c.isUpper()`, `c.isLower()`,
  `c.isPunct()`, `c.upper()`, `c.lower()`. Letters are those of every script; upper and lower case are known for Latin,
  Greek and Cyrillic (so `strings.upper("élan")` is `"ÉLAN"`). `\d` and `\w` in a regular expression stay ASCII, as in Go.

### uint, heap and parsing text (for puzzles)

```go
var h uint = 14695981039346656037            // FNV-1a: a literal above the int range is a uint
for _, b := range []byte(s) {
	h = (h ^ uint(b)) * 1099511628211          // wraps around, as in C or Go
}

for _, line := range strings.lines(input) {   // "\n" or "\r\n", no empty last line
	nums := strings.ints(line)                // "Sensor at x=2, y=-18" gives [2 -18]
	words := strings.fields(line)             // split at runs of spaces and tabs
}

type Step struct { dist int; at Point }
func closer(a, b Step) bool { return a.dist < b.dist }
q := heap.of(closer)                          // Heap<Step>: pop gives the smallest first
q.push(Step{dist: 0, at: start})
for !q.isEmpty() {
	s := q.pop().or(Step{})
	...
}
```

* **`uint`** is a 64-bit unsigned integer: `+ - *` wrap around modulo 2^64, `/` and `%` are unsigned (division by zero is
  a panic), `>>` fills with zeros, `<` compares unsigned. It does not mix with `int` without a conversion (`uint(i)`,
  `int(u)`); an integer constant adapts if it is not negative. A literal larger than the largest `int` (up to
  18446744073709551615, also in hex: `0xcbf29ce484222325`) is a `uint`. `^uint(0)` is the largest uint. `uint(f)` rounds
  like `int(f)` (negative gives 0); `int(u)` keeps the bits (so it can become negative). Printing, `strings.utoa` and
  `strings.atou`, arrays, sorting, map keys and `switch` work with it. A `uint` constant is computed at start-up (see
  Constants). JSON writes and reads it exactly (above 2^53 many other JSON readers, such as JavaScript, round it).
* **`heap.of(less)`** makes an empty priority queue `Heap<T>`; `less(a, b)` says whether `a` must come out before `b` (for
  the largest first, compare the other way round). `push(x)` and `pop()` take O(log n); `pop()` and `peek()` give an
  `Option<T>` (`None` when empty). It is written in cgr itself, as a generic struct (`internal/std/lib/heap.cgr`).
* **`strings.lines(s)`** splits at `"\n"` (a `"\r"` before it goes too) without an empty last line; **`strings.fields(s)`**
  splits at runs of white space; **`strings.ints(s)`** gives all whole numbers in `s`. In `ints` a `-` directly before the
  digits is a minus sign unless a letter or digit comes before it: `"x=-3"` gives -3, `"1-3"` gives 1 and 3.

### Random numbers (the module random)

```go
println(random.between(1, 6))          // a die: 1 .. 6, both included
i := random.below(names.len())         // 0 .. n-1: a random index
if random.chance(0.1) { ... }          // true about one time in ten
x := random.fraction()                 // a float in [0, 1)
h := random.normal(175.0, 7.0)         // normally distributed: mean 175, standard deviation 7
deck.shuffle()                         // any array, in a random order
order := random.perm(10)               // 0 .. 9 in a random order

random.seed(42)                        // repeatable from here on (this worker)
r := random.new(42)                    // a generator of your own, with the same methods: r.between(1, 6), ...
key := random.secureBytes(32)          // for secrets: from the operating system
```

* **The generator** is xoshiro256** (Blackman and Vigna): fast, 256 bits of state, a period of 2^256 - 1, and it passes the
  statistical test suites (BigCrush, PractRand). `below` and `between` have no bias: a number from the incomplete last block of
  the range is drawn again, so every value is exactly equally likely. `fraction` has 53 random bits, `normal` uses Box-Muller.
* **Seeds**: every worker has its own generator, which starts from a seed of the operating system, so every run is different.
  `random.seed(n)` makes the numbers of the current worker repeatable (other workers are not affected); `random.new(seed)` gives an
  `Rng`, a generator of your own with `below`, `between`, `fraction`, `chance`, `normal`, `perm` and `next()` (64 random bits).
  An `Rng` is an ordinary object: you can pass it on, and with the same seed it gives the same numbers in every worker and every run,
  so a simulation stays reproducible. `random.seed(n)` and `random.new(n)` give the same sequence; a test checks both against the
  reference implementation.
* **`a.shuffle()`** works on every array (Fisher-Yates, with the generator of the worker). The elements stay the same objects;
  only their order changes.
* **Secrets** (keys, tokens, passwords) must not be predictable, and xoshiro can be predicted from its output. For those,
  `random.secureBytes(n)` and `random.secureBelow(n)` use the random numbers of the operating system (`getrandom`).
* `below(n)` with `n < 1` and `between(lo, hi)` with `hi < lo` are a panic. Such a panic happens inside the library, so it has no
  line number: `panic: random.below(n) needs n >= 1`.
* See `examples/dice.cgr` (a file cannot be called `random.cgr`: that is the name of the module).

### JSON (the module json)

```go
type Server struct {
    host  string
    port  int
    users []string
    proxy Option<Server>
}

s := Server{host: "example.org", port: 8443, users: []string{"ann"}}
println(json.encode(s))   // {"host":"example.org","port":8443,"users":["ann"],"proxy":null}
println(json.pretty(s))   // over several lines, indented with two spaces
back := json.decode<Server>(content)?          // Result<Server, string>
```

The compiler writes the conversion for every type that is passed to `json.encode` or read with `json.decode<T>`, and for
everything that type contains. For data without a fixed shape there is `json.Value`:

```go
switch json.parse(content) {
case Ok(v):
    port := v.get("server").get("port").intOr(8080)    // forgiving: a missing field gives the default
    for u := range v.get("users").items() {
        println(u.get("name").stringOr("?"))
    }
case Err(e):
    println(e)            // invalid JSON at line 3, column 7: expected ':', found '2'
}

doc := json.object().set("name", json.str("Ann")).set("age", json.integer(31))
doc.set("tags", json.array().add(json.str("a")).add(json.str("b")))
println(doc.encode())     // {"name":"Ann","age":31,"tags":["a","b"]}
println(doc.pretty())     // over several lines, indented with two spaces
```

* **Structs and other types**: `json.encode(x)` and `json.pretty(x)` write any value that can be JSON; `json.decode<T>(s)`
  reads text as type T (the type between `<` and `>`); `json.toValue(x)` and `json.fromValue<T>(v)` do the same with a `json.Value`.
  cgr has no reflection, so the compiler writes the conversion (in cgr, like the `map` and `sort` templates):

  | cgr | JSON |
  |-----|------|
  | struct | an object with the fields in their order; when reading, a missing field (or `null`) keeps its default value, unknown fields are ignored |
  | `int`, `byte`, `float` | a number (reading checks that it is whole, and 0..255 for a `byte`) |
  | `bool`, `string` | `true`/`false`, a string; a `char` is a string of one character |
  | `[]T` | an array; `[]byte` is a base64 string, as in Go |
  | `map<K, V>` | an object; `int`, `byte`, `char` and `bool` keys are written as text and read back |
  | `Option<T>` | `null` for `None` |
  | `time.Time` | a string in RFC 3339, in UTC; read back as UTC |
  | `json.Value` | as it is |

  Interfaces, functions, channels, links and `Result` cannot be JSON: that is a compile error that says where in the type they
  are. An error when reading gives the place in the document: `$.servers[2].port: expected a whole number, found a string`.
  Field names are the names in the struct (there is no way yet to give a field another name in JSON).
* **A `json.Value`** is one of null, a boolean, a number, a string, an array or an object; `v.kind()` says which (`"null"`,
  `"bool"`, `"number"`, `"string"`, `"array"`, `"object"`). The fields of an object keep their order: that of the text, or of `set`
  (setting an existing field keeps its place). `var v json.Value` is null.
* **Reading is forgiving**: `v.get(key)` and `v.at(i)` give null when the field or element is missing or `v` is of another kind,
  so a path like `v.get("a").at(0).get("b")` never fails. `stringOr(def)`, `intOr(def)`, `numberOr(def)` and `boolOr(def)` give the
  value, or the default for anything else. When the difference matters there are `asString()`, `asInt()`, `asNumber()` and
  `asBool()` (an `Option`), and `has(key)`, `isNull()`, `len()`, `keys()` and `items()`.
* **Numbers**: a number without fraction or exponent that fits in an `int` is kept exactly as an `int`, a larger one
  up to 18446744073709551615 exactly as a `uint` (`asUint()`, `uintOr()`, `json.unsigned(u)`); others are a `float`.
  `asInt()` also gives whole floats (`1e3` is 1000). `encode` writes `NaN` and infinity as `null`, since JSON has no such numbers.
* **Building**: `json.object()`, `json.array()`, `json.str(s)`, `json.integer(n)`, `json.number(f)`, `json.boolean(b)`,
  `json.null()`; `v.set(key, x)`, `v.add(x)` (both return `v`, so calls can be chained) and `v.remove(key)`. A value is a reference, like a struct:
  adding the same value in two places shares it. A value that contains itself cannot be written (a panic after 1000 levels).
* **Strict parsing** (RFC 8259): no comments, no trailing commas, no single quotes, no leading zeros. `\uXXXX` escapes and surrogate
  pairs are read, a lone surrogate becomes U+FFFD. The error gives the line and column, in the language of the user.
* The module is written in cgr (`internal/std/lib/json.cgr`). A test sends 300 random documents (escapes, non-ASCII, all kinds of
  numbers) through `parse` and `encode`/`pretty` and compares the result with Go's `encoding/json`. Parsing 2 MB of JSON takes
  about 85 ms (Go: 40 ms); see "Reading JSON: why it was slow" under Speedups. See `examples/config.cgr`.

### Databases (the module sqlite)

SQLite is part of cgr: a program with a database needs no library on the system, on Linux or Windows.

```go
type Note struct {
    id    int
    title string
    done  bool
    added time.Time
    tags  []string       // stored as JSON text
}

db := sqlite.open("notes.db")?                    // made when it does not exist; ":memory:" for one in memory
defer db.close()
db.script("CREATE TABLE IF NOT EXISTS note (id INTEGER PRIMARY KEY, title TEXT, done BOOLEAN, added TEXT, tags TEXT)")?
id := db.insert("INSERT INTO note (title, done, added, tags) VALUES (?, ?, ?, ?)", "milk", false, time.now(), json.encode(tags))?
n := db.exec("UPDATE note SET done = ? WHERE id = ?", true, id)?           // the number of rows changed
for _, r := range db.query("SELECT id, title FROM note WHERE done = ?", false)? {
    println(r.getInt("id"), r.getString("title"))
}
notes := sqlite.scan<Note>(db.query("SELECT * FROM note")?)?               // rows as structs, by column name
db.transaction(func() Result<bool, string> { ... })?                      // COMMIT on Ok, ROLLBACK on Err
```

* **Values for the `?`** follow the SQL as arguments: `int`, `byte`, `uint`, `float`, `string`, `char`, `bool` (1 and
  0), `[]byte`, `time.Time` (RFC 3339 text in UTC), an `Option` of those (`None` is NULL), or a `sqlite.Value`. cgr has
  no variadic functions, so the compiler writes a small template per combination of types (as for `json.encode`) that
  converts them and calls `execValues(sql, []sqlite.Value)`; any other type is a compile error that names it. The
  values are bound, never pasted into the SQL: no SQL injection. The number of values must match the `?`.
* **Rows**: `query` gives `[]sqlite.Row`, `queryRow` an `Option<Row>`. A `Row` has getters by column name
  (`getInt`, `getFloat`, `getString`, `getBool`, `getBytes`, `isNull`, `get` for the `Value` itself), and prints as
  `{id: 1, title: "milk"}`. `sqlite.scan<T>(rows)` and `scanRow<T>(row)` fill structs through `json.fromValue`: by
  field name, a missing column or NULL keeps the default, a column declared `BOOLEAN` becomes a bool, text that holds
  JSON fills an array or struct field, a time field reads the text that a `time.Time` value was stored as.
* `script` runs several statements (a schema); `exec`, `insert` and `query` take exactly one (more is an error that
  says to use `script`). Errors are `Err("sqlite: ...")` with SQLite's message (`UNIQUE constraint failed: ...`).
* **Inside**: the amalgamation of SQLite 3.54.1 (public domain) is in cgrc, gzipped (`internal/sqlite3`, 2.4 MB). The
  first build of a program that uses `sqlite` compiles it with that C compiler into the cache (about 30 seconds,
  `~/.cache/cgr/sqlite/...`); after that it is only linked. The runtime declares the few SQLite functions it calls
  itself, so no `sqlite3.h` is needed. Options: foreign keys on, FTS5, JSON, R-tree and math functions, thread-safe
  (a connection may be used from any worker, one call at a time), a busy timeout of 5 seconds for writes from
  several connections. A call blocks its worker while SQLite works: give long queries a worker of their own.
* `examples/database.cgr` is a small library (schema, parameters of every kind, structs, a transaction that a foreign
  key rolls back, errors, an attempt at SQL injection); `tests/cgrc/progs/sqliteFile` checks a database file with two
  connections and a read-only one, and `tests/lang/testdata/messages.txt` the compile errors for values. It also runs under Wine for Windows.

### PostgreSQL and MariaDB (the module sql)

```go
db := sql.open("postgres://ann:secret@localhost/shop")?     // or "mariadb://ann:secret@localhost/shop" (mysql://)
defer db.close()
id := db.insert("INSERT INTO note (title, done) VALUES (?, ?) RETURNING id", "milk", false)?
for _, r := range db.query("SELECT id, title FROM note WHERE done = ?", false)? {
	println(r.getInt("id"), r.getString("title"))
}
notes := sql.scan<Note>(db.query("SELECT * FROM note")?)?
```

* The same methods as `sqlite` (`script`, `exec`, `insert`, `query`, `queryRow`, `transaction`, the `Row` getters plus
  `getTime`, `scan<T>`), with the same compile-time check of the values: `internal/check/sqlite.go` handles both
  modules. Named `sql` rather than `db` because `db` is what every program calls the connection.
* **No client library**: both wire protocols are written in cgr (`internal/std/lib/sql.cgr`), on top of `net`.
  PostgreSQL: protocol 3, SSLRequest and TLS, sign-in with SCRAM-SHA-256 (PBKDF2 and HMAC from `hash`), md5 or a
  clear-text password, the extended protocol (Parse/Bind/Describe/Execute/Sync) for statements with values (text
  parameters, `[]byte` binary as `bytea`), the simple protocol for `script`; the `?` become `$1`, `$2`, ... (not in
  strings, `E'...'`, quoted names, nested comments or `$tag$` bodies; `??` is the jsonb operator `?`). MariaDB/MySQL: handshake v10, TLS, `mysql_native_password`,
  `caching_sha2_password` (full sign-in only over TLS) and `mysql_clear_password` (only over TLS), COM_QUERY with
  multi-statements for `script`, prepared statements (COM_STMT_PREPARE/EXECUTE/CLOSE) with rows in the binary protocol.
  TLS on a connection that is already open is the new `net.Conn.startTLS(host, cfg)`.
* The address is a URL with `?tls=disable|prefer|require|verify`, `ca=` and `timeout=` (also PostgreSQL's `sslmode`,
  `sslrootcert`, `connect_timeout`); `sql.openWith(sql.Options{...})` takes the same as a struct. Every session is set
  to UTC, so times go and come back in UTC. `insert` on PostgreSQL needs `RETURNING id`.
* A `DB` is one connection; it waits without blocking the worker, and coroutines that share it take turns. No pool,
  no LISTEN/NOTIFY or COPY; a query reads all its rows. A failed statement inside `transaction` that `f` ignores makes
  the transaction an `Err` on PostgreSQL (the server has aborted it). MySQL statements that cannot be prepared run as
  text when they have no values.
* `examples/sql` runs on both (`cgrc -run main.cgr mariadb://user:pw@localhost/test`). Its compile errors
  (`tests/lang/testdata/messages.txt`) and `tests/cgrc/progs/sqlOffline` need no server; `testSQLServers` in
  `tests/cgrc` runs `tests/cgrc/testdata/sqlservers.cgr` and the example against the servers named in
  `CGR_TEST_POSTGRES` and `CGR_TEST_MARIADB` (e.g. `postgres://cgr:secret@127.0.0.1/cgrtest`), tested with PostgreSQL 16
  and MariaDB 10.11. The Windows test kit runs `windows/sqltest.cgr` when those variables are set.
* **Extensive tests, on request**: `tests/sql` (see its README) is a `cgrc test` suite of about 40 tests against real
  servers: every type at its limits, placeholders in all the places they are not, 50000 rows, transactions and locks,
  TLS modes with `verify`, killed connections, coroutines and workers, values around MariaDB's 16 MB packets, and
  other sign-in methods via `CGR_TEST_SQL_MORE`. Without the variables every test is skipped. Run with PostgreSQL
  16, MariaDB 10.11 and MySQL 8.0 (caching_sha2_password). The Windows kit runs them as `sqltests`.

### Hashes (the module hash)

```go
println(hash.sha256("abc"))                  // ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad
data := os.readBytes("photo.jpg")?
println(hash.hex(hash.sha256Bytes(data)))    // the same for bytes
sig := hash.hmacSha256(key, message)         // a signature only someone with the key can make
ok := hash.equal(sig, received)              // compared in constant time
```

* **Hash functions**: `md5`, `sha1`, `sha256` and `sha512`. For a string the result is hexadecimal text; the `...Bytes` forms
  (`sha256Bytes(b)`) take and return bytes. A string is hashed as its UTF-8 bytes.
* **HMAC** (RFC 2104): `hmacSha256(key, msg)` and `hmacSha512`, also as `...Bytes`. Compare a signature with `hash.equal`: its time
  does not depend on where two strings differ, so an attacker cannot learn from the time how much of a guess was right.
* **Checksums**: `crc32(s)` (IEEE, as in zip and PNG: a number in 0 .. 2^32-1) and `fnv1a(s)` (64 bits, for hash tables). They find
  accidental changes, not deliberate ones.
* `hex(b)` and `fromHex(s)` convert between bytes and hexadecimal text.
* MD5 and SHA-1 are broken as protection against deliberate changes; use them only to stay compatible. A plain hash is not
  enough to store passwords (that needs a slow, salted method).
* The hash functions are C (`MD5`, `SHA-1`, `SHA-256`, `SHA-512` and `CRC-32` after their standards); a test compares them, and
  HMAC and FNV, with Go's packages for messages of every length around the block boundaries.

### Base64 (the module base64)

* `base64.encode(b)` and `base64.decode(s)` (RFC 4648, the standard alphabet with padding); `encodeURL` and `decodeURL` use `-` and
  `_` and no padding, as in URLs and JSON Web Tokens. `encodeText(s)` and `decodeText(s)` work with the UTF-8 bytes of a string.
* Decoding accepts text with or without padding and skips line breaks; an error says what is wrong (`not base64: invalid character
  at position 3`). A test compares every length from 0 to 100 with Go's `encoding/base64`.

### Strings and char

A `string` is immutable text in UTF-8; a `char` is one Unicode character (a code point, like `rune` in Go).

**Strings over several lines** are written between `"""` and `"""` (as in Swift); the indentation of the closing
`"""` is removed from every line, so the text can be indented with the code:

```go
input := """
	467..114..
	...*......
	"""                        // "467..114..\n...*......"
```

The text starts on the line after the opening `"""` and ends before the closing `"""` (the line break before it is not
part of the text: leave an empty line for a final `\n`). A line with text may not be indented less than the closing
`"""`. Escapes work as in `"..."`, a `\` at the end of a line joins two lines, and `"` needs no escape. `cgrc fmt` moves
the lines along with the code without changing the text (`examples/multiline.cgr`).

```go
s := "héllo 😀"
println(s.len(), s.size()) // 7 characters, 11 bytes
println(s[1])              // é  (a char: the second character, not the second byte)
for i, c := range s {      // i = 0, 1, 2, ... (the position in characters), c = the character
    println(i, c)
}
t := s + "!" + '€'         // a new string; s stays unchanged
```

* **`s.len()`** is the number of characters and **`s.size()`** the number of bytes. Both cost nothing: the number of characters is counted when
  the string is created.
* **`s[i]`** is the `i`-th character. For a string with only ASCII that is direct; otherwise the string remembers where the previously requested
  character was, so that consecutive indexes (forwards or backwards, as in a loop) are O(1) too. A random index in a long
  string with other characters takes time proportional to the distance. Out of range is a panic.
* **Immutable**: `s[i] = c` and `s.append(c)` are not possible. `s + t`, `s + c` and `c + s` create a new string, and `s += t` / `s += c`
  gives `s` a new string. Whoever also had the old string sees no difference.
* **Appending is cheap**: building a string piece by piece with `s += t` costs time in proportion to what is added, not to the
  whole string (a million times `s += "x"` takes 55 ms; it used to take 23 seconds). A string of 64 bytes or more that is made by
  appending keeps its bytes in a buffer with room to spare; `s + t` copies only `t` into that room, and the new string shares the
  buffer, if `s` ends exactly where the used part of the buffer ends. `s` itself still sees only its own bytes, so nothing about
  it changes: two strings made from the same `s` (`s + "a"` and `s + "b"`) simply do not share. A buffer is freed when the last
  string that uses it is freed. A chain `a + b + c` makes one string for the whole chain, not one for every `+`.
* **`a.join(sep)`** puts the strings of a `[]string` one after another with `sep` between them; without an argument, without a
  separator: `[]string{"a", "b"}.join(", ")` is `"a, b"`, `.join()` is `"ab"`. It computes the size first and makes the string in
  one go.
* **`s[i..j]`** is the part from character `i` up to (not including) character `j`, counted in characters as `s[i]`:
  `"héllo"[1..3]` is `"él"`. `s[i..]` goes to the end and `s[..j]` starts at the beginning. A string is immutable, so a
  slice behaves as a copy; `s[..]` simply is `s`. Outside `0 <= i <= j <= s.len()` it is a panic. (`strings.substr(s, i, j)`
  does the same.)
* **Comparing** with `==`, `!=`, `<`, `<=`, `>`, `>=` is by content (by the order of the characters), not by identity.
* **Escapes** in strings and chars: `\n`, `\t`, `\r`, `\0`, `\\`, `\"`, `\'`, `` \` ``, `\x1b` (two hex digits, below `\x80`:
  a string is always valid UTF-8, so write other characters as themselves or as `\u{...}`) and `\u{263A}` (a code point,
  1 to 6 hex digits).
* **`char`**: literals like `'a'`, `'é'`, `'😀'`, `'\n'`, `'\''`, `'\u{e9}'`. Comparing is possible, arithmetic is not: `int(c)` gives the code point, `char(i)` turns
  it into a character again (an invalid code point becomes `�`, U+FFFD). A `switch` on a `char` is possible with `case 'a', 'b':`.
* **Conversions**: `string(c)` (one character), `string(b)` for a `[]byte` (invalid UTF-8 becomes `�`, U+FFFD, per byte), `string(cs)` for
  a `[]char`, `[]byte(s)` and `[]char(s)`. A string is therefore always valid UTF-8; a string literal with invalid UTF-8 in the
  source file is a compile error.
* **`for i, x := range a`** also works for arrays (`x` is then the element). With one name you get the values: `for x := range s` gives
  the characters (for an array the elements, for a map the values, for a channel what comes in); `for i, _ := range s` only the
  positions (see `examples/loops.cgr`). The string or array is evaluated once and stays alive during the loop; for an array the length at
  the start counts (as in Go). `i` and `x` are new variables in every iteration; changing `x` does not change the array (but with a struct
  you do change the object, because that is a reference).
* **Your own iterators**: `range` also works on a value with a method `next() Option<T>` (it is called until `None`),
  on a value with a method `iter()` that returns such an iterator (a tree gives a new walker per loop), and on a
  `func() Option<T>` (a closure). With two names you also get the position (`for i, x := range tree`). `break`,
  `continue` and `return` work as usual.

```go
type Tree struct { root Option<Node> }
func (t Tree) iter() InOrder { ... }                 // a new walker with its own stack
func (w InOrder) next() Option<int> { ... }          // Some(value) until the end, then None

for x := range tree { println(x) }
```

  This is *pull* style (the loop asks for the next value), not Go 1.23's push style (`func(yield func(T) bool)`): in
  cgr a push iterator would need a closure for the body that can `return` from the outer function, and pull style
  needs nothing new from the language. A generator that keeps its state in a coroutine is a `chan` (`for v := range c`)
  (see `examples/iterators.cgr`).
* `range`, `run`, `select`, `worker`, `defer`, `import`, `private` and `const` are keywords; `string`, `char`, `chan`, `link`, `map` and `yield` are reserved names.

### Coroutines and channels

```go
func handler(id int, jobs chan Job, done chan string) {
    for j := range jobs {                  // until the channel is closed and empty
        done <- j.name
    }
}

jobs := make(chan Job, 10)                 // buffered (make(chan T) is unbuffered)
done := make(chan string)
run handler(1, jobs, done)
jobs <- Job{name: "a"}
jobs.close()
println(<-done)
```

* **`run f(x)`** starts `f` (a function or method, also `run p.m(x)`) as a new coroutine; a result is thrown away. The arguments
  are evaluated right away and stay alive until the coroutine is done.
* **Channels**: `chan T` for every type `T`. `c <- v` sends, `<-c` receives (also as a statement, to throw a value away). An
  unbuffered channel makes the sender wait until a receiver has the value; a buffered channel (`make(chan T, n)`) only when the
  buffer is full. A channel is a reference (like a struct); `==` compares whether it is the same channel. The default value of a `chan T` variable
  or field is a new unbuffered channel (there is no nil channel).
* **`c.close()`**: after that `<-c` first gives the rest of the buffer and then the default value of `T`, and `for v := range c` stops. Sending
  on a closed channel, or closing twice, gives a panic. `c.len()` is the number of values in the buffer.
* **`select`** waits for the first of several channels:

  ```go
  select {
  case v := <-a:          // receive (also: case <-a: and case v, ok := <-a:)
      println(v)
  case b <- x:            // send
  default:                // if nothing can proceed right away: do not wait
  }
  ```

  If several cases can proceed right away, select picks one in a pseudo-random order (fair, as in Go). The
  seed of the choices is fixed, so the same input gives the same output; with `CGR_SEED=n` you choose another order,
  useful to test that a program does not depend on one particular order. Without `default` select waits on all channels
  at once. `case v, ok := <-c` gives `ok = false` if the channel is closed and empty (a closed channel is always ready).
  The channels and the values to send are evaluated once, before the choice. As with `switch`, `break` and
  `continue` leave the surrounding loop, not the select (useful in `for { select { ... } }`). `select {}` waits forever.
* **`yield()`** lets the other coroutines that are ready go first.
* **Deadlock**: if every coroutine (including `main`) is waiting, the program stops with `panic: all coroutines are waiting: deadlock`.
* When `main` is done, the program stops, even if coroutines are still waiting (as in Go). What they still held is freed.

**Cooperative, on one thread.** Exactly one coroutine runs at any time. They only switch at a channel operation that has to wait,
at `yield()` and when a coroutine is done; a new coroutine goes to the back of the queue. The behaviour is therefore deterministic (the same
input gives the same order), and there are no data races: between two waiting points a coroutine is alone. The downside: a coroutine
that computes without waiting holds the others up (call `yield()` now and then), and there is no gain from several processor cores.
Note: `a<-b` is a send, not `a < -b` (as in Go).

**The switch.** On x86-64 and aarch64 the runtime switches between coroutines with a routine of its own (a few lines of
assembler in `runtime.h`): it saves only what a C function must keep for its caller (the callee-saved registers, the
floating-point control registers and the stack pointer) on the stack of the coroutine it leaves, and continues on the stack of
the other. That takes a few nanoseconds; `swapcontext`, used before, also saved and restored the signal mask with a system call
at every switch (173 ns). A round trip through two channels (two switches) went from 383 to 50 ns. On other platforms, or when
compiled with `-DCGR_UCONTEXT`, `swapcontext` is used. The aarch64 version was tested with qemu (`examples/coroutines`, `workers`,
`floats`, `dates`). Leaving out any one of the six saved registers of x86-64 makes the examples fail (checked one by one).

**In memory.** Every coroutine has its own C stack (256 KB by default, with a guard page against too deep recursion; configurable
with `CGR_COSTACK` in KB) and its own shadow stack. **Stack overflow** (Linux, x86-64 and ARM64): the guard page gives a
SIGSEGV; its handler (on a `sigaltstack`) checks that the address is that of a stack guard (a coroutine's guard page, or
just below the stack pointer for a thread) and lets the thread continue on a *rescue stack* in `cgr_overflow_rescue`,
which panics as usual (`stack overflow: too deep a recursion`: defers run, variables are released, `done` gets the
`Err`); `cgr_panic_stop` then first moves back onto the coroutine's own stack, below its starting frame, before the
`longjmp` (so that glibc's `__longjmp_chk` sees an ordinary jump up one stack). A rescue stack is used once (its panic
may wait in a deferred call); every other SIGSEGV gets the default action. Not under ASan, which reports the overflow
itself; not on Windows. A flush scans the shadow stacks of all coroutines; direct freeing also looks in the
other shadow stacks (or leaves it to the flush if there are many). A buffered value is a child of the channel (like an
array element); a received value is written directly into an already rooted place of the receiver. Every waiting
operation is a *waiter* in a doubly linked queue of the channel, on the C stack of the waiting coroutine; a select
has one per case, and as soon as one case proceeds, the others are removed from their queues at once. **Waiting makes a function
impure**: while a coroutine waits, another one can overwrite a field. A function that can wait (a channel operation, `select`,
`yield()`, `time.sleep`, waiting for the network, or a call of such a function) therefore gets the rules of an impure function: fields and elements that it gets as
an argument are rooted, and a `switch` in which there is waiting does not borrow. `examples/coroutines.cgr` tests exactly those cases.

### Panics

A panic (an index out of range, a missing map key, `panic("message")`, ...) **stops only the coroutine where it
happens**, not the program:

```go
func handle(c net.Conn) {
	defer c.close()                    // runs also after a panic
	...
	x := items[i]                      // panic: index out of range (line 12) [coroutine 7 stops]
}
```

* The message goes to stderr with the line and the coroutine: `panic: index out of range (line 12) [coroutine 7 stops]`.
  Then the **deferred calls** of that coroutine run (the last one first; a panic in one of them skips the rest), its
  variables are released, and the other coroutines go on. A server therefore survives an error in one request:
  `http` handles every connection in a coroutine of its own, and its deferred `close` closes the connection.
* A panic in the function of a **worker** stops that worker the same way (`[worker 2 stops]`); the others go on.
* **A panic as an error for the parent**: `done := worker f(x)` (or `done := run f(x)`) starts the same worker (or
  coroutine) and gives a `link Result<R, string>` (a `chan Result<R, string>` for `run`), where `R` is the result of
  `f` (`bool` if `f` has none). When `f` ends, exactly one value arrives: `Ok(result)` (`Ok(true)` without a result), or
  `Err(message)` if it panicked. That panic is then **not printed**: the parent decides (log it, retry, count it).
  Inside the worker there is still no `recover`; the panic still stops it and runs its deferred calls. A server can
  so start every request with `done := run handle(req)` and survive a bad one (`examples/failures.cgr`):

```go
done := worker parse(text)
switch <-done {
case Ok(n):
	println("parsed", n)
case Err(e):
	println("failed:", e)          // failed: index out of range (line 12)
}
```

* A panic in **`main`** stops the program with exit code 2, as before (and as in Go). So does a panic of the runtime
  itself (out of memory), and every panic with **`CGR_PANIC=exit`** (the behaviour of Go, for example to stop at the
  first error while testing). `cgrc test` already runs every test in a process of its own.
* **`panic(message)`** stops on purpose; the compiler treats it as the end of a function, like `return`. There is no
  `recover`: a coroutine that should go on after an error returns an `Option` or a `Result`. Others that wait for a
  value from a stopped coroutine wait in vain, unless a deferred call sends something (see `examples/panics.cgr`).
* All values of one `println` are computed before anything is printed, so a panic in one of them prints nothing.
* **How it works**: every coroutine has a `setjmp` point where it starts (`cgr_g_entry`); `cgr_panic` prints the
  message, runs the defer records of the coroutine and jumps back there with `longjmp`, after which the coroutine ends
  as if its function had returned: its shadow stack is popped (the values become candidates, as at the end of a
  scope) and its C stack is released. A `println` that was busy releases the lock on stdout.


A panic releases the variables of the frames it gives up *before* it jumps back to where the coroutine (or worker)
started: after the jump, the C code that runs there would overwrite those frames before they were read.
`TestPanicReleasesFrames` checks that with AddressSanitizer's `detect_stack_use_after_return`.

### Workers and links

Coroutines share one thread. **Workers** run truly in parallel, each on its own OS thread with its **own heap**. They share
nothing: a value that goes to another worker is copied.

```go
func compute(from, to int, out link int) {
    out <- sum(from, to)
}

out := make(link int)
for w := 0; w < 4; w++ {
    worker compute(w*n, (w+1)*n, out)   // four threads
}
total := 0
for w := 0; w < 4; w++ {
    total += <-out
}
```

* **`worker f(x)`** starts `f` (a function or method) on a new thread. The arguments, also the receiver, are copied to the
  heap of the new worker. Inside a worker you can just use coroutines (`run`) and channels (`chan`).
* **`link T`** is a channel between workers, with the same operations as `chan`: `l <- v`, `<-l`, `l.close()`, `l.len()`,
  `for v := range l`, `select`, and `make(link T, n)` for a buffer. You can pass a link on (as an argument, in a struct, through
  another link): all handles point to the same link. Links cannot be compared with `==`.
* **Copying**: sending over a link copies the value, with everything it refers to (structs, arrays, strings, `Option`,
  `Result`, links). Shared objects and cycles stay shared and cyclic in the copy. A change after sending is not seen by the
  receiver, and vice versa. A `chan` cannot go to another worker (not inside a struct either): that gives a compile error.
* **Select** works with links, also together with channels in one select: `case v := <-fromWorker:` next to
  `case <-timeout:` or `case local <- x:`. See `examples/mixedselect.cgr`.
* **Deadlock** is detected across all workers: if every coroutine in every worker is waiting, the program stops. When `main` is
  done, the program stops, even if workers are still running.
* Every worker has its own memory management and flushes; with `CGR_TRACE=1` every worker that is done also reports how many objects
  are still alive. Output of `print`/`println` comes in one piece per statement, even when workers print at the same time.

**In the runtime.** All state of the memory management and the scheduler is per thread (`_Thread_local`): the heap, the shadow stacks,
the candidate buffer, the object pool, the coroutines. Shared are only the type table and the links. A link consists of a shared
core (outside every heap, with a reference count) and a small handle object per heap; when the last handle is freed,
the core goes away, with the messages still in it. A **message** is the serialized value: the objects in the order in which they
are found, with references as sequence numbers. The sender creates it (without a lock), the receiver builds it up in its own heap,
directly in a rooted place. One mutex protects the queues of all links. If a worker has nothing to do, its
thread waits on a condition variable until another worker wakes one of its coroutines. When a worker is done, its
coroutines that are still waiting on a link are removed from the queues, its heap is cleaned up and its memory is returned.

**A select over channels and links** can be woken from two sides at the same moment: by a coroutine of its own worker
(a channel, without a lock) and by another worker (a link, under the mutex). Whoever takes one of its waiters out of a
queue first claims the select with an atomic compare-and-swap; the other waiters stay in their queues until the
selecting coroutine runs again and removes them itself (the channel ones directly, the link ones under the mutex), and
whoever meets one of them in the meantime skips it. A select over only channels or only links works as before.

### Calling C (extern blocks)

```cgr
extern "z" {
	header "zlib.h"
	func crc32(crc uint, data []byte) uint
}

extern {
	header "tally.h"
	source "tally.c"                                     // compiled and linked with the program
	type Tally handle "tally *" free "tally_free"        // a C object, released with tally_free
	func newTally(name string) Option<Tally> = "tally_new"
	func report(t Tally) string = "tally_report" free "free"
}
```

* **Safe types only**: numbers, `bool`, `string` (copied, with a 0 at the end), `[]byte` (pointer and length) and
  handle types; results also `Option` of a string or handle (`NULL` is `None`). No pointers in cgr code.
* **Handles** hold a C pointer: released with their free function when the object is freed, closed when the free
  function is called through the block (a closed handle panics when passed to C); they cannot be copied, sent to a
  worker or converted to JSON.
* **Building**: `pkg-config` for the library (otherwise `-l<lib>`), `link` and `cflags` for extra options, `source`
  for C files next to the module (a part of their own with `-parts`). A wrapper is compiled with implicit function
  declarations as errors, reported at the line of the declaration. See `examples/clib`.

### No nil: Option and Result

There is no `nil` (and no null reference). A reference (struct, array, `Result`) is always valid. A value that may
not be there is an `Option<T>`: `Some(x)` or `None`. An operation that can fail returns a `Result<T, E>`: `Ok(x)` or `Err(e)`.
`E` may be any type, for example `string` for an error message.

```go
func parsePort(n int) Result<int, string> {
	if n < 1 {
		return Err("port too low")
	}
	return Ok(n)
}

func makeConfig(name string, port int) Result<Config, string> {
	p := parsePort(port)?          // on an Err the function returns right away with the same error
	return Ok(Config{name: name, port: p})
}

switch makeConfig("web", 8080) {
case Ok(c):
	println(c.port)
case Err(e):
	println(e)
}
```

* **Short forms** for the common case where only the value matters (they are short for a `switch` and compile to the
  same code):
  * `if x := e { ... } else { ... }`: the block runs with `x` bound to the value of `Some`/`Ok`; the `else` (optional, also
    `else if`) runs for `None`/`Err`. With a `Result`, `} else err {` names the error. An `if` with `:=` and without `;`
    is always this form; `if v := m.get(k); v.isSome() {` is still the ordinary `if`.
  * `x := e else { ... }`: `x` is the value for the rest of the block; the `else` block runs when there is none and must
    leave (`return`, `break` or `continue`; checked by the compiler). Also `x := e else err { ... }` with a `Result`.
    Without a name, `f() else { ... }` (or `else err`) only checks: the same as `_ := f() else { ... }`. Because no
    value is bound, that `else` block does not have to leave: after it the program just goes on.
  * `x = e else { ... }` (also a field or element: `c.port = strings.atoi(s) else err { ... }`): assigns the value; the
    `else` block runs when there is none and **may end normally**: `x` then keeps the value it had
    (`port = strings.atoi(s) else { println("bad port, keeping", port) }`).
  * `return e else { ... }`: returns the value of `e`; the `else` block runs when there is none and must leave, as
    with `:=`: `return w.eval(s) else err { return json.null() }`.
  * `for x := e { ... }`: `e` is evaluated before every round; the loop runs as long as it gives a value
    (`for line := f.readLine() { ... }`).

  See `examples/letforms.cgr`.
* **`switch` is exhaustive** on an `Option` or `Result`: all variants must appear, or there must be a `default:`. Each `case` has
  exactly one pattern; between the parentheses is a name (which binds the value) or `_`. For `int`, `byte`, `char`, `bool` and `string`, `switch` is an ordinary
  value switch with constant values (literals or `const`, without duplicates); there is no fallthrough. A `string` is compared by
  content, directly with the bytes of the constant (see `examples/calculator.cgr`). A `bool` switch is complete if `true` and `false` both appear.
* **`break` and `continue` in a `switch` inside a loop work on the loop**, as in Rust (you cannot "break out of" a `switch`).
* **`?`** works on a `Result` in a function that returns a `Result` with the same error type, and on an `Option` in a function that
  returns an `Option`. It gives the value of `Ok`/`Some`, or returns with `Err(the same error)` / `None`. A call with `?` can also
  be a statement on its own, when only the error matters: `os.mkdir(path)?`.
* **`None`, `Ok` and `Err` infer their full type from the context** (a declaration with a type, a `return`, an argument, a field
  in a struct literal). So `x := None` is not possible.
* **`o.isSome()` and `o.isNone()`** say whether an `Option` has a value, when the value itself is not needed:
  `if cache.get(key).isNone() { ... }`. To use the value, unpack it with a short form, a `switch` or `?`.
* **`r.isOk()` and `r.isErr()`** say the same for a `Result`; **`r.ok()`** gives the value as an `Option` (`None` for
  `Err`) and **`r.err()`** the error (`None` for `Ok`). (An earlier version left these out on purpose, so that an error
  could not be dropped by looking only at success. In practice that made tests and checks clumsy, and `?`, the short
  forms and `switch` are still the way to handle an error.)
* **`o.or(d)`** is the value of an `Option`, or `d` for `None`: `count := m.get(k).or(0)`, `name := find(id).or("?")`;
  **`r.or(d)`** the same for a `Result`: `text := os.readFile(p).or("")`. `d` is always computed (also when it is not
  needed), so keep it simple.
* **`==` and `!=` on `Option` and `Result`**: `o == Some(3)`, `o != None`, `r == Ok(1)`, `parse(a) == parse(b)`. Two
  values are equal when they are the same variant with equal values, compared as `==` compares them elsewhere (by
  content). The right side gets the type of
  the left one, so `None` and `Ok(1)` need no type. The compiler makes a small function per type (a `switch`).
* `Option<Option<T>>` does not exist.

### Enums

```go
type Shape enum {
	Circle(r float)
	Rect(w, h float)
}

func area(s Shape) float {
	switch s {
	case Circle(r):
		return 3.0 * r * r
	case Rect(w, h):
		return w * h
	}
}

s := Shape.Circle(1.5)        // a value: the enum, the variant and its fields
println(s, area(s))           // Circle(1.5) 6.75
```

* **A switch on an enum is complete**: every variant has a case, or there is a `default` (the compiler names what is
  missing). `case Circle(r):` binds the fields in order; several variants in one case only without names.
* An enum has no readable fields: the data of a variant only exists in its branch.
* **The default value is the first variant** (with default values for its fields), so the order matters: put the
  variant that makes the best default first. The first variant cannot contain the enum itself (its default would be
  infinitely large): `type Expr enum { Add(a, b Expr); Num(n int) }` is an error. Put a variant that does not contain
  it first (`Num`), add a placeholder `Dummy` as the first variant (every switch must then handle it), or make the
  field an `Option`. Later variants can contain the enum freely (`Add(a, b Expr)`: trees and expression evaluators).
* **`==` and `!=`** compare the variant (`d == Dir.North`), and for an enum with data also the values
  (`Shape.Circle(1.0) == Shape.Circle(1.0)`).
* Methods, map keys (by content), links to workers, `println`/`%v` (`Circle(1.5)`, with `%+v` `Rect(w:2, h:3)`), an
  enum from a module (`geo.Shape.Circle(1.0)`), `private type ... enum`.
* **Generic enums**: `type Tree<T> enum { Leaf; Node(left Tree<T>, value T, right Tree<T>) }`. A value names the type
  arguments (`Tree<int>.Node(...)`), or leaves them out where the type is known (`var t Tree<int> = Tree.Leaf`, an
  argument, a `return`, a field): then they come from the expected type. In a switch you write the variants as usual.
* **Enums in JSON** (`json.encode`/`json.decode`, and webview bindings) are *externally tagged*, like Rust's serde: a
  variant without fields is its name as a string (`"North"`), one with fields an object with one key
  (`{"Circle": {"r": 1.5}}`). Decoding accepts both forms, leaves missing fields at their default, and names the
  variants in its error (`$.shape: expected a variant of Shape (Circle, Rect): ...`). In TypeScript bindings an
  enum becomes a union type: `{Circle: {r: number}} | {Rect: {w: number, h: number}}`, `"North" | "East" | ...`. See `examples/genericenums.cgr`.
* How it works: the parser turns an enum into a struct with a hidden tag and a field per field of a variant; the
  fields of the first variant hold values, those of the other variants are `Option`s (`None` while unused, so no
  objects and recursion is possible). The checker turns `Shape.Circle(...)` into a literal of that struct and a switch
  into a switch on the tag (`internal/check/enum.go`). See `examples/enums.cgr`.

### Every variable has a default value right away

(Except an interface, and whatever contains one: you must always give those a value; see Interfaces.)

`var x int` is 0, `var b bool` is `false`, `var s string` is `""`, `var c char` is the character with code point 0, `var a []int` is an empty array, `var o Option<T>` is `None`, and `var p P` for a struct
is a new `P` whose fields all have their default value. A `Result<T, E>` starts as `Ok(default value of T)`. That also applies to
fields of a struct literal that you leave out.

A rule follows from that: **a struct may not contain itself without an `Option` or an array in between**, directly or indirectly, because then its
default value would be infinitely large. So you write `next Option<Node>` instead of `next Node`; the compiler explains it if you forget.

As in Go, the condition of `if`/`for` must be a `bool`, `else` is on the same line as the `}` before it,
`P{1, 2}` in the header of an `if`/`for`/`switch` needs parentheses (`if (P{1, 2}).x == 1 {`), but `P{}` and a literal with
names do not (`for x := range Counter{} {`, `if p == Point{x: 1, y: 2} {`): `{x:` cannot start a block, as cgr has no labels.
A function with a result must
end with a `return` on every path (`if`/`else` and complete `switch`es whose branches all return, and a `for {}` without `break`, count too).

Runtime checks: reading out of the range of an array, a negative index, growing automatically too far, a negative length or expected size and division by zero give a `panic` with the line number (exit code 2). A nil reference
can no longer occur.

## Memory model

There is no garbage collector and no reference counting. Structs and arrays are heap objects
(references, like `*T` in Go but without `*`/`&`); `int`, `byte`, `float` and `bool` are plain values.

**Option and Result in memory.** An `Option<T>` with a heap type as `T` (struct, array, `Result`) is internally just the reference, where
`None` is an empty (NULL) reference: nothing extra is created and the runtime does not need to know about it. In the language that
value can only be reached through `switch` or `?`, so there is no nil check anymore when accessing a field. An `Option<int>` (or `byte`, `float`, `bool`)
is a plain value `{has, v}` without heap. A stored `Result<T, E>` (in a variable, field, array, map or channel) is a heap object
with a tag and a slot for both values; for every combination that is used the compiler generates such a type, including the
default value function.

**A returned `Result` is a value.** A `Result` has no identity a program could observe: it cannot be changed and cannot be
compared with `==`, so a copy is as good as sharing. A function therefore returns it as a small C struct (tag and both values,
in registers), not as an object. The caller unpacks that directly at `f()?`, `switch f() {...}` and `return f()`; only when the
`Result` is stored does it become an object (it is "boxed"). Of the two values only one is active; if that is a reference, the
return register keeps it rooted until the caller has it (in a rooted temporary, in the box, or passed on), just like a returned
object. A call with `?` in a loop costs as much as a plain call now (see Speedups).

The default value of structs and `Result` is created by generated
`_default()` functions; the objects that are created for fields in the process go through the candidate buffer, just like every object that
is hung on a field.

**Unpacking without rooting.** A `case Some(x):` does not need to put `x` on the shadow stack separately if the branch cannot do anything that would
release the object. The checker decides that per branch (see `internal/check/borrow.go`): no reference field is overwritten, no impure function
is called, `x` itself is not reassigned, and the variable that was switched on is only assigned again as the last action, without using `x`
afterwards (like `cur = n.next` at the end of a list walk). If the subject is a function result, it is
rooted for the duration of the `switch`. `examples/unpacking.cgr` forces the cases in which borrowing is not allowed.

**Roots are on a shadow stack.** Every heap variable, non-borrowed parameter and temporary registers the address
of its C variable on one global stack, together with a static description: name, kind (local, parameter,
temporary) and scope depth. Only what is there (plus the current return value) is a root.

* `a = b` → an ordinary store; the old value of `a` becomes a *candidate* (see below)
* end of a block, `return`, `break`, `continue` → the shadow stack is cut back to the right level
* a heap parameter that the function never reassigns is not registered: the caller keeps the object
  rooted during the call (a receiver is just the first parameter). If the caller passes a field or array element
  (`f(p.next)`, `f(a[i])`, `a[i].m()`), it first puts it in
  a rooted temporary, unless the function is *pure*: the checker determines (through the call graph, also with recursion) which functions
  never overwrite a reference field or a reference in an array, and such a function cannot detach an object from its parent
  while it uses it
* temporary values (function result, `P{...}`, `make`, string) are temporaries on the shadow stack until the end of the statement
* a return value stays rooted through a register until the caller stores it. The result of a call goes directly
  into a variable (`x := f()`, `x = f()`), into a field (`p.f = f()`) or is returned (`return f()`), without a temporary

**Arrays in memory.** An array is a heap object with a fixed head (header, `len`, `cap` and a pointer to the elements).
On creation the elements are directly behind the head, in the same allocation (with room for the expected size). If the array grows
beyond that, the elements move to a buffer of their own that doubles each time; the head stays in place, so that references
to the array stay valid. An element that is a reference counts as a *heap field* of the array: the child gets the array
as a parent, with field index 255 (a struct uses 0..254). If the same object is in several places in an array, it has
that parent entry several times, one per element. During a flush the runtime walks over the elements of an array instead of over
fixed field offsets.

**Objects.** Every heap object has a header of **32 bytes**:

* **parents**: the *heap fields* of other objects that point to it. An entry is one word: the address of the owner (lower 56 bits)
  plus the index of the heap field (upper 8 bits). The first one is inline, beyond that an array, and from capacity 32 on a hash table
  so that removing stays O(1), also when the parents disappear in the same order in which they were created
* **sup** (support) with a **level** (32 bit): one of the parents through which the object is demonstrably reachable from a root.
  The support always has a strictly lower level (newer objects start lower), so that support never forms a cycle.
  The children in the support forest are found through the fields of an object
* a 16-bit type number (index into a table with, per type, the name and the offsets of the heap fields), an epoch stamp for
  root marking and a few flags

Limitations that follow from this: a struct may have at most 255 reference fields (the field index is 8 bit), and the packing of
parent entries assumes 56-bit addresses (x86-64 and aarch64 Linux). The level wraps around after 2^30 allocations; that only makes the
heuristic "a new object has a lower level" hit less often, the invariant is enforced again at every link.

Objects up to 1 KB come from a pool with size classes of 16 bytes and free lists. Every class has its own chunks of 1 MB that start on a
page boundary (`mmap`), so that an object of 64 bytes fills exactly one cache line instead of usually spanning two.
Under AddressSanitizer the pool is off.

**Deferred processing.** If an object loses a root and has no support, it is only put in a
candidate buffer (an object with support stays provably reachable and costs nothing). Only at `cgr_flush()` is the work done in one go:

1. one scan of the shadow stack marks all root objects (epoch stamp in the header)
2. every candidate without support and without a root is freed at once if it has no parents either (as on the fast path
   below; what it supported becomes a candidate later in the same loop); otherwise it looks for new support (a parent with
   a lower level), and if that fails, its support subtree is detached
3. detached objects are hung up again from anchors (rooted, or with a parent outside the detached set);
   what remains is unreachable and is freed, **cycles included**

A flush comes when there are at least 512 candidates and at least as many as the stack is deep (so that the scan pays
for itself), after 64 MB of new objects, and always at the end of the program. Invariant: every object without support that is not rooted
is in the candidate buffer. Because of that an object is sometimes only freed at the next flush, never too early.

The costs are proportional to the size of the stack (the scan) and of the detached subtree, never to the whole heap.

**Direct freeing (fast path).** An object without support and without parents can only still be reachable through the shadow stack.
When a variable lets go of such an object, the runtime scans the stack, if it is at most 16 entries deep: if the object is
nowhere else on it and is not the current return value, it is dead now and is freed at once, without the candidate buffer and
without a flush. The memory is then immediately available, hot, for the next allocation, and children that had support from this object become
candidates. If a variable got the result of a function call, that result goes directly into the variable,
without a temporary.

**Adoption.** An object that hangs on a structure and loses its last variable has parents but maybe no support: a new element
under an older array or object (a structure built from the top down) has a lower level than its parent, so the parent cannot be its
support. Instead of putting it in the candidate buffer, the runtime then gives the object a level just above the parent and the
parent as support, if that is allowed: when the objects it supports in turn can be raised too (at most two objects, and no
large arrays: measured, a larger budget costs more than it saves). Levels are only raised, so the rule "support has a lower
level" stays true everywhere. Only what cannot be adopted goes through the candidate buffer and the flush. The fuzz test of the runtime
catches mutations of this rule (not raising the supported objects, or not checking for a cycle through the parent).

**Constants.** The value of a constant that is computed at start-up lives in a thread-local C variable, not on a shadow
stack. Its root object gets a fixed support, `cgr_kanchor`: a header with level 0 that is never pending, so the support
forest treats the value as reachable for good, without a root to scan; the rest of the value hangs under it as usual. At
the end the anchor lets go and the final flush frees the values, so `still alive: 0` holds with constants too. Every
object in the value has the bit `frozen` in its header (one bit taken from the size class, which needs only 7), tested by
`cgr_w` before every change of an object; the map and sort modules skip that test, because their changing functions are
only called through a call that has already tested the map or array.

**String literals.** A string literal is made once per thread, at its first evaluation, in a static thread-local slot
(`cgr_str_k(&_k1, "text", 4, 4)`, with `static CGR_TLS cgr_str *_k1, ...;` at the start of the function, one slot per
different literal), and gets the same fixed support `cgr_kanchor`, so it needs no temporary on the shadow stack; the
empty string (the zero value) has one slot for the whole program. At the end `cgr_klits_release` lets go of them, as
with constants. Strings are immutable (the cursor of `s[i]` is only a
hint), so sharing one is not visible; in the compiler written in cgr it saved a quarter of all objects.

**Counted parents.** A literal, a shared enum value and the value of a constant (its root, if it had no parents when it
was pinned) are kept until the end whatever points to them, so their parents are only counted instead of listed:
`cparents` is `CGR_PCOUNT` and the count in `nparents` starts at `CGR_PBASE`, so that the usual path of `cgr_pbind` finds
no room and the cold path counts. The empty string or an empty array in a field of every node of a tree would otherwise
collect a parent array of hundreds of thousands of entries with a hash index. At the end such an object lets go at once
if its count is back at the base, and otherwise when its last parent goes.

**Dissolving.** When an object loses its support, the objects it supported lose theirs; each of them first tries
another parent with a lower level (`cgr_try_link`) and keeps everything below it if that works. Only the rest is
detached and examined again in the flush.

**Diagnostics.**
`CGR_TRACE=1` reports at the end how many objects are still alive, `CGR_TRACE=2` also every free, and `CGR_TRACE=3` prints the
shadow stack at every flush, so *who holds what*:

```
[cgr] shadow stack (3 entries):
[cgr]   local     a            depth 1 -> Node
[cgr]   local     x            depth 1 -> Node
[cgr]   local     y            depth 1 -> Node
```

`CGR_BATCH=N` sets the flush threshold; with `CGR_BATCH=0` a flush happens right away at every cleanup point, and with `CGR_FASTFREE=0`
direct freeing is off (both are stress modes for the tests). The final report of `CGR_TRACE=1` also states how many objects were freed directly.

**Known limitations.** A message to another worker is always copied completely, even a large, immutable string;
the runtime reports every switch between coroutines to AddressSanitizer, so that
there are no false errors; ThreadSanitizer cannot follow the switches (the TSan test uses workers without coroutines), and
neither can Valgrind (it reports errors for the waiters on the stacks of other coroutines, as it did with `swapcontext`).
A flush scans the whole shadow stack; with very deep recursion the threshold therefore grows along. If an
object with a large support subtree loses its support and there is no parent with a lower level, that subtree is revised
(as large as the subtree). Objects that hang on a structure are freed with a delay, so up to ~512 dead objects can remain. The runtime reads
variables as `cgr_header*`; `cgrc` therefore compiles with `-fno-strict-aliasing`. An array that grows past its expected size
keeps the original room behind its head until it is freed; an array never shrinks. When freeing or revising an
array with references the runtime walks along all elements (proportional to the length).

## Tests

**Continuous integration** (GitHub Actions, `.github/workflows`): `ci.yml` runs on every push. On Linux it runs the
quick tests: `tests/lang`, `tests/std`, and the formatting. On Windows it
runs the test kit (`windows/makekit.sh` builds it, `run-tests.ps1` runs it) with three C compilers of MSYS2: GCC with
UCRT, GCC with msvcrt, and clang. `nightly.yml` runs everything every night (and on request): `tests/cgrc` with the
webview on Xvfb, the tests inside the compiler in cgr (`selfhost`), the GUI Designer and the VS Code extension on Linux,
and on Windows also the Designer and the debugger. The results of the test kit (`results.txt`) are kept with each run.


```sh
cgrc test -timeout 90m tests/cgrc    # the command and the runtime, with the cgrc on the PATH
```

* all `examples/*.cgr` are compiled and run under AddressSanitizer/UBSan (pool off), optimized with the object pool on,
  and in three stress modes: `CGR_BATCH=0` (flush at every cleanup point), `CGR_FASTFREE=0` (everything through the candidate buffer) and both together. The output is compared with
  `examples/*.out` and no objects may be alive at the end. The programs run with `LANG=C`, so the standard library speaks English
* the tools: `cgrc test` on a project with a module and a main program (passing, failing, fatal, skipped and panicking
  tests, `-v`, `-run`, a wrong signature, `t.errorf` checked as `fmt.sprintf`), `cgrc fmt -l/-w`, and the `#line`
  directives (every directive back to the C file names the right line); `cgrc fmt` on the cases of `tests/cgrc/testdata/format.txt`
  and on every example and module of the standard library (formatting twice changes nothing); the
  language server's formatting and test lenses
* the code the checker generates (`==`, `println`, JSON, maps, sets, ...): `CGR_DUMP_INST=file cgrc -check x.cgr`
  appends the source of every generated module to `file`; running that over all programs before and after a change
  of the checker shows what changed (the shared walk of `derive.go` was checked that way: 2746 modules, identical)
* a fuzz test of the runtime (`tests/runtime_fuzz.c`) performs random operations on a small graph (new
  objects, assignments, field stores, arrays with append and element stores, function returns, local variables that are pushed and
  popped). Cleaning up is
  deferred: flushes come at random moments, also in the middle of a function return. After every flush the result is compared with a
  naive reachability oracle and the invariants of the support forest and the hash index are checked. The test runs normally (fails
  if direct freeing is never used), with `CGR_FASTFREE=0`, with many slots and a hub object (fails if the index is never
  used), with arrays that contain the same hub object dozens of times (duplicate entries in the hash index) and without sanitizer
  with the pool on
* runtime panics (exit code 2, message with line number, no sanitizer errors): reading outside an array, negative index, growing
  automatically too far, right side before extending, division by zero, deadlock (also in a select and with `select {}`), sending on
  or closing a channel twice (also from a select), and the same for links and deadlocks across workers
* ThreadSanitizer (`tests/workers_tsan.cgr`, a variant of `examples/workers.cgr` without coroutines): no data races in the runtime
  of workers and links
* checks on compile errors (type errors, `break` outside a loop, missing `return`, more than 255 reference fields, ...), and for the
  language rules: `nil` does not exist, a struct may not contain itself without `Option` (also indirectly and through `Result`), `None`/`Ok`/`Err`
  without a known type, incomplete or duplicate patterns in a `switch`, the `?` operator in the wrong function or with another error type
* the examples for these features: `errors.cgr` (`Result` and `?`), `defaults.cgr`, `valueswitch.cgr`, `combinations.cgr`
  (`?` in the middle of a loop with live heap variables, `Result` with heap values on both sides, nested types) and `unpacking.cgr` (the
  cases in which an unpacked value may NOT borrow; the test was verified by deliberately making borrowing too permissive: then it fails with
  a use-after-free)
* the time library against Go's `time` package (see Time), and the message tables of the module `text` (`selfhost/load_test.cgr`:
  every id of every language exists in English with the same placeholders, and every id the library asks for exists)
* translating a program: which strings are text and which are data, the warnings, `cgrc -strings`, errors in tables, and
  `examples/i18n/` in the same build variants as the other examples
* the module `os` (`TestOS`): files, directories, streams (also stdin from the test), `os.Writer` with a type of its own, arguments,
  environment, `exit`, and the error messages in English and Dutch, under AddressSanitizer and in the stress modes
* the module `random` (`TestRandom`): the generator against a reference implementation in Go, `random.seed` (C) against
  `random.new` (cgr), the distribution of `below` (chi-square), the bounds of `between` and `fraction`, the mean of `normal`, `perm`,
  `shuffle` with objects and strings, and the panics
* `json.encode`/`json.decode<T>` for structs and every supported type, with the error messages and the compile errors
  (`TestJSONStructs`), and `base64` against Go (`TestBase64`)
* a `Result` as a value (`TestResultValues`): returned, passed on with `?` and `return f()`, switched on, stored in a variable,
  field, array, map, `Option`, channel and link, through a function value, an interface method, `defer`, `run` and `worker`,
  ignored, and 2000 in a row
* the coroutine switch (`TestCoroutineSwitch`): ints and floats across switches in deep recursion in 100 coroutines, compared
  with the same computation without switches; also with `-DCGR_UCONTEXT` and under AddressSanitizer
* appending to strings and `join` (`TestStringAppend`): a million appends, strings that branch from the same string,
  multi-byte text, sharing between strings that are freed in between (in the stress modes, where a flush comes at every point),
  and strings sent to a worker
* the modules `json` and `hash` (`TestJSON`, `TestHash`): against Go's `encoding/json` and crypto packages (see above), invalid JSON,
  the accessors and the error messages, under AddressSanitizer and in the stress modes

The fuzz test was verified with mutation tests: deliberately introduced bugs in the runtime (not registering a candidate, not cutting back
the stack, not counting the return register as a root, not scanning the last stack entry, not updating the index, ...) are
caught, as well as six mutations of direct freeing (leaving out the stack scan, not checking the return value, freeing objects with parents or in the buffer
anyway, ...). Two earlier mutations escaped: the root criterion is checked in two places, so each one separately is redundant; removed together
they are caught.

### On request: extensive suites and fuzzers

These do not run with `tests/cgrc` (they take minutes, or need servers); each folder has a README.

```sh
cgrc test tests/lang                 # the language, the compiler and the runtime (about 60 tests)
cgrc test tests/std                  # the standard library against Go's own packages (about 13000 vectors)
CGR_TEST_POSTGRES=... CGR_TEST_MARIADB=... cgrc test tests/sql     # PostgreSQL, MariaDB, MySQL
python3 tests/fuzz/fuzz.py -n 2000   # broken programs: cgrc must never crash, and what it accepts must build and format
python3 tests/fuzz/exprfuzz.py       # integer expressions: as a constant, at run time and in Python
```

* `tests/lang`: numbers against 13000 vectors from Go (`go run ./gen`), strings (indexing in every order, `+=` that shares
  memory), arrays (sorting 0 to 100000 elements of five shapes), maps against a model, structs, `clone` with sharing and
  cycles, enums, Option/Result, tuples, closures, defer, iterators, generics, interfaces, switch, coroutines, select,
  workers, panics, **stack overflow** (a panic of that coroutine since this round), deadlocks, the memory manager under
  two random stress programs in five modes (every object freed), 58 compile errors with their exact message, and
  `cgrc fmt` (every example with its layout spoiled must come back as it was; formatting twice changes nothing).
* `tests/std`: `fmt.sprintf` in 2700 random formats against `fmt.Sprintf`, `strings.atoi` and the like against `strconv`, `strings`, `regexp`
  (55 patterns on 17 texts: every function), `json` (227 documents), `base64`, `csv`, `path`, `bigint` against
  `math/big`, `hash`, `crypto` (AES-GCM and Ed25519 against Go), `gzip`, `zip`, `math`, `time`, `template` against
  `text/template`, `url` against `net/url`; and by their rules `os`, `flag`, `random`, `heap`, `grid`, `text`,
  `slices`, `logging`, `watch`, `sqlite`, an http server spoken to with raw requests, the client against raw servers,
  and WebSockets with raw frames.
* Each suite was also run with `-asan` and in the stress modes of the memory manager.

## Benchmark

`bench/run.sh [cgrc] [live] [churn]` fills in the templates `bench/*.cgr`, compiles and measures. There are always
`live` objects alive as one long chain; besides that:

* **a**: temporary objects without parents  **b**: temporary object in the field of a rooted object, overwritten each time
* **d**: build and throw away a chain of 1000 objects  **t**: walk the lasting list with a cursor

Scaling of the current version (gcc -O2): with live = churn = 20 000 each scenario takes 0.005 to 0.007 s; with
200 000, a takes 0.04 s, b 0.05 s, d 0.04 s and t (200 walks over 200 000 elements) 0.28 s. Everything grows linearly.

Comparison with the previous version (backward search) on the same unrolled programs (the previous version did not have
loops yet). One walk with a cursor over the list (gcc -O0):

| length of the list | previous version | now |
|---|---|---|
| 10 000 | 0.41 s | 0.007 s |
| 20 000 | 1.90 s | 0.008 s |
| 40 000 | 9.45 s | 0.014 s |

The other scenarios (a, b, d) were already O(1) in the previous version and stayed the same. Scenario e from the previous
version (temporary object 1000 levels deep) is dominated by the path of 1000 steps that the program itself
has to walk: 0.31 s against 0.21 s now.

## Speed compared with Go

`go run ./bench/vsgo [-runs 5] [-only fib,list]` builds the same algorithms in both languages (`bench/vsgo/progs/<name>/`),
checks that the output is identical and runs them several times. Measured on an Intel Xeon 2.1 GHz **with 1 core**,
Go 1.27.3 (`go build`, default GC settings), cgr through `cgrc` with gcc 13 `-O2`; median of 5 runs
(raw table: `bench/vsgo/RESULTS.md`):

| program | Go | cgr | cgr/Go | memory Go | memory cgr |
|---|---|---|---|---|---|
| fib(40), recursion | 0.44 s | 0.13 s | 0.3x | 2 MB | 2 MB |
| sieve of Eratosthenes, 50M `[]byte` | 0.37 s | 0.27 s | 0.7x | 49 MB | 49 MB |
| Collatz up to 3M (loops, `%`, `/`) | 0.71 s | 0.62 s | 0.9x | 2 MB | 2 MB |
| binary search tree, 500k inserts | 0.26 s | 0.52 s | 2.0x | 14 MB | 39 MB |
| list of 1M, walked 50x with a cursor | 0.14 s | 0.21 s | 1.5x | 18 MB | 62 MB |
| 20M short-lived objects (allocate and throw away) | 0.15 s | 0.26 s | 1.75x | 6 MB | 2 MB |
| 20M field stores that really change target | 0.033 s | 0.10 s | 3.1x | 2 MB | 2 MB |
| hub: 1000 objects that keep pointing to one object | 0.005 s | 0.021 s | 4.6x | 2 MB | 2 MB |

The cgr versions of these programs use `Option` and `switch` (there is no `nil`); the Go versions use pointers with `nil`.
The ratios differ between sessions: the list came out at 1.25x to 1.5x in other sessions and the tree at 1.7x to 2.0x.

**Note: the machine fluctuates strongly between sessions.** The same list benchmark gave 0.31 to 0.86 s in different sessions,
while Go only fluctuated between 0.14 and 0.18 s. Memory-bound programs (list, tree) are therefore the least stable;
the ratio to Go is then roughly between 2x and 5x. So only compare measurements within one session, and versions with each other
preferably alternately (`bench/ab.sh`, see below).

* **Computation is as fast as Go or faster** (0.9x to 1.0x): cgr generates C and gcc optimizes it. `fib` is 3x faster than Go
  because the generated function now has no access at all to global state, so gcc optimizes it as a pure recursive function;
  that says nothing about the language itself (see "Speedups").
* **Work with heap objects is 1.25x to 5x slower**: the shadow stack is maintained when pointers move and on assignments,
  objects have a header with bookkeeping and allocation goes through a pool of our own. Go's bump allocator and GC-free
  moving of references are cheaper.
* **Was Go's garbage collector active?** Measured with `GODEBUG=gctrace=1`: with fib, Collatz, linkstore and hub Go ran
  **not a single GC cycle**, with sieve 1, with list and bst 2 and with churn 43 (each short, ~1% of the time). With `GOGC=off`
  list goes 152 -> 104 ms and bst 332 -> 266 ms (the GC costs Go 20% to 30% there); churn actually gets slower (156 -> 211 ms).
  Even with the GC off Go is still much faster than cgr on list and bst. Go ran on one core; on a machine with more cores
  Go's concurrent GC can move work elsewhere.
* A node of 96 bytes already makes Go's list benchmark 2.6x slower than a node of 16 bytes (176 -> 463 ms): a large part of
  cgr's gap on the list is therefore memory use and not the bookkeeping.
* In the `churn` program `newNode` is `//go:noinline` in Go, otherwise Go would put the object on the stack or
  optimize it away entirely.

## Speedups

Built in this order (by expected gain) and measured after every step, with the full test set:

| step | what | effect |
|---|---|---|
| 1 | compact header, no child lists anymore, type description instead of two pointers | list -32%, tree -20%; memory list 169 -> 108 MB |
| 2 | borrowed parameters and return flag instead of bind/unbind | **small**: short-lived objects -8%, the rest about the same |
| 3 | object pool with free lists | short-lived objects -32%, tree -6% |
| 4 | hash index for objects with many parents | hub -83% |
| extra | field table with offsets instead of a callback per object, hot paths inline | short-lived objects -40%, fixed a regression of `linkstore` |

### Hybrid: shadow stack with deferred processing

Proposed by the owner of the project: roots in a shadow stack with name, kind and scope depth (see "Memory model"), and
cleaning up deferred to batches. First an upper bound was measured (all stack bookkeeping removed from the generated code):
tree -33%, list no gain. Then it was built and measured **alternately** (old, new, Go, old, new, Go, ...) so that fluctuations
of the machine affect both sides equally; median of 11 runs, `bench/ab.sh <old> <new> 11`:

| program | previous design | hybrid | difference |
|---|---|---|---|
| list with cursor | 799 ms | 419 ms | **-47%** |
| field stores | 187 ms | 159 ms | -14% |
| hub | 32 ms | 27 ms | -15% |
| binary search tree | 769 ms | 727 ms | -5% |
| short-lived objects (allocate and throw away) | 424 ms | 556 ms | **+31%** |
| memory list / tree | 108 / 55 MB | 93 / 47 MB | -14% / -15% |

**What this says.** The hybrid wins where references are moved and walked (an assignment is now one store instead of two
writes in object headers) and saves ~15% memory through the smaller header. It loses when allocating and throwing away
very many short-lived objects: a dead object is only freed at the flush, so the pool reuses memory less directly
and every object goes through the candidate path. The batch size hardly matters there (16 to 8192 candidates: 580 to 710 ms, against
464 ms in the previous design). The upper bound of -33% for the tree was not reached (-5%): the pushes and pops cost something themselves too.

**A separate finding, valid for both designs.** `fib` became 3.7x faster (643 -> 173 ms). That does not come from the hybrid: the codegen put
a `cgr_gc()` and stack bookkeeping at every return, also in functions that never touch memory. Now it leaves that out for
functions that put nothing on the shadow stack, and then gcc can optimize `fib` as a pure function. (The first version of the hybrid actually made `fib`
35% slower, until this was solved.) Sieve (+5%) and Collatz (+2%) are within the noise.

**What went wrong along the way.** The first fuzz test failed because of a bug in the test itself: `CGR_SET(locals[rnd() % n], ...)`
evaluates its argument several times. In generated code that is always a plain name. A simplification of the flush condition
unintentionally made the stress mode weaker; that has been restored and the tests now run that mode for every example.

**First conclusion.** The hybrid was better for programs that build, walk and relink structures, and more economical with memory,
but slower for programs that mainly create short-lived objects. That last point was tackled next:

### Fast path for objects that die right away

Two changes (described under "Memory model"): an object without support and without parents is freed right away when the last variable
lets go of it, after a scan of the small shadow stack, and the result of a function call goes directly into a variable
without a temporary. Measured as before (alternately, median of 11 runs):

| program | first hybrid vs. original design | hybrid with fast path vs. original design |
|---|---|---|
| short-lived objects | +31% | **-5%** |
| list with cursor | -47% (very sensitive to noise) | **-24%** |
| binary search tree | -5% | 0% |
| field stores | -14% | -6% |
| hub | -15% | -7% |

Compared with the first hybrid, allocating and throwing away short-lived objects has become 30% faster. The hybrid is therefore at least
equal to the original design on all heap benchmarks and uses ~15% less memory. Computation stayed the same
(Collatz 0%, `fib` keeps the separate codegen gain); `sieve` is 5% to 10% slower: the variable that points to the byte array is
now on the shadow stack, so gcc has to read it from memory again after every byte store.

**Lessons along the way.**
* The first version of the fast path made the list benchmark **3x slower**, even with the fast path switched off. The cause was that `cgr_drop`
  (inlined at every assignment) became much larger because of the stack scan, so gcc optimized the hot loop worse. The slow part is now
  in a separate function. An intermediate form in which the conditions stay inline was worse on both benchmarks than the full split.
  How large the inline body of the hot paths is determines the performance here.
* The list measurement fluctuated so much (263 to 946 ms for the same binary) that the median of 11 runs said nothing; only 25 alternating runs
  with minimum and median showed that the difference was real and was not caused by the fast path.
* One of my earlier measurement scripts accidentally overwrote a generated C file of the other compiler (`cgrc` writes the C file
  next to the source); that stood out because two binaries performed identically. From now on I check measurement output that is "too equal" at the source.

### Option, Result and switch: what the language change cost

Rewriting the benchmarks without `nil` showed that a naive translation of `switch` is expensive: every `case Some(x):` put `x` on the
shadow stack and a `switch` on a field or function result got a rooted temporary of its own. In a loop that unpacks three times per iteration,
that is three pushes and pops. `linkstore` and `hub` were therefore 13x slower than Go (before ~3x and ~5x).

The solution is borrowing (see "Memory model"): if the branch cannot do anything that would release the object, x does not need to be rooted separately.
Measured (alternately, 11 runs), with borrowing vs. without borrowing, on the same programs:

| program | without borrowing | with borrowing | difference |
|---|---|---|---|
| `linkstore` (field stores with unpacking) | 808 ms | 214 ms | **-73%** |
| `hub` | 104 ms | 45 ms | **-56%** |
| list with cursor | 378 ms | 263 ms | -30% |
| binary search tree | 848 ms | 687 ms | -18% |
| short-lived objects | 476 ms | 438 ms | -7% |

(This comparison was measured before the development environment was reset; the code was then rebuilt from the same patches and checked
again with the full test set, the mutation tests on borrowing and a check that all benchmarks give the same output as Go.)

Compared with Go (see the table above) the language change is therefore cheap: the list 1.25x to 1.5x, `linkstore` ~3x (unchanged), the tree
1.7x to 2.0x (was 1.4x; the tree writes reference fields in every branch, so nothing can borrow there) and `hub` 4.6x to 5.9x (was 4.9x).

### Compact header and aligned pool

The idea was: the fields of an object in the same cache line as the hot parts of the header. A separate measurement showed that this by itself
gains nothing for the list benchmark: that is a stream over contiguous objects of 80 bytes, and every cache line is touched anyway. The gain
is in **smaller objects**. That is why the header went from 56 to 32 bytes: a type number instead of a pointer, parent entries of one
word instead of two, a 32-bit level, flags as bit fields, and the pointer to the hash table before the parent array instead of in the header.
After that the chunks of the pool were aligned on a page boundary per size class. Measured (alternately, 11 runs, median):

| program | vs. header of 56 bytes | vs. the original design |
|---|---|---|
| list with cursor | **-42%** | **-71%** |
| binary search tree | -9% | -12% |
| short-lived objects | -1% | -15% |
| field stores | -12% | -15% |
| hub | +5% | -12% |
| memory list | 93 -> 62 MB | 108 -> 62 MB (-43%) |
| memory tree | 47 -> 39 MB | 55 -> 39 MB (-29%) |

Computation stayed the same (Collatz 0%, `sieve` +3%; `fib` keeps the separate codegen gain). The alignment of the pool gave the tree
-8% and nothing elsewhere: an object of 64 bytes on a 16-byte boundary spans two cache lines in three of the four alignments, and with
random access (a tree) that costs a second cache miss per node. With the list (a sequential stream) that does not matter.

The fuzz test was checked again with mutations for the new packing (ignoring the field index, not updating or freeing the hash index, not freeing
the parent array, ...); all are caught. `tests/lang/testdata/errors.txt` also checks the limit of 255 reference fields.

### Cost of moving pointers: what the measurement showed

The suspicion was that `CGR_FSTORE` (the parent bookkeeping at every field store) slows down the tree and the field stores. A measurement showed
something else. With the tree there are only 500 000 real `pbind`/`punbind` calls (one per insert; the rest is a skipped
no-op because the field gets the same value) and the flush costs 58 of the 682 ms. The ablation (parts switched off one by one in
copies, only for the timing) pointed at the shadow stack:

| variant of the tree | time |
|---|---|
| current | 633 / 645 ms |
| `cgr_gc()` check removed | no effect |
| nil check (`cgr_nn`) removed | small, within the noise (the check no longer exists since Option/Result) |
| **push/pop of the shadow stack removed** | **416 / 403 ms (-36%)** |
| everything removed | 408 / 429 ms |
| Go | 305 / 340 ms |

That is why the pushes and pops themselves were tackled, in two steps that did gain something:

* **Result without a temporary** with `p.f = f(...)` and `return f(...)`: the return register holds the object until the store, after that
  the object itself becomes a candidate (exactly what cutting back a temporary did).
* **Purity analysis**: a function that never overwrites a reference field (and only calls pure functions) does not need to be given
  a field as a rooted temporary. In the tree `height` and `sum` therefore have no push at all anymore.

Measured (alternately, 11 runs): tree **-11%** (421 -> 371 ms), list, short-lived objects, field stores and hub unchanged (within the noise).
A third attempt, putting temporaries on the stack with their *value* instead of their address (so that the variable stays a register variable),
gave **no** gain (+2%, -1%, -2%, -4%, +3%) and was therefore reverted.

**What this said about the tests.** The mutation test for that third attempt showed that two of the three mutations were not caught: in the
fuzz test a temporary was always held by a slot *as well*, so it did not matter whether the temporary itself correctly counted as a
root or was released. There is now an operation for a discarded result (an object held *only* by its temporary,
with a flush in between), and all three mutations are caught. The safety limit of the purity analysis is in
`examples/fieldargs.cgr`: an impure function that overwrites the field it got as an argument must still be able to use the
object. Remove the rule, and that example gives a `heap-use-after-free` under `CGR_BATCH=0`.

Total compared with the original design (root lists per object), measured alternately: tree -21%, list -42% (very sensitive to noise),
short-lived objects -3%, field stores -17%, hub -11%; `fib` -73% (the separate codegen gain), `sieve` +8% and Collatz +4% (the variable to the
byte array is on the shadow stack; the difference with Collatz is code alignment: `-fno-strict-aliasing` turns out not to be the cause here).

Possible next steps: the tree is still 1.4x slower than Go; the remaining difference is in the one rooted temporary per recursion level
with impure functions (see the example above: that is a real safety requirement, not overhead that can simply be removed).

### Reading JSON: why it was slow

The first version of `json.parse` read 2 MB in 245 ms, six times slower than Go (40 ms). Measured with gprof, in four steps:

| step | what | objects | flushes | parse |
|---|---|---|---|---|
| | first version | 3.29 million | 3922 | 245 ms |
| 1 | a `json.Value` keeps its string, array and map in an `Option`, and the parser returns values instead of a `Result` per value | 1.23 million | 1528 | 114 ms |
| 2 | adoption in the runtime (see Memory model) | 1.23 million | 553 | 89 ms |
| 3 | `strings.substr` copies in one go (C) instead of character by character; `s[i]` inline for ASCII | | | 85 ms |

* **Default values.** Every variable and field has a value at once, also a `string`, an array and a map. A `json.Value` had all
  three, so every number and every `true` created an empty string, an empty array and a map (a map is five objects: the struct
  and four arrays): eight objects per value. With `Option<...>` an absent string or container is a null pointer and costs nothing.
  This holds for every program: a struct with fields that are usually empty is cheaper with `Option`.
* **A `Result` was an object**: `p.value(depth)?` created one for every value. The parser now keeps the first error in its state.
  (Since then a returned `Result` is a value and costs nothing; see the next section.)
* **Built from the top down**: a document is read from the outside in, so every new value hangs under an older array or object.
  Such a value could not get support and waited in the candidate buffer: 60% of the time went to flushes. Adoption fixes that for
  every program that builds structures this way; the A/B measurement of the benchmarks shows no measurable slowdown, and `linkstore`
  (-16%) and `bst` (-6%) got faster.
* What remains (2.1x Go): the flushes for arrays and objects themselves (about 40% of the time), the allocation of an object per
  value, and reading through the string cursor for text that is not pure ASCII.

### A returned `Result` as a value

Every function that returns a `Result` created an object for it, which the caller usually unpacked and threw away right away
(`x := f()?`). Since a `Result` cannot change and cannot be compared, the compiler may return it as a value instead (see
Memory model). Measured with 10 million calls (gcc -O2):

| | before | after |
|---|---|---|
| a loop with `s += half(i)?` (`Result<int, string>`) | 240 ms | 6 ms (a plain function: 3 ms) |
| `switch half(i) { ... }` | 277 ms | 32 ms |
| `make(i)?.x` with `Result<P, string>` (P a struct: still one object per call) | 487 ms | 285 ms |
| 1 million times `strings.atoi("12345")` | 55 ms | 33 ms |

Mutation tests: leaving out the step that hands the value over to the memory management when it is boxed, or the rooting by
the return register on a return, makes `TestResultValues` fail (objects that stay alive, or are freed too early).

## Project layout

```
selfhost/             the compiler cgrc, written in cgr (see selfhost/README.md): cgrc.cgr (the command), lexer, parser,
                      ast, types (per kind of type what copy, clone, workers, map keys, JSON, == and println allow),
                      load (modules), pkgs (cgr.mod, packages), check/ (name resolution and type checking), codegen/
                      (C generation, building in parts), cbuild (the C compiler and the build cache), lsp/ (cgrc -lsp),
                      format (cgrc fmt), doc, tools (fmt, doc, bindings), app (cgrc app); bootstrap.sh builds it from
                      the previous release
internal/codegen/     runtime.h, the runtime in C (embedded in cgrc)
internal/std/         the standard library: lib/*.cgr (modules), templates/ (map, set and sort in cgr), lang/*.txt (message tables)
internal/sqlite3/     SQLite (the amalgamation, compressed)
cmd/cgrc/apptemplate*  the templates of cgrc app new
bench/                benchmark templates (a, b, d, t), runner and ab.sh (alternating A/B comparison of two compiler versions)
bench/vsgo/           comparison with Go (the same algorithms in both languages)
tests/                lang, std (cgrc test), cgrc (the command and the runtime), sql; the fuzz test of the runtime (in C)
                      and the ThreadSanitizer program
editors/vscode/       the Visual Studio Code extension (grammar, snippets, client for cgrc -lsp; npm test, npm run package)
examples/             example programs, each with the expected output (.out); modules/ and i18n/ are projects with a directory of their own
designer/             cgr GUI Designer: a drag-and-drop GUI designer for cgr apps, itself a cgr app (see designer/README.md)
```

## Proposed next steps

1. `cgrc test -cover` and benchmarks,
   and faster rebuilds by caching the compiled runtime.
2. Methods with type parameters of their own (generic functions as values work where the function type is known).
3. `recover`-free supervision helpers on top of `done := worker f()` (restart policies, a pool of workers).
4. HTTP/2, and file watching with the system's own API (inotify, ReadDirectoryChangesW) next to polling.
5. Tools: a profiler; macOS.
