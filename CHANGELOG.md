# Changelog

The version is that of the language (`cgrc version`; the line `cgr 0.9` in `cgr.mod`). Until 1.0 the language may
still change; every change that can break code is marked **Breaking** here. A module is compiled with the rules of the
version its `cgr.mod` asks for, so a breaking change of the language applies only to code that asks for its version
or later (see *Compatibility* in the manual). From 1.0 on, cgr promises compatibility as Go does with Go 1.

## Unreleased

* The language server on Windows: an error that the checker gives as text names its file with `\` (or with the drive
  letter in another case) where the list of files of the program has `/`; it was then not found in that file, but
  shown with the whole text at the start of the file that was checked. The file names are now compared as paths.

## 0.9.10

* The language server (`cgrc -lsp`) shows the parameters of a function while its arguments are typed
  (`textDocument/signatureHelp`): the signature of the function or method of the call the cursor is in, the parameter
  the cursor is at, and the comment of the function; also while the call has no `)` yet. The checker now records the
  method of a call before it checks the arguments, so that hover and go to definition also work on a method call with
  an argument missing.

## 0.9.9

* The gdb script (`cgrc gdb-script`) has the command `cgr-set`, which gives a variable, a field or an element of a
  stopped program a new value written as in cgr: numbers, bools, chars and strings (also in a field or an element of
  an array), but not a part of a constant. A string is an object, so storing a new one must register it as the
  generated code does; the runtime has functions for that (`cgr_debug_string`, `cgr_debug_store`), only in builds
  without optimisation. For the debugger of cgrstudio, which could only change numbers and bools.

## 0.9.8

* `os.Command.terminal` also works on Windows (10 1809 and newer), with a pseudo-console (ConPTY); `os.Process.resize`
  resizes it. The Windows test kit runs its test on every run.

## 0.9.7

* `os.Command.terminal` starts a program with a pseudo-terminal as its standard input, output and error (Linux for
  now), with `columns` and `rows` for its size and `os.Process.resize` to change it: the program sees a terminal, as
  in a terminal window, so a shell shows its prompt and edits the command line, Ctrl+C typed with `write` stops what
  runs in it, and full-screen programs work. It is for the terminal panel of cgrstudio, which needed it for programs
  that only work in a terminal.

## 0.9.6

* `cgrc gdb-script [-o file]` writes the gdb script that shows the values of a program built with `cgrc -g` as cgr
  values, with the commands `cgr-locals`, `cgr-children`, `cgr-eval` and `cgr-panic`. It came only with the VS Code
  extension, while it has to follow the C names that the compiler generates; now every debugger front end (and gdb
  on its own) can take the one that fits the compiler. The debug adapter of the extension uses it (found while
  writing the debugger of cgrstudio).

## 0.9.5

* The output of an `os.Process` was made into text a piece at a time, so a character that a program wrote in two
  pieces (more than 64 KB of output at once, or a write in the middle of a character) reached `read`, `readLine` and
  `errors` as U+FFFD characters. A character that has not come in completely is now kept until the rest comes, or the
  program ends (found while writing the language client of cgrstudio, whose message lengths count bytes).
* The language server (`cgrc -lsp`), found while writing cgrstudio:
  * A test file was checked as a module on its own, so every name of the module it tests was an error. It is now
    checked as `cgrc test` builds it, with that module (or the main program).
  * References and rename left out the test files, so a rename broke the tests. They now also look in the test files
    of the project that contain the name.
  * The analysis of a file was kept as long as the text of that file was the same, so after a change in another file
    (a new import) references and rename could be out of date. It is now made again after a change in any file.
  * A file of a folder module that `main.cgr` does not import (another program of the project does) was checked
    without the other files of its folder.

## 0.9.4

* `os.Process` can talk to a program: with `Command.pipe` its standard input is a pipe (`p.write`, `p.closeInput`),
  `p.read` gives the output as it comes in (not cut into lines, so also a prompt or a message with a length in front),
  and with `Command.separateErrors` the standard error is kept apart (`p.errors`). This is what a language server or a
  debugger needs (found while writing cgrstudio, an IDE in cgr).

## 0.9.3

* `cgrc/bootstrap.sh` builds the compiler with the `cgrc` of release 0.9.2 (was 0.9.1), the first release whose
  `cgrc` is itself written in cgr; the compiler may use what 0.9.2 understands.
* `examples/aoc2025`: solutions of Advent of Code 2025 in cgr, one program per day, tested with the example of each
  puzzle (the inputs are not included).
* A variable named `set` or `map` compared with `<` (`if set < 1`) gave an error about the token after the `<`; the
  parser reads `set <` and `map <` as the start of a type, and the error now says so and suggests renaming the variable.
* Hints for habits from Go and other languages: a slice written `a[i:j]` (cgr writes `a[i..j]`), arithmetic on a
  `char` (convert it with `int(c)`), a default value as the last line of `x := e else { v }` (write `e.or(v)`), a
  declaration `struct P {` (write `type P struct {`) and `contains` on a map or set (it is `has`).
* `cgrc` warns about `a[x]` in `for x := range a` over an array of integers: with one name, `range` gives the elements,
  not the positions as in Go, so `a[x]` indexes the array with its own elements.

## 0.9.2

Bug fixes; the language is that of 0.9 (`cgr 0.9` in `cgr.mod`).

* The compiler `cgrc` is the one written in cgr (`cgrc/`); the compiler in Go is removed. To build `cgrc` from a
  checkout, `cgrc/bootstrap.sh` builds it with the `cgrc` of the previous release (downloaded once, its checksum
  checked) instead of `go build ./cmd/cgrc`; Go is no longer needed. On Windows it links the icon of cgr into
  `cgrc.exe`, with the new option below.
* The files the compiler embeds left `internal/` and `cmd/`: the standard library is in `std/`, the runtime and SQLite
  are in `runtime/`, and the templates of `cgrc app new` in `apptemplates/`. `CGR_ROOT` (the files from a checkout
  instead of those built into the compiler) expects this layout; an older `cgrc` needs a checkout of its own version.
* `cgrc -ldflags "..."`: more options for linking the program, such as an object file with the icon of a Windows
  program (made with `windres`), also when the program is built in parts (`-incremental`, `-run`).
* A generic struct can be used with type arguments that one of its method signatures does not allow, as its method
  bodies already could: `grid.Grid<Option<grid.Point>>` was refused because of `at(p Point) Option<T>`, with an error
  at that line of the standard library (`std/grid.cgr:232:30: Option<Option<T>> is not supported`) instead of in the
  program. Now only a call of `at` is an error, at the call. An error in the fields of an instance says which
  instance and where it is used (for a struct of the standard library, at that place in the program), and the error
  for `Option<Option<...>>` names the type.
* On Windows, `testing.catch` (and so `t.panics` and `t.panicsWith`) catches a deadlock in the function, as on Linux
  and macOS: the function's panic is `all coroutines are waiting: deadlock`, and the test goes on. Before, the deadlock
  stopped the whole test program (`testDeadlock` in `tests/lang` failed on Windows). Without `fork` the function runs
  in a coroutine of its own; a deadlock now wakes that coroutine to panic instead of ending the program.
* `watch.paths` with the folder `"."` watched what is in hidden folders (`.git`, `.cache`): the dot of `.hidden/x` was
  taken for the folder `"."` itself. Only the part below the folder counts now, as for other folders.
* `_` may be used again in a block: `_, _, z := t`, or `x, _ := a` and then `y, _ := b`, gave "'_' is already
  declared in this block".
* A program no longer hangs at its end while a worker waits for input on stdin (or another stream that stays open):
  at the end of `main`, in `os.exit` and after a panic. The waiting read held the lock of the stream, and the C
  library waited for that lock to flush the streams before the program ended. This also stopped `cgrc -lsp`, whose
  reader of stdin is a worker, from ending on the editor's `exit` (it ended only when the editor closed its input).

## 0.9.1

Bug fixes; the language is that of 0.9 (`cgr 0.9` in `cgr.mod`).

* The release bundles have the version of the release in their names (`cgr-0.9.1-linux-x86_64.tar.gz`), and the GUI
  Designer and the VS Code extension have it too (0.9.1).

* A primitive can be used before its declaration in the file: a struct field `Option<P>` or an enum variant with a
  field `P` gave a program the C compiler rejected (an unknown type), and a primitive with a field of a primitive
  declared further down was refused. The checker knew that `P` is a primitive only once it got to its declaration.
* `cgrc test -asan` no longer reports a leak when a test ends while a server connection still waits for its handler
  (for example after a client gave up on a slow request). When `main` returns, the objects of the coroutines that
  still wait are released without closing their sockets (the system closes them at the exit), and the leak check
  counted each of those sockets. Under AddressSanitizer the runtime now keeps the open sockets on a list.
* A function of the main program named `same` no longer stops the build with an error of the C compiler: the
  runtime's comparison of function values had the C name that such a function gets.
* `cgrc fmt` (and Format Document in VS Code) is about 8 times faster on a whole project, and much more on a large
  file: it no longer rebuilds the list of tokens for every ( after a name.
* Assigning to a function (`f = 1`, `main++`) is an error ("'f' is a function, not a variable") instead of a crash of
  `cgrc`.
* A variable that a closure changes, declared inside a function literal that is itself stored in a variable that
  another closure captures and that is assigned later, no longer gives "unknown name '#cell4_y'": the declaration
  inside the literal now goes into its cell as well.
* The body of a generic whose type parameters have constraints such as `T: Number` is checked with every type the
  constraint allows again (`x % 2` is an error because `Number` allows float, also when only int is used). In a module
  with several generic functions or structs this check was mostly skipped, or done for the wrong generic, depending
  on the order of a Go map.
* A string literal that contains `_ucF` (such as `"cgr_ucall = _ucF;"`) no longer stops the build with an error of
  the C compiler: in a function that calls nothing of the standard library, the compiler left out every line of C with
  that name, also the one that made the string.
* The C of a function no longer depends on the code generated before it: its first statement sometimes got a
  superfluous gc check, because the flag for it was still set.
* `os.stopSignals()`: a program can catch Ctrl+C and the requests to end it (SIGINT and SIGTERM on Unix; Ctrl+C,
  Ctrl+Break, closing the console window, logging off and shutting down on Windows), which then come in a channel
  (`"interrupt"`, `"terminate"`), so that it can stop what it started and end itself. Without it they end the program
  at once, as before.
* `os.Command.inherit`: a program started with `inherit: true` gets the standard input, output and error of the
  program that starts it, as from a shell (an editor, a program that asks questions, colours in a terminal).
* `strings.index`, `lastIndex`, `contains`, `hasPrefix`, `hasSuffix`, `split`, `splitN`, `count` and `cut` search
  the bytes of the string instead of comparing characters one by one: several times faster on long strings, also with
  characters other than ASCII. New: `strings.indexFrom(s, sub, from)` searches from a position, to go through all the
  places of sub without taking s apart.
* A string literal is made once (per worker) and then kept, instead of each time it is evaluated, and so is the empty
  string that is the zero value of string: a program that compares with or stores literals makes far fewer objects
  (a quarter fewer in the compiler written in cgr, and a fifth less work).
* The memory manager does less work when an object that holds many others goes away: those of them that are also in
  another array or object now hang on to that one at once, instead of being examined again, with everything they
  hold, at the next collection.
* The memory manager frees an object that nothing holds any more at once also in a collection, without examining it
  first as if it could still be reachable, and the scan of the variables for an object that might be freed directly is
  limited to 16 entries (it was 32; deeper scans cost more than they saved). The benchmarks `churn`, `list` and `bst`
  run 13, 5 and 3% faster, and the compiler written in cgr 14%.
* `text.fill` (and so `text.format` and every error message of the standard library with a value in it, such as that
  of a failed `strings.atoi`) makes one string instead of two per character of the message: about twice as fast.
* `string(b[i..j])` on bytes makes the string from the bytes in place, without first copying them into a new array.
* `x == E.V` (or `!=`, either way round) where `E.V` is a variant without fields of an enum with fields compares only
  the variant of `x`, without making the value `E.V` and calling the comparison of the whole enum (unless the enum has
  its own `equals`).
* A chain of `+` on strings (`"f(" + a + ", " + b + ")"`) makes one string instead of one for every `+`; as before,
  `s = s + x + y` adds behind `s` in its buffer when there is room, so building a string in a loop stays linear.
* `strings.Builder` builds a long text piece by piece (`b.add(s)`, `b.addPart(s, i, j)`, `b.addChar(c)`, `b.addInt(n)`,
  `b.string()`): the pieces go into one string of its own, in place, without a new string object for every piece as
  `s += x` makes. `b.string()` takes no time, and what it gave never changes.
* `s += t[i..j]` and `s + t[i..j]` on strings append the characters from `t` itself, without first making the string
  `t[i..j]`; `strings.substr` of the whole string (and so `trim` and the like when there is nothing to cut off) is the
  string itself, as `s[..]` already was.
* `strings.itoa` and `strings.utoa` are written in C: one string per call, where they made two arrays of characters
  and the string.
* The default value of an enum (`var d Dir`, a field a struct literal leaves out, a new element of an array) is one
  object per worker, shared by all such defaults, when the first variant holds nothing that can change (no fields, or
  only numbers, bool, char, strings and Options): it was a new object each time. The value of an enum never changes,
  so only `sameObject` sees the difference: it is now true for two such defaults. A tree with many leaves left at
  their default (such as the syntax tree of the compiler written in cgr) makes far fewer objects. If the first variant
  has no fields, writing it (`Tree.Nil`) gives that same object too.
* A map or set with string keys hashes a key in C, byte by byte for ASCII, instead of with a loop over its characters
  in cgr (the same hash values: `hashOf` does not change). Looking up string keys takes about a fifth fewer
  instructions.
* A string literal or a shared enum value in a field of many objects (the empty string in a field of every node of a
  tree) no longer collects a list of all those fields with a hash index: such a value is kept until the end of the
  program anyway, so the memory manager only counts them. The compiler written in cgr checks itself with 4% fewer
  instructions.
* The same holds for the value of a constant (such as an empty array or a default type that every node of a tree
  points to): its fields are only counted as well, and it lets go at the end with the literals. The compiler written
  in cgr checks itself with 3% fewer instructions.
* `x.clone()` copies the objects directly instead of through a message (the copy that goes to another worker), and
  shares the strings, which cannot change, instead of copying them. The compiler written in cgr, which clones the
  body of a generic for each instance, checks itself with about 3% fewer instructions.
* The memory manager remembers whether an object may be the support of another one, so that attaching a new object
  under an older one no longer looks through the fields of an object that supports nothing (most do not).
* The first array of parents an object gets (when a second field points to it) comes from the object pool instead of
  malloc. Together with the previous change, the compiler written in cgr checks itself with about 2% fewer
  instructions.
* A value that goes straight into a variable (`x := f()?`, `x = y.next`, `s += t`) no longer passes through a
  temporary on the shadow stack: it was pushed, popped and dropped again for nothing. The compiler written in cgr
  checks itself with 2.5% fewer instructions.
* Pointing to the value of a literal or a constant, or letting go of it, only counts (the parents of such a value are
  counted, not kept), now without a call of the slower part of the memory manager: 3% fewer instructions for the
  compiler written in cgr.
* A new object that goes into a field of an older one is linked to it right away, instead of when the variable or
  temporary that held it lets go (which then has nothing left to do): 4% fewer instructions for the compiler written
  in cgr.
* A value of an enum holds only the objects of its own variant: a value of a later variant no longer gets default
  objects for the fields of the first one. The memory manager then visits only the fields of the variant a value has
  (a node of a syntax tree has one variant of dozens); the compiler written in cgr checks itself with 1.6% fewer
  instructions.
* The fields of the variants of an enum share their memory (a C union) when at least two variants have fields: a
  value is as large as its largest variant instead of all of them together. The compiler written in cgr, whose syntax
  tree is made of such values, checks itself in 16% less time and with 30% less memory (107 instead of 152 MB). The
  debugger of the VS Code extension shows the fields of such a value as before.
* `strings.replace` gives `s` itself when `old` does not occur, and otherwise builds the result in one buffer instead
  of splitting `s` and joining the parts (four times as fast on a long text with many occurrences).
* `string(b)` and `string(b[i..j])` for bytes copy an ASCII text (or the ASCII start of one) at once, instead of
  decoding it character by character twice.
* The memory manager no longer takes apart and rebuilds everything below an object that loses the object holding it
  while an older array or object still holds it (a list of modules, a table of functions): it now checks that the
  older one is not below the object itself and lets it hold the object at once. A compiler written in cgr, which
  moves the syntax tree of each module from one holder to another, checks itself with 28% fewer instructions.
* An array that holds the same object in many elements no longer makes adding and removing elements slow: each time
  the memory manager went through all the other elements with that object. Filling an array with one string literal
  (which is now one object) took time quadratic in its length: 80,000 appends took 20 seconds, now milliseconds.

## 0.9

The first version with a number.

* Release bundles for Linux (x86-64) and Windows (x86-64) in the GitHub releases: `cgrc`, the GUI Designer as a ready
  program, the VS Code extension and the manuals, with *cgr Getting Started* (installing MSYS2 and gcc, `cgrc` and the
  designer, a first program and a first app). `release/makebundle.sh` builds them; `.github/workflows/release.yml`
  does that for a tag `v0.9.0` or by hand (Run workflow), and checks the build in pull requests. The GUI Designer and the VS Code extension now have the version of the language too (0.9.0).

* Language versions: `cgr.mod` says which version of the language a project is written for (`cgr 0.9`); `cgrc version`
  shows the version `cgrc` knows. `cgrc app new`, the GUI Designer and `cgrc get` write it in a new `cgr.mod`. A
  project or package that asks for a newer version than `cgrc` knows is an error that says to update `cgrc`.
* **Breaking:** reserved words, for later versions of the language: `async`, `await`, `impl`, `macro`, `trait`, `try`,
  `unsafe`, `nil` and `while` cannot be names (of variables, functions, types, fields, ...). After a dot they can be
  used, so also as the name of a method (`func (j Job) try()`, `j.try()`). A project whose `cgr.mod` asks for an older
  version (`cgr 0.8`) may still use them as names.
* `cgrc -incremental`: a build in parts with `-O2`; VS Code's Run Without Debugging uses it.
* `CGR_TIME=1`: how long each step of a build takes, and how long a program takes to start (with its window).
* A GUI program whose last window the user closes while it is busy in a function called from the page is stopped
  after 3 seconds; a panic in a handler of a GUI made with the Designer shows in a red bar in the window.
* Windows: the runtime works with GCC 16 and its native thread-local storage (thread-local variables were placed
  outside their block, which corrupted memory).
