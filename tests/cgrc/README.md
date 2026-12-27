# Tests of cgrc and the runtime

These tests build programs with the `cgrc` under test (`$CGRC`, or `cgrc` on the `PATH`; skipped without one) and run
them: the panics of the runtime, the examples and other programs under AddressSanitizer and in the stress modes of
the memory manager.
They replace the tests of the Go code (`cmd/cgrc/*_test.go`) one by one. They take a while: run them with a longer
time limit.

```sh
cgrc test -timeout 60m tests/cgrc          # all (the examples: about 7 minutes on 4 cores)
cgrc test -v -run Panics tests/cgrc        # one test
```

`harness.cgr` has what the tests share: finding `cgrc`, building a program (`cgrc -asan`, `-cflags`), running it, the
cases of a data file in the format of `tests/lang/testdata/errors.txt`, and running cases in parallel (one per core;
each case waits for its programs in a coroutine of its own).

| File | Tests |
|---|---|
| `panics_test.cgr` | `testdata/panics.txt`: 34 programs that stop with a panic of the runtime (exit code 2, the message), built with AddressSanitizer |
| `examples_test.cgr` | every `examples/*.cgr` against its `.out`: with AddressSanitizer, at `-O2`, and with `CGR_BATCH=0`, `CGR_FASTFREE=0` and both; nothing may stay alive |
| `progs_test.cgr` | every `progs/x.cgr` (or `progs/x/main.cgr`, a program of several modules) against `progs/x.out`, in the same ways as the examples, with `progs/x.in` as input and `progs/x.env` (lines `NAME=value`) as environment variables when they exist |
| `modules_test.cgr` | `testdata/modules.txt`: programs of several modules (each file after a line `-- path --`) that must not compile, with a text the errors must contain |

The error messages of the compiler are in `tests/lang` (`testdata/errors.txt` and `testdata/messages.txt`).
