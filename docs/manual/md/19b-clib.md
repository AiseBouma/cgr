# Calling C {#clib}

A cgr program can call functions of a C library, and of C files of its own next to a module. An `extern` block
declares them with cgr types; cgrc writes a small wrapper for every function that converts the values, so the rest of
the program uses them like any other function. There are no pointers in cgr code and no unsafe blocks: what the C
side gets and gives back goes through a fixed set of safe conversions, and C objects are held by *handles* that cgr
releases like any other object.

```cgr
extern "z" {                                    // zlib: pkg-config zlib, or -lz
	header "zlib.h"
	func crc32(crc uint, data []byte) uint      // []byte: a pointer and a length
	func zlibVersion() string                   // the C string is copied
}

func main() {
	println(crc32(0, []byte("hello")))          // 907060870
	println(zlibVersion())
}
```

## The extern block

`extern "lib" { ... }` stands at the top level of a file, between the types and functions. The string names the
library. cgrc asks `pkg-config` for its compiler and linker options. When `pkg-config` does not know the library, it
links with `-l<lib>`. `extern { ... }` without a name is for functions of the C library itself, or of C files that come
with the module. A module can have several blocks. The block can contain:

| Line | Meaning |
|------|---------|
| `header "x.h"` | `#include` for the wrappers: a header in the folder of the module by its path, otherwise `<x.h>` |
| `source "x.c"` | a C file in the folder of the module, compiled and linked with the program |
| `link "-lfoo -L/opt/foo/lib"` | extra options for the linker |
| `cflags "-DFOO=1 -I/opt/foo/include"` | extra options for the C compiler |
| `type T handle "c_type *" free "c_free"` | a handle type (see below) |
| `func name(params) result = "c_name" free "c_free"` | a C function; `= "c_name"` when the C name differs, `free` see below |

`private` before `func` or `type` keeps a declaration within its module, as elsewhere. Functions and handle types of
a block are named like other declarations of the module: `zlib.crc32(...)` from another module.

## Types

Only these types can cross. Anything else is an error, with a list of what is allowed:

| cgr | to C | from C |
|-----|------|--------|
| `int`, `uint`, `byte`, `float` | the number, converted to the parameter type of the C function | the result, converted to the cgr type |
| `bool` | `true` is 1 | not 0 is `true` |
| `string` | a copy with a 0 byte at the end, valid during the call; a string that contains a 0 byte panics | the C string is copied (`NULL` gives `""`); with `free "f"` cgr calls `f` on it afterwards |
| `Option<string>` | | `NULL` gives `None` |
| `[]byte` | **two** C arguments: a pointer to the bytes and their number | |
| a handle type `T` | the C pointer it holds; a closed or empty handle panics | a new handle that owns the pointer; `NULL` panics |
| `Option<T>` (T a handle type) | | `NULL` gives `None` |

The C compiler checks the call against the prototype in the header (a function without one is an error, reported
at the line of its declaration in the block). So `func half(x float) float` for
`double half(double)` and `func count(t Tally) int` for `long tally_count(const tally *)` are fine, but a wrong
number of arguments is a C compiler error. Numbers are converted as in C: an `int` passed as a C `int` loses its
upper bits.

A `[]byte` gives C its pointer and length, in that order, which suits most C functions (`crc32(crc, buf, len)`). C can
write into the bytes, within the length: `func fill(b []byte)` with `void fill(unsigned char *p, long n)` fills an
array that cgr made.

## Handles

A C library that has objects of its own (a database connection, a compressor, a parser) gives out pointers to them.
cgr holds such a pointer in a handle:

```cgr
extern "sqlite3" {
	header "sqlite3.h"
	type DB handle "sqlite3 *" free "sqlite3_close"
	...
}
```

A handle is an object like a struct, and it is passed and stored by reference: a field, an array element, a map
value. When the program no longer uses it, the runtime calls the free function on the pointer, at the same moment it
frees other objects (see [Memory management](#memory)). Calling the free function yourself is allowed too. Declare
it as a function of the block, and the handle is closed afterwards. A closed handle panics when it is passed to C, and
it is not freed twice:

```cgr
extern {
	header "tally.h"
	source "tally.c"
	type Tally handle "tally *" free "tally_free"
	func newTally(name string) Option<Tally> = "tally_new"   // NULL: None
	func add(t Tally, x float) = "tally_add"
	func report(t Tally) string = "tally_report" free "free"   // a malloc'd string
	func close(t Tally) = "tally_free"                        // the free function: t is closed
}

// methods can be added like to any other type of the module
func (t Tally) addAll(xs []float) {
	for _, x := range xs {
		add(t, x)
	}
}
```

Rules that keep this safe:

- Only C functions make handles; `Tally{}` is an error. A field or variable of a handle type that was never set holds
  an *empty* handle, which panics when it is passed to C.
- A handle cannot be copied (`copy()`, `clone()`), sent to a worker (also not inside a struct), converted to JSON or
  used as a map key. `a == b` is true only for the same handle. `println(t)` shows `<Tally>`.
- A handle returned by C is owned by cgr. Do not declare a function that returns a pointer that the library keeps
  owning (such as a field of another object) as a handle with a `free`: write a small C function that gives what you
  need instead (see the next section).

## C files of your own

The safe conversions cover simple C functions. For anything else write a few lines of C next to the module. This
covers structs passed by value, callbacks, out-parameters, error codes with messages, and pointers into other
objects. A `source` line compiles the C file with the program, and its functions are declared in the same block. They need
a header with their prototypes, as every C function does: a C function without a prototype is an error.

```c
/* db.h */
#include <sqlite3.h>
sqlite3 *db_open(const char *path);   /* the connection, or NULL (then db_error() says why) */
const char *db_error(void);
```

```c
/* db.c */
#include <stdio.h>
#include "db.h"
static char err[256];
sqlite3 *db_open(const char *path) {
    sqlite3 *db;
    if (sqlite3_open(path, &db) != SQLITE_OK) {
        snprintf(err, sizeof err, "%s", sqlite3_errmsg(db));
        sqlite3_close(db);
        return NULL;
    }
    return db;
}
const char *db_error(void) { return err; }
```

```cgr
extern "sqlite3" {
	header "db.h"
	source "db.c"
	type DB handle "sqlite3 *" free "sqlite3_close"
	func open(path string) Option<DB> = "db_open"
	func lastError() string = "db_error"
}
```

The example `examples/clib` has a complete program with the math library and a C file with a handle type.

## Building

cgrc compiles the wrappers with the program and the C files of the blocks with it, adds the options of `pkg-config`
and of `cflags` and `link`, and links the libraries. This works in every kind of build: `cgrc file.cgr`, `-run`, `-g`,
`-parts` (a C file is a part of its own, compiled again only when it or a header next to it changes), `cgrc test` and
`cgrc app`. On Windows (MinGW-w64) `pkg-config` is usually absent, so the library must be installed for that gcc
(MSYS2: `pacman -S mingw-w64-ucrt-x86_64-<library>`) and is linked with `-l<lib>`.

A C function runs on the coroutine that calls it, and the other coroutines of that worker wait until it returns.
Call a C function that can take long (network, a large computation) from a [worker](#workers) of its own.
