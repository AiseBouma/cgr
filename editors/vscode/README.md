# cgr for Visual Studio Code

Support for the cgr language:

* **Colours** for keywords, types, functions, strings (with `{name}` placeholders and fixed `` `...` `` text),
  numbers and constants (names in capitals, `MAX_SIZE`), and for translation tables (`translations/*.txt`).
* **Editor behaviour**: `//` comments (Ctrl+/), matching brackets and quotes, indenting after `{` and `case ...:`.
* **Snippets**: `main`, `func`, `meth`, `struct`, `iface`, `swo` (switch on an Option), `swr` (switch on a Result), `ifl`, `ifle`, `lete`, `forl` (the short forms for an Option or Result),
  `forr`, `fori`, `if`, `const`, `test`, `pf` (fmt.printf), `enum`, `swe` (switch on an enum).
* **Errors while you type**: the extension starts `cgrc -lsp` (the compiler as a language server). It checks the
  program a moment after every change, also with files that have not been saved yet, and shows up to 12 errors as
  red underlines and in the Problems panel (Ctrl+Shift+M).
  * A file with `func main` is checked as a program.
  * A module (a file without `main`) is checked as part of the program in the nearest directory upwards that has a
    `main.cgr`, so its errors also show when you use it wrongly; a module that no program imports yet is checked on
    its own.
* **Hover**: the type of a variable, the signature of a function, the fields of a struct, the value of a constant,
  with the comment above its declaration (also for the standard library).
* **Go to definition** (F12): also into a module or the standard library (shown read-only).
* **Find all references** (Shift+F12), and the other places of the name under the cursor are highlighted.
* **Rename** (F2): a variable, function, method, field, type or constant, in every file of the project.
* **Completion**: after a `.` the fields and methods (or what a module offers); otherwise the names that can be used
  there, and the keywords.
* **Parameters** (signature help): while you type the arguments of a call, the signature of the function with the
  parameter you are at (Ctrl+Shift+Space shows it again).
* **Outline**: constants, types with their fields, functions and methods (also for *Go to Symbol*, Ctrl+Shift+O).
* **Formatting** (Format Document, Shift+Alt+F, and on save): the same as `cgrc fmt`. A file with syntax errors is
  left as it is. Formatting on save is done by the extension itself (setting `cgr.formatOnSave`, on by default), so
  it works whatever `editor.formatOnSave`, `editor.formatOnSaveMode` or another formatter say; only auto save after a
  delay does not format. To turn it off: `"cgr.formatOnSave": false`.
* **Tests**: in a `_test.cgr` file a *▶ run test* lens above every test and *▶ run all tests* above the first; they
  run `cgrc test -v` in the terminal. The ▷ button of a test file runs its tests.
* **Debugging** (F5): breakpoints in `.cgr` files, stepping, the call stack, and variables shown as cgr values
  (`Point{x: 3, name: "ann"}`, `Some(5)`, `Err("bad")`, maps and enums), with gdb; see [Debugging](#debugging).
* **Commands**: *cgr: Run this program* (also the ▷ button at the top right of the editor), *cgr: Debug this
  program* (also under the ▷ button), *cgr: Build this program*, *cgr: Write bindings.js for this program*, *cgr: Run the app in development mode*, *cgr: Build the app for release*, *cgr: Run the tests in this file*, *cgr: Run the tests in this folder*, and *cgr: Restart the language
  server*.

## Installing

1. Get the compiler from a release (or build it from a checkout with `cgrc/bootstrap.sh bin/cgrc`) and put it in
   your `PATH` (or remember where it is).

2. Install the extension: in VS Code *Extensions* → `...` → *Install from VSIX...* and choose `cgr-0.9.10.vsix`, or
   on the command line `code --install-extension cgr-0.9.10.vsix`.
3. If `cgrc` is not in your `PATH`: set **cgr.compilerPath** (Settings → search for "cgr") to the full path of
   `cgrc`. The language server restarts by itself.

On Windows the compiler is `cgrc.exe` and needs MinGW-w64's `gcc`
in the `PATH` to build programs (see `windows/README-windows.md`); everything in the editor works the same. The
commands that run in the terminal (run, tests) work in PowerShell, the default terminal there.

## Debugging

Open the `.cgr` file with `main` and press **F5** (or *cgr: Debug this program*). The extension builds the program
with `cgrc -g` and runs it under **gdb**, which must be installed: on Linux the package `gdb`, on Windows MSYS2's
`pacman -S mingw-w64-ucrt-x86_64-gdb` (set **cgr.gdbPath** if it is not in your `PATH`). macOS (lldb) is not
supported.

* **Breakpoints**: click in the margin of a `.cgr` file. A condition is written in cgr (`i == 3 && p.x > 0`, with
  numbers, bools and fields), a hit count stops at the n-th time. **Panics** stop the program where they happen, with
  the message (*Panics* under Breakpoints; untick it to let the program end with the message as usual).
* **Stepping**: over (F10), into (F11; into the standard library too, shown read-only) and out (Shift+F11). The runtime
  (memory management, coroutine switches) is skipped.
* **Call stack**: cgr names (`main`, `Point.scale`, `strings.repeat`, `func literal`) without the frames of the
  runtime; every worker is a thread.
* **Variables**: by their cgr names, in the order of the source, only those already declared, with cgr values:
  `"text"`, `'x'`, `Some(5)`, `None`, `Ok(1)`/`Err("bad")`, `Point{x: 3, name: "ann"}`, `["a", "b"]`, `{"one": 1}`,
  `Rect(1, 2.5)`. Structs, arrays, maps, enums and results can be opened. A variable captured by a function literal
  shows its current value.
* **Hover and Watch**: a variable, a field or an element: `p`, `p.tags[1]`, `m["key"]`. In the Debug Console the same,
  and `-gdb <command>` for gdb itself (`-gdb info threads`).
* **Input and output**: the program runs in the integrated terminal, so it can also read input. With
  `"console": "internalConsole"` the output goes to the Debug Console (and input is empty). On Windows a debugged
  program's output goes to the Debug Console; `"console": "externalTerminal"` gives it a console window of its own
  instead, for input (it closes when the program ends). Run Without Debugging uses the terminal everywhere.

**Run Without Debugging** (Ctrl+F5, or *Run → Run Without Debugging*) does not use gdb: it builds the program as
*cgr: Run this program* does (in parts with `-O2`: after a change only the modules that changed are compiled again), next to its source (`main.cgr` gives `main.exe`), and runs it in the integrated terminal
(with `"console": "internalConsole"` its output goes to the Debug Console). When a session does not do what you
expect, `cgr-debug.log` in the temporary folder (`%TEMP%` on Windows, `/tmp` on Linux) shows every step of the last
one: the requests from VS Code, the build, and what gdb answered.

Without a `launch.json`, F5 debugs the open file. To keep settings (arguments, environment, the program to start when
another file is open), *Run → Add Configuration... → cgr: Debug a program*:

```json
{
  "type": "cgr",
  "request": "launch",
  "name": "Debug the server",
  "program": "${workspaceFolder}/main.cgr",
  "args": ["-port", "9000"],
  "env": { "CGR_LOG": "debug" },
  "stopOnEntry": false
}
```

**How it works.** `src/debugAdapter.js` is a debug adapter (VS Code's Debug Adapter Protocol) that drives gdb through
its machine interface. `cgrc -g` writes C with `#line` directives, so gdb knows the `.cgr` lines; the C names keep the
cgr names (`v_total_12` is `total`, `f_name` the field `name`, `cgr_fn_main` the function `main`), and
`debug/cgr_gdb.py`, loaded into gdb, reads objects by their type numbers and shows them as cgr values. Not shown: the
values of constants, and coroutines that are not running at the moment (a stack is only seen while its coroutine
runs). A desktop app (`cgrc app`) can be debugged as a program when it does not need `cgrc app dev`.

## Building the extension

```sh
cd editors/vscode
npm install
npm test          # the grammar against examples of every kind of token and all examples/*.cgr; the debug
                  # adapter against gdb (test/debug.test.js, with cgrc in the PATH or as its argument)
npm run package   # makes cgr-0.9.10.vsix
```

`src/extension.js` is bundled with esbuild into `dist/extension.js`. The extension contains no knowledge of the
language beyond the colours: everything else comes from the language server in the compiler (`cgrc/lsp`), so
features such as hover, go to definition and completion only need to be added there.
