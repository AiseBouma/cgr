# Tests of the language, the compiler and the runtime

These tests run only on request (`cgrc test tests/cgrc` does not run them):

```sh
cgrc test tests/lang                          # all, about a minute
cgrc test -asan tests/lang                    # with AddressSanitizer
CGR_BATCH=0 CGR_FASTFREE=0 cgrc test tests/lang   # in the other modes of the memory manager
cgrc test -v -run Sort tests/lang             # one test
```

`errors_test`, `tools_test` and `memory_test` call `cgrc` itself and need it on the `PATH` (they are skipped
otherwise); `memory_test` also needs a shell (not on Windows).

| File | Tests |
|---|---|
| `numbers_test.cgr` | int, uint, byte and float against 13000 vectors from Go (`testdata/*.txt`, made by `go run ./gen` with the rules of cgr): every operator, wrap-around, MIN / -1, division by zero, shifts of 64 and more, NaN and infinities, the shortest float text and reading it back, conversions (rounding, saturation, invalid characters), constants |
| `strings_test.cgr` | length, indexing forwards, backwards and at random (non-ASCII), slices, range, `+=` that shares memory (earlier values must not change), comparison by code point, the char methods, escapes, invalid UTF-8 |
| `arrays_test.cgr` | references and copies, writing past the end, every method, sorting 0 to 100000 elements of five shapes (also stable and with a function), slices, nested arrays, bounds |
| `maps_test.cgr` | insertion order through deletes, 30000 random changes against a model, struct keys (copies), every key type, changes during range, copy and clone |
| `types_test.cgr` | structs (identity, defaults, copy, clone with shared objects, cycles and a list of 200000), enums (recursive, deep), Option and Result (`?`, the short forms, helpers), tuples |
| `funcs_test.cgr` | closures (shared and loop variables, recursion, nesting), method values, defer (order, arguments, 10000 of them, with a panic), iterators, generics with constraints, interfaces and type switches |
| `control_test.cgr` | switch on every kind of value (break and continue act on the loop), loops, frozen constants, evaluation order, printing |
| `conc_test.cgr` | channels, select (fairness, default, send cases), 20000 coroutines, copies to workers (sharing and cycles kept), workers that start workers, panics, **stack overflow**, deadlock detection, sleeping |
| `memory_test.cgr` | `progs/memstress.cgr` (a graph that changes at random, checked against a model) and `progs/memstress2.cgr` (closures, recursive enums, interfaces, channel buffers, coroutines that panic, workers) in five modes of the memory manager: everything must be freed (`CGR_TRACE=1`) |
| `errors_test.cgr` | 56 wrong programs (`testdata/errors.txt`) and the exact message of the compiler for each |
| `tools_test.cgr` | `cgrc fmt` restores every example whose layout was spoiled |

## Fuzzing

`tests/fuzz` has two fuzzers, also run on request:

```sh
python3 tests/fuzz/fuzz.py -n 2000         # examples with random changes: cgrc must never crash or hang, and
                                           # what it accepts must also build (C code the C compiler refuses is a bug)
python3 tests/fuzz/exprfuzz.py -rounds 20  # random integer expressions: as a constant, at run time and in Python
```
