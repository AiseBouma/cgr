# Part IV · Tools {#tools .part}

# The compiler `cgrc` {#cgrc}

```text
source.cgr → lexer → parser → checker → codegen → source.c → cc → executable
```

`cgrc` takes exactly one file: the main file of the program. Modules are found from its directory.

| Option | Meaning |
|--------|---------|
| *(none)* | compile `x.cgr` into `x.c` and the executable `x` next to it |
| `-o name` | name of the executable (with `-S`: of the C file) |
| `-S` | only generate the C code, do not compile it |
| `-run` | run the program right after compiling it (built in parts with `-O2`, see [Building faster](#build-cache)); what follows the file goes to the program: `cgrc -run main.cgr --window` |
| `-check` | only check the program and report the errors; nothing is written |
| `-g` | build for a debugger: `-g -O0` instead of `-O2` (in parts) |
| `-parts` | build in parts, as `cgrc app dev` does: `-g -O0`, and only what changed is compiled again (see [Building faster](#build-cache)) |
| `-incremental` | build in parts with `-O2`, as `-run` does: after a change only the modules that changed are compiled again (VS Code's Run Without Debugging uses it) |
| `-asan` | build with AddressSanitizer and UndefinedBehaviorSanitizer (`-O0 -g`, in one piece), as `cgrc test -asan` does: errors in the use of memory are reported where they happen |
| `-cflags "..."` | more options for the C compiler, separated by spaces (in one piece), such as `-DCGR_NO_FORK` |
| `-ldflags "..."` | more options for linking the program, separated by spaces, after its own object files; also when it is built in parts. For example an object file with resources: `windres -O coff -i app.rc -o app_res.o` and `-ldflags app_res.o` give a Windows program its icon (`cgrc app build` does this for an app) |
| `-cc compiler` | the C compiler to use (default: the environment variable `CC`, otherwise `cc`; `gcc` on Windows). A compiler with `mingw` in its name makes a Windows program |
| `-translations` | warn about strings without a translation and about translations of strings the program no longer has |
| `-strings lang` | print the translation table for `lang` with every translatable string, do not compile |
| `-lsp` | run as a language server on stdin/stdout (see [Editor support](#editor)) |
| `cgrc get ...` | add, update or fetch packages (see [Packages](#packages)) |
| `cgrc test ...` | run tests (see [Tests](#tests)) |
| `cgrc fmt ...` | format source code (see [Formatting](#fmt)) |
| `cgrc doc ...` | show documentation (see [Documentation](#doc)) |
| `cgrc app new/dev/build/doctor` | desktop apps with the module webview (see [webview](#mod-webview)) |
| `cgrc bindings main.cgr` | write `bindings.js` for the structs bound with `w.bindAll` (see [webview](#mod-webview)) |
| `cgrc gdb-script [-o file]` | write the gdb script that shows cgr values (see [Debugging](#debugging)) |

The C compiler is called with `-O2 -pthread -fno-strict-aliasing` and `-lm`. The C file is self-contained, so it can
also be built elsewhere with any C11 compiler that has POSIX threads.

**Errors** are reported as `file:line:column: message`, up to 12 at once; then the compiler stops with `too many errors
(stopped after 12)`. After a syntax error the parser skips to the end of the statement (at the top level: to the next
`func`, `type` or `const` at the start of a line) and reads on. Types are checked only when the syntax of all files is
right. A variable whose declaration had an error still exists, so its uses do not give follow-up errors. An error in
the declarations (types, fields, signatures, imports) stops checking after that round of declarations.

The exit status of `cgrc` is 0 on success, 1 on an error in the program and 2 on wrong usage; with `-run` it is the exit status of the program.

**Debugging.** The generated C contains `#line` directives, so gdb, lldb, AddressSanitizer and the C compiler refer
to the `.cgr` source. All C lines of a statement get the line of that statement; after each function the numbering
goes back to the C file, so the runtime points at the C code. With `cgrc -g` the program is built for a debugger:

```text
$ cgrc -g crash.cgr && gdb -batch -ex "break cgr_panic" -ex run -ex bt ./crash
#2  cgr_fn_boom (v_a=..., v_i=7) at crash.cgr:2
#3  cgr_fn_main () at crash.cgr:9
```

A cgr function `f` is the C function `cgr_fn_f` (in a module the module comes first: `cgr_fn_s_strings__upper` for
`strings.upper`, `cgr_fn_u_lib_calc__div` for `div` in `lib/calc.cgr`); set a breakpoint on a line with `break crash.cgr:2`, and on a
panic with `break cgr_panic`. In Visual Studio Code all of this is done for you, with cgr names and values: see
[Debugging in VS Code](#debugging).

To see cgr values in gdb itself, load the script that the VS Code extension uses; `cgrc gdb-script` writes the one
that fits the compiler, which knows its C names (to standard output, or with `-o` to a file):

```text
$ cgrc gdb-script -o cgr_gdb.py
$ gdb -ex "source cgr_gdb.py" -ex "break crash.cgr:2" -ex run -ex cgr-locals ./crash
```

It adds the commands `cgr-locals` (the variables of the selected frame), `cgr-children EXPR` (the parts of a value),
`cgr-eval TEXT` (a name such as `p.name` or `a[2]`), `cgr-panic` (the message of a panic, at `cgr_panic`) and
`cgr-set {"name": TEXT, "value": V}`, which gives a variable, field or element a new value written as in cgr (`42`,
`2.5`, `true`, `'x'`, `"text"`); each prints one line of JSON, for debugger front ends. `cgr-set` changes numbers,
bools, chars and strings, but not a part of a constant; a new string is stored the way the program itself stores
one, with functions that the runtime has in builds without optimisation (`cgrc -g`).

## Building faster {#build-cache}

Most of the time of a build goes to the C compiler. `cgrc` keeps the last 12 programs it built in a build cache
(`builds` in `CGR_CACHE`, or `cgr/builds` in the cache directory of the system): when the C code, the compiler and the options are the same as for one of them, the program is copied from there
instead of compiled. That makes `cgrc -run` and `cgrc app dev` start at once after a change that does not reach the
program (a comment, a function nobody calls, the frontend). The environment variable `CGR_NOCACHE=1` turns the cache
off. With `CGR_TIME=1` cgrc reports how long each step of a build takes (loading, checking, generating C, each part
that is compiled, linking), and the program how long it takes to start up (with a window: the window, WebView2 and
the first page).

**In parts.** `cgrc app dev` (and `cgrc -parts`) compiles a program in parts: the runtime, every module of the
standard library that the program uses, every module of your own, the generic instances, and the main program, each
into an object file that is kept (the last 400, under `objs` in the same cache), at the same time on all cores, with
`-O0`. The C code of a module is the same in every program and after every change elsewhere, so after an edit only
the module you changed (and sometimes the generic instances) is compiled again: for the Designer's login example a
change in its GUI code builds in about 1.5 s instead of 5 s, a change in `main.cgr` in under a second. The release
build (`cgrc app build`, plain `cgrc`) stays one C file with `-O2`.

`cgrc -run`, `cgrc -incremental` and `cgrc -g` (and so the Run and Debug buttons of VS Code) build in parts too: `-run`
and `-incremental` with `-O2`, as before, `-g` with `-O0 -g`. A puzzle program that is run again after a small change is compiled in a fraction of a
second; the program runs as fast as one built from one C file (the compiler only cannot inline across parts).
`CGR_PARTS=0` builds one C file again, for all three.

# Tests {#tests}

As with `go test`: tests are functions in files whose name ends in `_test.cgr`, next to the module they test.
A test is called `test` followed by a capital letter and takes one parameter of type `testing.T`:

```cgr
// shapes_test.cgr, next to shapes.cgr
func testArea(t testing.T) {
	if got := area(2, 3); got != 6 {
		t.errorf("area(2, 3) = %d, want 6", got)
	}
}

func testScale(t testing.T) {
	s := scaled(-1) else {
		t.fatal("scaled(-1) gave nothing")
		return                        // the compiler wants the else block to leave
	}
	t.logf("scaled: %v", s)
}
```

```sh
cgrc test                        # the tests in this directory
cgrc test ./...                  # and in all directories below it
cgrc test -v -run Area lib/shapes_test.cgr
```

```text
--- FAIL: testArea (0.00s)
    shapes_test.cgr:4: area(2, 3) = 5, want 6
FAIL
FAIL	lib/shapes	0.412s
ok  	main	0.398s
```

* **A test file is part of the module it tests**: `shapes_test.cgr` belongs to `shapes.cgr`, `main_test.cgr` to the
  main program (whose `main` is replaced by the test runner). Tests can therefore use private functions and types. A
  test file without a module next to it is a program of its own.
* **Every test runs in a process of its own.** A panic fails only that test; `-timeout` (default 10 minutes) stops a
  test that hangs. The program is built once per test file.
* Messages get the place of the call (`file:line`). `t.errorf`, `t.fatalf`, `t.logf` and `t.skipf` take a format,
  checked by the compiler as with `fmt.sprintf`.

| Method | Meaning |
|--------|---------|
| `t.error(msg)`, `t.errorf(format, ...)` | report a failure and go on |
| `t.fatal(msg)`, `t.fatalf(format, ...)` | report a failure and stop the test |
| `t.skip(msg)`, `t.skipf(format, ...)` | stop the test and mark it as skipped |
| `t.log(msg)`, `t.logf(format, ...)` | a line that is shown with `-v` or when the test fails |
| `t.tempDir()` | a new empty folder for this test; `cgrc test` removes it afterwards |
| `t.panics(f)`, `t.panicsWith(f, text)` | fail unless `f` panics (with a message that contains `text`) |
| `t.fail()`, `t.failed()`, `t.name()` | fail without a message, has it failed, the name of the test |

**Checking for a panic.** A test can check that a function panics, for example on bad input; the call goes in a
function literal (or a named function):

```cgr
func testDivide(t testing.T) {
	t.panicsWith(func() { println(divide(1, 0)) }, "division by zero")
	if msg := testing.catch(func() { println(divide(1, 0)) }) {
		t.logf("the message: %s", msg)        // division by zero (line 2)
	}
}
```

`testing.catch(f)` runs `f` in a copy of the process (with `fork`) and gives the message of its panic, or `None`
when `f` returns normally; `t.panics` and `t.panicsWith` are built on it. Because `f` runs in a copy, what it prints
is shown but what it changes is gone afterwards, and it should not start workers. It also works with `-asan`. On
Windows, which has no `fork`, `f` runs in a coroutine of its own instead: its panic stops only that coroutine and is
caught, and what `f` changes stays changed. A deadlock in `f` (it waits on a channel that nothing will fill) is
caught there too, as its panic `all coroutines are waiting: deadlock`.

| Flag | Meaning |
|------|---------|
| `-v` | show every test (`=== RUN`, `--- PASS`) and its output |
| `-run regexp` | only the tests whose name matches |
| `-timeout d` | the time limit per test (`30s`, `2m`; default `10m`) |
| `-asan` | build with AddressSanitizer: also checks the memory use of the program and the runtime |
| `-cc compiler` | the C compiler |

The exit code is 1 when a test failed or a test file did not compile.

{{api:testing}}

# Documentation: cgrc doc {#doc}

`cgrc doc` shows documentation as `go doc` does: the comment at the top of a module, and the comment right above every
declaration. It works for the standard library (which is built into the compiler) and for your own modules.

```sh
cgrc doc                        # the modules of the standard library, each with one line
cgrc doc strings                # a module: its comment and its declarations
cgrc doc strings.split          # one declaration with its comment (also: cgrc doc strings split)
cgrc doc net.Conn               # a type with its methods
cgrc doc net.Conn.readLine      # one method
cgrc doc readLine               # look a name up in every module
cgrc doc geometry/shape         # a module of your own (geometry/shape.cgr, from the current directory)
cgrc doc main.cgr area          # a declaration in a file
cgrc doc builtin                # the built-in functions, types and methods
```

For example:

```
$ cgrc doc net.Conn.readLine
module net

func (c Conn) readLine() Option<string>
    readLine reads the next line, without "\n" or "\r\n". None at the end of the connection, or on an error: then
    c.error() says what went wrong. With this method a Conn is an os.Reader.
```

| Flag | Meaning |
|------|---------|
| `-all` | every declaration of the module with its comment |
| `-src` | the source of the declaration (or of the whole module) |
| `-u` | also private declarations |
| `-json` | the documentation as JSON (without arguments: the whole standard library) |

Case is ignored when nothing matches exactly, and a name that does not exist gets a suggestion (`did you mean
split?`). The functions that the compiler writes itself, such as `fmt.printf` and `json.decode`, are included.

**Writing documentation.** As in Go: put a comment right above a declaration, without an empty line in between, and
start it with the name of what it documents. A comment at the very top of a file, followed by an empty line,
documents the module; its first sentence is the summary that `cgrc doc` shows in the list of modules.

```cgr
// shape: shapes and their areas.

// Circle is a circle around the origin.
type Circle struct {
	r float
}

// area returns the area of the circle.
func (c Circle) area() float {
	return math.PI * c.r * c.r
}
```

The language server shows the same comments when you hover over a name in the editor. The reference sections of this
manual are made with `cgrc doc -json`.

# Formatting {#fmt}

`cgrc fmt` formats source code in one fixed style, as `gofmt` does for Go, so that all cgr code looks the same and
nobody has to think about layout.

```sh
cgrc fmt main.cgr         # the formatted file on stdout
cgrc fmt -w .             # format every .cgr file in this directory and below it, in place
cgrc fmt -l .             # only list the files that are not formatted
cgrc fmt -d main.cgr      # show the changes as a diff
```

Without a file, `cgrc fmt` formats stdin to stdout. The rules:

* **Indentation** with tabs: one level per block or bracket that stays open at the end of a line; `case` and
  `default` at the level of their `switch`; one extra level for a line that continues an expression.
* **Spaces** around binary operators, `=` and `:=`, after commas and keywords; none inside brackets, around `.` and
  `..`, between a function and `(`, or around the `< >` of a generic type: `map<string, []int>{"a": []int{1, 2}}`.
* **Alignment** with spaces: the types of struct fields, the `=` of constants in a `const ( ... )` block, the values
  of a literal over several lines, the bodies of consecutive one-line functions, and comments at the end of
  consecutive lines.
* **Empty lines**: at most one in a row, none at the start or end of a block or the file. A `;` at the end of a line
  goes.
* Line breaks and comments stay where they were written. A file with a syntax error is not formatted (the error is
  reported). The formatter checks that the result has exactly the same tokens as the source.

```cgr
type Server struct {
	host    string // the name or address
	port    int
	backups []Server
}

func area(w, h int) int  { return w * h }
func double(x int) int   { return x * 2 }
```

# Editor support {#editor}

The extension for Visual Studio Code (`editors/vscode`) adds colours, editor behaviour and snippets, and starts the
compiler as a language server (`cgrc -lsp`). Everything the compiler knows is available while you type:

| Feature | How |
|---------|-----|
| Errors while you type | red underlines and the Problems panel (Ctrl+Shift+M), also for unsaved files |
| Hover | type of a variable, signature of a function, fields of a struct, value of a constant, with its comment |
| Go to definition | F12, also into a module or the standard library (opened read-only) |
| Find all references | Shift+F12; other uses of the name under the cursor are highlighted |
| Rename | F2, for variables, functions, methods, fields, types and constants, in every file of the project |
| Completion | after `.` the fields and methods (or a module's contents), otherwise every name that fits, and keywords |
| Parameters | while you type the arguments of a call, the signature of the function with the parameter you are at, and its comment |
| Outline | constants, types with fields, functions and methods (Ctrl+Shift+O) |
| Formatting | Format Document (Shift+Alt+F) and on save (setting **cgr.formatOnSave**): the same as `cgrc fmt` |
| Tests | *▶ run test* above every test in a `_test.cgr` file, *▶ run all tests* above the first |
| Snippets | `main`, `func`, `meth`, `struct`, `iface`, `swo`, `swr`, `ifl`, `ifle`, `lete`, `forl`, `forr`, `fori`, `if`, `const`, `test`, `pf`, `enum`, `swe` |
| Debugging | F5: breakpoints, stepping, the call stack and variables in cgr terms, with gdb (see below) |
| Commands | *cgr: Run this program* (▷ button; in a test file it runs the tests), *cgr: Debug this program*, *cgr: Build this program*, *cgr: Run the tests in this file*, *cgr: Run the tests in this folder*, *cgr: Restart the language server* |

A file with `func main` is checked as a program. A module is checked as part of the program in the nearest directory
upwards that has a `main.cgr`, so wrong uses of the module also show; a module that this program does not import is
checked on its own (a file of a folder module with the other files of its folder). A test file is checked as `cgrc
test` builds it, with the module or program it tests. References and rename also look in the test files of the
project.

**Installing.**

1. Build `cgrc` and put it in your `PATH`.
2. `code --install-extension cgr-0.9.11.vsix`, or in VS Code *Extensions* → `...` → *Install from VSIX...*.
3. If `cgrc` is not in your `PATH`, set **cgr.compilerPath** to its full path. The server restarts by itself.

## Debugging in VS Code {#debugging}

Open the `.cgr` file with `main` and press **F5**. The extension builds the program with `cgrc -g`, runs it under
**gdb** and shows it in cgr terms. gdb must be installed: on Linux the package `gdb`, on Windows the MSYS2 package
`mingw-w64-ucrt-x86_64-gdb` (the setting **cgr.gdbPath** names another one).

```cgr
func (p Point) scale(f int) int {
	y := p.x * f            // ● a breakpoint here: p = Point{x: 3, name: "ann"}, f = 2
	return y
}
```

* **Breakpoints** in the margin of a `.cgr` file, with a condition in cgr if you like (`i == 3 && p.x > 0`: numbers,
  bools and fields) or a hit count. **Panics** stop the program where they happen, with the message (the *Panics*
  checkbox under Breakpoints).
* **Stepping** over (F10), into (F11) and out (Shift+F11). The runtime is skipped; stepping into the standard library
  shows its source read-only.
* **The call stack** has cgr names (`main`, `Point.scale`, `strings.repeat`, `func literal`), without the frames of
  the runtime. Every worker is a thread.
* **Variables** appear by their cgr names, in the order of the source, once they are declared, with cgr values:
  `"text"`, `'x'`, `Some(5)`, `None`, `Err("bad")`, `Point{x: 3, name: "ann"}`, `["a", "b"]`, `{"one": 1}`,
  `Rect(1, 2.5)`. Structs, arrays, maps and enums open like folders. A variable that a function literal has captured
  shows its current value.
* **Hover**, **Watch** and the **Debug Console** show a variable, a field or an element: `p.tags[1]`, `m["key"]`. In
  the Debug Console `-gdb <command>` talks to gdb itself.
* The program runs in the **integrated terminal**, so it can read input; `"console": "internalConsole"` sends its
  output to the Debug Console instead. On Windows a debugged program writes to the Debug Console, or with
  `"console": "externalTerminal"` to a console window of its own (for input); Run Without Debugging uses the terminal.

**Run Without Debugging** (Ctrl+F5) needs no gdb: it builds the program next to its source, as *cgr: Run this
program* does, and runs it in the integrated terminal. If a session does not work, `cgr-debug.log` in the temporary
folder (`%TEMP%` on Windows) records every step of the last one.

Without a `launch.json`, F5 debugs the open file. *Run → Add Configuration... → cgr: Debug a program* makes one, for
arguments, environment variables or a fixed program:

```json
{ "type": "cgr", "request": "launch", "name": "Debug the server",
  "program": "${workspaceFolder}/main.cgr", "args": ["-port", "9000"], "env": { "CGR_LOG": "debug" } }
```

The extension contains a debug adapter that drives gdb; a script loaded into gdb reads the objects of the program by
their type numbers and shows them as cgr values. It takes the script from `cgrc gdb-script`, so it fits the compiler
that built the program (with a `cgrc` older than 0.9.6, the copy in the extension). Not shown are constants, and coroutines that are not running at the
moment of the stop (a coroutine's stack is only visible while it runs). macOS (lldb) is not supported.

**Other editors.** Neovim, Helix, Emacs, Sublime Text and every other editor that speaks the Language Server Protocol
can use the same server: configure `cgrc -lsp` as the command for files ending in `.cgr`. For Neovim:

```text
vim.lsp.start({ name = "cgr", cmd = { "cgrc", "-lsp" }, root_dir = vim.fs.dirname(vim.fs.find({ "main.cgr" }, { upward = true })[1]) })
```
