# Installing and running {#install}

## The release bundles

The releases of cgr (on GitHub) have a ready bundle for Linux on x86-64 (`cgr-0.9.11-linux-x86_64.tar.gz`) and one for
Windows (`cgr-0.9.11-windows-x86_64.zip`): `cgrc`, the cgr GUI Designer, the VS Code extension, this manual, the Designer
manual and *cgr Getting Started*, which explains step by step how to install them with a C compiler (on Windows with
MSYS2). The rest of this section is about building the compiler yourself.

## Building the compiler

cgr's compiler is written in cgr, so it is built with the compiler of the previous release, as Go and Rust build
themselves. You need a C11 compiler (gcc or clang) with POSIX threads, OpenSSL and zlib, for the compiler and for the
programs it generates. In the directory of the project:

```sh
cgrc/bootstrap.sh bin/cgrc
```

It downloads the `cgrc` of the previous release once (and checks its checksum), builds the compiler with it, and then
builds the compiler again with that one: the result has the standard library of your checkout built in. `CGRC0=<path
of a cgrc>` uses that compiler instead of the download.

Put `cgrc` somewhere in your `PATH`. The standard library is built into the compiler (SQLite too), so `cgrc` is all
you need; packages of other projects (`cgrc get`) are fetched with git.
Linux on x86-64 and aarch64 and Windows on x86-64 (see [Windows](#windows)) are supported and tested; other POSIX
systems should work with small adaptations.

## Compiling a program

```sh
cgrc hello.cgr               # makes hello.c and the executable ./hello
cgrc -run hello.cgr          # compiles and runs right away
cgrc -run hello.cgr a b      # ... with the arguments a and b for the program
cgrc -o app main.cgr         # the executable is called app
cgrc -S main.cgr             # only generates the C file (main.c)
cgrc -check main.cgr         # only checks the program and reports the errors
```

The generated C file is self-contained: the runtime is included. `cgrc` compiles it with `-O2 -pthread
-fno-strict-aliasing` and links `-lm`. To compile it yourself:

```sh
cc -O2 -pthread -fno-strict-aliasing main.c -lm -o main
```

The environment variable `CC` (or the option `-cc`) chooses another C compiler. All options of `cgrc` are listed in
[The compiler](#cgrc).

## Windows {#windows}

cgr runs on 64-bit Windows with the C compiler of MinGW-w64. The easiest way to get it is MSYS2
(<https://www.msys2.org>); in its UCRT64 shell:

```sh
pacman -S --needed mingw-w64-ucrt-x86_64-gcc mingw-w64-ucrt-x86_64-openssl mingw-w64-ucrt-x86_64-zlib
```

Add `C:\msys64\ucrt64\bin` to the `PATH`, and use the `cgrc.exe` of a release (or build it in the UCRT64 shell
with `cgrc/bootstrap.sh bin/cgrc.exe`). Then everything works as on Linux: `cgrc -run hello.cgr` makes `hello.exe` and runs it,
`cgrc test`, `cgrc fmt` and `cgrc doc` work the same, and the VS Code extension finds `cgrc.exe` in the `PATH`. The
programs are linked statically, so they run on other Windows machines without MinGW's DLLs. OpenSSL is needed for
programs that use TLS (every program that imports `http`), zlib for `gzip` and `zip`.

These libraries belong to MSYS2's gcc of the same environment: `pacman` puts them in `C:\msys64\ucrt64`, and another
gcc that comes first in the `PATH` (a stand-alone MinGW-w64, for example) does not find them, so programs that use
them fail with `zlib.h: No such file or directory`. Put `C:\msys64\ucrt64\bin` first in the `PATH` (or set
`CC=C:\msys64\ucrt64\bin\gcc.exe`). `cgrc app doctor` shows which gcc is used and whether it has the libraries, and
names the gcc that has them; a build that fails for a missing library says so too.

The generated C file is the same on every system: the runtime chooses with `#ifdef _WIN32`. A C compiler with `mingw`
in its name builds for Windows, so on Linux

```sh
cgrc -cc x86_64-w64-mingw32-gcc-posix -o app main.cgr     # makes app.exe
```

What is different on Windows: paths are written with `/` and may start with a drive (`C:/Users/ann`), `os.shell` uses
`cmd /c`, `os.platform()` says `"windows"`, `net.listenShared` is not available, and `testing.catch` runs the function
in a coroutine instead of a forked process. Coroutines, workers, the network (Winsock), running programs, TLS (with the
certificates of the Windows certificate store) and everything else behave the same. The directory `windows` of the
project is a test kit: `run-tests.cmd` compiles and checks every example and runs a test of everything that works
differently on Windows.

## A program with several files

A program can consist of a main file and modules. Imports are paths from the directory of the main file, without
`.cgr`:

```text
shop/
  main.cgr                  import "lib/prices"
  lib/prices.cgr            func total(...) ...
  translations/nl.txt       (optional: translations of the program's text)
```

```sh
cgrc -run shop/main.cgr
```

Everything ends up in one C file, and only the functions that can be reached from `main` are included.

## Error messages

The compiler reports errors as `file:line:column: message`, and goes on after an error to report up to 12 at once:

```text
shop.cgr:6:9: + on a string works with a string or char, not with int and string
shop.cgr:14:3: P has no field 'y'
shop.cgr:29:3: f expects 1 argument(s), got 2
```

After the 12th error it stops with `too many errors (stopped after 12)`. A failed declaration does not cause a flood
of follow-up errors: when `x := missing(1)` fails, the later uses of `x` are not reported. Errors in a module name
its file; errors in an instance of a generic function also say which instance and where it is used.

At run time, an error such as an index out of range stops the program with a panic, the line and exit code 2:

```text
panic: index out of range (line 12)
panic: division by zero (lib/calc.cgr line 2)
```

## Editor support

The directory `editors/vscode` contains an extension for Visual Studio Code with syntax highlighting, snippets and
the language server (errors while you type, hover, go to definition, references, rename, completion). See
[Editor support](#editor).
