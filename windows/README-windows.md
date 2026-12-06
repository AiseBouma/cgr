# cgr on Windows

`cgrc.exe` is the cgr compiler for Windows (64-bit). It produces C, and a C compiler of MinGW-w64 turns that into a
normal `.exe` that runs without extra DLLs. This folder is also a test kit: `run-tests.cmd` checks that everything
works on your machine.

## 1. Install a C compiler (MinGW-w64)

The simplest way is MSYS2:

1. Download and install MSYS2 from https://www.msys2.org (the default location is `C:\msys64`).
2. Open **MSYS2 UCRT64** from the Start menu and run:

   ```sh
   pacman -S --needed mingw-w64-ucrt-x86_64-gcc mingw-w64-ucrt-x86_64-openssl mingw-w64-ucrt-x86_64-zlib
   ```

   gcc is required; OpenSSL is needed for programs that use TLS (`net.dialTLS`, https, so every program that imports
   `http`) and zlib for `gzip`.
3. Add `C:\msys64\ucrt64\bin` to your `PATH` (Settings, search for "environment variables", Path, New), or work from
   the MSYS2 UCRT64 window. Check in a new Command Prompt with `gcc --version`.

**The libraries belong to one gcc.** `pacman` installs OpenSSL and zlib into MSYS2's own folder
(`C:\msys64\ucrt64`), and only MSYS2's gcc of that environment looks there. With another gcc first in the `PATH` (a
stand-alone MinGW-w64 such as the builds of winlibs.com, or MSYS2's `mingw64` environment while the libraries are in
`ucrt64`), programs that use `http`, TLS, `gzip` or `zip` fail with `fatal error: zlib.h: No such file or directory`
(or `openssl/ssl.h`), however often the packages are installed. Do not point that other gcc at MSYS2's folders: the
UCRT64 libraries are built for another C runtime than, for example, an msvcrt build of gcc. Use the gcc that goes
with the libraries instead: put `C:\msys64\ucrt64\bin` first in the `PATH`, or set `CC=C:\msys64\ucrt64\bin\gcc.exe`.
`cgrc app doctor` checks this: it names the gcc it uses, and when a library is missing for that gcc but installed for
another one, it says which gcc to use. A failed build says the same.

Other MinGW-w64 builds work for programs that need neither library: `cgrc` uses the `gcc` in `PATH`, or the one
named with `-cc` or the environment variable `CC`. Microsoft's own compiler (MSVC) is not supported; clang of MSYS2
(`mingw-w64-ucrt-x86_64-clang`, `-cc clang`) should work.

## 2. Run the test kit

Double-click `run-tests.cmd` (or run it in a Command Prompt). It

* compiles every example in `examples` and compares its output with the `.out` file next to it (`programs.cgr` is
  skipped: it runs Linux commands such as `sh` and `tr`). `database.cgr` uses SQLite: the first time cgrc compiles
  SQLite with MinGW into its cache (`%LocalAppData%\cgr\sqlite`), which takes a minute or two;
* builds and runs `wintest.cgr`, which checks everything that works differently on Windows: files and directories with
  non-ASCII names, the working directory, the command line, environment variables, running programs (`cmd`, `sort`,
  quoting of arguments, input, exit codes), sleeping with a 1 ms resolution, 10000 coroutines, 8 workers, panics,
  300 TCP connections at once, UDP, name lookup, http, TLS and gzip, temporary folders (`os.tempDir`, `removeAll`),
  file watching, WebSockets and crypto (AES-GCM, Ed25519, scrypt with OpenSSL);
* opens a few windows for a moment (`examples/webview` and `webviewtest`): pages from a file and from a string,
  errors, a window of a worker, waiting for a window to close, calls between the page and cgr (`bind`, `eval`, `bindAll` with `bindings.js`), events,
  and `examples/notes`, an app with its frontend embedded in the executable (assets from `https://cgr.localhost/`).
  The file dialogs, message boxes, menu, shortcuts and file drop can only be tried by hand: run `examples\notes`,
  use the menu (and Ctrl+O, Ctrl+S, F11), drop a text file on the window, type something and close it (it asks).
  `examples/invoice` and `webviewtest/pdf` save a PDF without a dialog (`webview.savePdf`); printing with the dialog
  is tried by hand: `..\..\cgrc.exe -run main.cgr --window` in `examples\invoice`, then *Print…*.
  `webviewtest/features` checks screens, zoom, the console of the page, `once`, the asset handler and one instance.
  The tray, notifications, message boxes with their own buttons, context menus and Mica are tried by hand with
  `examples\desktop` (`..\..\cgrc.exe -run main.cgr`, or `-run main.cgr --mica` on Windows 11): right-click a task,
  press *Ask something* and *Notify me*, close the window and get it back from the tray icon (left click, or *Show*
  in its right-click menu), start it a second time (the first window comes back), switch Windows between light and
  dark mode. This needs the Microsoft Edge WebView2 Runtime, which Windows 10 and 11 already have;
* makes a new app with `cgrc app new`, checks the tools with `cgrc app doctor`, and builds it with `cgrc app build`
  (an `.exe` with icon, version information and manifest, without a console window); with Node.js and npm also an
  app with a Vite frontend (`cgrc app new -template vite`, built with `npm run build`). Try `cgrc app dev` in that
  directory by hand: Vite starts, the window shows the page, and a change in `frontend\src\style.css` shows at once;
  Ctrl+C stops both;
* with `CGR_TEST_POSTGRES` and/or `CGR_TEST_MARIADB` set to a database address (for example
  `set CGR_TEST_POSTGRES=postgres://user:password@localhost/test` before `run-tests.cmd`), builds `sqltest.cgr` and
  runs it against that server: the module `sql` makes the tables `cgr_book` and `cgr_loan` (dropped first), inserts,
  queries, scans, transactions, NULLs, bytes and times; its output must equal `sqltest.out`. Then it runs the
  extensive tests of `sqltests` (a copy of `tests/sql`, see its README; `CGR_TEST_POSTGRES_CA`, `CGR_TEST_MARIADB_CA`
  and `CGR_TEST_SQL_MORE` work there too). Without these variables this step is skipped;
* with `CGR_TEST_EXTENSIVE=1`, runs the extensive suites `tests/lang` (the language, compiler and runtime) and `tests/std`
  (the standard library against vectors from Go); a few of their tests need Linux and skip themselves;
* runs `cgrc test` on `testrunner` (tests with `t.panics`, which on Windows run without `fork`), and checks
  `cgrc fmt` and `cgrc doc`;
* runs the tests of `designer` (cgr GUI Designer: the code generator, projects, and a generated project that must
  compile), and with npm builds the designer with `cgrc app build`. Try it by hand: put the folder with `cgrc.exe` on
  the `PATH`, start `designer\build\cgr-gui-designer.exe`, make a project with **New**, place a few items, press
  **F5** (it runs `cgrc app dev` in the project: the window of your app opens) and **Shift+F5** (it stops the app and
  Vite), and double-click an event to open its handler in VS Code.

A program that cannot be built because the gcc lacks zlib or OpenSSL is skipped, not failed, with the advice of
`cgrc` (once per library); the summary lists what was skipped. At the end it says how many checks passed and failed; everything is also written to `results.txt`. With
`run-tests.cmd -Only dates` only the examples whose name contains `dates` are run. If something fails, please send
`results.txt`.

Compiling takes a few seconds per program (mostly gcc), so the whole kit takes a few minutes.

## 3. Using cgrc

Put `cgrc.exe` in a folder in your `PATH` and use it as on Linux:

```bat
cgrc -run hello.cgr          rem compile and run
cgrc hello.cgr               rem makes hello.c and hello.exe
cgrc -o tool.exe main.cgr
cgrc test .                  rem the tests in *_test.cgr
cgrc fmt -w .
cgrc doc strings
```

For Visual Studio Code: install the extension (`cgr-*.vsix`, Extensions, ..., Install from VSIX) and make sure
`cgrc.exe` is in `PATH` or set `cgr.compilerPath`. For debugging (F5) install gdb as well:
`pacman -S --needed mingw-w64-ucrt-x86_64-gdb` (it is then in the same `bin` folder as gcc; otherwise set
`cgr.gdbPath`). Please try it by hand: open `examples\basics.cgr` (or any example), click left of a line number to set
a breakpoint, press F5, and check that it stops there, that the variables show cgr values, and that F10/F11 step. The
output appears in the Debug Console. Run → Run Without Debugging (Ctrl+F5) builds `main.exe` next to `main.cgr` and runs
it in the terminal, without gdb. If a session does not work, `%TEMP%\cgr-debug.log` shows every step of the last one.

## What is different on Windows

* **Paths** are UTF-8 strings with `/` (Windows accepts `/` everywhere): `os.workingDir()` gives `C:/Users/you/work`,
  `path.isAbs("C:/x")` is true, and `os.glob("C:/data/*.csv")` works. A `\` is not a separator for the module `path`.
* **`os.shell`** uses `cmd /c` instead of `sh -c`; `os.platform()` says `"windows"`, so a program can choose:
  `if os.platform() == "windows" { ... }`.
* **Running programs**: arguments are quoted the way the C runtime of the other program splits them again, so
  `os.exec(name, args)` passes every argument unchanged. A program is looked up in `PATH` (`.exe` may be left out).
  Exit codes are the program's own (there are no signals).
* **Files** are always opened in binary mode: what you write is what is in the file (no `\n` to `\r\n`). `readLine`
  removes a `\r` before the `\n`, so files with Windows line endings read the same.
* **Output** is UTF-8; the program switches the console to UTF-8 while it runs.
* **A refused connection** (nothing listens on that port) takes about 2 seconds on Windows, also on 127.0.0.1:
  Windows tries twice more before it gives up. A firewall that drops connections makes `dial` wait until its time
  limit (`net.dialTimeout`).
* **`net.listenShared`** (several workers on one port) is not available: it gives an error.
* **`testing.catch`** (and so `t.panics`) runs the function in a coroutine of its own instead of in a copy of the
  process: a panic stops only that coroutine, but what the function changes stays changed.
* **TLS** uses the trusted certificates of Windows (the certificate store) for https.
* **webview** (windows with a web page) uses WebView2; its data (cache, cookies) is kept in
  `%LOCALAPPDATA%\cgr\webview\<program>`. A program does not need `WebView2Loader.dll`.
* Coroutines switch with a routine of their own for the Windows x64 calling convention; the stack of the main program
  is 8 MB, as on Linux. Windows on ARM can run the x64 programs (emulated).

The C file that cgrc generates is the same on every system (the runtime chooses with `#ifdef _WIN32`), so you can
also make a Windows program on Linux with a cross compiler: `cgrc -cc x86_64-w64-mingw32-gcc-posix -o app main.cgr`
gives `app.exe`.
