# Memory and the runtime {#memory}

## Memory management

Structs, arrays, maps, strings, channels and stored `Result` values live on the heap; numbers, `bool`, `char`,
`Option` of a value and function values do not. Heap objects are freed automatically when the program can no longer
reach them, also when they form cycles.

cgr uses neither a tracing garbage collector nor reference counting. The runtime keeps for every object which fields
point to it, and maintains a *support forest*: every reachable object is supported by a parent that is reachable
itself, with a level that guarantees there are no cycles of support. Variables on the stack are registered on a
*shadow stack*. When an object loses its last variable or its supporting parent, it becomes a candidate; a candidate
that finds another supporting parent stays, one that does not is freed, together with what only it supported. Short-
lived objects are usually freed at once; the rest is processed in batches. The cost is spread over the run of the
program, without pauses that stop everything.

The compiler helps by analysing which functions can change references in objects they receive (*impure* functions)
and only registers what needs it. Workers each have their own heap, so memory management needs no locks.

For a programmer this means:

* There is nothing to free by hand, and no `nil` to check.
* Objects that die right away cost little; long-lived graphs of objects cost bookkeeping per reference.
* Files and network connections are **not** closed automatically: close them yourself (`defer f.close()`).

## Run-time checks

All operations are defined; what cannot be done is a panic with the place and exit code 2 (see
[Panics](#option)). An integer overflow is not an error: it wraps around.

## Environment variables

| Variable | Effect |
|----------|--------|
| `CGR_TRACE=1` | at the end, report how many heap objects were made, freed and are still alive (per worker) |
| `CGR_TRACE=2`, `3` | also every free; also the shadow stack at every batch |
| `CGR_SEED=n` | another (reproducible) order of choices in `select` |
| `CGR_COSTACK=kb` | the C stack per coroutine in KB (default 256); too deep a recursion is a panic of that coroutine |
| `CGR_BATCH=n` | the size of a batch of candidates (`0`: process at once; for tests) |
| `CGR_FASTFREE=0` | turns off freeing at once (for tests) |
| `CGR_LANG`, `LANG`, `LC_ALL`, `LC_MESSAGES` | the language of the messages of the standard library and of a translated program (`CGR_LANG=nl` first: only cgr programs read it) |

A program that ends normally with `CGR_TRACE=1` reports `still alive: 0`: everything was freed.
