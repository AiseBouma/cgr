# Appendices {#appendices .part}

# A · Keywords and reserved names {#app-keywords}

```text
break     case      const     continue  default   defer     else      false
for       func      if        import    private   range     return    run
select    struct    switch    true      type      var       worker
```

`interface` is a keyword only after `type Name`. A keyword can be the name of a method, as it is always written after
a dot: `func (w Worker) run()`, `w.run()`, `p.select(x)`. Reserved names, which cannot be declared:

```text
int  uint  byte  float  bool  char  string  chan  link  map  set
Option  Result  Some  None  Ok  Err  make  print  println  yield  sameObject
```

The names of the standard library modules (`base64`, `bigint`, `csv`, `embed`, `fmt`, `grid`, `gzip`, `hash`, `heap`, `http`, `json`, `math`, `net`, `os`, `path`, `random`, `regexp`, `slices`, `sqlite`, `strings`, `testing`, `text`, `time`, `url`, `webview`)
cannot be used for your own functions, types, constants or imports.

# B · cgr for Go programmers {#app-go}

cgr looks like Go and most Go habits carry over. These are the differences that surprise people:

| In Go | In cgr |
|-------|--------|
| `nil` pointers, slices, maps, interfaces | no `nil`: `Option<T>` for "maybe absent", `Result<T, E>` for "value or error" |
| `for i := range xs` gives indexes | `for v := range xs` gives **values**; `for i, v := range xs` gives both |
| `a[i:j]` shares the underlying array | `a[i..j]` is a **copy** |
| pointers `*T`, `&x` | structs, arrays and maps are already references; there are no pointers |
| no enums with data (an interface and a type switch) | `type Shape enum { Circle(r float); Rect(w, h float) }` with an exhaustive `switch` |
| a set is a `map[T]bool` or `map[T]struct{}` | `set<T>`, with `add`, `has`, `delete`, `union`, `intersect`, ... |
| `p == q` on structs compares fields; slices and maps cannot be compared | `==` compares the content of everything: structs, arrays, maps, sets (in any order), interface values; `sameObject(a, b)` for identity |
| map keys by value | the same: struct keys are compared **by content**, and the map keeps a copy of the key |
| loop variables of `for i := 0; ...` shared by closures (before Go 1.22) | a new variable per round, as in Go 1.22 |
| several results `(int, string)` | a tuple: `func f() (int, string)`, `a, b := f()` |
| `(value, error)` results | `Result<T, E>`: errors are never a tuple |
| an inner `x := ...` may hide an outer `x` (`go vet -shadow` warns) | an error: a name is declared once per function, so `total := total + x` in a loop cannot happen by accident |
| package-level `var` | no global variables; constants (also runtime constants) are allowed |
| `x.method` as a value | the same: the receiver is taken at that moment |
| goroutines in one shared heap | coroutines within a worker; workers share nothing and communicate over `link`s by copying |
| `fmt.Printf("%d", x)` | `fmt.printf("%d", x)`: the format must be a constant, and a wrong verb is a compile error |
| `panic`/`recover` | a panic stops only its coroutine or worker and runs its defers; there is no `recover`, but `done := worker f()` gives the panic to the parent as an `Err` |
| raw strings `` `...` `` over several lines | `"""` … `"""` over several lines, with the indentation of the closing `"""` removed; `` `...` `` is a one-line string that is never translated |
| strings are bytes | strings are immutable and indexed by **character** |
| exported by capital letter | everything is visible to importers unless marked `private` |
| garbage collector | no GC and no reference counting: ownership through a support forest and a shadow stack |

# C · Current limitations {#app-limits}

* `uint` and maps with struct keys cannot be converted to JSON.
* A method cannot have type parameters of its own, and a generic function is a value only where its function type is
  known.
* `fmt.printf` needs a constant format (so that the compiler can check it); for text known only at run time use
  `fmt.printf("%s", text)`, or `text.fill` with named placeholders.
* There is no `recover`: a panic stops its coroutine or worker (use `done := run/worker f()` to see it as an `Err`).
* Supported and tested on Linux (x86-64 and aarch64) and Windows (x86-64, with MinGW-w64).
