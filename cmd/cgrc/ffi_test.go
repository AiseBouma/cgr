package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"cgr/internal/codegen"
)

// A small C library for the tests of extern blocks: counters with a name, released with counter_free.
const ffiHeader = `#ifndef COUNTER_H
#define COUNTER_H
typedef struct counter counter;
counter *counter_new(const char *name);
void counter_add(counter *c, long n);
long counter_get(counter *c);
const char *counter_name(counter *c);
char *counter_describe(counter *c);
void counter_free(counter *c);
long counter_freed(void);
long sum_bytes(const unsigned char *p, long n);
void fill(unsigned char *p, long n);
double half(double x);
int is_even(long n);
#endif
`

const ffiSource = `#include <stdlib.h>
#include <string.h>
#include <stdio.h>
#include "counter.h"
struct counter { char *name; long n; };
static long nfreed = 0;
counter *counter_new(const char *name) {
    if (!*name) return NULL;
    counter *c = malloc(sizeof *c); c->name = strdup(name); c->n = 0; return c;
}
void counter_add(counter *c, long n) { c->n += n; }
long counter_get(counter *c) { return c->n; }
const char *counter_name(counter *c) { return c->name; }
char *counter_describe(counter *c) { char *b = malloc(100); snprintf(b, 100, "%s=%ld", c->name, c->n); return b; }
void counter_free(counter *c) { free(c->name); free(c); nfreed++; }
long counter_freed(void) { return nfreed; }
long sum_bytes(const unsigned char *p, long n) { long s = 0; for (long i = 0; i < n; i++) s += p[i]; return s; }
void fill(unsigned char *p, long n) { for (long i = 0; i < n; i++) p[i] = (unsigned char)(i + 1); }
double half(double x) { return x / 2; }
int is_even(long n) { return n % 2 == 0; }
`

const ffiProgram = `extern "z" {
	header "zlib.h"
	func crc32(crc uint, data []byte) uint
}

extern {
	header "counter.h"
	source "counter.c"
	type Counter handle "counter *" free "counter_free"
	func newCounter(name string) Option<Counter> = "counter_new"
	func mustCounter(name string) Counter = "counter_new"
	func add(c Counter, n int) = "counter_add"
	func get(c Counter) int = "counter_get"
	func name(c Counter) string = "counter_name"
	func describe(c Counter) string = "counter_describe" free "free"
	func close(c Counter) = "counter_free"
	func freed() int = "counter_freed"
	func sumBytes(b []byte) int = "sum_bytes"
	func fill(b []byte)
	func half(x float) float
	func isEven(n int) bool = "is_even"
}

type Box struct {
	c Counter
	n int
}

func (c Counter) inc() {
	add(c, 1)
}

func churn() {
	for i := 0; i < 1000; i++ {
		c := mustCounter("tmp")
		add(c, i)
	}
}

func main() {
	println(crc32(0, []byte("hello")))
	c := mustCounter("apples")
	add(c, 3)
	c.inc()
	println(get(c), name(c), describe(c), c, c == c)
	switch newCounter("") {
	case Some(x):
		println("some", get(x))
	case None:
		println("none")
	}
	b := []byte{0, 0, 0}
	fill(b)
	println(b[0], b[2], sumBytes(b), half(3), isEven(4), isEven(5))
	before := freed()
	churn()
	println(freed() - before >= 990)
	box := Box{c: mustCounter("boxed")}
	var empty Box
	println(get(box.c), empty.n)
	close(c)
	println(freed() - before >= 1001)
}
`

const ffiOutput = `907060870
4 apples apples=4 <Counter> true
none
1 3 6 1.5 true false
true
0 0
true
`

func writeFFI(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"counter.h": ffiHeader, "counter.c": ffiSource, "main.cgr": ffiProgram} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "main.cgr")
}

// Extern blocks: a C library (zlib) and a C file next to the program with a handle type; the handles are released
// when their objects are freed (and not twice after close), under AddressSanitizer.
func TestForeign(t *testing.T) {
	main := writeFFI(t)
	so, se := compileAndRun(t, main, "-g", "-fsanitize=address,undefined")
	if so != ffiOutput {
		t.Errorf("got:\n%s\nwant:\n%s\n%s", so, ffiOutput, se)
	}
	if !allFreed(se) || strings.Contains(se, "Sanitizer") {
		t.Errorf("objects left or sanitizer errors:\n%s", se)
	}
}

// The panics of the wrappers: a closed handle, a string with a 0 byte, NULL for a handle that is no Option.
func TestForeignPanics(t *testing.T) {
	cases := []struct{ body, want string }{
		{"c := mustCounter(\"a\")\n\tclose(c)\n\tget(c)", "panic: get: the Counter is closed or empty (called at line 43)"},
		{"mustCounter(\"a\\x00b\")", "panic: mustCounter: argument name contains a 0 byte (called at line 41)"},
		{"mustCounter(\"\")", "panic: mustCounter returned no Counter (NULL) (called at line 41)"},
		{"var b Box\n\tget(b.c)", "panic: get: the Counter is closed or empty (called at line 42)"},
	}
	for _, c := range cases {
		main := writeFFI(t)
		src := ffiProgram[:strings.Index(ffiProgram, "func main()")] + "func main() {\n\t" + c.body + "\n}\n"
		os.WriteFile(main, []byte(src), 0o644)
		csrc, err := compileFile(main)
		if err != nil {
			t.Fatal(err)
		}
		cfile, exe := filepath.Join(filepath.Dir(main), "p.c"), filepath.Join(filepath.Dir(main), "p")
		os.WriteFile(cfile, []byte(csrc), 0o644)
		args := append([]string{"-pthread", "-o", exe, cfile}, codegen.Libs(csrc)...)
		if out, err := exec.Command("cc", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		out, _ := exec.Command(exe).CombinedOutput()
		if !strings.Contains(string(out), c.want) {
			t.Errorf("%s: got %s, want %s", c.body, out, c.want)
		}
	}
}

// In parts the C file of an extern block is a part of its own: compiled again after a change of it, or of a header
// next to it, and only then.
func TestForeignParts(t *testing.T) {
	main := writeFFI(t)
	dir := filepath.Dir(main)
	build := func() (int, string) {
		raw, csrc, _, err := compileProgramRaw(main)
		if err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(dir, "p")
		_, compiled, err := ccBuildParts("cc", []string{"-O0", "-g"}, exe, raw, csrc, t.TempDir(), io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := exec.Command(exe).Output()
		return compiled, string(out)
	}
	build()
	if n, out := build(); n != 0 || out != ffiOutput {
		t.Errorf("unchanged: %d compiled, output\n%s", n, out)
	}
	src := strings.Replace(ffiSource, "return x / 2;", "return x / 4;", 1)
	os.WriteFile(filepath.Join(dir, "counter.c"), []byte(src), 0o644)
	if n, out := build(); n == 0 || !strings.Contains(out, " 0.75 ") {
		t.Errorf("after a change of the C file: %d compiled, output\n%s", n, out)
	}
	os.WriteFile(filepath.Join(dir, "counter.h"), []byte(ffiHeader+"\n"), 0o644)
	if n, _ := build(); n == 0 {
		t.Errorf("a change of the header compiled nothing")
	}
}

// examples/clib: the math library and a C file with a handle type, in one C file (under AddressSanitizer) and in parts.
func TestForeignExample(t *testing.T) {
	want, err := os.ReadFile("../../examples/clib/main.out")
	if err != nil {
		t.Fatal(err)
	}
	so, se := compileAndRun(t, "../../examples/clib/main.cgr", "-g", "-fsanitize=address,undefined")
	if so != string(want) || !allFreed(se) || strings.Contains(se, "Sanitizer") {
		t.Errorf("got:\n%s\n%s", so, se)
	}
	raw, csrc, _, err := compileProgramRaw("../../examples/clib/main.cgr")
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "clib")
	if _, _, err := ccBuildParts("cc", []string{"-O0", "-g"}, exe, raw, csrc, t.TempDir(), io.Discard); err != nil {
		t.Fatal(err)
	}
	if out, _ := exec.Command(exe).Output(); string(out) != string(want) {
		t.Errorf("in parts:\n%s", out)
	}
}
