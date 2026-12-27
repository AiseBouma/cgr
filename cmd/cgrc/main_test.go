package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"hash/fnv"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"cgr/internal/codegen"
)

// compileAndRun compiles a .cgr file through the whole pipeline (with AddressSanitizer)
// and returns the stdout and stderr of the program.
func compileAndRun(t *testing.T, path string, flags ...string) (stdout, stderr string) {
	return compileAndRunEnv(t, path, nil, flags...)
}

func compileAndRunEnv(t *testing.T, path string, env []string, flags ...string) (stdout, stderr string) {
	t.Helper()
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler found")
	}
	csrc, err := compileFile(path) // (from its file: embed.file reads next to it)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	dir := t.TempDir()
	cfile := filepath.Join(dir, "p.c")
	exe := filepath.Join(dir, "p")
	if err := os.WriteFile(cfile, []byte(csrc), 0o644); err != nil {
		t.Fatal(err)
	}
	args := append(append(append([]string{"-pthread"}, flags...), "-o", exe, cfile), codegen.Libs(csrc)...)
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("C compilation failed: %v\n%s", err, out)
	}
	var so, se bytes.Buffer
	cmd := exec.Command(exe)
	cmd.Env = append(append(os.Environ(), "CGR_TRACE=1", "LC_ALL=", "LC_MESSAGES=", "LANG=C"), env...)
	cmd.Stdout, cmd.Stderr = &so, &se
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s: program failed: %v\n%s", path, err, se.String())
	}
	return so.String(), se.String()
}

// allFreed: the program reports (with CGR_TRACE=1) per heap how many objects are still alive: main and every worker. That
// must be 0 everywhere.
func allFreed(stderr string) bool {
	return strings.Contains(stderr, "still alive: 0") && !regexp.MustCompile(`still alive: [1-9]`).MatchString(stderr)
}

// Every example must give the expected output, without AddressSanitizer errors and
// without heap objects still alive at the end.
func TestExamples(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*.cgr")
	if len(files) == 0 {
		t.Fatal("no examples found")
	}
	for _, f := range files {
		f := f
		t.Run(filepath.Base(f), func(t *testing.T) {
			want, err := os.ReadFile(strings.TrimSuffix(f, ".cgr") + ".out")
			if err != nil {
				t.Fatal(err)
			}
			// 1. with AddressSanitizer (pool off: every error in the memory use is seen)
			// 2. optimized with the object pool on (like a normal build)
			variants := [][]string{{"-g", "-fsanitize=address,undefined", "-fno-strict-aliasing"}, {"-O2", "-fno-strict-aliasing"}}
			// 3. stress modes: CGR_BATCH=0 flushes at every cleanup point; CGR_FASTFREE=0 turns direct freeing off,
			//    so everything goes through the candidate buffer and flush; both together is the strictest
			defer func() {
				for _, env := range [][]string{{"CGR_BATCH=0"}, {"CGR_FASTFREE=0"}, {"CGR_BATCH=0", "CGR_FASTFREE=0"}} {
					o, e := compileAndRunEnv(t, f, env, "-g", "-fsanitize=address,undefined", "-fno-strict-aliasing")
					if o != string(want) {
						t.Errorf("stress mode %v: output differs:\n%s", env, o)
					}
					if !allFreed(e) || strings.Contains(e, "ERROR: AddressSanitizer") {
						t.Errorf("stress mode %v: %s", env, e)
					}
				}
			}()
			var out, errOut string
			for _, v := range variants {
				o, e := compileAndRun(t, f, v...)
				if out != "" && o != out {
					t.Errorf("output differs between build variants %v", v)
				}
				out, errOut = o, e
				if !allFreed(e) {
					t.Errorf("%v: objects stay alive: %s", v, e)
				}
			}
			if out != string(want) {
				t.Errorf("output differs.\ngot:\n%s\nexpected:\n%s", out, want)
			}
			if !allFreed(errOut) {
				t.Errorf("objects stay alive: %s", errOut)
			}
			if strings.Contains(errOut, "ERROR: AddressSanitizer") || strings.Contains(errOut, "runtime error") {
				t.Errorf("sanitizer report: %s", errOut)
			}
		})
	}
}

// Programs that must be rejected, with the expected error message.
func TestCompileErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{"func main() { x := 1; if x { } }", "the condition of if must be a bool, not int"},
		// constants
		{"const a = 1\nfunc main() { a = 2 }", "'a' is a constant and cannot change"},
		{"const a = 1\nfunc main() { a++ }", "'a' is a constant and cannot change"},
		{"const a = b\nconst b = a + 1\nfunc main() {}", "constant 'a' refers to itself (through other constants)"},
		{"func f() int { return 1 }\nfunc main() { const a = f() }", "the value of constant 'a' is not known at compile time"},
		{"func main() { x := 1\nconst a = x }", "the value of constant 'a' is not known at compile time (use numbers, strings, chars, true/false, other constants, operators and int()/byte()/float())"},
		{"func main() { x := iota }", "iota only exists in a const declaration: const ( A = iota; B; C )"},
		{"const b byte = 256\nfunc main() {}", "constant 256 does not fit in a byte (0..255)"},
		{"const a = 1 / 0\nfunc main() {}", "division by constant zero"},
		{"type P struct { x int }\nconst a P = 1\nfunc main() {}", "cannot use an integer constant as P"},
		{"type P struct { x int }\nfunc main() { const a P = P{} }", "a constant inside a function is an int, byte, float, bool, char or string, not P"},
		{"const a = 1\nfunc a() {}\nfunc main() {}", "'a' is already a constant"},
		{"type a struct { x int }\nconst a = 1\nfunc main() {}", "'a' is already a type"},
		{"const a = 1\nconst a = 2\nfunc main() {}", "constant 'a' is already declared"},
		{"func main() { const a = 2\nconst a = 3 }", "'a' is already declared in this block"},
		{"func main() { n := 0\nfor i := 0; i < 3; i++ { n := n + i }\nprintln(n) }", "'n' is already declared at line 1; use = to change it, or choose another name"},
		{"func main() { x := 1\nf := func() { var x int\nprintln(x) }\nf() }", "'x' is already declared at line 1"},
		{"const math = 1\nfunc main() {}", "'math' is the name of a module of the standard library; choose another name"},
		{"const (\na = iota\nb int\n)\nfunc main() {}", "constant 'b' needs a value: const b = ..."},
		{"const a\nfunc main() {}", "constant 'a' needs a value: const a = ..."},
		{"func main() { println(math.PI()) }", "math.PI is a constant, not a function: write math.PI without ()"},
		{"const k = 1\nfunc main() { k() }", "'k' is a constant, not a function"},
		// switch on strings
		{"func main() { s := \"a\"\nswitch s {\ncase \"a\", \"b\":\ncase \"a\":\n} }", "string \"a\" occurs twice in this switch"},
		{"const a = \"x\"\nfunc main() { switch \"x\" {\ncase \"x\", a:\n} }", "string \"x\" occurs twice in this switch"},
		{"func main() { s := \"a\"\nt := \"b\"\nswitch s {\ncase t:\n} }", "a case value must be a constant (a literal or const)"},
		{"func main() { s := \"a\"\nswitch s {\ncase 'a':\n} }", "cannot use a value of type char as string"},
		{"func main() { s := \"a\"\nswitch s {\ncase 1:\n} }", "cannot use an integer constant as string"},
		{"func main() { var f float\nswitch f {\n} }", "switch works on Option, Result, int, uint, byte, char, bool and string, not on float"},
		{"const K int = 1\nfunc main() { switch 1 {\ncase K, 1:\n} }", "value 1 occurs twice in this switch"},
		// maps
		{"func main() { var m map<float, int> }", "a map key is an int, uint, byte, char, bool, string, or an array, Option, struct or enum of those, not float"},
		{"func main() { var m map<string, Option<int>> }", "map<string, Option<int>> is not possible: m.get(k) returns an Option<V>, and an Option inside an Option does not exist"},
		{"func main() { var m map<string> }", "map has exactly two type arguments: map<K, V>"},
		{"func main() { var m map<string, int>\nprintln(m.ks) }", "a map has no fields: use m[k], m.get(k), m.len(), ..."},
		{"func main() { var m map<string, int>\nprintln(m.lookup(\"a\")) }", "map<string, int> has no method 'lookup' (available: len, has, get, set, delete, keys, values, clear)"},
		{"func main() { var m map<string, int>\nprintln(m.at(\"a\", 1)) }", "map<string, int> has no method 'at' (available: len, has, get, set, delete, keys, values, clear)"},
		{"func main() { var m map<string, int>\nm[\"a\"] = \"x\" }", "cannot use a value of type string as int"},
		{"func main() { var m map<string, int>\nm[1] = 2 }", "cannot use an integer constant as string"},
		{"func main() { var m map<string, int>\nx := m['a'] }", "cannot use a value of type char as string"},
		{"func (m map<string, int>) f() {}\nfunc main() {}", "you cannot define methods on a map"},
		{"type P struct { x int }\nfunc main() { var m map<string, P>\nm[\"a\"] += 1 }", "operator + cannot be applied to P and constant"},
		{"func main() { m := make(map<string, int>) }", "create a map with var m map<string, int>: it starts empty"},
		{"func main() { var m map<string, int>\nfor k, k := range m {} }", "'k' is already declared in this block"},
		{"func main() { var m map<string, int>\nvar n map<string, string>\nif m == n {} }", "cannot compare map<string, int> and map<string, string> with =="},
		{"type map struct { x int }\nfunc main() {}", "'map' is a reserved name"},
		// time
		{"func main() { println(time.nowNano()) }", "function time.nowNano is private: it can only be used in module time"},
		{"func main() { time.sleep(1.5) }", "cannot use a value of type float as int"},
		{"func main() { var t time.Time = time.now()\nx := t.format(1) }", "cannot use an integer constant as string"},
		// sorting
		{"type P struct { x int }\ntype Q struct { x int }\nfunc (q Q) less(r Q) int { return 0 }\nfunc lt(a, b int) bool { return a < b }\nfunc main() { a := []P{}\na.sort() }", "P has no natural order: pass a comparison, a.sort(f) with f a func(a, b P) bool, or give P a method less(other P) bool"},
		{"type P struct { x int }\ntype Q struct { x int }\nfunc (q Q) less(r Q) int { return 0 }\nfunc lt(a, b int) bool { return a < b }\nfunc main() { a := []Q{}\na.sort() }", "Q.less must have the form less(other Q) bool to use a.sort()"},
		{"type P struct { x int }\ntype Q struct { x int }\nfunc (q Q) less(r Q) int { return 0 }\nfunc lt(a, b int) bool { return a < b }\nfunc main() { a := []string{}\na.sort(lt) }", "sort expects a comparison func(string, string) bool (is a less than b?), not func(int, int) bool"},
		{"type P struct { x int }\ntype Q struct { x int }\nfunc (q Q) less(r Q) int { return 0 }\nfunc lt(a, b int) bool { return a < b }\nfunc main() { a := []int{}\na.sort(1) }", "sort expects a comparison func(int, int) bool and/or a bool (stable), not a number"},
		{"type P struct { x int }\ntype Q struct { x int }\nfunc (q Q) less(r Q) int { return 0 }\nfunc lt(a, b int) bool { return a < b }\nfunc main() { a := []int{}\na.sort(lt, true, true) }", "sort expects at most two arguments: a.sort(), a.sort(f), a.sort(stable) or a.sort(f, stable)"},
		{"type P struct { x int }\ntype Q struct { x int }\nfunc (q Q) less(r Q) int { return 0 }\nfunc lt(a, b int) bool { return a < b }\nfunc main() { a := []int{}\na.sort(true, lt) }", "the comparison comes first: a.sort(f, true)"},
		{"type P struct { x int }\ntype Q struct { x int }\nfunc (q Q) less(r Q) int { return 0 }\nfunc lt(a, b int) bool { return a < b }\nfunc main() { a := []bool{}\na.sort() }", "bool has no natural order: pass a comparison, a.sort(f) with f a func(a, b bool) bool"},
		// the module conv is gone: its functions are in strings
		{"func main() { println(conv.itoa(3)) }", "the module conv is no more: itoa, atoi, utoa, atou, ftoa and atof are in strings now (strings.itoa(n), strings.atoi(s))"},
		// sorting a map
		{"type P struct { x int }\nfunc main() { m := map<P, int>{}\nm.sort() }", "P has no natural order: pass a comparison, a.sort(f) with f a func(a, b P) bool, or give P a method less(other P) bool (in map<P, int>.sort)"},
		{"func main() { m := map<string, int>{}\nm.sort(1, 2) }", "sort of a map takes no argument (the order of the keys) or one: a function less(a, b K) bool"},
		{"func main() { m := map<string, int>{}\nm.sort(func(a, b int) bool { return a < b }) }", "cannot use a value of type func(int, int) bool as func(string, string) bool"},
		{"func main() { m := map<string, int>{}\nm.sortByValue(1, 2) }", "sortByValue of a map takes no argument (the order of the values) or one: a function less(a, b V) bool"},
		{"type P struct { x int }\nfunc main() { m := map<string, P>{}\nm.sortByValue() }", "the values of map<string, P> have no natural order: use m.sortByValue(f) with f a func(a, b P) bool, or give P a method less(other P) bool"},
		{"func main() { m := map<string, bool>{}\nm.sortByValue() }", "the values of map<string, bool> have no natural order: use m.sortByValue(f) with f a func(a, b bool) bool"},
		{"const C = map<string, int>{\"a\": 1}\nfunc main() { C.sort() }", "'C' is a constant and cannot change"},
		{"type P struct { x int }\ntype Q struct { x int }\nfunc (q Q) less(r Q) int { return 0 }\nfunc lt(a, b int) bool { return a < b }\nfunc main() { s := \"abc\"\ns.sort() }", "a string has no method 'sort' (available: len, size)"},
		// function values
		{"func double(x int) int { return x * 2 }\nfunc txt(s string) string { return s }\ntype P struct { x int }\nfunc (p P) m() int { return p.x }\nfunc main() { var f func(int) int }", "f has no default value (a function value always is a function; there is no nil); give it a value: var f func(int) int = ..., or use Option<func(int) int>"},
		{"func double(x int) int { return x * 2 }\nfunc txt(s string) string { return s }\ntype P struct { x int }\nfunc (p P) m() int { return p.x }\nfunc main() { var f func(int) int = txt }", "cannot use a value of type func(string) string as func(int) int"},
		{"func double(x int) int { return x * 2 }\nfunc txt(s string) string { return s }\ntype P struct { x int }\nfunc (p P) m() int { return p.x }\nfunc main() { f := double\nf(\"x\") }", "cannot use a value of type string as int"},
		{"func double(x int) int { return x * 2 }\nfunc txt(s string) string { return s }\ntype P struct { x int }\nfunc (p P) m() int { return p.x }\nfunc main() { f := double\nf(1, 2) }", "this func(int) int expects 1 argument(s), got 2"},
		{"func double(x int) int { return x * 2 }\nfunc txt(s string) string { return s }\ntype P struct { x int }\nfunc (p P) m() int { return p.x }\nfunc main() { x := 1\nx(2) }", "'x' is a variable, not a function"},
		{"func double(x int) int { return x * 2 }\nfunc txt(s string) string { return s }\ntype P struct { x int }\nfunc (p P) m() int { return p.x }\nfunc main() { a := []int{1}\na[0](2) }", "int is not a function and cannot be called"},
		{"func double(x int) int { return x * 2 }\nfunc txt(s string) string { return s }\ntype P struct { x int }\nfunc (p P) m() int { return p.x }\nfunc main() { p := P{}\nf := p.mm }", "P has no field 'mm'"},
		{"func double(x int) int { return x * 2 }\nfunc txt(s string) string { return s }\ntype P struct { x int }\nfunc (p P) m() int { return p.x }\nfunc main() { f := double\ng := double\nif f == g {} }", "cannot compare func(int) int and func(int) int with =="},
		{"func double(x int) int { return x * 2 }\nfunc txt(s string) string { return s }\ntype P struct { x int }\nfunc (p P) m() int { return p.x }\nfunc main() { a := make([]func(int) int, 2) }", "make([]func(int) int, n) is not possible: func(int) int has no default value; start with []func(int) int{} and use append"},
		{"func double(x int) int { return x * 2 }\nfunc txt(s string) string { return s }\ntype P struct { x int }\nfunc (p P) m() int { return p.x }\ntype K struct { f func() }\nfunc main() { k := K{} }", "field 'f' of K must be given a value: func() has no default value"},
		{"func double(x int) int { return x * 2 }\nfunc txt(s string) string { return s }\ntype P struct { x int }\nfunc (p P) m() int { return p.x }\nfunc main() { f := strings.isFloat }", "function strings.isFloat is private: it can only be used in module strings"},
		{"func double(x int) int { return x * 2 }\nfunc txt(s string) string { return s }\ntype P struct { x int }\nfunc (p P) m() int { return p.x }\nfunc main() { c := make(chan func()) }", "chan func() is not possible: <-c on a closed channel gives the default value, and func() has none; use chan Option<func()>"},
		{"func double(x int) int { return x * 2 }\nfunc txt(s string) string { return s }\ntype P struct { x int }\nfunc (p P) m() int { return p.x }\nfunc main() { var f func(int) int = double\nx := f(1) + \"a\" }", "+ on a string works with a string or char, not with int and string"},
		// interfaces
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var v V }", "v has no default value (an interface always points to an object; there is no nil); give it a value: var v V = ..., or use Option<V>"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var v V = B{} }", "B does not implement interface V: method B.f does not have the form f() int"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var v V = C{} }", "C does not implement interface V: C has no method f() int"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var v V = 5 }", "cannot use an integer constant as V"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var v V = A{}\nprintln(v.x) }", "an interface has no fields: V only has methods (get the concrete type with a type switch or x.(T))"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var v V = A{}\nv.g() }", "interface V has no method 'g'"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var v V = A{}\nv.f(1) }", "V.f expects 0 argument(s), got 1"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var v V = A{}\nx := v.(C) }", "C does not implement V, so a V can never be a C: C has no method f() int"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var v V = A{}\nx := v.(type) }", "x.(type) is only possible in a switch: switch v := x.(type) { case T: ... }"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { a := A{}\nx := a.(A) }", "x.(T) only works on an interface, not on A"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var v V = A{}\nswitch x := v.(type) {\ncase C:\n} }", "C does not implement V, so this case can never match: C has no method f() int"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var v V = A{}\nswitch x := v.(type) {\ncase A:\ncase A:\n} }", "type A occurs twice in this switch"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var v V = A{}\nswitch x := v.(type) {\ncase 1:\n} }", "a case in a type switch is followed by a type: case Circle:"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { x := 1\nswitch x.(type) {\n} }", "a type switch works on an interface, not on int"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\ntype P struct { v V }\nfunc main() { var p P }", "p has no default value (field 'v' is a V); give it a value: var p P = ..., or use Option<P>"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\ntype P struct { v V }\nfunc main() { p := P{} }", "field 'v' of P must be given a value: V has no default value"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { a := make([]V, 3) }", "make([]V, n) is not possible: V has no default value; start with []V{} and use append"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { c := make(chan V) }", "chan V is not possible: <-c on a closed channel gives the default value, and V has none; use chan Option<V>"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { l := make(link V) }", "link V is not possible: <-l on a closed link gives the default value, and V has none; use link Option<V>"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var r Result<V, string> }", "r has no default value (the default value would be Ok(default value of V)); give it a value: var r Result<V, string> = ..., or use Option<Result<V, string>>"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\ntype W interface { f() int\n g() }\nfunc main() { var v V = A{}\nvar w W = v }", "V does not fit in W: V has no method g()"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\ntype Q interface { f()\n f() }\nfunc main() {}", "method 'f' occurs twice in interface Q"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var v V = A{}\nif v == 3 {} }", "cannot compare V and constant with =="},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc main() { var v V = A{}\nvar c C\nif v == c {} }", "cannot compare V and C with =="},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc (v V) g() {}\nfunc main() {}", "a method belongs to a struct; V is not a struct"},
		{"type V interface {\n\tf() int\n}\ntype A struct { x int }\nfunc (a A) f() int { return a.x }\ntype B struct { x int }\nfunc (b B) f() string { return \"b\" }\ntype C struct { y int }\nfunc V() {}\nfunc main() {}", "'V' is already a type"},
		// array and map literals
		{"func main() { m := map<string, int>{\"a\": 1, \"b\": 2, \"a\": 3} }", "key \"a\" occurs twice in this map literal"},
		{"const k = 'a'\nfunc main() { m := map<char, int>{k: 1, 'a': 2} }", "key 'a' occurs twice in this map literal"},
		{"func main() { a := []int{1, \"x\"} }", "cannot use a value of type string as int"},
		{"func main() { x := {1, 2} }", "{...} without a type is only allowed as an element of a literal or as the value of a struct field; write the type before it, like []int{1, 2}"},
		{"func main() { a := []int{1: 2} }", "an array literal holds only values: []T{a, b, c}"},
		{"func main() { m := map<string, int>{\"a\": 1, 2} }", "in a map literal every value has a key: map<K, V>{k: v, ...}"},
		{"func main() { a := [][]int{{1}, {\"x\"}} }", "cannot use a value of type string as int"},
		{"func main() { a := [][]int{{1: 2}} }", "an array literal holds only values: {a, b, c}"},
		{"func main() { a := []map<string, int>{{1}} }", "in a map literal every value has a key: {k: v, ...}"},
		{"type P struct { x int }\nfunc main() { a := []P{{1}} }", "in a struct literal every value has a field name: {field: value, ...}"},
		{"type P struct { x int }\nfunc main() { a := []P{{y: 1}} }", "P has no field 'y'"},
		{"type P struct { x int }\nfunc main() { p := P{x: {1}} }", "{...} cannot be a int"},
		{"func main() { a := []int{{1}} }", "{...} cannot be a int"},
		{"func main() { var b []byte = []byte{1, 300} }", "constant 300 does not fit in a byte (0..255)"},
		{"func main() { m := map<string, int>{{1}: 2} }", "{...} is not a string: only a struct key can be written as {...}"},
		{"func main() { m := map<string, int> }", "a type cannot be used as a value; did you mean a map literal map<K, V>{k: v, ...}?"},
		{"func main() { a := []int\n}", "a type cannot be used as a value; did you mean an array literal []T{...} or a conversion like []byte(s)?"},
		// bit operators
		{"func main() { x := 1.5 & 2 }", "operator & works on int, uint and byte, not on float and constant"},
		{"func main() { x := 1.5\nx <<= 1 }", "operator << works on int, uint and byte, not on float and constant"},
		{"func main() { x := ^1.5 }", "operator ^ works on int, uint and byte, not on float"},
		{"func main() { x := true | false }", "operator | works on int, uint and byte, not on bool and bool"},
		{"func main() { x := 1 << -1 }", "negative shift count -1"},
		{"const n = -2\nfunc main() { x := 3\nx >>= n }", "negative shift count -2"},
		{"func main() { var b byte = 1\nvar i int = 2\nx := b & i }", "mismatched types: byte & int"},
		{"func main() { var b byte = 1 << 8 }", "constant 256 does not fit in a byte (0..255)"},
		{"func main() { break }", "'break' outside a for loop"},
		{"func f() int { for { break } }\nfunc main() {}", "function 'f' is missing a return at the end"},
		{"func main() { var a byte; var i int; if a < i { } }", "mismatched types: byte < int"},
		{"type P struct { x int }\nfunc main() { p := P{x: 1}; if p == 3 { } }", "cannot compare P and constant with =="},
		{"func main() { for i := 0; i < 3; j := 1 { } }", "the post statement of a for loop cannot be a declaration"},
		{"func main() { var b bool = 1 }", "cannot use an integer constant as bool"},
		{"func main() { x := true; x++ }", "operator + cannot be applied to bool and constant"},
		{"func main() { println(1 < 2 < 3) }", "operator < cannot be applied to bool and constant"},

		// nil no longer exists
		{"func main() { x := nil }", "cgr has no nil: use Option<T> and None for a value that may be absent"},
		{"type P struct { x int }\nfunc main() { var p P; if p == nil { } }", "cgr has no nil: use Option<T> and None for a value that may be absent"},

		// every variable gets a default value, so a struct cannot contain itself without Option
		{"type Node struct { next Node }\nfunc main() {}", "type Node contains itself through field 'next' without an Option: its default value would be infinitely large; make the field an Option<Node>"},
		{"type A struct { b B }\ntype B struct { a A }\nfunc main() {}", "type A contains itself through field 'a' without an Option: its default value would be infinitely large; make the field an Option<A>"},
		{"type A struct { r Result<A, int> }\nfunc main() {}", "type A contains itself through field 'r' without an Option: its default value would be infinitely large; make the field an Option<A>"},
		{"type E enum {\n\tAdd(a, b E)\n\tNum(n int)\n}\nfunc main() {}", "E.Add cannot contain E (that default would be infinitely large): put a variant that does not contain it first (here Num), or a placeholder without fields such as Dummy"},
		{"type T enum {\n\tA(x T)\n\tB(y T)\n}\nfunc main() {}", "T.A cannot contain T (that default would be infinitely large): put a placeholder variant without fields first, such as Dummy, or make the field an Option<T>"},

		// Option and Result
		{"func main() { x := None }", "cannot infer the type of None: use it where the Option type is known (for example `var x Option<int> = None` or `return None`)"},
		{"func main() { x := Ok(2) }", "cannot infer the Result type of Ok: use it where the type is known (for example in a return or in `var r Result<int, []byte> = ...`)"},
		{"func main() { var o Option<Option<int>> }", "Option<Option<int>> is not supported"},
		{"func main() { var a Option<func()> = None; if a == None { } }", "Option<func()> cannot be compared with ==: the values in it cannot be compared; use a switch"},
		{"func main() { var a Option<int>; var b Option<string>; if a == b { } }", "cannot compare Option<int> and Option<string> with =="},
		{"func main() { r := strings.atoi(\"1\")\nprintln(r.value()) }", "type Result<int, string> has no method 'value' (available: isOk, isErr, ok, err, or)"},
		{"func f() int {\n\treturn strings.atoi(\"1\") else {\n\t\tprintln(1)\n\t}\n}\nfunc main() {}", "the else block of return ... else { must leave"},
		{"func main() { x := 1\nx = \"s\" else { } }", "x = ... else { needs an Option or a Result, not string"},
		{"func main() { s := \"\\xff\" }", "\\xff is not a character on its own (strings are UTF-8): write \\u{ff}"},
		{"func main() { s := \"\\u{d800}\" }", "is not a valid code point"},
		{"func main() { var o Option<int> = Some(1); println(o.x) }", "type Option<int> has no fields: unpack the value with a switch or the ? operator"},
		{"func main() { var o Option<int> = Some(true) }", "cannot use a value of type bool as int"},

		// switch on Option and Result: complete and without duplicate or wrong patterns
		{"func main() { var x Option<int> = Some(1); switch x { case Some(v): println(v) } }", "the switch is not complete: pattern None is missing (or add a default)"},
		{"func main() { var x Option<int> = Some(1); switch x { case Some(v): println(v)\ncase Some(w): println(w)\ncase None: } }", "pattern Some occurs twice"},
		{"func main() { var x Option<int> = Some(1); switch x { case Ok(v): println(v)\ncase None: } }", "invalid pattern for Option<int>: use Some(name) and None"},
		{"func main() { var x Option<int> = Some(1); switch x { case Some(v), None: println(1) } }", "with an Option or Result every case has exactly one pattern"},
		{"func main() { switch 1 { case 1: println(1)\ncase 1: println(2) } }", "value 1 occurs twice in this switch"},
		{"func main() { var x int = 1; switch x { case x: } }", "a case value must be a constant (a literal or const)"},
		{"func main() { var f double; }", "unknown type 'double'"},

		// float
		{"func main() { var f float = 1.5; var i int = 2; println(f * i) }", "mismatched types: float * int"},
		{"func main() { var i int = 1.5 }", "cannot use a value of type float as int"},
		{"func main() { var b byte = 2.0 }", "cannot use a value of type float as byte"},
		{"func main() { f := 7.5; println(f % 2) }", "operator % cannot be applied to float"},
		{"func main() { f := 7.5; f %= 2.0 }", "operator % cannot be applied to float"},
		{"func main() { f := 1.5; switch f { case 1: } }", "switch works on Option, Result, int, uint, byte, char, bool and string, not on float"},
		{"func main() { b := make([]byte, 4); println(b[1.0]) }", "index/length must be an integer, not float"},
		{"func main() { println(float(true)) }", "cannot convert bool to float"},
		{"func main() { println(1e400) }", "invalid or too large float 1e400"},
		{"func main() { var i int = .9 }", "cannot use a value of type float as int"},
		{"func main() { var x float = 1.5; x = x / 0 }", "division by constant zero"},
		{"func float() {}\nfunc main() {}", "'float' is a reserved name"},

		// arrays
		{"func main() { var a [5]int }", "an array has no fixed length: write []T, optionally with an expected size in the declaration (var a []int(100))"},
		{"func main() { var a []int; a.append(1.5) }", "cannot use a value of type float as int"},
		{"func main() { x := 5; x.append(1) }", "type int has no methods"},
		{"func main() { var a []int; a.append() }", "append expects at least one value: a.append(x)"},
		{"func main() { var a []int; var b []float; a.append(b) }", "append on []int expects a int or a []int, not []float"},
		{"func main() { var a [][]int; var b [][][]int; a.append(b) }", "append on [][]int expects a []int or a [][]int, not [][][]int"},
		// len, size and append are methods; the old function form gives a hint
		{"func main() { var a []int; println(len(a)) }", "len is a method of strings and arrays: write x.len(...)"},
		{"func main() { var a []int; append(a, 1) }", "append is a method of strings and arrays: write x.append(...)"},
		{"func main() { println(size(\"a\")) }", "size is a method of strings and arrays: write x.size(...)"},
		{"func main() { var a []int; n := a.len }", "'len' is a method of []int: call it with len()"},
		{"func main() { var a []int; println(a.len(1)) }", "len takes no arguments"},
		{"func main() { println(\"ab\".length()) }", "a string has no method 'length' (available: len, size)"},
		{"func main() { var a []int; a.push(1) }", "an array has no method 'push' (available: len, size, append, pop, truncate, sort, shuffle, join, contains, index, count, equals, reverse, sum, min, max, unique, toSet)"},
		{"type P struct { x int }\nfunc main() { var a []P; println(a.size()) }", "size is not available on []P: the elements are references, and the size of what they point to is not well defined (objects can be shared); use len()"},
		{"func main() { var a []string; println(a.size()) }", "size is not available on []string: the elements are references, and the size of what they point to is not well defined (objects can be shared); use len()"},
		{"func main() { var a []int(10) = make([]int, 2) }", "an expected size cannot be combined with an initial value: write `var a []int(n)` without `= ...`"},
		{"func main() { var a []int(1.5) }", "index/length must be an integer, not float"},
		{"func main() { var a []int(-1) }", "index/length must not be negative"},
		{"func main() { var a []int; println(a[1.0]) }", "index/length must be an integer, not float"},
		{"func main() { x := make(int, 3) }", "make works with an array ([]T), a channel (chan T) or a link (link T), not with int"},
		{"func main() { println(5.len()) }", "type constant has no methods"},
		{"func main() { var a []int; var b []float; if a == b { } }", "cannot compare []int and []float with =="},
		{"func main() { x := 5; println(x[0]) }", "indexing only works on an array or string, not on int"},
		{"func main() { var a []int; var b []byte = a }", "cannot use a value of type []int as []byte"},

		// methods
		{"func (x int) f() {}\nfunc main() {}", "a method belongs to a struct; int is not a struct"},
		{"type P struct { x int }\nfunc (p Option<P>) f() {}\nfunc main() {}", "a method belongs to a struct; Option<P> is not a struct"},
		{"type P struct { x int }\nfunc (p P) x() {}\nfunc main() {}", "P already has a field 'x': a method cannot have that name"},
		{"type P struct { x int }\nfunc (p P) f() {}\nfunc (q P) f() {}\nfunc main() {}", "method P.f is already declared"},
		{"type P struct { x int }\nfunc main() { var p P; p.g() }", "P has no method 'g'"},
		{"type P struct { x int }\nfunc main() { var p P; p.x() }", "'x' is a field of P, not a method"},
		{"type P struct { x int }\nfunc (p P) f() int { return 1 }\nfunc main() { var p P; var g func() string = p.f }", "cannot use a value of type func() int as func() string"},
		{"type P struct { x int }\nfunc (p P) f(a int) {}\nfunc main() { var p P; p.f() }", "P.f expects 1 argument(s), got 0"},
		{"type P struct { x int }\nfunc (p P) f(a int) {}\nfunc main() { var p P; p.f(true) }", "cannot use a value of type bool as int"},
		{"type P struct { x int }\nfunc (p P) f() {}\nfunc main() { var o Option<P>; o.f() }", "type Option<P> has no method 'f' (available: isSome, isNone, or); unpack the value with a switch or the ? operator"},
		{"func main() { x := 5; x.f() }", "type int has no methods"},
		{"type P struct { x int }\nfunc (p P) f() int { }\nfunc main() {}", "function 'P.f' is missing a return at the end"},
		{"type P struct { x int }\nfunc (p P) f() {}\nfunc main() { f() }", "unknown function 'f'"},
		{"type P struct { x int }\nfunc () f() {}\nfunc main() {}", "a method needs a receiver: func (p P) name(...)"},
		{"type P struct { x int }\nfunc (P) f() {}\nfunc main() {}", "the receiver needs a name and a type: func (p P) name(...)"},

		// strings and chars
		{"func main() { s := \"ab\"; s[0] = 'x' }", "a string is immutable: s[i] = c is not possible; make a new string (for example with +)"},
		{"func main() { s := \"ab\"; s.append('x') }", "a string is immutable: use s = s + t (or s += c) instead of append"},
		{"func main() { var b []byte = \"x\" }", "cannot use a value of type string as []byte"},
		{"func main() { c := 'ab' }", "a character literal between '' holds exactly one character; use \" \" for a string"},
		{"func main() { c := '' }", "empty character literal ''"},
		{"func main() { c := 'a' + 1 }", "operator + cannot be applied to char and constant"},
		{"func main() { s := \"a\" + 1 }", "+ on a string works with a string or char, not with string and constant"},
		{"func main() { s := \"a\" - \"b\" }", "operator - cannot be applied to string and string"},
		{"func main() { var o Option<string>; println(o.size()) }", "type Option<string> has no method 'size' (available: isSome, isNone, or)"},
		{"func main() { a := []int(\"a\") }", "cannot convert string to []int (possible: []byte(s) and []char(s) of a string)"},
		{"func main() { s := string(5) }", "cannot convert constant to string (possible: a char, []byte or []char)"},
		{"func main() { c := char(1.5) }", "cannot convert float to char (possible: an int or byte)"},
		{"func main() { f := float('a') }", "cannot convert char to float"},
		{"func main() { var c char = 65 }", "cannot use an integer constant as char"},
		{"func main() { for i, c := range 5 { } }", "range works on a string, array, map, channel or link, or on a value with a method next() Option<T> or iter() (an iterator), or a func() Option<T>; not on int"},
		{"func main() { for x, x := range \"a\" { } }", "'x' is already declared in this block"},
		{"func main() { for range \"a\" { } }", "write for x := range a (the values) or for i, x := range a (position and value)"},
		{"func main() { switch 'a' { case 'a': println(1)\ncase 'a': println(2) } }", "character 'a' occurs twice in this switch"},
		{"func main() { s := \"a\"; if s == 'a' { } }", "cannot compare string and char with =="},
		{"func string() {}\nfunc main() {}", "'string' is a reserved name"},
		{"func main() { s := \"\\q\" }", "unknown escape sequence \\q"},

		// coroutines and channels
		{"func main() { x := 5; x <- 1 }", "sending with <- only works on a channel or link, not on int"},
		{"func main() { x := 5; println(<-x) }", "receiving with <- only works on a channel or link, not on int"},
		{"func main() { c := make(chan int); c <- 1.5 }", "cannot use a value of type float as int"},
		{"func main() { c := make(chan int); var s string = <-c }", "cannot use a value of type int as string"},
		{"func main() { run println(1) }", "run works with a function or method of the program, not with a builtin"},
		{"func main() { run 5 }", "run must be followed by a call: run f(...)"},
		{"func f() {}\nfunc main() { run f }", "run must be followed by a call: run f(...)"},
		{"func main() { c := make(chan int); for i, v := range c { } }", "range over a channel gives one value: for v := range c"},
		{"func main() { c := make(chan int); c.push(1) }", "a channel has no method 'push' (available: len, close)"},
		{"func main() { c := make(chan int); c.close(1) }", "close takes no arguments"},
		{"func main() { var a []int = make([]int) }", "make([]int, n) needs a length"},
		{"func main() { c := make(chan int, 1.5) }", "index/length must be an integer, not float"},
		{"func main() { yield(1) }", "yield expects 0 argument(s), got 1"},
		{"func main() { c := make(chan int); d := make(chan float); if c == d { } }", "cannot compare chan int and chan float with =="},
		{"func main() { c := make(chan int); c }", "expression is not used"},
		{"func chan() {}\nfunc main() {}", "'chan' is a reserved name"},

		// select
		{"func main() { x := 5; select { case <-x: } }", "a case in select works with a channel or link, not with int"},
		{"func main() { x := 5; select { case v := <-x: } }", "a case in select works with a channel or link, not with int"},
		{"func main() { x := 5; select { case x <- 1: } }", "a case in select works with a channel or link, not with int"},
		{"func main() { c := make(chan int); select { case c <- \"a\": } }", "cannot use a value of type string as int"},
		{"func main() { c := make(chan int); select { case v := 5: } }", "a case in select is a receive (<-c, v := <-c, v, ok := <-c) or a send (c <- v)"},
		{"func main() { c := make(chan int); select { case c: } }", "a case in select is a receive (<-c, v := <-c, v, ok := <-c) or a send (c <- v)"},
		{"func main() { c := make(chan int); select { default:\ndefault: } }", "a select can have only one default"},
		{"func main() { c := make(chan int); select { case v := <-c: s := v + \"x\" } }", "+ on a string works with a string or char, not with int and string"},
		{"func main() { c := make(chan int); select { case v, ok := <-c: x := ok + 1 } }", "operator + cannot be applied to bool and constant"},
		{"func main() { c := make(chan int); select { case <-c: break } }", "'break' outside a for loop"},
		{"func f(c chan int) int { select { case v := <-c: return v\ndefault: } }\nfunc main() {}", "function 'f' is missing a return at the end"},
		{"func select() {}\nfunc main() {}", "expected 'name', got 'select'"},

		// workers and links
		{"func main() { l := make(link chan int) }", "link chan int is not possible: a value sent over a link is copied to another worker, and chan int belongs to one worker"},
		{"type P struct { c chan int }\nfunc main() { l := make(link P) }", "link P is not possible: a value sent over a link is copied to another worker, and field 'c' of P: chan int belongs to one worker"},
		{"type P struct { c []Option<chan int> }\nfunc main() { l := make(link []P) }", "link []P is not possible: a value sent over a link is copied to another worker, and field 'c' of P: chan int belongs to one worker"},
		{"func f(c chan int) {}\nfunc main() { worker f(make(chan int)) }", "this argument cannot go to a worker: it is copied, and chan int belongs to one worker; use a link"},
		{"type P struct { c chan int }\nfunc (p P) m() {}\nfunc main() { var p P; worker p.m() }", "this argument cannot go to a worker: it is copied, and field 'c' of P: chan int belongs to one worker; use a link"},
		{"func main() { worker println(1) }", "worker works with a function or method of the program, not with a builtin"},
		{"func main() { worker 5 }", "worker must be followed by a call: worker f(...)"},
		{"func main() { a := make(link int); b := make(link int); if a == b { } }", "links cannot be compared with == (a link has its own handle in every worker)"},
		{"func main() { a := make(link int); a.push(1) }", "a link has no method 'push' (available: len, close)"},
		{"func main() { a := make(link int); a <- 1.5 }", "cannot use a value of type float as int"},
		{"func link() {}\nfunc main() {}", "'link' is a reserved name"},
		{"func worker() {}\nfunc main() {}", "expected 'name', got 'worker'"},

		// defer
		{"func main() { defer 5 }", "defer must be followed by a call: defer f(...)"},
		{"func f() {}\nfunc main() { defer f }", "defer must be followed by a call: defer f(...)"},
		{"func main() { var a []int; defer a.append(1) }", "defer works with a function or method of the program, print/println or x.close(), not with append"},
		{"func main() { var a []int; defer a.len() }", "defer works with a function or method of the program, print/println or x.close(), not with len"},
		{"func main() { defer yield() }", "defer works with a function or method of the program, print/println or x.close(), not with yield"},
		{"func main() { defer int(5) }", "defer works with a function or method of the program, print/println or x.close(), not with int"},
		{"func f(x int) {}\nfunc main() { defer f(\"a\") }", "cannot use a value of type string as int"},
		{"func defer() {}\nfunc main() {}", "expected 'name', got 'defer'"},

		// the ? operator
		{"func f() int { x := Some(1)?\nreturn x }\nfunc main() {}", "the ? operator on an Option can only be used in a function that returns an Option itself (this one returns int)"},
		{"func f() Result<int, int> { var o Option<int> = None\nx := o?\nreturn Ok(x) }\nfunc main() {}", "the ? operator on an Option can only be used in a function that returns an Option itself (this one returns Result<int, int>)"},
		{"func g() Result<int, []byte> { return Ok(1) }\nfunc f() Result<int, int> { x := g()?\nreturn Ok(x) }\nfunc main() {}", "the ? operator on Result<int, []byte> can only be used in a function that returns a Result with the same error type []byte (this one returns Result<int, int>)"},
		{"func f() Option<int> { x := 5?\nreturn Some(x) }\nfunc main() {}", "the ? operator only works on Option and Result, not on constant"},
		// operators on bigint.Int
		{"func main() { a := bigint.of(1)\nprintln(a + 1.5) }", "operator + cannot combine bigint.Int with float (bigint.Int.add takes a bigint.Int; an int works: it becomes of(n))"},
		{"func main() { a := bigint.of(1)\nprintln(a & 1) }", "operator & is not defined on bigint.Int"},
		{"func main() { a := bigint.of(1)\na <<= 1 }", "operator <<= is not defined on bigint.Int"},
		{"func main() { a := bigint.of(1)\nprintln(a + \"x\") }", "operator + cannot combine bigint.Int with string"},
		// enums
		{"type Shape enum {\n\tCircle(r float)\n\tRect(w, h float)\n\tEmpty\n}\nfunc main() { println(Shape.Square) }", "enum Shape has no variant 'Square' (variants: Circle, Rect, Empty)"},
		{"type Shape enum {\n\tCircle(r float)\n\tRect(w, h float)\n\tEmpty\n}\nfunc main() { println(Shape.Circle(1.0, 2.0)) }", "Shape.Circle has 1 field(s): Shape.Circle(r float), got 2 value(s)"},
		{"type Shape enum {\n\tCircle(r float)\n\tRect(w, h float)\n\tEmpty\n}\nfunc main() { s := Shape.Empty\nswitch s {\ncase Circle(r):\nprintln(r)\n} }", "the switch on Shape is not complete: Rect, Empty are missing (or add a default)"},
		{"type Shape enum {\n\tCircle(r float)\n\tRect(w, h float)\n\tEmpty\n}\nfunc main() { s := Shape.Empty\nswitch s {\ncase Rect(w):\nprintln(w)\ndefault:\n} }", "Rect has 2 field(s), so the pattern has 2 name(s)"},
		{"type Shape enum {\n\tCircle(r float)\n\tRect(w, h float)\n\tEmpty\n}\nfunc main() { s := Shape.Empty\nswitch s {\ncase Circle(r), Empty:\nprintln(r)\ndefault:\n} }", "a case with several variants cannot bind names"},
		{"type Shape enum {\n\tCircle(r float)\n\tRect(w, h float)\n\tEmpty\n}\nfunc main() { s := Shape.Empty\nprintln(s._tag) }", "enum Shape has no fields: unpack the variants with a switch"},
		{"type Shape enum {\n\tCircle(r float)\n\tRect(w, h float)\n\tEmpty\n}\nfunc main() { println(Shape{}) }", "Shape is an enum: make a value with Shape.Circle(r float)"},
		{"type Shape enum {\n\tCircle(r float)\n\tRect(w, h float)\n\tEmpty\n}\nfunc main() { s := Shape.Empty\nswitch s {\ncase Empty, Empty:\ndefault:\n} }", "variant Empty occurs twice in this switch"},
		{"type List enum {\n\tCons(head int, tail List)\n\tNil\n}\nfunc main() {}", "the first variant of an enum is its default value"},
		{"type E enum {\n}\nfunc main() {}", "an enum needs at least one variant"},
		{"type E<T> enum {\n\tA\n\tB(x T)\n}\nfunc main() { e := E.A }", "E is generic: give the type arguments, like E<T>.A (or use it where the type is known)"},
		{"type E enum {\n\tA\n\tB(f func())\n}\nfunc main() { println(json.encode(E.A)) }", "func() cannot be converted to JSON (field f of E.B)"},
		{"func f() chan int { return make(chan int) }\nfunc main() { d := worker f() }", "the result of this worker cannot come back"},
		{"type It struct { n int }\nfunc (i It) next() int { return 1 }\nfunc main() { it := It{}\nfor x := range it { } }", "range works on a string"},
		{"type Shape enum {\n\tCircle(r float)\n\tRect(w, h float)\n\tEmpty\n}\nfunc f(s Shape) int { switch s {\ncase Circle(_):\nreturn 1\ncase Rect(_, _):\nreturn 2\n} }\nfunc main() {}", "the switch on Shape is not complete: Empty is missing"},
		// strings over several lines
		{"func main() { x := \"\"\"abc\n\"\"\"\nprintln(x) }", "after an opening \"\"\" the text starts on the next line"},
		{"func main() {\n\tx := \"\"\"\n\t\ta\n\tb\n\t\t\"\"\"\n\tprintln(x)\n}", "4:1: this line of the string is indented less than its closing \"\"\""},
		{"func main() {\n\tx := \"\"\"\n\t\ta\n}", "unterminated string: the closing \"\"\" is missing"},
		{"func main() {\n\tx := \"\"\"\n\t\ta \\q\n\t\t\"\"\"\n\tprintln(x)\n}", "unknown escape sequence \\q"},
		// fmt.printf and fmt.sprintf: the format is checked against the arguments
		{"import \"fmt\"\nfunc main() { fmt.printf(\"%d\\n\", \"x\") }", "fmt.printf: %d needs an integer, not string (for string use %s or %q)"},
		{"import \"fmt\"\nfunc main() { fmt.printf(\"%d %d\\n\", 1) }", "fmt.printf: the format has 2 verb(s) but there are 1 argument(s)"},
		{"import \"fmt\"\nfunc main() { fmt.printf(\"%z\", 1) }", "fmt.printf: unknown verb %z"},
		// function literals (closures)
		{"func main() { f := func(x int) int { if x > 0 { return 1 } } }", "the function literal is missing a return at the end"},
		{"func main() { f := func(x int) int { return \"s\" } }", "cannot use a value of type string as int"},
		{"func main() { for { f := func() { break } } }", "'break' outside a for loop"},
		{"func main() { f := func(x int) int { return x }\nf(\"a\") }", "cannot use a value of type string as int"},
		{"func main() { f := func(x int) int { return x }\ng := func(x string) int { return 1 }\nf = g }", "cannot use a value of type func(string) int as func(int) int"},
		{"func main() { f := func() {}\nprintln(f == f) }", "cannot compare func() and func() with =="},
		{"func main() { f := func(x int) int\n}", "expected '{' (the body of the function)"},
		{"func main() { var f func(int) int }", "f has no default value (a function value always is a function; there is no nil)"},
		// panic
		{"func main() { panic(3) }", "panic expects a string (the message), not constant"},
		// several assignments in one statement
		{"func main() { a, b := 1 }", "2 names on the left need a tuple on the right"},
		{"func main() { a := 1; a, 3 = 1, 2 }", "this cannot be assigned to"},
		{"func main() { a, a := 1, 2 }", "'a' occurs twice on the left"},
		{"func main() { var a, b int = 1 }", "2 names but 1 values"},
		{"func main() { a := 1; b := \"x\"; a, b = b, a }", "cannot use a value of type string as int"},
		{"func main() { for i := 0; i < 3; i, j := 1, 2 { } }", "the post statement of a for loop cannot be a declaration"},
		{"func main() { a, b := 1, 2; a, b += 1, 2 }", "expected = or := after 2 names (a, b = 1, 2), got '+='"},
		// constraints of type parameters
		{"type P struct { x int }\nfunc max<T: Ordered>(a, b T) T { return a }\nfunc main() { max(P{}, P{}) }", "max: P does not satisfy the constraint T: Ordered: Ordered allows"},
		{"func half<T: Number>(x T) T { return x % 2 }\nfunc main() {}", "operator % cannot be applied to float (in half<float>: T: Number allows float)"},
		{"func f<T: Ordered>(x T) T { return -x }\nfunc main() {}", "operator - cannot be applied to char (in f<char>: T: Ordered allows char)"},
		{"type A<T: Number> struct { v T }\nfunc (a A<T>) half() T { return a.v % 2 }\nfunc main() {}", "(in A<float>.half: T: Number allows float)"},
		{"type Shape interface { area() float }\nfunc f<S: Shape>(s S) float { return s.area() }\nfunc main() { f(3) }", "f: int does not satisfy the constraint S: Shape: int has no methods, so it does not implement Shape"},
		{"func f<T: int | string>(x T) T { return x }\nfunc main() { f(true) }", "f: bool does not satisfy the constraint T: int | string: the allowed types are int, string"},
		{"type S<T: Key> struct { m map<T, int> }\nfunc main() { s := S<float>{} }", "S: float does not satisfy the constraint T: Key"},
		{"type N interface { int | float }\nfunc main() { var x N }", "N is a constraint (it lists types): it can only be used for a type parameter, as in func f<T: N>(x T)"},
		{"func main() { var x Ordered }", "Ordered is a constraint: it can only be used for a type parameter"},
		{"type N interface { int | float; f() }\nfunc main() {}", "interface N lists types and methods"},
		{"type A interface { B }\ntype B interface { A }\nfunc f<T: A>(x T) {}\nfunc main() {}", "constraint A contains itself"},
		{"func f<T, U: []T>(x T) {}\nfunc main() {}", "a constraint cannot use a type parameter (T)"},
		{"func f() int { return 1 }\nfunc main() { f() else { return } }", "f() else { needs a call that gives an Option or a Result, not int"},
		// sscanf / scanf
		{"func main() { x := 0; fmt.sscanf(\"1\", \"%d %d\", x) }", "fmt.sscanf: the format has 2 verb(s) but there are 1 variable(s)"},
		{"func main() { s := \"\"; fmt.sscanf(\"1\", \"%d\", s) }", "fmt.sscanf: %d cannot read into string"},
		{"const k = 3\nfunc main() { fmt.sscanf(\"1\", \"%d\", k) }", "'k' is a constant and cannot change"},
		{"func main() { x := 0; fmt.sscanf(\"1\", \"%5d\", x) }", "fmt.sscanf: flags, widths and precisions (%5d) are not supported when reading"},
		{"func main() { x := 0; f := \"%d\"; fmt.sscanf(\"1\", f, x) }", "the format of fmt.sscanf must be a constant"},
		{"func main() { x := 0; fmt.sscanf(\"1\", \"%d\", x + 1) }", "fmt.sscanf fills variables"},
		{"func main() { s := \"ab\"; fmt.sscanf(\"x\", \"%c\", s[0]) }", "fmt.sscanf cannot fill a map element or a character of a string"},
		{"func main() { x := 0; fmt.scanf(\"%q\", x) }", "fmt.scanf: "},
		{"import \"fmt\"\nfunc main() { f := \"%d\"\nfmt.printf(f, 1) }", "the format of fmt.printf must be a constant (a literal or const)"},
		{"import \"fmt\"\nfunc main() { fmt.printf(\"%*d\", 1) }", "the format takes 2 argument(s) (its verbs and *) but there are 1"},
		{"import \"fmt\"\nfunc main() { fmt.printf(\"%*d\", 1.5, 2) }", "a width or precision from the arguments (*) must be an int, not float"},
		{"import \"fmt\"\nfunc main() { fmt.printf(\"%[2]d\", 1, 2) }", "argument 1 is not used by the format"},
		{"import \"fmt\"\nfunc main() { fmt.printf(\"%[3]d\", 1) }", "the format uses argument 3 but there are 1 argument(s)"},
		{"import \"fmt\"\nfunc main() { fmt.printf(\"%[0]d\", 1) }", "an argument index is [n] with n from 1"},
		{"func main() { x := 0; fmt.sscanf(\"1\", \"%[1]d\", x) }", "* and [n] are not supported when reading"},
		{"import \"fmt\"\nfunc main() { var o Option<int> = None\nfmt.printf(\"%d\", o) }", "%d cannot format Option<int>; use %v, or unpack it first"},
		{"import \"fmt\"\ntype P struct { x int }\nfunc main() { fmt.printf(\"%d\", P{}) }", "%d cannot format P; use %v (or %+v with the field names)"},
		// the methods of arrays from the module slices
		{"func main() { fs := []func(){}\nprintln(fs.contains(main)) }", "contains: func() does not satisfy the constraint T: Comparable"},
		{"func main() { println(sameObject(\"a\", \"a\")) }", "sameObject compares two structs, arrays, maps, sets, channels, functions or interface values of the same type, not string and string"},
		{"func main() { println([]bool{true}.sum()) }", "sum: bool does not satisfy the constraint T: Number"},
		{"type P struct { x int }\nfunc main() { println([]P{}.max()) }", "max: P does not satisfy the constraint T: Ordered"},
		{"func main() { println([]int{1}.contains(\"x\")) }", "cannot use a value of type string as int"},
		{"func main() { println([]int{1}.index()) }", "index expects 1 argument(s), got 0"},
		{"const A = []int{1}\nfunc main() { A.reverse() }", "'A' is a constant and cannot change"},
		{"import \"fmt\"\nfunc main() { fmt.printf(\"100%\") }", "the format ends in the middle of a verb"},
		{"import \"fmt\"\nfunc main() { x := fmt.printf(\"a\") }", "expression has no value"},
		{"import \"fmt\"\nfunc main() { s := fmt.sprintf(\"%f\", 3)\nprintln(s) }", "%f needs a float, not int"},
		// pop, truncate, ord
		{"func main() { a := []Option<int>{}\nprintln(a.pop()) }", "pop is not available on []Option<int>"},
		{"func main() { a := []int{}\na.truncate() }", "truncate expects one argument, the new length"},
		{"func main() { a := []int{}\na.truncate(\"x\") }", "index/length must be an integer, not string"},
		{"func main() { c := 'x'\nprintln(c.ord()) }", "a char has no method 'ord' (available: digit, isDigit, isLetter, isSpace, isUpper, isLower, isPunct, upper, lower)"},
		{"const A = []int{1}\nfunc main() { A.pop() }", "'A' is a constant and cannot change"},
		// grid and bigint
		{"import \"grid\"\nfunc main() { g := grid.parse(\"ab\")\ng.set(grid.pt(0, 0), 1) }", "cannot use"},
		// the short forms for Option and Result
		{"func main() { if x := 5 { println(x) } }", "if x := ... { needs an Option or a Result, not int; for a condition write if x := ...; condition {"},
		{"func main() { for x := \"a\" { println(x) } }", "for x := ... { needs an Option or a Result, not string"},
		{"func main() { x := 1.5 else { return }\nprintln(x) }", "x := ... else { needs an Option or a Result, not float"},
		{"func main() { var o Option<int> = None\nx := o else { println(1) }\nprintln(x) }", "the else block of x := ... else { must leave: end it with return, break or continue"},
		{"func main() { var o Option<int> = None\nif x := o { println(x) } else e { println(e) } }", "'else e' names the error of a Result, but this is an Option<int>, which has no error"},
		{"func main() { var o Option<int> = None\nif x := o { println(x) } else e if true { } }", "expected '{' after 'else e'"},
		{"func main() { var o Option<int> = None\nx := o else { return }\nprintln(x)\nprintln(y) }", "unknown name 'y'"},
		{"func main() { var o Option<int> = None\nif x := o { }\nprintln(x) }", "unknown name 'x'"},
	}
	for _, c := range cases {
		_, err := compile([]byte(c.src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: expected an error with %q, got %v", c.src, c.want, err)
		}
	}
}

// The runtime records for each child which reference field of which owner points to it, with an 8-bit index:
// more than 255 reference fields in one struct are therefore rejected.
func TestTooManyPointerFields(t *testing.T) {
	var b strings.Builder
	b.WriteString("type Node struct {\n")
	for i := 0; i < 256; i++ {
		b.WriteString("\tf" + strings.Repeat("x", 0) + string(rune('a'+i%26)) + string(rune('a'+(i/26)%26)) + string(rune('a'+(i/676)%26)) + " Option<Node>\n")
	}
	b.WriteString("}\nfunc main() {}\n")
	if _, err := compile([]byte(b.String())); err == nil || !strings.Contains(err.Error(), "too many reference fields") {
		t.Errorf("expected an error about too many reference fields, got %v", err)
	}
	// exactly 255 is still allowed
	b.Reset()
	b.WriteString("type Node struct {\n")
	for i := 0; i < 255; i++ {
		b.WriteString("\tf" + string(rune('a'+i%26)) + string(rune('a'+(i/26)%26)) + string(rune('a'+(i/676)%26)) + " Option<Node>\n")
	}
	b.WriteString("}\nfunc main() {}\n")
	if _, err := compile([]byte(b.String())); err != nil {
		t.Errorf("255 reference fields must be possible: %v", err)
	}
}

// A function whose paths all return (if/else, infinite for) is accepted.
func TestTerminatingStatements(t *testing.T) {
	ok := []string{
		"func f(b bool) int { if b { return 1 } else { return 2 } }\nfunc main() { println(f(true)) }",
		"func f() int { for { return 1 } }\nfunc main() { println(f()) }",
		// a complete switch (patterns, default, or bool with both values) is terminating
		"func f(o Option<int>) int { switch o { case Some(v): return v\ncase None: return 0 } }\nfunc main() { println(f(None)) }",
		"func f(n int) int { switch n { case 1: return 1\ndefault: return 2 } }\nfunc main() { println(f(1)) }",
		"func f(b bool) int { switch b { case true: return 1\ncase false: return 0 } }\nfunc main() { println(f(true)) }",
		// a function that ends with a select in which every branch returns, or with an empty select
		"func f(c chan int) int { select { case v := <-c: return v\ndefault: return 0 } }\nfunc main() { println(f(make(chan int))) }",
		"func f() int { select {} }\nfunc main() {}",
		// arrays: a struct may contain itself through an array (the default value is an empty array)
		"type T struct { kids []T }\nfunc main() { var t T; t.kids.append(t); println(t.kids.len()) }",
		"func f() []int { var a []int(2)\na.append(1)\nreturn a }\nfunc main() { println(f()) }",
		"func main() { var a [][]Option<int>; a.append(make([]Option<int>, 2)); println(a[0].len(), a[0].size()) }",
		// len, size and append are no longer reserved names
		"func len(x int) int { return x }\nfunc size() int { return 1 }\nfunc append(a []int) {}\nfunc main() { var len int = 3; println(len, size(), \"é\".len(), \"é\".size()) }",
		"type P struct { len int\nsize []int }\nfunc (p P) append() int { return p.len }\nfunc main() { var p P; p.size.append(1); println(p.append(), p.size.len()) }",
		// Option and Result in structs, nested and as an argument
		"type N struct { next Option<N>\nr Result<Option<int>, []byte> }\nfunc main() { var n N; println(1) }",
		"func f() Result<Option<int>, []byte> { return Ok(Some(1)) }\nfunc main() { switch f() { case Ok(o): switch o { case Some(v): println(v)\ncase None: }\ncase Err(e): println(e) } }",
		// a complete switch on an enum is a return on every path
		"type Shape enum {\n\tCircle(r float)\n\tRect(w, h float)\n\tEmpty\n}\nfunc f(s Shape) int { switch s {\ncase Circle(_):\nreturn 1\ncase Rect(_, _):\nreturn 2\ncase Empty:\nreturn 3\n} }\nfunc main() { println(f(Shape.Empty)) }",
		// x := e else { ... }: what follows counts, the else block leaves anyway
		"func f(o Option<int>) int { x := o else { return 0 }\nreturn x }\nfunc main() { println(f(None)) }",
		"func f(o Option<int>) int { if x := o { return x } else { return 0 } }\nfunc main() { println(f(None)) }",
		"func f(o Option<int>) int { for { x := o else { continue }\nreturn x } }\nfunc main() { println(f(Some(1))) }",
		"func f(o Result<int, string>) int { x := o else e { if e == \"\" { return 0 } else { return 1 } }\nreturn x }\nfunc main() { println(f(Ok(1))) }",
	}
	for _, src := range ok {
		if _, err := compile([]byte(src)); err != nil {
			t.Errorf("%q: unexpected error %v", src, err)
		}
	}
}

// Runtime panics: the program stops with exit code 2 and a message with the line number, also under AddressSanitizer
// without other errors. Arrays: reading out of range, a negative index and growing automatically too far.
func TestRuntimePanics(t *testing.T) {
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler found")
	}
	cases := []struct{ src, want string }{
		{"func main() {\nvar a []int\na[2] = 5\nprintln(a[3])\n}", "index out of range (line 4)"},
		{"func main() {\nn := 0 - 1\nprintln(1 << n)\n}", "negative shift count (line 3)"},
		{"func main() {\ntime.sleep(time.MILLISECOND)\nc := make(chan int)\n<-c\n}", "all coroutines are waiting: deadlock"},
		{"func f() {}\nfunc main() {\nvar fs []func()\nfs[0] = f\nfs[2] = f\n}", "index out of range (the elements have no default value, so the array only grows at the end) (line 5)"},
		{"type V interface { f() }\ntype A struct { x int }\nfunc (a A) f() {}\nfunc main() {\nvar vs []V\nvs[0] = A{}\nvs[2] = A{}\n}", "index out of range (the elements have no default value, so the array only grows at the end) (line 7)"},
		{"type V interface { f() }\ntype A struct { x int }\nfunc (a A) f() {}\ntype P struct { v V }\nfunc main() {\nvar ps []P\nps[0].v = A{}\n}", "index out of range (line 7)"},
		{"func main() {\nvar m map<string, int>\nm[\"a\"] = 1\nprintln(m[\"b\"])\n}", "key not found in map (line 4)"},
		{"func main() {\nvar m map<int, int>\nm[2] += 1\n}", "key not found in map (line 3)"},
		{"func main() {\nx := 0 - 1\nx >>= x\n}", "negative shift count (line 3)"},
		{"func main() {\nvar a []int\ni := 0 - 1\na[i] = 5\n}", "index out of range (line 4)"},
		// the right side is read first, before the target extends the array
		{"type P struct { x int }\nfunc main() {\nvar a []P\na[3].x = a[3].x + 1\n}", "index out of range (line 4)"},
		{"func main() {\nvar a []int\na[0] = a[0]\n}", "index out of range (line 3)"},
		// automatic growth: up to 256 elements, beyond that at most doubling
		{"func main() {\nvar a []int\na[256] = 1\n}", "index too far past the end (line 3)"},
		{"func main() {\nvar a []int\na[255] = 1\na[511] = 1\na[1024] = 1\n}", "index too far past the end (line 5)"},
		{"func main() {\nvar a [][]int\na[1000][0] = 1\n}", "index too far past the end (line 3)"},
		{"func main() {\nvar a []int(10)\na.append(1)\nn := 0 - 2\nvar b []int(n)\n}", "negative expected size (line 5)"},
		{"func main() {\nx := 0\nprintln(5 / x)\n}", "division by zero (line 3)"},
		// coroutines and channels
		{"func main() {\nc := make(chan int)\nc <- 1\n}", "all coroutines are waiting: deadlock"},
		{"func f(c chan int) { <-c }\nfunc main() {\nc := make(chan int)\nrun f(c)\nrun f(c)\nc <- 1\nc <- 2\nc <- 3\n}", "all coroutines are waiting: deadlock"},
		{"func main() {\nc := make(chan int, 1)\nc.close()\nc <- 1\n}", "send on a closed channel (line 4)"},
		{"func f(c chan int) { c.close() }\nfunc main() {\nc := make(chan int)\nrun f(c)\nc <- 1\n}", "send on a closed channel (line 5)"},
		{"func main() {\nc := make(chan int)\nc.close()\nc.close()\n}", "channel is already closed (line 4)"},
		{"func main() {\nn := 0 - 1\nc := make(chan int, n)\n}", "negative buffer size for a channel (line 3)"},
		{"func main() {\nc := make(chan int)\nselect {\ncase v := <-c:\nprintln(v)\n}\n}", "all coroutines are waiting: deadlock"},
		{"func main() {\nselect {}\n}", "all coroutines are waiting: deadlock"},
		{"func f(l link int) { <-l }\nfunc main() {\nl := make(link int)\nworker f(l)\n<-l\n}", "all coroutines are waiting: deadlock"},
		{"func f(l link int) {}\nfunc main() {\nl := make(link int)\nworker f(l)\n<-l\n}", "all coroutines are waiting: deadlock"},
		{"func main() {\nl := make(link int, 1)\nl.close()\nl <- 1\n}", "send on a closed link (line 4)"},
		{"func f(l link int) { l.close() }\nfunc main() {\nl := make(link int)\nworker f(l)\nl <- 1\n}", "send on a closed link (line 5)"},
		{"func main() {\nl := make(link int)\nl.close()\nl.close()\n}", "link is already closed (line 4)"},
		{"func main() {\nc := make(chan int, 1)\nc.close()\nselect {\ncase c <- 1:\n}\n}", "send on a closed channel (line 4)"},
		{"func f(c chan int) { c.close() }\nfunc main() {\nc := make(chan int)\nd := make(chan int)\nrun f(c)\nselect {\ncase c <- 1:\ncase <-d:\n}\n}", "send on a closed channel (line 6)"},
		{"func main() {\ns := \"aé😀\"\nprintln(s[2])\nprintln(s[3])\n}", "index out of range (line 4)"},
		{"func main() {\ns := \"abc\"\ni := 0 - 1\nprintln(s[i])\n}", "index out of range (line 4)"},
	}
	for _, c := range cases {
		csrc, err := compile([]byte(c.src))
		if err != nil {
			t.Errorf("%q: compile error %v", c.src, err)
			continue
		}
		dir := t.TempDir()
		cfile, exe := filepath.Join(dir, "p.c"), filepath.Join(dir, "p")
		os.WriteFile(cfile, []byte(csrc), 0o644)
		if out, err := exec.Command(cc, "-g", "-pthread", "-fsanitize=address,undefined", "-fno-strict-aliasing", "-o", exe, cfile, "-lm").CombinedOutput(); err != nil {
			t.Fatalf("C compilation failed: %v\n%s", err, out)
		}
		var se bytes.Buffer
		cmd := exec.Command(exe)
		cmd.Stderr = &se
		err = cmd.Run()
		ee, ok := err.(*exec.ExitError)
		want := strings.Replace(c.want, "too far past the end", "too far past the end of the array (automatic growth: up to 256 elements, beyond that at most doubling)", 1)
		if !ok || ee.ExitCode() != 2 || !strings.Contains(se.String(), "panic: "+want) || strings.Contains(se.String(), "Sanitizer") {
			t.Errorf("%q: expected panic %q with exit code 2, got %v\n%s", c.src, want, err, se.String())
		}
	}
}

// testing.catch without fork, as on Windows (-DCGR_NO_FORK): a deadlock in the function is its panic, also with
// coroutines, a select, a worker and a catch inside a catch; the program goes on, the channel the function waited on
// is still usable, and nothing stays alive. Before, the deadlock stopped the whole program.
func TestCatchDeadlockNoFork(t *testing.T) {
	want, err := os.ReadFile("testdata/catchdeadlock.out")
	if err != nil {
		t.Fatal(err)
	}
	for _, opt := range []string{"-O0", "-O2"} {
		out, se := compileAndRun(t, "testdata/catchdeadlock.cgr", "-g", opt, "-fsanitize=address,undefined", "-fno-strict-aliasing", "-DCGR_NO_FORK")
		if out != string(want) || !allFreed(se) || strings.Contains(se, "Sanitizer") {
			t.Errorf("%s: got\n%s\nwant\n%s\n%s", opt, out, want, se)
		}
	}
}

// Workers run truly in parallel: ThreadSanitizer must not find data races in the runtime (links, queues, waking
// across threads, copying messages). Without coroutines, because TSan cannot follow swapcontext.
// The jump of a panic that clang uses on Windows (cgr_w_setjmp and cgr_w_longjmp in the runtime, for the Win64
// calling convention), tested on Linux x86-64 with -DCGR_WJMP: the examples that panic, recover from panics in
// coroutines and workers, and catch them. clang's own __builtin_setjmp crashed there (see runtime.h).
func TestWin64Jump(t *testing.T) {
	if runtime.GOARCH != "amd64" || runtime.GOOS == "windows" {
		t.Skip("only on x86-64 (Windows itself runs this jump in every program built with clang)")
	}
	for _, name := range []string{"failures", "panics", "workers", "mixedselect", "closures"} {
		f := "../../examples/" + name + ".cgr"
		want, err := os.ReadFile("../../examples/" + name + ".out")
		if err != nil {
			t.Fatal(err)
		}
		for _, opt := range []string{"-O0", "-O2"} {
			if out, _ := compileAndRun(t, f, opt, "-fno-strict-aliasing", "-DCGR_WJMP"); out != string(want) {
				t.Errorf("%s %s: output differs.\ngot:\n%s\nexpected:\n%s", name, opt, out, want)
			}
		}
	}
}

func TestWorkersThreadSanitizer(t *testing.T) {
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler found")
	}
	src, err := os.ReadFile("../../tests/workers_tsan.cgr")
	if err != nil {
		t.Fatal(err)
	}
	csrc, err := compile(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cfile, exe := filepath.Join(dir, "p.c"), filepath.Join(dir, "p")
	os.WriteFile(cfile, []byte(csrc), 0o644)
	if out, err := exec.Command(cc, "-g", "-O1", "-pthread", "-fsanitize=thread", "-fno-strict-aliasing", "-o", exe, cfile, "-lm").CombinedOutput(); err != nil {
		t.Skipf("ThreadSanitizer not available: %v\n%s", err, out)
	}
	want, _ := os.ReadFile("../../examples/workers.out")
	for i := 0; i < 5; i++ {
		var so, se bytes.Buffer
		cmd := exec.Command(exe)
		cmd.Stdout, cmd.Stderr = &so, &se
		if err := cmd.Run(); err != nil || strings.Contains(se.String(), "ThreadSanitizer") {
			t.Fatalf("run %d: %v\n%s", i, err, se.String())
		}
		if !strings.Contains(string(want), strings.TrimSpace(strings.SplitN(so.String(), "\n", 2)[0])) {
			t.Fatalf("run %d: unexpected output\n%s", i, so.String())
		}
	}
}

// buildFile compiles a program with modules (the main file at path) to an executable.
func buildFile(t *testing.T, path string, flags ...string) string {
	t.Helper()
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler found")
	}
	csrc, err := compileFile(path)
	if err != nil {
		t.Fatalf("%v", err)
	}
	dir := t.TempDir()
	cfile, exe := filepath.Join(dir, "p.c"), filepath.Join(dir, "p")
	os.WriteFile(cfile, []byte(csrc), 0o644)
	args := append(append(append([]string{"-pthread"}, flags...), "-o", exe, cfile), codegen.Libs(csrc)...)
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("C compilation failed: %v\n%s", err, out)
	}
	return exe
}

// The example projects (with their own modules in subdirectories, with translation tables, and with TLS and its test
// certificate), also under AddressSanitizer.
func TestModules(t *testing.T) {
	for _, ex := range []string{"modules", "i18n", "tls", "folders"} {
		want, err := os.ReadFile("../../examples/" + ex + "/main.out")
		if err != nil {
			t.Fatal(err)
		}
		for _, flags := range [][]string{{"-O2", "-fno-strict-aliasing"}, {"-g", "-fsanitize=address,undefined", "-fno-strict-aliasing"}} {
			exe := buildFile(t, "../../examples/"+ex+"/main.cgr", flags...)
			for _, env := range [][]string{nil, {"CGR_BATCH=0"}, {"CGR_FASTFREE=0"}} {
				var so, se bytes.Buffer
				cmd := exec.Command(exe)
				cmd.Dir = "../../examples/" + ex // (tls reads its certificate there)
				cmd.Env = append(append(os.Environ(), "CGR_TRACE=1", "LC_ALL=", "LC_MESSAGES=", "LANG=C"), env...)
				cmd.Stdout, cmd.Stderr = &so, &se
				if err := cmd.Run(); err != nil {
					t.Fatalf("%s %v %v: %v\n%s", ex, flags, env, err, se.String())
				}
				if so.String() != string(want) {
					t.Errorf("%s %v %v: output differs:\n%s", ex, flags, env, so.String())
				}
				if !allFreed(se.String()) || strings.Contains(se.String(), "Sanitizer") {
					t.Errorf("%s %v %v: %s", ex, flags, env, se.String())
				}
			}
		}
	}
}

// project writes files (path -> content) to a temporary directory and returns the path of main.cgr.
func project(t *testing.T, files map[string]string) string {
	dir := t.TempDir()
	for name, src := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "main.cgr")
}

func TestModuleErrors(t *testing.T) {
	cases := []struct {
		files map[string]string
		want  string
	}{
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() {}", "a.cgr": "import \"b\"\nfunc f() {}", "b.cgr": "import \"a\"\nfunc g() {}"},
			"modules must not import each other cyclically: \"a\" -> \"b\" -> \"a\""},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() {}", "a.cgr": "import \"a\"\nfunc f() {}"}, "cyclically"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() { a.f() }", "a.cgr": "private func f() {}"}, "function a.f is private"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() { var p a.P }", "a.cgr": "private type P struct { x int }"}, "type a.P is private"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() { p := a.P{x: 1} }", "a.cgr": "private type P struct { x int }"}, "type a.P is private"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() { var p a.P\np.m() }", "a.cgr": "type P struct { x int }\nprivate func (p P) m() {}"}, "method a.P.m is private"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() { a.g() }", "a.cgr": "func f() {}"}, "module a has no function 'g'"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() { var x a.Q }", "a.cgr": "func f() {}"}, "module a has no type 'Q'"},
		{map[string]string{"main.cgr": "import \"nowhere\"\nfunc main() {}"}, "module \"nowhere\" not found"},
		{map[string]string{"main.cgr": "func main() { var x a.Q }"}, "unknown module 'a'"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() { x := a }", "a.cgr": "func f() {}"}, "'a' is a module, not a value"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() { x := a.g }", "a.cgr": "func f() int { return 1 }"}, "module a has no 'g'"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() { a.P() }", "a.cgr": "type P struct { x int }"}, "a.P is a type"},
		// folder modules: a folder whose files form one module
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() {}", "a.cgr": "func f() {}", "a/x.cgr": "func g() {}"},
			"import \"a\" is ambiguous: there is a file a.cgr and a folder a"},
		{map[string]string{"main.cgr": "import \"a\"\nimport \"a/x\"\nfunc main() {}", "a/x.cgr": "func g() {}", "a/y.cgr": "func h() {}"},
			"x.cgr is part of the folder module \"a\": import the folder, not the file"},
		{map[string]string{"main.cgr": "import \"a/x\"\nimport \"a\"\nfunc main() {}", "a/x.cgr": "func g() {}", "a/y.cgr": "func h() {}"},
			"x.cgr is part of the folder module \"a\", but it is also imported as a module of its own"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() {}", "a/x.cgr": "func g() {}", "a/y.cgr": "func g() {}"},
			"g"},
		// the standard library can be used without import, so its names are taken
		{map[string]string{"main.cgr": "func main() {}", "strings.cgr": "func f() {}"}, "strings.cgr has the same name as module strings of the standard library"},
		{map[string]string{"main.cgr": "import \"strings\"\nfunc main() {}", "strings.cgr": "func f() {}"}, "the same name as module strings"},
		{map[string]string{"main.cgr": "import \"util/math\"\nfunc main() {}", "util/math.cgr": "func f() {}"}, "has the same name as module math of the standard library; give it another name"},
		{map[string]string{"main.cgr": "import math \"a\"\nfunc main() {}", "a.cgr": "func f() {}"}, "'math' is the name of a module of the standard library"},
		{map[string]string{"main.cgr": "import math \"strings\"\nfunc main() {}"}, "'math' is the name of a module of the standard library"},
		{map[string]string{"main.cgr": "func strings() {}\nfunc main() {}"}, "'strings' is the name of a module of the standard library"},
		{map[string]string{"main.cgr": "type math struct { x int }\nfunc main() {}"}, "'math' is the name of a module of the standard library"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() {}", "a.cgr": "func math() {}"}, "'math' is the name of a module of the standard library"},
		{map[string]string{"main.cgr": "func main() { strings.nope() }"}, "module strings has no function 'nope'"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() { println(a.k) }", "a.cgr": "private const k = 1"}, "constant a.k is private"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() { a.k = 2 }", "a.cgr": "const k = 1"}, "a.k is a constant and cannot change"},
		{map[string]string{"main.cgr": "import \"a\"\nconst x = a.y\nfunc main() {}", "a.cgr": "const y = z\nconst z = y"}, "a.cgr:1:7: constant 'y' refers"},
		{map[string]string{"main.cgr": "func main() { println(strings.isFloat(\"1\")) }"}, "function strings.isFloat is private"},
		{map[string]string{"main.cgr": "import \"conv\"\nfunc main() {}"}, "the module conv is no more: itoa, atoi, utoa, atou, ftoa and atof are in strings now, which needs no import"},
		{map[string]string{"main.cgr": "func main() { x := math }"}, "'math' is a module, not a value"},
		// a function without a body only exists in the standard library (written in C)
		{map[string]string{"main.cgr": "func f() int\nfunc main() {}"}, "function f has no body"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() {}", "a.cgr": "func f()"}, "function f has no body"},
		{map[string]string{"main.cgr": "type P struct { x int }\nfunc (p P) m()\nfunc main() {}"}, "function m has no body"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc (p a.P) m() {}\nfunc main() {}", "a.cgr": "type P struct { x int }"}, "a method can only be defined on a struct of the same module"},
		{map[string]string{"main.cgr": "import \"a\"\nimport \"b/a\"\nfunc main() {}", "a.cgr": "func f() {}", "b/a.cgr": "func g() {}"}, "there is already a module named 'a'"},
		{map[string]string{"main.cgr": "import \"../a\"\nfunc main() {}"}, "invalid import path"},
		{map[string]string{"main.cgr": "import \"a.cgr\"\nfunc main() {}"}, "invalid import path"},
		{map[string]string{"main.cgr": "import \"my-mod\"\nfunc main() {}", "my-mod.cgr": "func f() {}"}, "is not a valid module name; give it a name"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc a() {}\nfunc main() {}", "a.cgr": "func f() {}"}, "is already the name of an imported module"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() {}", "a.cgr": "func main() {}"}, "main belongs in the main program"},
		{map[string]string{"main.cgr": "func main() {}\nimport \"a\""}, "imports must be at the top"},
		{map[string]string{"main.cgr": "import \"a\"\nfunc main() { a.f(1) }", "a.cgr": "func f() {}"}, "a.f expects 0 argument(s)"},
		// errors in a module name the file
		{map[string]string{"main.cgr": "import \"lib/a\"\nfunc main() {}", "lib/a.cgr": "func f() { x := 1 + \"b\" }"}, "lib/a.cgr:1:"},
	}
	for _, c := range cases {
		_, err := compileFile(project(t, c.files))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: expected an error with %q, got %v", c.files, c.want, err)
		}
	}
	// allowed: the same module twice (under another name), private within its own module,
	// the same struct name in two modules, and a module that only provides types
	ok := map[string]string{
		"main.cgr": "import \"a\"\nimport x \"a\"\nimport \"b\"\ntype P struct { y int }\nfunc main() { var p a.P\nvar q b.P\nvar r P\nprintln(a.f(), x.f(), p.x, q.z, r.y, p.m()) }",
		"a.cgr":    "type P struct { x int }\nfunc f() int { return g() }\nprivate func g() int { return 1 }\nfunc (p P) m() int { return p.n() }\nprivate func (p P) n() int { return 2 }",
		"b.cgr":    "type P struct { z int }",
	}
	exe := buildFile(t, project(t, ok))
	out, err := exec.Command(exe).Output()
	if err != nil || string(out) != "1 1 0 0 0 2\n" {
		t.Errorf("got %q, %v", out, err)
	}
	// the standard library without import (also in a module), a module of your own with a standard name under an
	// alias, a variable that shadows a module, extern as an ordinary name, and types from a module that comes later
	ok = map[string]string{
		"main.cgr":         "import t \"util/strings\"\nimport \"a\"\nimport m \"math\"\nfunc main() {\nextern := strings.upper(\"ab\")\nprintln(extern, t.split(), a.f(), strings.itoa(7))\nmath := 2\nprintln(math, m.sqrt(4.0))\nvar d a.D\nprintln(d.b.n)\n}",
		"util/strings.cgr": "func split() string { return strings.repeat(\"-\", 3) }",
		"a.cgr":            "import \"b\"\ntype D struct { b b.B }\nfunc f() string { return strings.trim(\" x \") + strings.itoa(b.g()) }",
		"b.cgr":            "type B struct { n int }\nfunc g() int { return math.abs(-5) + k - k }\nconst k = math.MAX_INT >> 62",
	}
	exe = buildFile(t, project(t, ok))
	out, err = exec.Command(exe).Output()
	if err != nil || string(out) != "AB --- x5 7\n2 2\n0\n" {
		t.Errorf("got %q, %v", out, err)
	}
}

// A panic in a module names the file of that module.
func TestModulePanicLocation(t *testing.T) {
	main := project(t, map[string]string{
		"main.cgr":     "import \"lib/calc\"\nfunc main() {\nprintln(calc.div(1, 0))\n}",
		"lib/calc.cgr": "func div(a, b int) int {\n\treturn a / b\n}",
	})
	exe := buildFile(t, main)
	var se bytes.Buffer
	cmd := exec.Command(exe)
	cmd.Stderr = &se
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 2 || !strings.Contains(se.String(), "lib/calc.cgr line 2)") {
		t.Errorf("expected a panic with lib/calc.cgr line 2, got %v: %s", err, se.String())
	}
}

// A panic inside the standard library says where the program called it: for one in cgr code next to its own place in
// std/..., for one in C (strings.substr, bigint, json) as the place of the call. Calls of the library inside a callback
// (the comparison of a sort) do not stay behind when the callback returns.
func TestLibraryPanicLocation(t *testing.T) {
	cases := []struct{ src, want string }{
		{"func main() {\ns := \"abc\"\nprintln(strings.substr(s, 1, 9))\n}", "panic: index out of range in strings.substr (called at line 3)"},
		{"func cut(s string) string {\n\treturn strings.substr(s, 2, 10)\n}\nfunc main() {\nprintln(cut(\"abc\"))\n}",
			"panic: index out of range in strings.substr (called at line 2)"},
		{"func less(a, b string) bool {\n\treturn strings.lower(a) < strings.lower(b)\n}\nfunc main() {\nw := []string{\"b\", \"a\"}\nw.sort(less)\nz := 0\nprintln(math.divRound(1, z))\n}",
			", called at line 8)"},
		{"func main() {\nprintln(bigint.of(2).pow(0 - 1).toString())\n}", "panic: bigint.pow: negative exponent -1 (called at line 2)"},
		{"func main() {\nprintln(5 / 1)\nx := 0\nprintln(math.mod(5, x))\n}", "panic: math.mod: division by zero (std/math.cgr line "},
	}
	for _, c := range cases {
		main := project(t, map[string]string{"main.cgr": c.src})
		exe := buildFile(t, main)
		var se bytes.Buffer
		cmd := exec.Command(exe)
		cmd.Stderr = &se
		err := cmd.Run()
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 2 || !strings.Contains(se.String(), c.want) {
			t.Errorf("%q: want %q, got %v: %s", c.src, c.want, err, se.String())
		}
	}
}

// >> is a shift, but also closes two type arguments at once (also at the end of a line).
func TestShiftAndNestedTypes(t *testing.T) {
	src := "func main() {\nvar o Option<[]Option<int>>\nvar p Option<[]Option<int>> = None\nx := 256 >> 4\nx >>= 1\nx <<= 2\nprintln(x)\nswitch o {\ncase None:\ndefault:\n}\nswitch p {\ncase None:\ndefault:\n}\n}"
	if _, err := compile([]byte(src)); err != nil {
		t.Fatal(err)
	}
}

// The same map type in two modules is one type (one struct in the C code); values may be types from a module.
func TestMapsAcrossModules(t *testing.T) {
	files := map[string]string{
		"main.cgr":      "import \"lib/shape\"\nfunc main() {\nm := shape.table()\nm[\"c\"] = shape.Shape{n: 3}\nvar extra map<string, shape.Shape>\nextra = m\nfor k, v := range extra {\nprint(k, v.n, \" \")\n}\nprintln(shape.count(m))\n}",
		"lib/shape.cgr": "type Shape struct { n int }\nfunc table() map<string, Shape> {\nvar m map<string, Shape>\nm[\"a\"] = Shape{n: 1}\nm[\"b\"] = Shape{n: 2}\nreturn m\n}\nfunc count(m map<string, Shape>) int { return m.len() }",
	}
	exe := buildFile(t, project(t, files), "-g", "-fsanitize=address,undefined", "-fno-strict-aliasing")
	var se bytes.Buffer
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "CGR_TRACE=1")
	cmd.Stderr = &se
	out, err := cmd.Output()
	if err != nil || string(out) != "a1 b2 c3 3\n" || !allFreed(se.String()) {
		t.Errorf("got %q, %v\n%s", out, err, se.String())
	}
}

// An interface from a module, with structs from two modules and a type switch with module.Type.
func TestInterfacesAcrossModules(t *testing.T) {
	files := map[string]string{
		"main.cgr": "import \"lib/animal\"\nimport \"lib/zoo\"\ntype Cat struct { name string }\nfunc (k Cat) sound() string { return k.name + \": meow\" }\n" +
			"func main() {\nvar d []animal.Animal\nd.append(Cat{name: \"kitty\"}, zoo.Lion{weight: 190})\nfor x := range d {\nprintln(animal.show(x))\nswitch y := x.(type) {\ncase zoo.Lion:\nprintln(\"lion of\", y.weight)\ncase Cat:\nprintln(\"cat\", y.name)\n}\n}\n}",
		"lib/animal.cgr": "type Animal interface {\n\tsound() string\n}\nfunc show(d Animal) string { return \"[\" + d.sound() + \"]\" }\nprivate type Secret interface { x() }",
		"lib/zoo.cgr":    "type Lion struct { weight int }\nfunc (l Lion) sound() string { return \"roar\" }",
	}
	exe := buildFile(t, project(t, files), "-g", "-fsanitize=address,undefined", "-fno-strict-aliasing")
	var se bytes.Buffer
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "CGR_TRACE=1")
	cmd.Stderr = &se
	out, err := cmd.Output()
	want := "[kitty: meow]\ncat kitty\n[roar]\nlion of 190\n"
	if err != nil || string(out) != want || !allFreed(se.String()) {
		t.Errorf("got %q, %v\n%s", out, err, se.String())
	}
	files["main.cgr"] = "import \"lib/animal\"\nfunc main() { var g animal.Secret }"
	if _, err := compileFile(project(t, files)); err == nil || !strings.Contains(err.Error(), "type animal.Secret is private") {
		t.Errorf("expected an error about a private interface, got %v", err)
	}
}

// The time library against Go's time package: format random moments (UTC and local in Europe/Amsterdam, with
// daylight saving time), components, weekday, day of the year, parse back, and addDate.
func TestTimeAgainstGo(t *testing.T) {
	ams, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Skip("no time zone database")
	}
	isoDay := func(tm time.Time) int { return (int(tm.Weekday())+6)%7 + 1 }
	expect := func(tm time.Time) string {
		return fmt.Sprintf("%s %s %s %d %d %d", tm.Format("2006-01-02 15:04:05.000000000 -07:00"), tm.Weekday(), tm.Month(), isoDay(tm), tm.YearDay(), tm.Unix())
	}
	r := rand.New(rand.NewSource(7))
	var src strings.Builder
	var want strings.Builder
	src.WriteString("func show(t time.Time) {\n\tprintln(t.format(\"yyyy-MM-dd HH:mm:ss.SSSSSSSSS ZZ EEEE MMMM\"), t.weekday(), t.yearDay(), t.unix())\n}\n")
	src.WriteString("func back(t time.Time) {\n\tswitch time.parseUTC(\"yyyy-MM-dd'T'HH:mm:ss.SSSSSSSSSZ\", t.utc().format(\"yyyy-MM-dd'T'HH:mm:ss.SSSSSSSSSZ\")) {\n\tcase Ok(u):\n\t\tprintln(u.equal(t))\n\tcase Err(e):\n\t\tprintln(e)\n\t}\n}\n")
	src.WriteString("func main() {\n")
	for i := 0; i < 400; i++ {
		ns := r.Int63n(9e18)*2 - 9e18 // about 1684 .. 2255 (an int in nanoseconds goes from 1677 to 2262)
		tm := time.Unix(0, ns).UTC()
		fmt.Fprintf(&src, "\tshow(time.unixNano(%d).utc())\n\tback(time.unixNano(%d))\n", ns, ns)
		want.WriteString(expect(tm) + "\ntrue\n")
		if y := tm.Year(); y >= 1970 && y < 2100 {
			fmt.Fprintf(&src, "\tshow(time.unixNano(%d))\n", ns)
			want.WriteString(expect(tm.In(ams)) + "\n")
		}
	}
	// around the daylight saving changes of 2026 (29 March and 25 October) and addDate across them
	for _, s := range []string{"2026-03-29T00:59:59Z", "2026-03-29T01:00:00Z", "2026-10-25T00:59:59Z", "2026-10-25T01:00:00Z", "2026-10-25T01:30:00Z"} {
		tm, _ := time.Parse(time.RFC3339, s)
		fmt.Fprintf(&src, "\tshow(time.unix(%d))\n", tm.Unix())
		want.WriteString(expect(tm.In(ams)) + "\n")
	}
	src.WriteString("\tshow(time.date(2026, 3, 28, 12, 0, 0).addDate(0, 0, 1))\n\tshow(time.date(2026, 1, 31, 9, 0, 0).addDate(0, 1, 0))\n\tshow(time.dateUTC(2024, 12, 31, 23, 0, 0).addDate(0, 2, 0))\n")
	want.WriteString(expect(time.Date(2026, 3, 29, 12, 0, 0, 0, ams)) + "\n" + expect(time.Date(2026, 1, 31, 9, 0, 0, 0, ams).AddDate(0, 1, 0)) + "\n" +
		expect(time.Date(2024, 12, 31, 23, 0, 0, 0, time.UTC).AddDate(0, 2, 0)) + "\n")
	src.WriteString("}\n")
	dir := t.TempDir()
	path := filepath.Join(dir, "times.cgr")
	os.WriteFile(path, []byte(src.String()), 0o644)
	exe := buildFile(t, path, "-O1")
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "TZ=Europe/Amsterdam", "LC_ALL=", "LC_MESSAGES=", "LANG=C")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	got, exp := strings.Split(string(out), "\n"), strings.Split(want.String(), "\n")
	for i := range exp {
		if i >= len(got) || got[i] != exp[i] {
			g := "(nothing)"
			if i < len(got) {
				g = got[i]
			}
			t.Fatalf("line %d:\ngot      %s\nexpected %s", i+1, g, exp[i])
		}
	}
}

// Which strings of a program are translated: text, but not data (comparisons, case values, map keys, arguments of
// the standard library, receivers, []byte(s), constants, strings without letters, strings between backquotes).
func TestTranslations(t *testing.T) {
	files := map[string]string{
		"main.cgr": "const k = \"word\"\n" +
			"func show(s string) string { return s }\n" +
			"func main() {\n" +
			"text.setLanguage(`nl`)\n" +
			"println(\"word\", show(\"word\"), `word`, k, text.translate(k), \", \")\n" +
			"x := \"word\"\n" +
			"println(x == \"word\", x < \"word\")\n" +
			"switch x {\ncase \"word\":\nprintln(1)\ndefault:\nprintln(2)\n}\n" +
			"var m map<string, string>\n" +
			"m[\"word\"] = \"word\"\n" +
			"m.set(\"word2\", \"word\")\n" +
			"println(m.has(\"word\"), m[\"word\"], m[\"word2\"], map<string, int>{\"word\": 1}.keys())\n" +
			"println(strings.contains(\"a word\", \"word\"), \"word\".len(), []byte(\"word\").len())\n" +
			"println(text.fill(\"word {x}\", map<string, string>{\"x\": \"word\"}), \"other\")\n" +
			"println(\"string(rope)\", \"string(text)\")\n" +
			"}\n",
		"translations/en.txt": "\"string(rope)\" = \"string\"\n\"string(text)\" = \"string\"\n",
		"translations/nl.txt": "# test\n\"word\" = \"woord\"\n\"word {x}\" = \"{x} woord\"\n\", \" = \"; \"\n\"wrod\" = \"typo\"\n\"other\" = \"\"\n\"string(rope)\" = \"touw\"\n",
		"translations/de.txt": "\"word\" = \"Wort\"\n",
	}
	main := project(t, files)
	_, mod, err := compileProgram(main)
	if err != nil {
		t.Fatal(err)
	}
	// always shown: a string that is text in one place and data in another
	warnings := strings.Join(mod.Warnings, "\n")
	if !strings.Contains(warnings, `"word" is translated here`) || strings.Contains(warnings, "does not occur") {
		t.Errorf("warnings:\n%s", warnings)
	}
	// only with -translations: unused and missing translations (not for English, the language of the program)
	tw := strings.Join(mod.TableWarnings, "\n")
	for _, w := range []string{`"wrod" does not occur`, `", " does not occur`, `"string(text)" has no translation into nl`,
		`"other" has no translation into nl`, `"word {x}" has no translation into de`} {
		if !strings.Contains(tw, w) {
			t.Errorf("expected a warning with %q, got:\n%s", w, tw)
		}
	}
	if strings.Contains(tw, "into en") || strings.Contains(tw, `"string(rope)" has no translation into nl`) {
		t.Errorf("unexpected warning:\n%s", tw)
	}
	exe := buildFile(t, main, "-g", "-fsanitize=address,undefined", "-fno-strict-aliasing")
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "CGR_TRACE=1", "LC_ALL=", "LC_MESSAGES=", "LANG=C")
	var se bytes.Buffer
	cmd.Stderr = &se
	out, err := cmd.Output()
	want := "woord woord word word woord , \n" + // the constant itself is not translated, text.translate(k) is
		"false true\n2\n" + // x is "woord": compared with the untranslated "word"
		"true woord woord [word]\n" + // keys are data, values are text
		"true 4 4\n" + // arguments of the standard library, a receiver, []byte(s)
		"woord woord other\n" + // the first argument of text.fill is text; an empty translation is not used
		"touw string\n" // the same word in two meanings: without a Dutch translation the English one is used
	if err != nil || string(out) != want || !allFreed(se.String()) {
		t.Errorf("got %q, %v, expected %q\n%s", out, err, want, se.String())
	}
	// the table for translators: every translatable string, with the existing translations
	table, _ := stringsTable(mod, "nl")
	for _, w := range []string{`"word" = "woord"`, `"other" = ""`, `"word {x}" = "{x} woord"`, `# "wrod" = "typo"`} {
		if !strings.Contains(table, w) {
			t.Errorf("table without %q:\n%s", w, table)
		}
	}
	if strings.Contains(table, `"a word"`) || strings.Contains(table, "\"word2\"") {
		t.Errorf("table with data strings:\n%s", table)
	}
	// errors in a table
	for _, c := range []struct{ file, src, want string }{
		{"translations/nl.txt", "\"a\" \"b\"\n", "a line of a translation table is \"source\" = \"translation\""},
		{"translations/nl.txt", "\"a\" = \"b\"\n\"a\" = \"c\"\n", "nl.txt:2:1: \"a\" is already translated on line 1"},
		{"translations/NL.txt", "\"a\" = \"b\"\n", "the name of a translation table is a language code"},
		{"translations/nl.txt", "\"a = \"b\"\n", "unterminated string"},
	} {
		_, err := compileFile(project(t, map[string]string{"main.cgr": "func main() {}", c.file: c.src}))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: expected an error with %q, got %v", c.src, c.want, err)
		}
	}
}

// The module os: files, directories, streams (also stdin), the process, and the errors (in the language of the user).
func TestOS(t *testing.T) {
	src := `
type Upper struct { out os.File }
func (u Upper) write(s string) Result<int, string> { return u.out.write(strings.upper(s)) }

func opt(o Option<string>) string {
	switch o {
	case Some(s):
		return "Some(" + s + ")"
	case None:
	}
	return "None"
}

// report writes to any os.Writer: a File, or a type of our own
func report(w os.Writer, s string) Result<int, string> { return w.write(s + "\n") }

func work(dir string) Result<bool, string> {
	os.mkdirAll(dir + "/a/b/c")?
	os.mkdirAll(dir + "/a/b")?
	println(os.writeFile(dir + "/f.txt", "one\ntwo\r\n\nthree")?, os.appendFile(dir + "/f.txt", "\nfour\n")?)
	f := os.open(dir + "/f.txt")?
	defer f.close()
	n := 0
	for {
		switch f.readLine() {
		case Some(l):
			n++
			print("[", l, "]")
		case None:
			break
		}
	}
	println(" lines:", n, opt(f.error()))
	info := os.stat(dir + "/f.txt")?
	println(info.name, info.size, info.isDir, os.stat(dir + "/a")?.isDir, time.since(info.modified) < time.HOUR)
	w := os.create(dir + "/g.bin")?
	w.writeBytes([]byte{0, 255, 10})?
	w.write("é")?
	w.close()?
	b := os.readBytes(dir + "/g.bin")?
	println(b.len(), b[1], b[4], os.readFile(dir + "/g.bin")?.len())
	println(os.listDir(dir)?, os.listDir(dir + "/a/b/c")?.len(), os.exists(dir + "/g.bin"), os.isDir(dir + "/g.bin"))
	os.rename(dir + "/g.bin", dir + "/a/h.bin")?
	println(os.exists(dir + "/g.bin"), os.exists(dir + "/a/h.bin"))
	report(os.stdout(), "to stdout")?
	report(Upper{out: os.stdout()}, "shouting")?
	println(os.args().len(), os.args()[2], opt(os.getenv("CGR_OS_TEST")), opt(os.getenv("CGR_OS_NOPE")))
	in := os.stdin()
	print("name? ")
	switch in.readLine() {
	case Some(name):
		println("hello", name)
	case None:
	}
	println(in.readAll()?.len())
	return Ok(true)
}

func show(r Result<bool, string>) {
	switch r {
	case Ok(_):
		println("ok")
	case Err(e):
		println("error:", e)
	}
}

func remove(path string) Result<bool, string> { return os.remove(path) }

func main() {
	dir := os.args()[1]
	show(work(dir))
	show(remove(dir + "/a"))
	show(os.mkdir(dir + "/a"))
	show(remove(dir + "/missing"))
	f := os.open(dir + "/f.txt")
	switch f {
	case Ok(g):
		g.close()
		switch g.readAll() {
		case Ok(_):
		case Err(e):
			println("error:", e)
		}
	case Err(e):
	}
	text.setLanguage(` + "`nl`" + `)
	switch os.readFile(dir + "/a") {
	case Ok(_):
	case Err(e):
		println(e)
	}
	switch os.stat(dir + "/nope") {
	case Ok(_):
	case Err(e):
		println(e)
	}
	os.exit(7)
}
`
	dir := t.TempDir()
	path := filepath.Join(dir, "ostest.cgr")
	os.WriteFile(path, []byte(src), 0o644)
	data := filepath.Join(dir, "data")
	os.Mkdir(data, 0o755)
	asan := []string{"-g", "-fsanitize=address,undefined", "-fno-strict-aliasing"}
	for _, v := range []struct{ flags, env []string }{{asan, nil}, {asan, []string{"CGR_BATCH=0"}}, {asan, []string{"CGR_FASTFREE=0"}},
		{[]string{"-O2", "-fno-strict-aliasing"}, nil}} {
		flags := v.flags
		exe := buildFile(t, path, flags...)
		os.RemoveAll(data)
		os.Mkdir(data, 0o755)
		cmd := exec.Command(exe, data, "second")
		cmd.Env = append(append(os.Environ(), "LC_ALL=", "LC_MESSAGES=", "LANG=C", "CGR_OS_TEST=yes"), v.env...)
		cmd.Stdin = strings.NewReader("Ann\nrest of\ninput\n")
		var se bytes.Buffer
		cmd.Stderr = &se
		out, err := cmd.Output()
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 7 {
			t.Errorf("%v: expected exit code 7, got %v\n%s", flags, err, se.String())
		}
		want := "15 6\n" +
			"[one][two][][three][four] lines: 5 None\n" +
			"f.txt 21 false true true\n" +
			"5 255 169 4\n" +
			"[a f.txt g.bin] 0 true false\n" +
			"false true\n" +
			"to stdout\nSHOUTING\n" +
			"3 second Some(yes) None\n" +
			"name? hello Ann\n" +
			"14\n" +
			"ok\n" +
			"error: cannot remove \"" + data + "/a\": the directory is not empty\n" +
			"error: cannot create directory \"" + data + "/a\": it already exists\n" +
			"error: cannot remove \"" + data + "/missing\": the file or directory does not exist\n" +
			"error: the file is not open\n" +
			"kan \"" + data + "/a\" niet lezen: het is een map\n" +
			"geen informatie over \"" + data + "/nope\": het bestand of de map bestaat niet\n"
		if string(out) != want || strings.Contains(se.String(), "Sanitizer") {
			t.Errorf("%v: got\n%s\nexpected\n%s\n%s", flags, out, want, se.String())
		}
	}
}

// xoshiro256** with splitmix64 seeding, as in the reference implementation (to check the module random against).
func xoshiro(seed uint64, n int) []int64 {
	x := seed
	split := func() uint64 {
		x += 0x9e3779b97f4a7c15
		z := x
		z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
		z = (z ^ (z >> 27)) * 0x94d049bb133111eb
		return z ^ (z >> 31)
	}
	s := [4]uint64{split(), split(), split(), split()}
	rotl := func(v uint64, k int) uint64 { return (v << k) | (v >> (64 - k)) }
	var out []int64
	for i := 0; i < n; i++ {
		out = append(out, int64(rotl(s[1]*5, 7)*9))
		t := s[1] << 17
		s[2] ^= s[0]
		s[3] ^= s[1]
		s[1] ^= s[2]
		s[0] ^= s[3]
		s[2] ^= t
		s[3] = rotl(s[3], 45)
	}
	return out
}

// The module random: the generator against the reference, the C generator (random.seed) against the one in cgr
// (random.new), the distribution of below and between, perm, shuffle (also with heap elements), and the errors.
func TestRandom(t *testing.T) {
	src := `
type P struct { n int; name string }

func main() {
	for seed := range []int{0, 42, -1} {
		r := random.new(seed)
		for i := 0; i < 5; i++ {
			print(r.next(), " ")
		}
		println()
	}
	// the generator of the worker (C) and an Rng (cgr) give the same numbers
	random.seed(7)
	r := random.new(7)
	same := true
	for i := 0; i < 10000; i++ {
		if random.below(1000) != r.below(1000) || random.between(-5, 5) != r.between(-5, 5) || random.fraction() != r.fraction() {
			same = false
		}
	}
	println("same:", same)
	// below: every value about equally often (chi-square with 9 degrees of freedom; 99.9%: below 27.9)
	counts := make([]int, 10)
	n := 200000
	for i := 0; i < n; i++ {
		counts[random.below(10)]++
	}
	chi := 0.0
	for c := range counts {
		d := float(c) - float(n) / 10.0
		chi += d * d / (float(n) / 10.0)
	}
	println("chi ok:", chi < 27.9)
	// between: the bounds are reached, never passed; the whole range of int works
	lo := 100
	hi := 0
	for i := 0; i < 10000; i++ {
		v := random.between(1, 6)
		lo = math.min(lo, v)
		hi = math.max(hi, v)
	}
	println(lo, hi, random.between(3, 3), random.between(math.MIN_INT, math.MAX_INT) == random.between(math.MIN_INT, math.MAX_INT))
	// fraction in [0, 1), the mean of normal
	fmin := 1.0
	fmax := 0.0
	sum := 0.0
	for i := 0; i < 100000; i++ {
		f := random.fraction()
		if f < fmin { fmin = f }
		if f > fmax { fmax = f }
		sum += random.normal(3.0, 2.0)
	}
	println(fmin >= 0.0, fmax < 1.0, fmin < 0.001, fmax > 0.999, math.abs(int(sum / 100000.0 * 100.0) - 300) < 3)
	// perm is a permutation
	p := random.perm(1000)
	seen := make([]bool, 1000)
	for v := range p {
		seen[v] = true
	}
	all := true
	for b := range seen {
		all = all && b
	}
	println("perm:", all, p.len(), random.perm(0).len(), r.perm(5).len())
	// shuffle keeps the elements, also references; and it changes the order
	var ps []P
	for i := 0; i < 50; i++ {
		ps.append(P{n: i, name: "p" + strings.itoa(i)})
	}
	ps.append(ps[0])
	ps.shuffle()
	total := 0
	moved := 0
	for i, q := range ps {
		total += q.n
		if q.n != i { moved++ }
	}
	words := []string{"a", "b", "c"}
	words.shuffle()
	words.sort()
	var empty []int
	empty.shuffle()
	println("shuffle:", total, moved > 25, words)
	println("secure:", random.secureBytes(32).len(), string(random.secureBytes(16)) != string(random.secureBytes(16)), random.secureBelow(10) < 10)
}
`
	dir := t.TempDir()
	path := filepath.Join(dir, "rnd.cgr")
	os.WriteFile(path, []byte(src), 0o644)
	var want strings.Builder
	for _, seed := range []int64{0, 42, -1} {
		for _, v := range xoshiro(uint64(seed), 5) {
			fmt.Fprintf(&want, "%d ", v)
		}
		want.WriteString("\n")
	}
	want.WriteString("same: true\nchi ok: true\n1 6 3 false\ntrue true true true true\nperm: true 1000 0 5\nshuffle: 1225 true [a b c]\nsecure: 32 true true\n")
	asan := []string{"-g", "-fsanitize=address,undefined", "-fno-strict-aliasing"}
	for _, v := range []struct{ flags, env []string }{{asan, nil}, {asan, []string{"CGR_BATCH=0"}}, {asan, []string{"CGR_FASTFREE=0"}},
		{[]string{"-O2", "-fno-strict-aliasing"}, nil}} {
		exe := buildFile(t, path, v.flags...)
		cmd := exec.Command(exe)
		cmd.Env = append(append(os.Environ(), "CGR_TRACE=1"), v.env...)
		var se bytes.Buffer
		cmd.Stderr = &se
		out, err := cmd.Output()
		if err != nil || string(out) != want.String() || !allFreed(se.String()) {
			t.Errorf("%v %v: %v\ngot\n%s\nexpected\n%s\n%s", v.flags, v.env, err, out, want.String(), se.String())
		}
	}
	// errors: a panic inside the library, with the place where the program called it
	for _, c := range []struct{ call, want string }{
		{"random.below(0)", "panic: random.below(n) needs n >= 1 (called at line 2)\n"},
		{"random.between(2, 1)", "panic: random.between(lo, hi) needs lo <= hi (called at line 2)\n"},
		{"random.new(1).below(-3)", "panic: Rng.below(n) needs n >= 1 (called at line 2)\n"},
	} {
		p := filepath.Join(dir, "fail.cgr")
		os.WriteFile(p, []byte("func main() {\n\tprintln("+c.call+")\n}\n"), 0o644)
		exe := buildFile(t, p)
		var se bytes.Buffer
		cmd := exec.Command(exe)
		cmd.Stderr = &se
		err := cmd.Run()
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 2 || se.String() != c.want {
			t.Errorf("%s: expected %q with exit code 2, got %v %q", c.call, c.want, err, se.String())
		}
	}
	// the type checker knows shuffle
	if _, err := compile([]byte("func main() { a := []int{1}\na.shuffle(1) }")); err == nil || !strings.Contains(err.Error(), "shuffle takes no arguments") {
		t.Errorf("got %v", err)
	}
}

// TestRuntimeNames: the functions of a program have C names (cgr_fn_<name>) that the runtime does not use itself.
// A function named same once clashed with the runtime's comparison of function values.
func TestRuntimeNames(t *testing.T) {
	src := `func same(a, b int) bool { return a == b }

func twice(x int) int { return 2 * x }

func main() {
	f, g := twice, twice
	println(same(1, 1), same(1, 2), sameObject(f, g))
}
`
	if got := runProgram(t, src, ""); got != "true false true\n" {
		t.Errorf("got %q", got)
	}
}

// runProgram compiles src (as a file in a temporary directory) and runs it with AddressSanitizer and in the stress
// modes, and once optimized; every run must give the same output, without objects left alive. It returns the output.
func runProgram(t *testing.T, src string, stdin string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "prog.cgr")
	os.WriteFile(path, []byte(src), 0o644)
	asan := []string{"-g", "-fsanitize=address,undefined", "-fno-strict-aliasing"}
	first := ""
	for i, v := range []struct{ flags, env []string }{{asan, nil}, {asan, []string{"CGR_BATCH=0"}}, {asan, []string{"CGR_FASTFREE=0"}},
		{[]string{"-O2", "-fno-strict-aliasing"}, nil}} {
		exe := buildFile(t, path, v.flags...)
		cmd := exec.Command(exe)
		cmd.Env = append(append(os.Environ(), "CGR_TRACE=1", "LC_ALL=", "LC_MESSAGES=", "LANG=C"), v.env...)
		cmd.Stdin = strings.NewReader(stdin)
		var se bytes.Buffer
		cmd.Stderr = &se
		out, err := cmd.Output()
		if err != nil || !allFreed(se.String()) {
			t.Fatalf("%v %v: %v\n%s\n%s", v.flags, v.env, err, out, se.String())
		}
		if i == 0 {
			first = string(out)
		} else if string(out) != first {
			t.Fatalf("%v %v: other output:\n%s", v.flags, v.env, out)
		}
	}
	return first
}

// The module hash against Go's crypto packages, for messages of every length around the block boundaries.
func TestHash(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	var msgs [][]byte
	for n := 0; n <= 300; n++ {
		if n < 140 || n%17 == 0 {
			b := make([]byte, n)
			r.Read(b)
			msgs = append(msgs, b)
		}
	}
	var src strings.Builder
	src.WriteString("func show(h string) { println(h) }\nfunc main() {\n")
	var want strings.Builder
	key := []byte("a key that is longer than one block of sixty-four bytes, so it is hashed first.........")
	for _, m := range msgs {
		fmt.Fprintf(&src, "\tswitch hash.fromHex(%q) {\n\tcase Ok(b):\n", hex.EncodeToString(m))
		src.WriteString("\t\tprintln(hash.hex(hash.md5Bytes(b)), hash.hex(hash.sha1Bytes(b)), hash.hex(hash.sha256Bytes(b)))\n")
		src.WriteString("\t\tprintln(hash.hex(hash.sha512Bytes(b)), hash.crc32Bytes(b), hash.fnv1aBytes(b))\n")
		fmt.Fprintf(&src, "\t\tprintln(hash.hex(hash.hmacSha256Bytes([]byte(%q), b)), hash.hex(hash.hmacSha512Bytes(b, b)))\n", key)
		src.WriteString("\tcase Err(e):\n\t\tprintln(e)\n\t}\n")
		m5, s1, s2, s5 := md5.Sum(m), sha1.Sum(m), sha256.Sum256(m), sha512.Sum512(m)
		f := fnv.New64a()
		f.Write(m)
		h1 := hmac.New(sha256.New, key)
		h1.Write(m)
		h2 := hmac.New(sha512.New, m)
		h2.Write(m)
		fmt.Fprintf(&want, "%x %x %x\n%x %d %d\n%x %x\n", m5, s1, s2, s5, crc32.ChecksumIEEE(m), int64(f.Sum64()), h1.Sum(nil), h2.Sum(nil))
	}
	// the string forms, hex with upper case, equal, and the errors of fromHex
	src.WriteString(`	println(hash.sha256("é"), hash.md5(""), hash.crc32("123456789"), hash.fnv1a("a"))
	println(hash.hmacSha256("key", "The quick brown fox jumps over the lazy dog"))
	println(hash.equal("abc", "abc"), hash.equal("abc", "abd"), hash.equal("abc", "ab"), hash.hex(hash.sha1Bytes([]byte("abc"))) == hash.sha1("abc"))
	for s := range []string{"00FFab", "abc", "zz"} {
		switch hash.fromHex(s) {
		case Ok(b):
			println(b.len(), b[1])
		case Err(e):
			println(e)
		}
	}
}
`)
	e := sha256.Sum256([]byte("é"))
	fmt.Fprintf(&want, "%x d41d8cd98f00b204e9800998ecf8427e 3421780262 -5808556873153909620\n", e)
	want.WriteString("f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8\n")
	want.WriteString("true false false true\n3 255\nhexadecimal text must have an even number of digits: \"abc\"\nnot hexadecimal text: \"zz\"\n")
	if got := runProgram(t, src.String(), ""); got != want.String() {
		gl, wl := strings.Split(got, "\n"), strings.Split(want.String(), "\n")
		for i := range wl {
			if i >= len(gl) || gl[i] != wl[i] {
				t.Fatalf("line %d:\ngot      %s\nexpected %s", i+1, gl[min(i, len(gl)-1)], wl[i])
			}
		}
	}
}

// randomJSON makes a random JSON value (as Go sees it) with strings that need escapes, non-ASCII, and numbers of all
// kinds.
func randomJSON(r *rand.Rand, depth int) any {
	strs := []string{"", "plain", "quote \" and \\ backslash", "line\nbreak\ttab", "é😀€", "\u0001\u001f", "</script>", "\u2028"}
	switch k := r.Intn(10); {
	case depth > 4 || k < 2:
		return strs[r.Intn(len(strs))]
	case k < 4:
		switch r.Intn(5) {
		case 0:
			return float64(r.Intn(2000) - 1000)
		case 1:
			return r.NormFloat64() * 1e6
		case 2:
			return float64(r.Int63n(1 << 53))
		case 3:
			return r.Float64() * 1e-10
		}
		return 0.5
	case k < 5:
		return []any{nil, true, false}[r.Intn(3)]
	case k < 7:
		a := []any{}
		for i := r.Intn(5); i > 0; i-- {
			a = append(a, randomJSON(r, depth+1))
		}
		return a
	}
	o := map[string]any{}
	for i := r.Intn(5); i > 0; i-- {
		o[strs[r.Intn(len(strs))]+fmt.Sprint(i)] = randomJSON(r, depth+1)
	}
	return o
}

// The module json: random documents through parse and encode/pretty compared with Go's encoding/json, invalid
// documents, the accessors, building values, and the error messages.
func TestJSON(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	var docs []any
	var input strings.Builder
	for i := 0; i < 300; i++ {
		d := randomJSON(r, 0)
		docs = append(docs, d)
		var b []byte
		if i%2 == 0 {
			b, _ = json.Marshal(d)
		} else {
			b, _ = json.MarshalIndent(d, " ", "\t") // other white space
		}
		input.Write(b)
		input.WriteString("\n=====\n")
	}
	src := `
func main() {
	all := os.stdin().readAll()
	switch all {
	case Ok(s):
		docs := strings.split(s, "\n=====\n")
		for i, d := range docs {
			if i == docs.len() - 1 {
				break
			}
			switch json.parse(d) {
			case Ok(v):
				println(v.encode())
				println(v.pretty())
				println("=====")
			case Err(e):
				println(e)
			}
		}
	case Err(e):
		println(e)
	}
}
`
	out := runProgram(t, src, input.String())
	parts := strings.Split(out, "\n=====\n")
	if len(parts) != len(docs)+1 {
		t.Fatalf("%d documents back instead of %d:\n%s", len(parts)-1, len(docs), out)
	}
	for i, d := range docs {
		compact, pretty, _ := strings.Cut(parts[i], "\n")
		for _, s := range []string{compact, pretty} {
			var back any
			if err := json.Unmarshal([]byte(s), &back); err != nil || !reflect.DeepEqual(back, d) {
				t.Fatalf("document %d: %v\nin:  %#v\nout: %s", i, err, d, s)
			}
		}
		var buf bytes.Buffer
		json.Indent(&buf, []byte(compact), "", "  ")
		if buf.String() != pretty {
			t.Fatalf("document %d: pretty differs from Go's indentation:\n%s\n%s", i, pretty, buf.String())
		}
	}

	// invalid documents: every one an error, as for Go
	bad := []string{"", " ", "{", "}", "[1,]", "[,1]", "{\"a\":1,}", "{\"a\" 1}", "{a:1}", "[1] x", "01", "-", "1.", ".5", "1e", "+1",
		"tru", "nul", "\"abc", "\"\\q\"", "\"\\u12g4\"", "\"a\tb\"", "'a'", "[1 2]", "NaN", "[" + strings.Repeat("[", 1001) + strings.Repeat("]", 1002)}
	good := []string{"0", "-0", "1e-3", "1E+3", "-1.5e10", "\"\\ud83d\\ude00\\u00e9\\/\"", " [ ] ", "{}", "true", "null", "123456789012345678901234567890"}
	var src2 strings.Builder
	src2.WriteString("func main() {\n\tfor s := range []string{")
	for _, b := range append(bad, good...) {
		if json.Valid([]byte(b)) == contains(bad, b) && !strings.HasPrefix(b, "[[") {
			t.Fatalf("test case %q: Go says valid=%v", b, json.Valid([]byte(b)))
		}
		fmt.Fprintf(&src2, "%q, ", b)
	}
	src2.WriteString(`} {
		switch json.parse(s) {
		case Ok(v):
			println("ok", v.encode())
		case Err(e):
			println("error")
		}
	}
	// accessors: forgiving navigation with defaults, and Options where the kind matters
	switch json.parse("{\"name\": \"Ann\", \"age\": 31, \"size\": 1.75, \"tags\": [\"x\", \"y\"], \"admin\": false, \"n\": null, \"big\": 1e3}") {
	case Ok(v):
		println(v.kind(), v.len(), v.keys(), v.has("age"), v.has("nope"), v.get("tags").len(), v.get("tags").kind())
		println(v.get("name").stringOr("?"), v.get("age").intOr(0), v.get("size").numberOr(0.0), v.get("size").intOr(-1), v.get("big").intOr(0))
		println(v.get("tags").at(1).stringOr("?"), v.get("tags").at(5).stringOr("none"), v.get("nope").get("deeper").at(0).intOr(7))
		println(v.get("admin").boolOr(true), v.get("n").isNull(), v.get("n").kind(), v.get("age").stringOr("not a string"))
		switch v.get("age").asInt() {
		case Some(n):
			println("age", n)
		case None:
		}
		println(v.remove("tags"), v.remove("tags"), v.encode())
	case Err(e):
		println(e)
	}
	// building
	o := json.object().set("id", json.integer(-42)).set("price", json.number(9.95)).set("tags", json.array().add(json.str("a")).add(json.null()))
	o.set("nested", json.object().set("ok", json.boolean(true)).set("empty", json.array()).set("none", json.object()))
	o.set("id", json.integer(7)) // an existing field keeps its place
	var later json.Value
	later.add(json.str("a null value becomes an array"))
	println(o.encode())
	println(o.pretty())
	println(later.encode(), json.number(0.0 / 0.0).encode(), json.str(string(char(1)) + "é\"").encode())
	// error messages: where, and in the language of the user
	for s := range []string{"{\n  \"a\": 1,\n  \"b\" 2\n}", "[1, 2", "\"tab\there\""} {
		switch json.parse(s) {
		case Ok(_):
		case Err(e):
			println(e)
		}
	}
	text.setLanguage(` + "`nl`" + `)
	switch json.parse("[1, 2,]") {
	case Ok(_):
	case Err(e):
		println(e)
	}
}
`)
	var want strings.Builder
	for range bad {
		want.WriteString("error\n")
	}
	// (numbers as Go and JavaScript write them in JSON: -0 stays -0, -1.5e10 is -15000000000)
	want.WriteString("ok 0\nok -0\nok 0.001\nok 1000\nok -15000000000\nok \"😀é/\"\nok []\nok {}\nok true\nok null\nok 1.2345678901234568e+29\n")
	want.WriteString("object 7 [name age size tags admin n big] true false 2 array\n")
	want.WriteString("Ann 31 1.75 -1 1000\n")
	want.WriteString("y none 7\n")
	want.WriteString("false true null not a string\n")
	want.WriteString("age 31\n")
	want.WriteString("true false {\"name\":\"Ann\",\"age\":31,\"size\":1.75,\"admin\":false,\"n\":null,\"big\":1000}\n")
	want.WriteString(`{"id":7,"price":9.95,"tags":["a",null],"nested":{"ok":true,"empty":[],"none":{}}}
{
  "id": 7,
  "price": 9.95,
  "tags": [
    "a",
    null
  ],
  "nested": {
    "ok": true,
    "empty": [],
    "none": {}
  }
}
["a null value becomes an array"] null "\u0001é\""
invalid JSON at line 3, column 7: expected ':', found '2'
invalid JSON at line 1, column 6: expected ',' or ']', found the end of the text
invalid JSON at line 1, column 5: a control character in a string (write it as \n, \t or \u00..)
ongeldige JSON op regel 1, kolom 7: onverwachte ']'
`)
	if got := runProgram(t, src2.String(), ""); got != want.String() {
		t.Fatalf("got\n%s\nexpected\n%s", got, want.String())
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// The module base64 against Go's encoding/base64: every length from 0 to 100, both alphabets, with and without
// padding, line breaks, and invalid text.
func TestBase64(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	var src, want strings.Builder
	src.WriteString("func main() {\n")
	for n := 0; n <= 100; n++ {
		b := make([]byte, n)
		r.Read(b)
		std, url := base64.StdEncoding.EncodeToString(b), base64.RawURLEncoding.EncodeToString(b)
		fmt.Fprintf(&src, "\tswitch hash.fromHex(%q) {\n\tcase Ok(b):\n", hex.EncodeToString(b))
		src.WriteString("\t\tprintln(base64.encode(b), base64.encodeURL(b))\n")
		fmt.Fprintf(&src, "\t\tprintln(hash.hex(base64.decode(%q)?), hash.hex(base64.decodeURL(%q)?), hash.hex(base64.decode(%q)?))\n",
			std, url, strings.TrimRight(std, "="))
		src.WriteString("\tcase Err(e):\n\t\tprintln(e)\n\t}\n")
		h := hex.EncodeToString(b)
		fmt.Fprintf(&want, "%s %s\n%s %s %s\n", std, url, h, h, h)
	}
	src.WriteString(`	println(base64.encodeText("héllo"), base64.decodeText("aMOpbGxv")?, base64.decodeText("aMOp\nbGxv\r\n")?)
	for s := range []string{"a", "ab=c", "ab!c", "abc==", "ab===", "a-b_", "YQ"} {
		switch base64.decode(s) {
		case Ok(b):
			println(s, "ok", b.len())
		case Err(e):
			println(s, e)
		}
	}
	return
}
`)
	// the ? needs a function that returns a Result: wrap the body
	prog := strings.Replace(src.String(), "func main() {\n", "func main() {\n\tswitch work() {\n\tcase Ok(_):\n\tcase Err(e):\n\t\tprintln(e)\n\t}\n}\n\nfunc work() Result<bool, string> {\n", 1)
	prog = strings.Replace(prog, "\treturn\n}\n", "\treturn Ok(true)\n}\n", 1)
	want.WriteString("aMOpbGxv héllo héllo\n")
	want.WriteString("a not base64: the length is wrong (a character is missing or there is too much padding)\n")
	want.WriteString("ab=c not base64: invalid character at position 4\n")
	want.WriteString("ab!c not base64: invalid character at position 3\n")
	want.WriteString("abc== not base64: the length is wrong (a character is missing or there is too much padding)\n")
	want.WriteString("ab=== not base64: the length is wrong (a character is missing or there is too much padding)\n")
	want.WriteString("a-b_ not base64: invalid character at position 2\n")
	want.WriteString("YQ ok 1\n")
	if got := runProgram(t, prog, ""); got != want.String() {
		t.Fatalf("got\n%s\nexpected\n%s", got, want.String())
	}
}

// json.encode and json.decode<T> for structs and other types: the conversion the compiler writes.
func TestJSONStructs(t *testing.T) {
	src := `
type Address struct {
	city string
	zip  Option<string>
}

type Tree struct {
	name     string
	children []Tree
}

type Person struct {
	name    string
	age     int
	height  float
	admin   bool
	initial char
	level   byte
	tags    []string
	scores  map<string, int>
	byYear  map<int, string>
	flags   map<bool, char>
	home    Address
	moved   []Address
	partner Option<Person>
	photo   []byte
	born    time.Time
	extra   json.Value
	tree    Tree
}

func work() Result<bool, string> {
	var p Person
	p.name = "Ann \"A\""
	p.age = -31
	p.height = 1.75
	p.initial = 'é'
	p.level = 200
	p.tags = []string{"x", "y"}
	p.scores["math"] = 9
	p.byYear[2024] = "good"
	p.flags[true] = 'y'
	p.home = Address{city: "Utrecht", zip: Some("3511")}
	p.moved.append(Address{city: "Delft"})
	p.partner = Some(Person{name: "Bob"})
	p.photo = []byte{1, 2, 255}
	p.born = time.dateUTC(1995, 5, 17, 8, 30, 0)
	p.extra = json.object().set("free", json.boolean(true))
	p.tree = Tree{name: "root", children: []Tree{{name: "a"}, {name: "b", children: []Tree{{name: "c"}}}}}
	s := json.encode(p)
	println(s)
	q := json.decode<Person>(s)?
	println(json.encode(q) == s, q.name, q.initial, q.level, q.flags[true], q.photo.len(), q.born.string(), q.tree.children[1].children[0].name)
	switch q.partner {
	case Some(b):
		println("partner", b.name, b.age)
	case None:
	}
	println(json.pretty(Address{city: "Gouda"}))
	println(json.encode([]int{1, 2}), json.encode(3), json.encode("x"), json.encode(map<string, []float>{"a": {0.5}}), json.encode(json.null()))
	// missing fields keep their default value, unknown fields are ignored
	a := json.decode<Address>("{\"city\": \"Ede\", \"country\": \"NL\"}")?
	b := json.decode<Address>("{}")?
	println(a.city, b.city == "", json.encode(b))
	n := json.decode<[]int>("[1, 2, 3]")?
	m := json.decode<map<string, []Option<bool>>>("{\"x\": [true], \"y\": [null]}")?
	v := json.toValue(p.home)
	h := json.fromValue<Address>(v)?
	println(n.len(), m.len(), v.get("city").stringOr(""), h.city, json.decode<int>("42")?, json.decode<string>("\"é\"")?)
	return Ok(true)
}

func main() {
	switch work() {
	case Ok(_):
	case Err(e):
		println("error:", e)
	}
	for s := range []string{"{\"name\": 5}", "{\"tags\": [\"a\", 2]}", "{\"byYear\": {\"x\": \"y\"}}", "{\"level\": 300}", "[1]",
		"{\"born\": \"yesterday\"}", "{\"home\": {\"zip\": 7}}", "{\"photo\": \"!!\"}", "{\"initial\": \"ab\"}", "{\"flags\": {\"maybe\": \"x\"}}",
		"{\"age\": 1.5}", "{\"tree\": {\"children\": [{\"children\": [{\"name\": false}]}]}}", "{"} {
		switch json.decode<Person>(s) {
		case Ok(_):
			println("ok")
		case Err(e):
			println(e)
		}
	}
	text.setLanguage(` + "`nl`" + `)
	switch json.decode<Person>("{\"age\": \"old\"}") {
	case Ok(_):
	case Err(e):
		println(e)
	}
}
`
	want := `{"name":"Ann \"A\"","age":-31,"height":1.75,"admin":false,"initial":"é","level":200,"tags":["x","y"],"scores":{"math":9},"byYear":{"2024":"good"},"flags":{"true":"y"},"home":{"city":"Utrecht","zip":"3511"},"moved":[{"city":"Delft","zip":null}],"partner":{"name":"Bob","age":0,"height":0,"admin":false,"initial":"\u0000","level":0,"tags":[],"scores":{},"byYear":{},"flags":{},"home":{"city":"","zip":null},"moved":[],"partner":null,"photo":"","born":"1970-01-01T00:00:00.000000000+00:00","extra":null,"tree":{"name":"","children":[]}},"photo":"AQL/","born":"1995-05-17T08:30:00.000000000+00:00","extra":{"free":true},"tree":{"name":"root","children":[{"name":"a","children":[]},{"name":"b","children":[{"name":"c","children":[]}]}]}}
true Ann "A" é 200 y 3 1995-05-17 08:30:00 +0000 c
partner Bob 0
{
  "city": "Gouda",
  "zip": null
}
[1,2] 3 "x" {"a":[0.5]} null
Ede true {"city":"","zip":null}
3 2 Utrecht Utrecht 42 é
$.name: expected a string, found a number
$.tags[1]: expected a string, found a number
$.byYear: the key "x" is not a whole number
$.level: expected a whole number from 0 to 255, found a number
$: expected an object, found an array
$.born: expected a time (RFC 3339, like "2026-11-19T14:03:05+01:00"), found a string
$.home.zip: expected a string, found a number
$.photo: expected base64 text, found a string
$.initial: expected a string of one character, found a string
$.flags: the key "maybe" is not true or false
$.age: expected a whole number, found a number
$.tree.children[0].children[0].name: expected a string, found true or false
invalid JSON at line 1, column 2: expected a field name in quotes, found the end of the text
$.age: een geheel getal verwacht, maar een string gevonden
`
	if got := runProgram(t, src, ""); got != want {
		t.Fatalf("got\n%s\nexpected\n%s", got, want)
	}
	// what cannot be converted, and type arguments where they do not belong
	for _, c := range []struct{ src, want string }{
		{"type S struct { f func(int) int }\nfunc g(x int) int { return x }\nfunc main() { println(json.encode(S{f: g})) }", "json.encode: func(int) int cannot be converted to JSON (field f of S)"},
		{"type V interface { m() }\ntype S struct { a []V }\nfunc main() { var s S\nprintln(json.encode(s)) }", "json.encode: V cannot be converted to JSON (an element of []V)"},
		{"func main() { c := make(chan int)\nprintln(json.encode(c)) }", "json.encode: chan int cannot be converted to JSON"},
		{"func main() { var r Result<int, string> = json.decode<Result<int, string>>(\"1\") }", "json.decode: Result<int, string> cannot be converted to JSON"},
		{"func main() { println(json.decode(\"1\")) }", "json.decode needs the type to read as a type argument: json.decode<Server>(...)"},
		{"func main() { println(json.encode<int>(1)) }", "json.encode takes no type argument"},
		{"func main() { x := strings.upper<int>(\"a\") }", "strings.upper takes no type arguments"},
		{"func main() { var r Result<int, string> = json.decode<int>(1) }", "cannot use an integer constant as string"},
	} {
		_, err := compile([]byte(c.src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: expected an error with %q, got %v", c.src, c.want, err)
		}
	}
	// a comparison followed by something in parentheses is not mistaken for type arguments
	if _, err := compile([]byte("type P struct { x int }\nfunc main() { p := P{x: 1}\nb := 2\nprintln(p.x < b, p.x > (b), p.x < b == true) }")); err != nil {
		t.Errorf("comparisons: %v", err)
	}
}

// s + t and s += t share a buffer with room to spare (amortized O(len(t))), without a string ever changing; and
// a.join(sep) for a []string.
func TestStringAppend(t *testing.T) {
	src := `
func worker1(s string, out link string) {
	out <- s + "|worker"
}

func main() {
	// a million appends: linear (with copying every time this took more than 20 seconds)
	begin := time.now()
	s := ""
	for i := 0; i < 1000000; i++ {
		s += "x"
	}
	println(s.len(), time.since(begin) < 2 * time.SECOND)
	// branches from the same string: each keeps its own text
	base := "a string that is long enough to get a buffer of its own: 0123456789"
	a := base + "A"
	b := base + "B"
	c := a + "C"
	d := a + "D"
	println(base.size(), a[a.len() - 1], b[b.len() - 1], c[c.len() - 2], c[c.len() - 1], d[d.len() - 1], base == strings.substr(a, 0, base.len()))
	// characters and multi-byte text, and strings kept in an array while their buffer is shared
	var kept []string
	t := "é"
	for i := 0; i < 300; i++ {
		t += 'ü'
		t = t + "😀"
		if i % 50 == 0 {
			kept.append(t)
		}
	}
	println(t.len(), t.size(), t[1], t[2], t[599], t[600])
	for k := range kept {
		print(k.len(), " ")
	}
	println()
	// s + s, appending the empty string, and a string to another worker (copied)
	u := base + base
	u = u + u
	println(u.size(), (u + "").size(), u + "" == u)
	out := make(link string)
	worker worker1(a, out)
	println(<-out == base + "A|worker", a == base + "A")
	// many strings that share one buffer, freed in between (the stress modes flush at every point)
	total := 0
	for round := 0; round < 100; round++ {
		w := "start: a string of more than sixty-four bytes so that it has a buffer"
		var parts []string
		for i := 0; i < 50; i++ {
			w += strings.itoa(i)
			parts.append(w)
		}
		total += parts[49].len() - parts[0].len()
	}
	println(total)
	// join
	words := []string{"a", "bé", "c"}
	var none []string
	println(words.join(), words.join(", "), "[" + none.join("-") + "]", []string{"x"}.join(" and "), strings.join(words, "/"), kept.join("").len())
}
`
	want := "1000000 true\n" +
		"67 A B A C D true\n" +
		"601 1802 ü 😀 ü 😀\n" +
		"3 103 203 303 403 503 \n" +
		"268 268 true\n" +
		"true true\n" +
		"8900\n" +
		"abéc a, bé, c [] x a/bé/c 1518\n"
	if got := runProgram(t, src, ""); got != want {
		t.Fatalf("got\n%s\nexpected\n%s", got, want)
	}
	for _, c := range []struct{ src, want string }{
		{"func main() { a := []int{1}\nprintln(a.join()) }", "join works on []string, not on []int"},
		{"func main() { a := []string{}\nprintln(a.join(\",\", \";\")) }", "join expects at most one argument, the separator"},
		{"func main() { a := []string{}\nprintln(a.join(1)) }", "cannot use an integer constant as string"},
	} {
		_, err := compile([]byte(c.src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: expected an error with %q, got %v", c.src, c.want, err)
		}
	}
}

// The coroutine switch of our own (x86-64 and aarch64): values in registers and on the stack survive a switch, also
// floats and deep recursion, in many coroutines at once; and a switch is fast.
func TestCoroutineSwitch(t *testing.T) {
	src := `
// work computes the same with and without switches in between: every level of the recursion keeps ints and floats
// (in registers, with -O2) across a yield.
func work(n int, x float, switching bool) float {
	if n == 0 {
		return x
	}
	a := n * 7 + 3
	b := x * 1.5 + float(n)
	if switching {
		yield()
	}
	c := work(n - 1, b / 3.0, switching)
	if switching {
		yield()
	}
	return c + float(a) * b - x
}

func runner(id int, out chan float) {
	out <- work(200 + id, float(id) + 0.25, true)
}

func pong(in chan int, out chan int) {
	for v := range in {
		out <- v + 1
	}
}

func main() {
	out := make(chan float, 100)
	for id := 0; id < 100; id++ {
		run runner(id, out)
	}
	sum := 0.0
	for id := 0; id < 100; id++ {
		sum += <-out
	}
	want := 0.0
	for id := 0; id < 100; id++ {
		want += work(200 + id, float(id) + 0.25, false)
	}
	println("same:", sum == want)
	// a round trip: two switches and two channel operations
	a := make(chan int)
	b := make(chan int)
	run pong(a, b)
	n := 200000
	begin := time.now()
	for i := 0; i < n; i++ {
		a <- i
		<-b
	}
	println("fast:", time.since(begin) / n < 200)
	a.close()
}
`
	dir := t.TempDir()
	path := filepath.Join(dir, "sw.cgr")
	os.WriteFile(path, []byte(src), 0o644)
	for _, flags := range [][]string{{"-O2", "-fno-strict-aliasing"}, {"-O2", "-fno-strict-aliasing", "-DCGR_UCONTEXT"},
		{"-g", "-fsanitize=address,undefined", "-fno-strict-aliasing"}} {
		exe := buildFile(t, path, flags...)
		out, err := exec.Command(exe).Output()
		want := "same: true\nfast: true\n"
		if len(flags) > 2 { // swapcontext, and the sanitizer: only the result counts
			want = "same: true\n"
			out = []byte(strings.SplitAfter(string(out), "\n")[0])
		}
		if err != nil || string(out) != want {
			t.Errorf("%v: %v %q", flags, err, out)
		}
	}
}

// A Result is returned as a value (no object) and only boxed when it is stored: every way of using one, with heap and
// plain values on both sides, under AddressSanitizer and in the stress modes (where a flush comes at every point).
func TestResultValues(t *testing.T) {
	src := `
type P struct { name string; n int }
type Holder struct { r Result<P, string> }
type Maker interface { make(n int) Result<P, string> }
type M struct { prefix string }

func (m M) make(n int) Result<P, string> { return mk(m.prefix, n) }

func mk(prefix string, n int) Result<P, string> {
	if n < 0 {
		return Err(prefix + ": negative " + strings.itoa(n))
	}
	return Ok(P{name: prefix + strings.itoa(n), n: n})
}

func plain(n int) Result<int, int> {
	if n < 0 {
		return Err(n)
	}
	return Ok(n * 2)
}

func label(n int) Result<string, int> {
	if n < 0 {
		return Err(n)
	}
	return Ok("t" + strings.itoa(n))
}

// ? on a call with a heap value, a plain value, and passing a Result on
func chain(n int) Result<string, string> {
	p := mk("c", n)?
	q := mk("d", p.n + 1)?.name
	return Ok(p.name + q)
}

func through(n int) Result<P, string> {
	return mk("through", n)
}

func withDefer(n int) Result<P, string> {
	defer println("defer runs")
	return mk("deferred", n)
}

func early(n int) Result<P, string> {
	defer println("early defer")
	p := mk("early", n)?
	return Ok(p)
}

func viaValue(f func(string, int) Result<P, string>, n int) Result<P, string> {
	return f("value", n)
}

func show(r Result<P, string>) string {
	switch r {
	case Ok(p):
		return "Ok(" + p.name + ")"
	case Err(e):
		return "Err(" + e + ")"
	}
	return "?"
}

func sender(n int, out chan Result<P, string>) {
	out <- mk("chan", n)
}

func work(n int, out link Result<P, string>) {
	out <- mk("worker", n)
}

func ignored(n int) {
	mk("ignored", n)
	plain(n)
}

func main() {
	for n := range []int{1, -1} {
		println(show(mk("direct", n)), show(through(n)), show(withDefer(n)), show(early(n)), show(viaValue(mk, n)))
		switch chain(n) {
		case Ok(s):
			println("chain", s)
		case Err(e):
			println("chain error:", e)
		}
		switch plain(n) {
		case Ok(v):
			println("plain", v)
		case Err(e):
			println("plain error", e)
		}
		switch label(n) {
		case Ok(s):
			println("text", s)
		case Err(e):
			println("text error", e)
		}
	}
	// stored: a variable, a field, an array, a map, Option, a channel and a link
	r := mk("var", 3)
	h := Holder{r: mk("field", 4)}
	h.r = mk("field", 5)
	var rs []Result<P, string>
	for i := 0; i < 5; i++ {
		rs.append(mk("array", i - 2))
	}
	var m map<string, Result<P, string>>
	m["a"] = mk("map", 6)
	m["b"] = mk("map", -6)
	var o Option<Result<P, string>> = Some(mk("option", 7))
	println(show(r), show(h.r), show(rs[0]), show(rs[4]), show(m["a"]), show(m["b"]))
	switch o {
	case Some(x):
		println(show(x))
	case None:
	}
	c := make(chan Result<P, string>, 2)
	run sender(8, c)
	run sender(-8, c)
	println(show(<-c), show(<-c))
	l := make(link Result<P, string>)
	worker work(9, l)
	println(show(<-l))
	var mk2 Maker = M{prefix: "iface"}
	println(show(mk2.make(10)), show(mk2.make(-10)))
	run ignored(11)
	ignored(12)
	yield()
	defer mk("deferred call", 13)
	// many results in a row (flushes in between in the stress modes)
	total := 0
	for i := 0; i < 2000; i++ {
		switch mk("loop", i % 7 - 3) {
		case Ok(p):
			total += p.n
		case Err(e):
			total += e.len()
		}
	}
	println(total)
}
`
	want := "defer runs\nearly defer\nOk(direct1) Ok(through1) Ok(deferred1) Ok(early1) Ok(value1)\n" +
		"chain c1d2\nplain 2\ntext t1\n" +
		"defer runs\nearly defer\nErr(direct: negative -1) Err(through: negative -1) Err(deferred: negative -1) Err(early: negative -1) Err(value: negative -1)\n" +
		"chain error: c: negative -1\nplain error -1\ntext error -1\n" +
		"Ok(var3) Ok(field5) Err(array: negative -2) Ok(array2) Ok(map6) Err(map: negative -6)\n" +
		"Ok(option7)\nOk(chan8) Err(chan: negative -8)\nOk(worker9)\nOk(iface10) Err(iface: negative -10)\n" +
		"16297\n"
	if got := runProgram(t, src, ""); got != want {
		t.Fatalf("got\n%s\nexpected\n%s", got, want)
	}
}

// Generic structs and functions: instances per type arguments, inferred and given type arguments, methods, recursion
// in types and functions, instances in interfaces, type switches, maps, JSON, sorting and links; across modules; and
// the errors (also those found in the body of an instance).
func TestGenerics(t *testing.T) {
	src := `
type Stack<T> struct {
	items []T
}

func (s Stack<T>) push(x T) Stack<T> {
	s.items.append(x)
	return s
}

func (s Stack<T>) pop() Option<T> {
	if s.items.len() == 0 {
		return None
	}
	x := s.items[s.items.len() - 1]
	rest := []T{}
	for i := 0; i < s.items.len() - 1; i++ {
		rest.append(s.items[i])
	}
	s.items = rest
	return Some(x)
}

func or<T>(o Option<T>, def T) T {
	switch o {
	case Some(x):
		return x
	case None:
		return def
	}
}

type Pair<A, B> struct {
	first A
	second B
}

func swap<A, B>(p Pair<A, B>) Pair<B, A> {
	return Pair<B, A>{first: p.second, second: p.first}
}

type Tree<T> struct {
	value T
	kids []Tree<T>
}

func (t Tree<T>) count() int {
	n := 1
	for _, k := range t.kids {
		n += k.count()
	}
	return n
}

func (t Tree<T>) all(out []T) []T {
	out.append(t.value)
	for _, k := range t.kids {
		out = k.all(out)
	}
	return out
}

type Cell<T> struct {
	value T
	next Option<Cell<T>>
}

func length<T>(c Cell<T>) int {
	switch c.next {
	case Some(n):
		return 1 + length(n)
	case None:
		return 1
	}
}

func max<T>(a, b T) T {
	if a < b {
		return b
	}
	return a
}

func mapAll<T, U>(xs []T, f func(T) U) []U {
	out := []U{}
	for _, x := range xs {
		out.append(f(x))
	}
	return out
}

func sum<T>(xs []T) T {
	var t T
	for _, x := range xs {
		t = t + x
	}
	return t
}

func parse<T>(s string) Result<T, string> {
	return json.decode<T>(s)
}

type Shape interface {
	area() float
}

type Box<T> struct {
	value T
	w float
}

func (b Box<T>) area() float { return b.w * b.w }

type Named struct {
	name string
	age int
}

func produce<T>(x T, out link T) {
	out <- x
	out <- x
}

func label(x int) string { return "#" + strings.itoa(x) }
func byName(x, y Box<Named>) bool { return x.value.name < y.value.name }

func main() {
	s := Stack<int>{}
	s.push(1).push(2)
	println(or(s.pop(), 0), or(s.pop(), 0), or(s.pop(), -1))
	words := Stack<string>{}
	words.push("a")
	println(or(words.pop(), "?"), or(words.pop(), "?"))
	println(max(3, 7), max("x", "b"), max<float>(1, 2), max(1, 2.5), max(2.5, 1))
	p := Pair<int, string>{first: 1, second: "one"}
	q := swap(p)
	println(q.first, q.second, swap(q).first)
	tr := Tree<string>{value: "root", kids: {{value: "a"}, {value: "b", kids: {{value: "c"}}}}}
	println(tr.count(), tr.all([]string{}))
	c := Cell<int>{value: 1, next: Some(Cell<int>{value: 2, next: Some(Cell<int>{value: 3})})}
	println(length(c))
	println(mapAll([]int{1, 2, 3}, label), sum([]int{1, 2, 3}), sum([]float{1.5, 2}), sum([]string{"p", "q"}))
	var shapes []Shape
	shapes.append(Box<int>{value: 1, w: 2}, Box<string>{value: "x", w: 3})
	for _, sh := range shapes {
		switch b := sh.(type) {
		case Box<int>:
			println("int box", b.value, b.area())
		case Box<string>:
			println("string box", b.value, b.area())
		}
	}
	m := map<string, Stack<Named>>{}
	m["x"] = Stack<Named>{}
	m["x"].push(Named{name: "ann", age: 3})
	println(m["x"].items.len(), m["x"].items[0].name)
	b := Box<Named>{value: Named{name: "ann", age: 3}, w: 1}
	println(json.encode(b))
	switch parse<Box<Named>>("{\"value\":{\"name\":\"bob\",\"age\":5},\"w\":2}") {
	case Ok(v):
		println(v.value.name, v.value.age, v.w)
	case Err(e):
		println(e)
	}
	people := []Box<Named>{{value: {name: "z", age: 1}}, {value: {name: "a", age: 2}}}
	people.sort(byName)
	println(people[0].value.name, people[1].value.name)
	lk := make(link Box<string>)
	worker produce(Box<string>{value: "w", w: 4}, lk)
	x := <-lk
	y := <-lk
	println(x.value, y.w)
	big := Stack<Pair<string, []int>>{}
	for i := 0; i < 1000; i++ {
		big.push(Pair<string, []int>{first: strings.itoa(i), second: []int{i, i * 2}})
	}
	n := 0
	for i := 0; i < 1000; i++ {
		top := or(big.pop(), Pair<string, []int>{})
		n += top.second[1]
	}
	println(n)
}
`
	want := `2 1 -1
a ?
7 x 2 2.5 2.5
one 1 1
4 [root a b c]
3
[#1 #2 #3] 6 3.5 pq
int box 1 4
string box x 9
1 ann
{"value":{"name":"ann","age":3},"w":1}
bob 5 2
a z
w 4
999000
`
	if got := runProgram(t, src, ""); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// across modules: a generic struct and functions of a module, instantiated with types of the main program (and the
	// other way round); the instance in the module may use the private names of that module
	files := map[string]string{
		"main.cgr": `import "lib/coll"
type P struct { name string }
type Wrap<T> struct { inner T }
func show(s string) { print(s, ";") }
func main() {
	l := coll.of([]string{"a", "b"})
	l.add("c").add("d")
	println(l.size(), l.get(3), coll.first(l), l.name)
	l.each(show)
	println()
	ps := coll.of([]P{{name: "q"}})
	ps.add(P{name: "r"})
	println(ps.size(), coll.first(ps).name, ps.get(1).name)
	nested := coll.of([]coll.List<Wrap<int>>{coll.of([]Wrap<int>{{inner: 5}})})
	println(coll.first(coll.first(nested)).inner)
	var w Wrap<coll.List<float>>
	w.inner.add(1.5)
	println(w.inner.size(), coll.sum(w.inner.items), coll.sum([]int{4, 5}))
}`,
		"lib/coll.cgr": `type List<T> struct {
	items []T
	name string
}
func (l List<T>) add(x T) List<T> {
	l.items.append(x)
	return l
}
func (l List<T>) size() int { return l.items.len() }
func (l List<T>) get(i int) T { return l.items[i] }
func (l List<T>) each(f func(T)) {
	for _, x := range l.items {
		f(x)
	}
}
func of<T>(xs []T) List<T> { return List<T>{items: xs, name: secret()} }
func first<T>(l List<T>) T { return l.items[0] }
private func secret() string { return "lst" }
func sum<T>(xs []T) T {
	var t T
	for _, x := range xs {
		t = t + x
	}
	return t
}
private type Hidden<T> struct { x T }
private func hidden<T>(x T) T { return x }`,
	}
	exe := buildFile(t, project(t, files), "-g", "-fsanitize=address,undefined", "-fno-strict-aliasing")
	var se bytes.Buffer
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "CGR_TRACE=1")
	cmd.Stderr = &se
	out, err := cmd.Output()
	want = "4 d a lst\na;b;c;d;\n2 q r\n5\n1 1.5 9\n"
	if err != nil || string(out) != want || !allFreed(se.String()) {
		t.Errorf("modules: got %q, %v\n%s", out, err, se.String())
	}
	for _, c := range []struct{ main, want string }{
		{"import \"lib/coll\"\nfunc main() { var h coll.Hidden<int> }", "type coll.Hidden is private"},
		{"import \"lib/coll\"\nfunc main() { coll.hidden(1) }", "function coll.hidden is private"},
		{"import \"lib/coll\"\nfunc main() { f := coll.first }", "coll.first is generic: as a value it needs a known function type"},
		{"import \"lib/coll\"\nfunc main() { var l coll.List }", "List is generic: give the type arguments, like List<T>"},
		{"import \"lib/coll\"\nfunc main() { coll.sum([]bool{true}) }", "operator + cannot be applied to bool and bool (in sum<bool>, used at "},
	} {
		files["main.cgr"] = c.main
		if _, err := compileFile(project(t, files)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: expected an error with %q, got %v", c.main, c.want, err)
		}
	}

	for _, c := range []struct{ src, want string }{
		{"func max<T>(a, b T) T { if a < b { return b }\nreturn a }\ntype P struct { x int }\nfunc main() { println(max(P{}, P{}).x) }",
			"1:30: operator < cannot be applied to P and P (in max<P>, used at 4:26)"},
		{"func id<T>(a T) T { return a }\nfunc main() { x := id }", "id is generic: as a value it needs a known function type"},
		{"func none<T>() Option<T> { return None }\nfunc main() { x := none() }", "cannot infer type parameter T of none from the arguments: write none<...>(...)"},
		{"func f<T>(a, b T) {}\nfunc main() { f(1, \"a\") }", "f: type parameter T is int and also string"},
		{"func f<T>(a, b T) {}\nfunc main() { f(true, \"a\") }", "cannot use a value of type string as bool"},
		{"func f<T>(a T) {}\nfunc main() { f(1, 2) }", "f expects 1 argument(s), got 2"},
		{"type S<T> struct { x T }\nfunc main() { var s S }", "S is generic: give the type arguments, like S<T>"},
		{"type S<T> struct { x T }\nfunc main() { s := S{x: 1} }", "S is generic: give the type arguments, like S<T>{...}"},
		{"type S<T> struct { x T }\nfunc main() { var s S<int, int> }", "S has 1 type parameter(s): S<T>"},
		{"type S<T> struct { x T }\nfunc (s S) m() {}\nfunc main() {}", "the receiver of a method of S names its type parameters: func (s S<T>) m(...)"},
		{"type S<T> struct { x T }\nfunc (s S<T>) m<U>() {}\nfunc main() {}", "a method has no type parameters of its own"},
		{"type S<T> struct { next S<[]T> }\nfunc main() { var s S<int> }", "more than 100 instances of S"},
		{"func f<T>(x T) int { return f([]T{x}) }\nfunc main() { f(1) }", "more than 100 instances of f"},
		{"type S<T> struct { s S<T> }\nfunc main() { var x S<int> }", "type S<int> contains itself through field 's' without an Option"},
		{"type S<T> struct { x T }\ntype S struct { y int }\nfunc main() {}", "'S' is already declared"},
		{"func f<T>(x T) {}\nfunc f(x int) {}\nfunc main() {}", "'f' is already declared"},
		{"func f<T, T>(x T) {}\nfunc main() {}", "type parameter T occurs twice"},
		{"func f<int>(x int) {}\nfunc main() {}", "'int' cannot be the name of a type parameter: it is a type"},
		{"func f(x int) {}\nfunc main() { f<int>(1) }", "f takes no type arguments: it is not generic"},
		{"func f<T>(x T) T { return x.foo }\nfunc main() { f(1) }", "type int has no fields (in f<int>, used at"},
		{"type S<T> struct { x T }\nfunc (s S<T>) get() T { return s.x }\nfunc main() { s := S<int>{x: 1}\nvar y string = s.get() }", "cannot use a value of type int as string"},
		{"type S<T> struct { x T }\nfunc main() { s := S<int>{y: 1} }", "S<int> has no field 'y'"},
		{"type S<T> struct { x T }\nfunc main() { s := S<int>{}\ns.m() }", "S<int> has no method 'm'"},
		{"type S<T> struct { x T }\nfunc main() { var a S<int> = S<string>{} }", "cannot use a value of type S<string> as S<int>"},
	} {
		_, err := compile([]byte(c.src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: expected an error with %q, got %v", c.src, c.want, err)
		}
	}
}

// The modules net and http: TCP (echo server with a coroutine per connection and with a worker per connection),
// time limits, close while another coroutine waits, UDP, listenShared in two workers, names, and HTTP (client and
// server in one program, chunked answers, keep-alive, forms, errors). Both pollers: epoll and poll().
func TestNet(t *testing.T) {
	src := `
func has(r Result<bool, string>, what string) string {
	switch r {
	case Ok(_):
		return "ok"
	case Err(e):
		if strings.contains(e, what) {
			return what
		}
		return e
	}
}

func errOf<T>(r Result<T, string>, what string) string {
	switch r {
	case Ok(_):
		return "no error"
	case Err(e):
		if strings.contains(e, what) {
			return what
		}
		return e
	}
}

func echo(c net.Conn) {
	defer c.close()
	for {
		switch c.readLine() {
		case Some(line):
			c.writeLine(strings.upper(line))
		case None:
			return
		}
	}
}

func acceptor(l net.Listener, n int, workers bool) {
	for i := 0; i < n; i++ {
		switch l.accept() {
		case Ok(c):
			if workers {
				worker echo(c)
			} else {
				run echo(c)
			}
		case Err(e):
			println(e)
			return
		}
	}
}

func client(addr string, id int, done chan string) {
	switch net.dial(addr) {
	case Ok(c):
		total := 0
		for i := 0; i < 40; i++ {
			c.writeLine("msg" + strings.itoa(i) + strings.repeat("x", id * 100))
			switch c.readLine() {
			case Some(s):
				total += s.len()
			case None:
			}
		}
		c.close()
		done <- "client " + strings.itoa(id) + " " + strings.itoa(total)
	case Err(e):
		done <- e
	}
}

func echoTest(workers bool) {
	switch net.listen("127.0.0.1:0") {
	case Ok(l):
		run acceptor(l, 6, workers)
		done := make(chan string)
		for i := 0; i < 6; i++ {
			run client(l.addr(), i, done)
		}
		var res []string
		for i := 0; i < 6; i++ {
			res.append(<-done)
		}
		res.sort()
		println(res)
		l.close()
	case Err(e):
		println(e)
	}
}

func reader(c net.Conn, done chan string) {
	done <- errOf(c.read(10), "has been closed")
}

func sharedServer(port int, out link string) {
	switch net.listenShared("127.0.0.1:" + strings.itoa(port)) {
	case Ok(l):
		out <- "listening"
		l.setTimeout(300)
		for {
			switch l.accept() {
			case Ok(c):
				c.readLine()
				c.writeLine("ok")
				c.close()
			case Err(_):
				l.close()
				out <- "done"
				return
			}
		}
	case Err(e):
		out <- e
	}
}

// a raw HTTP server that answers in chunks, with a body that arrives in pieces
func chunked(l net.Listener) {
	switch l.accept() {
	case Ok(c):
		for {
			switch c.readLine() {
			case Some(s):
				if s == "" {
					c.write("HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\nX-Test: a\r\nX-Test: b\r\n\r\n")
					c.write("5\r\nhello\r\n")
					yield()
					c.write("1;ext=1\r\n \r\nA\r\n" + strings.repeat("w", 10) + "\r\n0\r\nTrailer: x\r\n\r\n")
					c.close()
					return
				}
			case None:
				return
			}
		}
	case Err(e):
		println(e)
	}
}

type Counter struct {
	n int
}

func (s Counter) handle(r http.Request) http.Response {
	s.n++
	if r.path == "/echo" {
		name := "?"
		switch r.param("name") {
		case Some(v):
			name = v
		case None:
		}
		return http.reply(200, r.method + " " + name + " " + strings.itoa(r.body.size()))
	}
	if r.path == "/json" {
		return http.replyType(200, "application/json", json.encode(r.headers["x-list"]))
	}
	return http.reply(404, "no " + r.path)
}

func serveHTTP(l net.Listener, c Counter, out chan string) {
	switch http.serveOn(l, c) {
	case Ok(_):
		out <- "stopped after " + strings.itoa(c.n)
	case Err(e):
		out <- e
	}
}

func show(r Result<http.Response, string>) {
	switch r {
	case Ok(resp):
		x := ""
		switch resp.header("X-TEST") {
		case Some(v):
			x = v
		case None:
		}
		println(resp.status, resp.body, x)
	case Err(e):
		println("error:", e)
	}
}

func hello(r http.Request) http.Response { return http.reply(200, "hi " + r.path) }

func keepAlive(addr string) {
	switch net.dial(addr) {
	case Ok(c):
		// two requests over one connection, the second with a body of a few KB
		body := strings.repeat("b", 5000)
		c.write("GET /x HTTP/1.1\r\nHost: h\r\n\r\nPOST /y HTTP/1.1\r\nHost: h\r\nContent-Length: 5000\r\nConnection: close\r\n\r\n" + body)
		switch c.readAll() {
		case Ok(s):
			println(strings.split(s, "\r\n").len(), strings.contains(s, "hi /x"), strings.contains(s, "hi /y"), strings.contains(s, "Connection: close"))
		case Err(e):
			println(e)
		}
		c.close()
	case Err(e):
		println(e)
	}
}

func isNone(o Option<string>) bool {
	switch o {
	case Some(_):
		return false
	case None:
		return true
	}
}

func freeAgain(port int) string {
	switch net.listen("127.0.0.1:" + strings.itoa(port)) {
	case Ok(l):
		l.close()
		return "ok"
	case Err(e):
		return e
	}
}

func main() {
	echoTest(false)
	echoTest(true)

	// time limits, and close while another coroutine waits
	switch net.listen("127.0.0.1:0") {
	case Ok(l):
		l.setTimeout(20)
		println(errOf(l.accept(), "time limit"))
		switch net.dial(l.addr()) {
		case Ok(a):
			switch l.accept() {
			case Ok(b):
				println(a.remoteAddr() == b.localAddr(), b.remoteAddr() == a.localAddr())
				a.setTimeout(20)
				println(errOf(a.read(10), "time limit"))
				a.setTimeout(0)
				done := make(chan string)
				run reader(a, done)
				yield()
				a.close()
				println(<-done, errOf(a.read(1), "not open"), has(a.close(), "not open"))
				b.writeLine("after close")
				switch b.readLine() {
				case Some(s):
					println("?", s)
				case None:
					println("end", isNone(b.error()))
				}
				b.close()
			case Err(e):
				println(e)
			}
		case Err(e):
			println(e)
		}
		l.close()
	case Err(e):
		println(e)
	}
	println(errOf(net.dial("127.0.0.1:1"), "refused"), errOf(net.dial("no port"), "host:port"),
		errOf(net.dial("[::1"), "host:port"), errOf(net.dial("nonexistent.invalid:80"), "unknown host"))

	// UDP
	switch net.udp("127.0.0.1:0") {
	case Ok(u):
		switch net.udp("127.0.0.1:0") {
		case Ok(v):
			v.sendTo([]byte("ping"), u.addr())
			switch u.receive() {
			case Ok(p):
				println(string(p.data), p.from == v.addr())
				u.sendTo([]byte("pong"), p.from)
				switch v.receive() {
				case Ok(q):
					println(string(q.data))
				case Err(e):
					println(e)
				}
			case Err(e):
				println(e)
			}
			v.setTimeout(20)
			println(errOf(v.receive(), "time limit"))
			v.close()
		case Err(e):
			println(e)
		}
		u.close()
	case Err(e):
		println(e)
	}

	// two workers that listen on one port
	port := 0
	switch net.listen("127.0.0.1:0") {
	case Ok(t):
		port = t.port()
		t.close()
	case Err(e):
		println(e)
	}
	out := make(link string)
	worker sharedServer(port, out)
	worker sharedServer(port, out)
	println(<-out, <-out)
	answers := 0
	for i := 0; i < 20; i++ {
		switch net.dial("127.0.0.1:" + strings.itoa(port)) {
		case Ok(c):
			c.writeLine("hi")
			switch c.readLine() {
			case Some(s):
				if s == "ok" {
					answers++
				}
			case None:
			}
			c.close()
		case Err(e):
			println(e)
		}
	}
	println(answers, <-out, <-out)
	println(freeAgain(port))

	// names and addresses
	switch net.lookup("localhost") {
	case Ok(ips):
		println(ips.len() > 0)
	case Err(e):
		println(e)
	}
	switch net.splitHostPort("[::1]:8080") {
	case Ok(hp):
		println(hp.host, hp.port, net.joinHostPort(hp.host, hp.port), net.joinHostPort("a.b", 1))
	case Err(e):
		println(e)
	}

	// HTTP
	switch net.listen("127.0.0.1:0") {
	case Ok(l):
		c := Counter{}
		stopped := make(chan string)
		run serveHTTP(l, c, stopped)
		base := "http://" + l.addr()
		show(http.get(base + "/echo?name=" + http.escape("Ann & Bé")))
		show(http.post(base + "/echo", "application/x-www-form-urlencoded", "a=1&name=form+user%21"))
		show(http.send("PUT", base + "/echo", map<string, string>{"X-List": "1"}, strings.repeat("é", 3000), 5000))
		show(http.send("GET", base + "/json", map<string, string>{"x-list": "a", "X-List": "b"}, "", 0))
		show(http.get(base + "/nothing"))
		show(http.send("HEAD", base + "/echo", map<string, string>{}, "", 0))
		l.close()
		println(<-stopped)
	case Err(e):
		println(e)
	}
	switch net.listen("127.0.0.1:0") {
	case Ok(l):
		run chunked(l)
		show(http.get("http://" + l.addr() + "/c"))
		l.close()
	case Err(e):
		println(e)
	}
	switch net.listen("127.0.0.1:0") {
	case Ok(l):
		stopped := make(chan string)
		run serveHTTP2(l, stopped)
		keepAlive(l.addr())
		l.close()
		println(<-stopped)
	case Err(e):
		println(e)
	}
	println(errOf(http.get("https://127.0.0.1:1/"), "refused"), errOf(http.get("ftp://x"), "invalid URL"),
		errOf(http.get("http:///x"), "invalid URL"), errOf(http.get("http://127.0.0.1:1/"), "refused"))
	println(http.escape("a b/c?d=é~"), http.unescape("a+b%2Fc%3fd%3D%C3%A9~%zz"), http.statusText(404))
}

func serveHTTP2(l net.Listener, out chan string) {
	switch http.serveOn(l, http.handlerOf(hello)) {
	case Ok(_):
		out <- "stopped"
	case Err(e):
		out <- e
	}
}
`
	want := `[client 0 190 client 1 4190 client 2 8190 client 3 12190 client 4 16190 client 5 20190]
[client 0 190 client 1 4190 client 2 8190 client 3 12190 client 4 16190 client 5 20190]
time limit
true true
time limit
has been closed not open not open
end true
refused host:port host:port unknown host
ping true
pong
time limit
listening listening
20 done done
ok
true
::1 8080 [::1]:8080 a.b:1
200 GET Ann & Bé 0 
200 POST form user! 21 
200 PUT ? 6000 
200 "a, b" 
404 no /nothing 
200  
stopped after 6
200 hello wwwwwwwwww a, b
10 true true true
stopped
refused invalid URL invalid URL refused
a%20b%2Fc%3Fd%3D%C3%A9~ a b/c?d=é~%zz Not Found
`
	got := runProgram(t, src, "")
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	// the same with poll() instead of epoll
	dir := t.TempDir()
	path := filepath.Join(dir, "prog.cgr")
	os.WriteFile(path, []byte(src), 0o644)
	exe := buildFile(t, path, "-g", "-fsanitize=address,undefined", "-fno-strict-aliasing", "-DCGR_NET_POLL")
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "CGR_TRACE=1")
	var se bytes.Buffer
	cmd.Stderr = &se
	out, err := cmd.Output()
	if err != nil || string(out) != want || !allFreed(se.String()) {
		t.Errorf("poll(): %v\n%s\n%s", err, out, se.String())
	}
}

// Constants computed at start-up: structs, arrays, maps and results of functions; in other constants, functions,
// workers (a copy) and other modules; frozen (a direct change is a compile error, an indirect one a panic); the order
// of computing and a constant that needs itself.
func TestRuntimeConstants(t *testing.T) {
	src := `
type Point struct {
	x, y int
}

type Config struct {
	name  string
	ports []int
	tags  map<string, int>
	home  Point
	next  Option<Point>
}

const MAX = 10
const DOUBLE = MAX * 2          // compile time, as before
const TABLE = squares(MAX)      // computed at start-up, after MAX
const TOTAL = total(TABLE)      // needs TABLE: computed after it
const NAMES = []string{"jan", "feb", "mrt"}
const ORIGIN = Point{x: 1, y: 2}
const CONFIG = Config{name: "demo", ports: []int{80, 443}, tags: map<string, int>{"a": 1, "b": 2}, home: ORIGIN, next: Some(Point{x: 9})}
const GREETING = strings.upper("hello ") + NAMES[0]
const ROOT2 = math.sqrt(2.0)
const LAST = LATER.len()        // LATER comes further on: the order follows what is needed
const LATER = []int{7, 8, 9}
const OPS = []func(int) int{inc, twice}

func inc(x int) int { return x + 1 }
func twice(x int) int { return x * 2 }

func squares(n int) []int {
	var out []int
	for i := 0; i < n; i++ {
		out.append(i * i)
	}
	return out
}

func total(xs []int) int {
	t := 0
	for _, x := range xs {
		t += x
	}
	return t
}

func work(out link string) {
	// a worker has its own copy: the same values, and just as frozen
	out <- strings.itoa(total(TABLE)) + " " + CONFIG.name + " " + strings.itoa(CONFIG.tags["b"]) + " " + NAMES[2]
}

func nested(out link string) {
	worker work(out)
}

func main() {
	println(DOUBLE, TABLE, TOTAL, NAMES, ORIGIN.x, ORIGIN.y, GREETING, ROOT2, LAST, LATER)
	println(CONFIG.name, CONFIG.ports, CONFIG.tags["a"], CONFIG.home == ORIGIN, json.encode(CONFIG))
	println(OPS[0](5), OPS[1](5))
	// reading, copying and sharing is fine
	var mine []string
	mine.append(NAMES)
	mine.append("apr")
	println(mine, NAMES.len())
	p := ORIGIN
	println(p == ORIGIN, p.x)
	holder := Config{ports: CONFIG.ports}
	println(holder.ports, holder.ports == CONFIG.ports)
	keys := CONFIG.tags.keys()
	keys.sort()
	println(keys)
	sorted := []int{}
	sorted.append(LATER)
	sorted.sort(desc)
	println(sorted)
	out := make(link string)
	worker work(out)
	worker nested(out)
	println(<-out)
	println(<-out)
	for i := 0; i < 1000; i++ {
		t := TABLE
		h := Config{ports: t, home: ORIGIN}
		h.name = NAMES[i % 3]
	}
	println("done")
}

func desc(a, b int) bool { return a > b }
`
	want := `20 [0 1 4 9 16 25 36 49 64 81] 285 [jan feb mrt] 1 2 HELLO jan 1.4142135623730951 3 [7 8 9]
demo [80 443] 1 true {"name":"demo","ports":[80,443],"tags":{"a":1,"b":2},"home":{"x":1,"y":2},"next":{"x":9,"y":0}}
6 10
[jan feb mrt apr] 3
true 1
[80 443] true
[a b]
[9 8 7]
285 demo 2 mrt
285 demo 2 mrt
done
`
	if got := runProgram(t, src, ""); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// a change through a function (the compiler cannot see it) is a panic, in a worker too
	pre := "type P struct { x int; xs []int; m map<string, int>; ss []string; ps []P }\n" +
		"const A = P{xs: []int{2, 1}, m: map<string, int>{\"a\": 1}, ss: []string{\"s\"}, ps: []P{{x: 1}}}\n"
	for _, body := range []string{
		"func f(p P) { p.x = 5 }\nfunc main() { f(A) }",
		"func (p P) grow() { p.xs.append(1) }\nfunc main() { A.grow() }",
		"func f(m map<string, int>) { m[\"z\"] = 1 }\nfunc main() { f(A.m) }",
		"func f(m map<string, int>) { m.delete(\"a\") }\nfunc main() { f(A.m) }",
		"func f(m map<string, int>) { m.clear() }\nfunc main() { f(A.m) }",
		"func f(a []int) { a.sort() }\nfunc main() { f(A.xs) }",
		"func f(a []int) { a.shuffle() }\nfunc main() { f(A.xs) }",
		"func f(a []int) { a[0] += 1 }\nfunc main() { f(A.xs) }",
		"func f(a []int) { a[5] = 1 }\nfunc main() { f(A.xs) }",
		"func f(a []string) { a[0] += \"x\" }\nfunc main() { f(A.ss) }",
		"func f(ps []P) { ps[0].x = 2 }\nfunc main() { f(A.ps) }",
		"func f(ps []P) { ps[0].xs.append(2) }\nfunc main() { f(A.ps) }",
		"func f(out link int) { a := A\na.x = 1\nout <- 1 }\nfunc main() { l := make(link int)\nworker f(l)\n<-l }",
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "p.cgr")
		os.WriteFile(path, []byte(pre+body), 0o644)
		exe := buildFile(t, path, "-g", "-fsanitize=address,undefined", "-fno-strict-aliasing")
		var se bytes.Buffer
		cmd := exec.Command(exe)
		cmd.Stderr = &se
		err := cmd.Run()
		if err == nil || !strings.Contains(se.String(), "panic: cannot change the value of a constant") {
			t.Errorf("%q: expected a panic, got %v\n%s", body, err, se.String())
		}
	}

	for _, c := range []struct{ src, want string }{
		{"const A = []int{1}\nfunc main() { A[0] = 2 }", "2:16: 'A' is a constant and cannot change"},
		{"const A = []int{1}\nfunc main() { A.append(2) }", "'A' is a constant and cannot change"},
		{"const A = []int{1}\nfunc main() { A.sort() }", "'A' is a constant and cannot change"},
		{"const A = []int{1}\nfunc main() { A = []int{} }", "'A' is a constant and cannot change"},
		{"type P struct { x int }\nconst A = P{x: 1}\nfunc main() { A.x = 2 }", "'A' is a constant and cannot change"},
		{"type P struct { x int }\nconst A = P{x: 1}\nfunc main() { A.x++ }", "'A' is a constant and cannot change"},
		{"type P struct { xs []int }\nconst A = P{}\nfunc main() { A.xs[3] = 2 }", "'A' is a constant and cannot change"},
		{"const M = map<string, int>{\"a\": 1}\nfunc main() { M[\"b\"] = 2 }", "'M' is a constant and cannot change"},
		{"const M = map<string, int>{\"a\": 1}\nfunc main() { M[\"a\"] += 2 }", "'M' is a constant and cannot change"},
		{"const M = map<string, int>{\"a\": 1}\nfunc main() { M.set(\"a\", 2) }", "'M' is a constant and cannot change"},
		{"const A = f()\nfunc f() []int { return B }\nconst B = g()\nfunc g() []int { return A }\nfunc main() { println(A) }",
			"constant 'A' needs itself to be computed"},
		{"const A = f()\nfunc f() int { return A + 1 }\nfunc main() { println(A) }", "constant 'A' needs itself to be computed"},
		{"const C = make(chan int)\nfunc main() {}", "a constant cannot be a chan int"},
		{"func f() Result<int, string> { return Ok(1) }\nconst R = f()\nfunc main() {}", "a constant cannot be a Result<int, string>: unpack it first"},
		{"type I interface { m() }\ntype P struct { x int }\nfunc (p P) m() {}\nconst X I = P{}\nfunc main() {}", "every worker gets a copy of a constant"},
		{"func main() { const X = []int{1} }", "a constant inside a function is an int, byte, float, bool, char or string, not []int"},
		{"func f() {}\nconst X = f()\nfunc main() {}", "expression has no value"},
		{"const A = []int{1}\nfunc main() { switch 1 {\ncase A[0]:\n} }", "case"},
	} {
		_, err := compile([]byte(c.src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: expected an error with %q, got %v", c.src, c.want, err)
		}
	}

	// across modules (also private, and a constant of a module that uses a constant of another)
	files := map[string]string{
		"main.cgr": "import \"lib/colors\"\nconst MINE = colors.ALL.len() + 1\nfunc main() {\nprintln(colors.ALL, colors.BY_NAME[\"red\"], MINE, colors.count())\n}",
		"lib/colors.cgr": "import \"lib/base\"\nconst ALL = []string{\"red\", \"green\", base.EXTRA}\nconst BY_NAME = index(ALL)\nprivate const HIDDEN = []int{1}\n" +
			"func index(xs []string) map<string, int> {\nm := map<string, int>{}\nfor i, x := range xs {\nm[x] = i\n}\nreturn m\n}\nfunc count() int { return HIDDEN.len() + BY_NAME.len() }",
		"lib/base.cgr": "const EXTRA = strings.repeat(\"b\", 3)",
	}
	exe := buildFile(t, project(t, files), "-g", "-fsanitize=address,undefined", "-fno-strict-aliasing")
	var se bytes.Buffer
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "CGR_TRACE=1")
	cmd.Stderr = &se
	out, err := cmd.Output()
	if err != nil || string(out) != "[red green bbb] 0 4 4\n" || !allFreed(se.String()) {
		t.Errorf("modules: got %q, %v\n%s", out, err, se.String())
	}
	files["main.cgr"] = "import \"lib/colors\"\nfunc main() { println(colors.HIDDEN) }"
	if _, err := compileFile(project(t, files)); err == nil || !strings.Contains(err.Error(), "constant colors.HIDDEN is private") {
		t.Errorf("expected an error about a private constant, got %v", err)
	}
	files["main.cgr"] = "import \"lib/colors\"\nfunc main() { colors.ALL[0] = \"x\" }"
	if _, err := compileFile(project(t, files)); err == nil || !strings.Contains(err.Error(), "'colors.ALL' is a constant and cannot change") {
		t.Errorf("expected an error about changing a constant, got %v", err)
	}
}

// Slices a[i..j], a[i..], a[..j], a[..] (a copy, of arrays and strings) and o.isSome() / o.isNone().
func TestSlicesAndIsSome(t *testing.T) {
	src := `
type P struct { x int }

func find(xs []int, v int) Option<int> {
	for i, x := range xs {
		if x == v {
			return Some(i)
		}
	}
	return None
}

func get(b bool) Option<P> {
	if b {
		return Some(P{x: 1})
	}
	return None
}

func mid(xs []string) []string { return xs[1..xs.len() - 1] }

const DAYS = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

func main() {
	a := []int{10, 20, 30, 40, 50}
	println(a[1..3], a[..2], a[3..], a[..], a[2..2], a[5..], a[..0])
	b := a[1..4] // a copy: changing it leaves a alone
	b[0] = 99
	b.append(7)
	println(a, b)
	n := 3
	println(a[n - 2..n], a[..a.len() - 1], a[n..][0])
	s := "héllo wörld" // in characters, not bytes
	println(s[0..5], s[6..], s[..1], s[..] == s, s[3..3].len(), s[7..8])
	ps := []P{{x: 1}, {x: 2}, {x: 3}}
	qs := ps[1..] // a new array with the same elements (structs are references)
	qs[0].x = 100
	qs.append(P{x: 4})
	println(ps[1].x, ps.len(), qs.len())
	println(mid(DAYS), DAYS[5..].join("+"))
	weekend := DAYS[5..] // a copy of a constant may change
	weekend.append("holiday")
	println(weekend, DAYS.len())
	bs := []byte("abcdef")
	println(bs[2..4], string(bs[..3]))
	var big []int
	for i := 0; i < 10000; i++ {
		big.append(i)
	}
	total := 0
	for i := 0; i < 100; i++ {
		total += big[i * 100..i * 100 + 50].len()
	}
	println(total)
	println(find(a, 30).isSome(), find(a, 31).isNone(), get(true).isSome(), get(false).isNone(), !find(a, 10).isNone())
	if get(true).isSome() && find(a, 99).isNone() {
		println("both")
	}
}
`
	want := `[20 30] [10 20] [40 50] [10 20 30 40 50] [] [] []
[10 20 30 40 50] [99 30 40 7]
[20 30] [10 20 30 40] 40
héllo wörld h true 0 ö
100 3 3
[tue wed thu fri sat] sat+sun
[sat sun holiday] 7
cd abc
5000
true true true true true
both
`
	got := runProgram(t, src, "")
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	for _, c := range []struct{ body, want string }{
		{"a := []int{1, 2}\ni := 3\nprintln(a[1..i])", "panic: slice [1..3] out of range for an array of length 2 (line 4)"},
		{"a := []int{1, 2}\ni := -1\nprintln(a[i..])", "panic: slice [-1..2] out of range for an array of length 2"},
		{"a := []int{1, 2}\ni := 2\nprintln(a[i..1])", "panic: slice [2..1] out of range"},
		{"s := \"hé\"\ni := 3\nprintln(s[..i])", "panic: slice [0..3] out of range for a string of length 2"},
		{"b := []byte(\"hé\")\ni := 4\nprintln(string(b[1..i]))", "panic: slice [1..4] out of range for an array of length 3 (line 4)"},
		{"b := []byte(\"hé\")\ni := 2\nprintln(string(b[i..1]))", "panic: slice [2..1] out of range for an array of length 3"},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "p.cgr")
		os.WriteFile(path, []byte("func main() {\n"+c.body+"\n}\n"), 0o644)
		exe := buildFile(t, path, "-g", "-fsanitize=address,undefined", "-fno-strict-aliasing")
		var se bytes.Buffer
		cmd := exec.Command(exe)
		cmd.Stderr = &se
		if err := cmd.Run(); err == nil || !strings.Contains(se.String(), c.want) {
			t.Errorf("%q: expected %q, got %v\n%s", c.body, c.want, err, se.String())
		}
	}
	for _, c := range []struct{ src, want string }{
		{"func main() { a := []int{1}\nb := a[3..1] }", "slice [3..1]: the start comes after the end"},
		{"func main() { m := map<int, int>{}\nb := m[1..2] }", "a slice a[i..j] works on an array or a string, not on map<int, int>"},
		{"func main() { a := []int{1}\na[0..1] = []int{2} }", "this cannot be assigned to"},
		{"func main() { a := []int{1}\nb := a[-1..] }", "must not be negative"},
		{"func main() { a := []int{1}\nb := a[\"x\"..] }", "must be an integer, not string"},
		{"func f() Result<int, int> { return Ok(1) }\nfunc main() { println(f().value()) }", "type Result<int, int> has no method 'value' (available: isOk, isErr, ok, err, or)"},
		{"func main() { f := math.max }", "math.max is generic: as a value it needs a known function type"},
		{"func main() { var f func(int, string) int = math.max }", "math.max: type parameter T is int and also string"},
		{"func main() { o := Some(1)\nprintln(o.map(2)) }", "type Option<int> has no method 'map' (available: isSome, isNone, or)"},
		{"func main() { o := Some(1)\nprintln(o.isSome(1)) }", "isSome takes no arguments"},
	} {
		_, err := compile([]byte(c.src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: expected an error with %q, got %v", c.src, c.want, err)
		}
	}
}

// The compiler goes on after an error and reports up to 12 at once: type errors per statement (without follow-up
// errors for a variable whose declaration failed), syntax errors per statement and declaration, in several files.
func TestManyErrors(t *testing.T) {
	check := func(name string, err error, want string) {
		t.Helper()
		if err == nil || err.Error() != want {
			t.Errorf("%s: got\n%v\nwant\n%s", name, err, want)
		}
	}
	_, err := compile([]byte(`type P struct {
	x int
}

func f(a int) int {
	b := a + "x"
	println(b)
	c := b * 2
	return c
}

func g() {
	var p P
	p.y = 3
	for i := 0; i < 3; i++ {
		if i == "a" {
			println(i)
		}
		k := i
		k = true
	}
}

func h() string {
	return 5
}

func main() {
	f(1, 2)
	switch 3 {
	case 1:
		y := nothing
		println(y.z, y + 1)
	case 2:
		println(h().foo())
	}
}
`))
	check("types", err, `6:9: + on a string works with a string or char, not with int and string
14:3: P has no field 'y'
16:8: cannot compare int and string with ==
20:7: cannot use a value of type bool as int
25:9: cannot use an integer constant as string
29:3: f expects 1 argument(s), got 2
32:8: unknown name 'nothing'
35:14: a string has no method 'foo' (available: len, size)`)

	var src strings.Builder
	src.WriteString("func main() {\n")
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&src, "\tx%d := missing%d\n", i, i)
	}
	src.WriteString("}\n")
	_, err = compile([]byte(src.String()))
	var lines []string
	for i := 0; i < 12; i++ {
		lines = append(lines, fmt.Sprintf("%d:%d: unknown name 'missing%d'", i+2, 8+len(fmt.Sprint(i))-1, i))
	}
	check("limit", err, strings.Join(lines, "\n")+"\ntoo many errors (stopped after 12)")

	_, err = compile([]byte(`func f() {
	x :=
	y := 3 +
	println(y)
}

func g( {
}

type T struct {
	a int
	b
}

func main() {
	z := [1, 2]
	if x {
}
`))
	check("syntax", err, `3:4: expected ';', got ':='
7:9: expected 'name', got '{'
12:3: expected 'name', got end of line
16:8: an array has no fixed length: write []T, optionally with an expected size in the declaration (var a []int(100))
19:1: expected '}', got end of file`)

	// syntax errors in several files; type errors only when the syntax is right
	_, err = compileFile(project(t, map[string]string{
		"main.cgr": "import \"a\"\nfunc main() {\n\ta.f()\n\tx := ]\n}",
		"a.cgr":    "func f() {\n\ty := )\n}\nfunc g() int { return \"no type error yet\" }",
	}))
	if err == nil || !strings.Contains(err.Error(), "a.cgr:2:7: ") || !strings.Contains(err.Error(), "main.cgr:4:7: ") ||
		strings.Contains(err.Error(), "no type error") {
		t.Errorf("files: got %v", err)
	}
}

// For puzzles like Advent of Code: uint, structs as map keys, the module heap, strings.lines/fields/ints and o.or(d).
func TestPuzzleHelpers(t *testing.T) {
	src := `
type Point struct {
	x, y int
}

type State struct {
	pos  Point
	dir  byte
	name string
	done bool
	big  uint
}

type Step struct {
	dist int
	at   Point
}

func closer(a, b Step) bool { return a.dist < b.dist }
func less(a, b int) bool { return a < b }
func more(a, b string) bool { return a > b }

func fnv(s string) uint {
	var h uint = 14695981039346656037
	for _, b := range []byte(s) {
		h = (h ^ uint(b)) * 1099511628211
	}
	return h
}

// Dijkstra on a grid of digits (the cost of entering a cell)
func shortest(grid []string) int {
	h := grid.len()
	w := grid[0].len()
	dist := map<Point, int>{}
	q := heap.of(closer)
	q.push(Step{dist: 0, at: {x: 0, y: 0}})
	dist[Point{}] = 0
	for !q.isEmpty() {
		s := q.pop().or(Step{})
		if s.dist > dist.get(s.at).or(1 << 60) {
			continue
		}
		if s.at.x == w - 1 && s.at.y == h - 1 {
			return s.dist
		}
		for _, d := range []Point{{x: 1}, {x: -1}, {y: 1}, {y: -1}} {
			n := Point{x: s.at.x + d.x, y: s.at.y + d.y}
			if n.x < 0 || n.y < 0 || n.x >= w || n.y >= h {
				continue
			}
			nd := s.dist + int(grid[n.y][n.x]) - 48
			if nd < dist.get(n).or(1 << 60) {
				dist[n] = nd
				q.push(Step{dist: nd, at: n})
			}
		}
	}
	return -1
}

func okU(r Result<uint, string>) string {
	switch r {
	case Ok(v):
		return strings.utoa(v)
	case Err(e):
		return e
	}
}

func main() {
	// uint: wraps, unsigned division, comparison and shifts; literals above the int range
	var a uint = 3
	b := uint(10)
	println(a + b, a - b, a * b, b / a, b % a, a << 62, ^a, a >> 1, -a, a < b, a - b > a)
	println(fnv("hello"), strings.utoa(^uint(0)), okU(strings.atou("18446744073709551615")), okU(strings.atou("18446744073709551616")),
		int(^uint(0)), uint(-1), uint(2.5), uint(-3.7), byte(a + 255), 0xFFFFFFFFFFFFFFFF)
	us := []uint{5, 1, ^uint(0), 3}
	us.sort()
	println(us)
	var total uint
	for i := uint(0); i < 5; i++ {
		total += i << 40
	}
	println(total, total % 7)

	// structs as map keys: compared by content, copied into the map
	seen := map<Point, int>{}
	p := Point{x: 1, y: 2}
	seen[p] = 5
	p.x = 9
	println(seen[Point{x: 1, y: 2}], seen.has(p), seen.len())
	for i := 0; i < 1000; i++ {
		q := Point{x: i % 10, y: i / 10}
		seen[q] = seen.get(q).or(0) + 1
	}
	println(seen.len(), seen[Point{x: 3, y: 4}], seen[Point{x: 1, y: 2}])
	seen.delete(Point{})
	println(seen.len(), seen.keys()[0].x)
	states := map<State, bool>{}
	states[State{pos: {x: 1, y: 1}, dir: 2, name: "a", big: ^uint(0)}] = true
	println(states.has(State{pos: {x: 1, y: 1}, dir: 2, name: "a", big: ^uint(0)}),
		states.has(State{pos: {x: 1, y: 1}, dir: 2, name: "b", big: ^uint(0)}),
		states.has(State{pos: {x: 1, y: 2}, dir: 2, name: "a", big: ^uint(0)}))
	big := map<uint, string>{}
	big[^uint(0)] = "max"
	println(big[^uint(0)])

	// heap
	h := heap.of(less)
	for _, x := range strings.ints("5, 3, -8, 13, 1, 2, 21") {
		h.push(x)
	}
	println(h.len(), h.peek().or(0))
	var out []int
	for !h.isEmpty() {
		out.append(h.pop().or(0))
	}
	println(out, h.pop().isNone(), h.peek().or(-1))
	words := heap.of(more)
	words.push("b")
	words.push("c")
	words.push("a")
	println(words.pop().or(""), words.len())
	var many []int
	n := heap.of(less)
	for i := 0; i < 5000; i++ {
		n.push((i * 7919) % 5003)
	}
	for !n.isEmpty() {
		many.append(n.pop().or(0))
	}
	sorted := true
	for i := 1; i < many.len(); i++ {
		sorted = sorted && many[i - 1] <= many[i]
	}
	println(many.len(), sorted)
	println(shortest(strings.lines("1163751742\n1381373672\n2136511328\n3694931569\n7463417111\n1319128137\n1359912421\n3125421639\n1293138521\n2311944581\n")))

	// strings
	println(strings.fields("  a b\tc  \n d "), strings.ints("Sensor at x=2, y=-18: closest beacon is at x=-2, y=15"),
		strings.ints("1-3 a: abcde"), strings.ints("Button A: X+94, Y=-34 (x3)"), strings.ints("none").len())
	println(strings.lines("a\r\nb\n\nc"), strings.lines("").len(), strings.lines("x\n"), strings.lines("x\n\n").len())

	// o.or(d)
	var m map<string, int>
	m["a"] = m.get("a").or(0) + 1
	m["a"] = m.get("a").or(0) + 1
	var none Option<Point> = None
	println(m["a"], m.get("b").or(-1), none.or(Point{x: 7}).x, Some(Point{x: 3}).or(Point{}).x)
}
`
	want := `13 18446744073709551609 30 3 1 13835058055282163712 18446744073709551612 1 18446744073709551613 true true
11831194018420276491 18446744073709551615 18446744073709551615 too large: "18446744073709551616" -1 18446744073709551615 3 0 2 18446744073709551615
[1 3 5 18446744073709551615]
10995116277760 6
5 false 1
1000 1 6
999 1
true false false
max
7 -8
[-8 1 2 3 5 13 21] true -1
c 2
5000 true
40
[a b c d] [2 -18 -2 15] [1 3] [94 -34 3] 0
[a b  c] 0 [x] 2
2 -1 7 3
`
	if got := runProgram(t, src, ""); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	for _, c := range []struct{ src, want string }{
		{"func main() { var u uint = 1\nvar i int = 2\nprintln(u + i) }", "mismatched types: uint + int"},
		{"func main() { var u uint = -1 }", "constant -1 does not fit in a uint"},
		{"func main() { var i int = 18446744073709551615 }", "cannot use a value of type uint as int"},
		{"func main() { x := 18446744073709551616 }", "invalid or too large number"},
		{"func main() { var u uint = 1\nx := u + 1.5 }", "mismatched types: uint + float"},
		{"type P struct { xs []float }\nfunc main() { var m map<P, int> }", "P cannot be a map key: an element of []float is a float"},
		{"type P struct { f float }\nfunc main() { var m map<P, int> }", "P cannot be a map key: field 'f' is a float"},
		{"type P struct { x int }\nfunc main() { println(json.encode(map<P, int>{})) }", "the keys of a JSON object are text"},
		{"func main() { o := Some(1)\nprintln(o.or(\"x\")) }", "cannot use a value of type string as int"},
		{"func main() { o := Some(1)\nprintln(o.or()) }", "or expects one argument"},
		{"func f(a, b int) bool { return a < b }\nfunc main() { h := heap.of(f)\nh.push(\"x\") }", "cannot use a value of type string as int"},
	} {
		_, err := compile([]byte(c.src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: expected an error with %q, got %v", c.src, c.want, err)
		}
	}
}

// captureStdout runs f and gives what it wrote to stdout.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	w.Close()
	os.Stdout = old
	return <-done
}

// cgrc test: a project with a main program, a module with a private function, passing, failing, fatal, skipped and
// panicking tests.
func TestTestCommand(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler")
	}
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "lib"), 0o755)
	write := func(name, src string) { os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644) }
	write("main.cgr", "import \"lib/shapes\"\n\nfunc double(x int) int {\n\treturn x * 2\n}\n\nfunc main() {\n\tprintln(double(shapes.area(2, 3)))\n}\n")
	write("main_test.cgr", `func testDouble(t testing.T) {
	if double(3) != 6 {
		t.error("double(3) is wrong")
	}
}

func testFails(t testing.T) {
	got := double(2)
	t.logf("computing %d", got)
	if got != 5 {
		t.errorf("double(2) = %d, want %d", got, 5)
	}
}

func testFatal(t testing.T) {
	t.fatal("stop here")
	t.log("never")
}

func testPanics(t testing.T) {
	a := []int{1}
	println(a[3])
}

func testSkipped(t testing.T) {
	t.skip("not today")
}
`)
	write("lib/shapes.cgr", "func area(w, h int) int {\n\treturn mul(w, h)\n}\n\nprivate func mul(a, b int) int {\n\treturn a * b\n}\n")
	write("lib/shapes_test.cgr", "func testArea(t testing.T) {\n\tif area(2, 3) != 6 {\n\t\tt.errorf(\"area = %d\", area(2, 3))\n\t}\n}\n\nfunc testPrivate(t testing.T) {\n\tif mul(4, 5) != 20 {\n\t\tt.error(\"mul\")\n\t}\n}\n")
	var status int
	out := captureStdout(t, func() { status = testMain([]string{dir + "/..."}) })
	for _, want := range []string{
		"ok  \t" + filepath.Join(dir, "lib/shapes"),
		"--- FAIL: testFails", "main_test.cgr:9: computing 4", "main_test.cgr:11: double(2) = 4, want 5",
		"--- FAIL: testFatal", "main_test.cgr:16: stop here",
		"--- FAIL: testPanics", "panic: index out of range",
		"FAIL\t" + filepath.Join(dir, "main"),
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	for _, not := range []string{"never", "testDouble", "testSkipped", "testArea"} {
		if strings.Contains(out, not) {
			t.Errorf("%q should not be in:\n%s", not, out)
		}
	}
	if status != 1 {
		t.Errorf("status %d, want 1", status)
	}
	out = captureStdout(t, func() { status = testMain([]string{"-v", "-run", "Double|Skip", dir}) })
	for _, want := range []string{"=== RUN   testDouble", "--- PASS: testDouble", "main_test.cgr:26: not today", "--- SKIP: testSkipped", "ok  \t"} {
		if !strings.Contains(out, want) {
			t.Errorf("-v: missing %q in:\n%s", want, out)
		}
	}
	if status != 0 {
		t.Errorf("-run: status %d, want 0", status)
	}
	// a test with a wrong signature, and a test file on its own (without a module next to it)
	write("solo_test.cgr", "func add(a, b int) int { return a + b }\n\nfunc testAdd(t testing.T) {\n\tif add(1, 2) != 3 {\n\t\tt.error(\"bad\")\n\t}\n}\n\nfunc testBad(x int) {}\n")
	out = captureStdout(t, func() { status = testMain([]string{filepath.Join(dir, "solo_test.cgr")}) })
	if !strings.Contains(out, "test testBad must be func testBad(t testing.T)") || status != 1 {
		t.Errorf("wrong signature: %d\n%s", status, out)
	}
	write("solo_test.cgr", "func add(a, b int) int { return a + b }\n\nfunc testAdd(t testing.T) {\n\tif add(1, 2) != 3 {\n\t\tt.error(\"bad\")\n\t}\n}\n")
	out = captureStdout(t, func() { status = testMain([]string{filepath.Join(dir, "solo_test.cgr")}) })
	if !strings.Contains(out, "ok  \t") || status != 0 {
		t.Errorf("solo: %d\n%s", status, out)
	}
	// compile errors in t.errorf are checked like fmt.sprintf
	write("solo_test.cgr", "func testAdd(t testing.T) {\n\tt.errorf(\"%d\", \"x\")\n}\n")
	out = captureStdout(t, func() { status = testMain([]string{filepath.Join(dir, "solo_test.cgr")}) })
	if !strings.Contains(out, "%d needs an integer, not string") || !strings.Contains(out, "[build failed]") {
		t.Errorf("errorf: %d\n%s", status, out)
	}
}

// cgrc fmt -l / -w on files and directories.
func TestFmtCommand(t *testing.T) {
	dir := t.TempDir()
	messy := filepath.Join(dir, "a.cgr")
	os.WriteFile(messy, []byte("func main(){\nx:=1+2\nprintln(x)}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.cgr"), []byte("func main() {\n\tprintln(1)\n}\n"), 0o644)
	out := captureStdout(t, func() { fmtMain([]string{"-l", dir}) })
	if strings.TrimSpace(out) != messy {
		t.Errorf("-l: %q", out)
	}
	captureStdout(t, func() { fmtMain([]string{"-w", messy}) })
	b, _ := os.ReadFile(messy)
	if string(b) != "func main() {\n\tx := 1 + 2\n\tprintln(x) }\n" {
		t.Errorf("-w: %q", b)
	}
	os.WriteFile(messy, []byte("func main() { x := }\n"), 0o644)
	if status := fmtMain([]string{"-l", messy}); status != 2 {
		t.Errorf("a syntax error: status %d", status)
	}
}

// #line: the generated C names the .cgr lines; after a function the numbering returns to the C file itself.
func TestLineDirectives(t *testing.T) {
	src := "func boom(a []int, i int) int {\n\tx := a[i]\n\treturn x * 2\n}\n\nfunc main() {\n\tprintln(boom([]int{1}, 0))\n}\n"
	c, err := compile([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(c, "\n")
	found := map[string]bool{}
	for i, l := range lines {
		if !strings.HasPrefix(l, "#line ") {
			continue
		}
		var n int
		var file string
		fmt.Sscanf(l, "#line %d %s", &n, &file)
		if file == "\"program.c\"" {
			if n != i+2 { // the line after the directive (i+1, counted from 1) is line i+2
				t.Errorf("line %d: %s, want %d", i+1, l, i+2)
			}
			continue
		}
		found[fmt.Sprint(n)] = true
	}
	for _, want := range []string{"1", "2", "3", "6", "7"} {
		if !found[want] {
			t.Errorf("no #line %s", want)
		}
	}
}

// t.panics, t.panicsWith and testing.catch: the function runs in a copy of the process.
func TestPanicsInTests(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "calc.cgr"), []byte("func divide(a, b int) int {\n\treturn a / b\n}\n\nfunc at(a []int, i int) int {\n\treturn a[i]\n}\n\nfunc main() {\n\tprintln(divide(6, 3))\n}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "calc_test.cgr"), []byte(`func divideByZero() {
	println(divide(1, 0))
}

func outOfRange() {
	println(at([]int{1, 2}, 5))
}

func fine() {
	println("no panic here")
}

func testPanics(t testing.T) {
	t.panics(divideByZero)
	t.panicsWith(outOfRange, "index out of range")
}

func testWrongText(t testing.T) {
	t.panicsWith(outOfRange, "division")
}

func testNoPanic(t testing.T) {
	t.panics(fine)
}

func testCatch(t testing.T) {
	if msg := testing.catch(divideByZero) {
		t.logf("caught: %s", msg)
	} else {
		t.error("expected a panic")
	}
	if testing.catch(fine).isSome() {
		t.error("fine panicked")
	}
	println("still here")
}
`), 0o644)
	var status int
	out := captureStdout(t, func() { status = testMain([]string{"-v", dir}) })
	for _, want := range []string{
		"--- PASS: testPanics",
		"calc_test.cgr:19: the function panicked with \"index out of range (line 6)\", which does not contain \"division\"",
		"--- FAIL: testWrongText",
		"calc_test.cgr:23: the function did not panic", "--- FAIL: testNoPanic",
		"calc_test.cgr:28: caught: division by zero (line 2)", "still here", "--- PASS: testCatch",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if status != 1 {
		t.Errorf("status %d", status)
	}
	// the same under AddressSanitizer
	out = captureStdout(t, func() { status = testMain([]string{"-asan", "-run", "Panics|Catch", dir}) })
	if status != 0 || strings.Contains(out, "AddressSanitizer") {
		t.Errorf("-asan: %d\n%s", status, out)
	}
}

// A test that ends while a server connection waits for its handler passes under AddressSanitizer: when main returns,
// the objects of the waiting coroutines are released without closing their sockets, which the leak check reported.
func TestAsanServerBusyAtEnd(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil || runtime.GOOS == "windows" {
		t.Skip("no C compiler with AddressSanitizer")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "busy_test.cgr"), []byte(`import "http"
import "net"
import "testing"
import "time"

type Slow struct{}

func (s Slow) handle(r http.Request) http.Response {
	time.sleep(300 * time.MILLISECOND)
	return http.reply(200, "slow")
}

func testBusy(t testing.T) {
	l := net.listen("127.0.0.1:0") else err {
		t.fatal(err)
		return
	}
	run http.serveOn(l, Slow{})
	if http.send("GET", "http://" + l.addr() + "/", map<string, string>{}, "", 100).isOk() {
		t.error("no time limit")
	}
}
`), 0o644)
	var status int
	out := captureStdout(t, func() { status = testMain([]string{"-asan", dir}) })
	if status != 0 || strings.Contains(out, "Sanitizer") {
		t.Errorf("-asan: %d\n%s", status, out)
	}
}

// A select over channels and links together, under ThreadSanitizer: a channel case (this worker) and a link case
// (another worker) can fire at the same moment.
func TestMixedSelectThreadSanitizer(t *testing.T) {
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler found")
	}
	src, err := os.ReadFile("../../examples/mixedselect.cgr")
	if err != nil {
		t.Fatal(err)
	}
	csrc, err := compile(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cfile, exe := filepath.Join(dir, "p.c"), filepath.Join(dir, "p")
	os.WriteFile(cfile, []byte(csrc), 0o644)
	if out, err := exec.Command(cc, "-g", "-O1", "-pthread", "-fsanitize=thread", "-fno-strict-aliasing", "-o", exe, cfile, "-lm").CombinedOutput(); err != nil {
		t.Skipf("ThreadSanitizer not available: %v\n%s", err, out)
	}
	want, _ := os.ReadFile("../../examples/mixedselect.out")
	for i := 0; i < 5; i++ {
		var so, se bytes.Buffer
		cmd := exec.Command(exe)
		cmd.Stdout, cmd.Stderr = &so, &se
		if err := cmd.Run(); err != nil || strings.Contains(se.String(), "ThreadSanitizer") {
			t.Fatalf("run %d: %v\n%s", i, err, se.String())
		}
		if so.String() != string(want) {
			t.Fatalf("run %d: unexpected output\n%s", i, so.String())
		}
	}
}

// cgrc doc: the standard library, a declaration, a method, a search over all modules, a module of your own, private
// declarations, the source, and the JSON for the manual (every public function of the standard library has a comment).
func TestDocCommand(t *testing.T) {
	run := func(args ...string) (string, int) {
		var status int
		out := captureStdout(t, func() { status = docMain(args) })
		return out, status
	}
	expect := func(out string, status int, wants ...string) {
		t.Helper()
		if status != 0 {
			t.Errorf("status %d:\n%s", status, out)
		}
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Errorf("missing %q in:\n%s", w, out)
			}
		}
	}
	out, st := run()
	expect(out, st, "strings   working with text.", "net       TCP connections", "builtin")
	out, st = run("strings")
	expect(out, st, "module strings // the standard library", "func split(s, sep string) []string", "\nfunc trim(s string) string\n")
	if strings.Contains(out, "isWordByte") {
		t.Errorf("a private function is shown:\n%s", out)
	}
	out, st = run("strings.split")
	expect(out, st, "func split(s, sep string) []string\n    split splits s at every sep")
	out, st = run("strings", "Split") // case is ignored when nothing matches exactly
	expect(out, st, "func split(s, sep string)")
	out, st = run("net.Conn")
	expect(out, st, "type Conn struct { ... }\n    Conn is a TCP connection", "func (c Conn) readLine() Option<string>")
	out, st = run("net.Conn.readLine")
	expect(out, st, "readLine reads the next line")
	out, st = run("readLine") // in every module
	expect(out, st, "module net", "module os")
	out, st = run("fmt.sscanf") // written by the compiler
	expect(out, st, "func sscanf(text string, format string, variables ...) Result<int, string>")
	out, st = run("testing.T.errorf")
	expect(out, st, "func (t T) errorf(format string, args ...)")
	out, st = run("-src", "strings.trim")
	expect(out, st, "func trim(s string) string {", "\n}\n")
	out, st = run("-u", "strings.isWordByte")
	expect(out, st, "func isWordByte(c byte) bool")
	out, st = run("builtin")
	expect(out, st, "println(x, ...)", "o.isSome()")
	if _, st := run("strings.splt"); st != 1 {
		t.Errorf("an unknown name: status %d", st)
	}
	// a module of your own
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "geo"), 0o755)
	os.WriteFile(filepath.Join(dir, "geo", "shape.cgr"), []byte("// shape: shapes.\n\n// Circle is round.\ntype Circle struct {\n\tr float\n}\n\n// area of the circle.\nfunc (c Circle) area() float {\n\treturn 3.14 * c.r * c.r\n}\n\nprivate func helper() {}\n\nconst PI = 3.14 // about\n"), 0o644)
	wd, _ := os.Getwd()
	os.Chdir(dir)
	defer os.Chdir(wd)
	out, st = run("geo/shape")
	expect(out, st, "module shape // import \"geo/shape\"", "shape: shapes.", "const PI = 3.14", "type Circle struct { ... }\n    func (c Circle) area() float")
	out, st = run("geo/shape.Circle.area")
	expect(out, st, "func (c Circle) area() float\n    area of the circle.")
	out, st = run("-all", "geo/shape")
	expect(out, st, "type Circle struct {\n\tr float\n}\n    Circle is round.")
	os.Chdir(wd)
	// JSON: every public function and type of the standard library is documented
	out, st = run("-json")
	expect(out, st)
	var mods map[string]struct {
		Doc     string
		Entries []struct{ Kind, Name, Recv, Sig, Doc string }
	}
	if err := json.Unmarshal([]byte(out), &mods); err != nil {
		t.Fatal(err)
	}
	for name, m := range mods {
		if m.Doc == "" {
			t.Errorf("module %s has no comment at the top", name)
		}
		for _, e := range m.Entries {
			if e.Doc == "" && e.Kind != "const" {
				t.Errorf("%s.%s has no comment", name, strings.TrimPrefix(e.Recv+"."+e.Name, "."))
			}
		}
	}
}

// A panic in a coroutine releases the variables of the frames it gives up before it jumps back (those frames are
// overwritten afterwards): AddressSanitizer with detect_stack_use_after_return sees any read of them.
func TestPanicReleasesFrames(t *testing.T) {
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler found")
	}
	src, _ := os.ReadFile("../../examples/panics.cgr")
	want, _ := os.ReadFile("../../examples/panics.out")
	csrc, err := compile(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cfile, exe := filepath.Join(dir, "p.c"), filepath.Join(dir, "p")
	os.WriteFile(cfile, []byte(csrc), 0o644)
	args := append([]string{"-pthread", "-O1", "-g", "-fsanitize=address", "-fno-strict-aliasing", "-o", exe, cfile}, codegen.Libs(csrc)...)
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("C compilation failed: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var so, se bytes.Buffer
	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = append(os.Environ(), "ASAN_OPTIONS=detect_stack_use_after_return=1", "LC_ALL=", "LANG=C")
	cmd.Stdout, cmd.Stderr = &so, &se
	cmd.Run()
	if strings.Contains(se.String(), "AddressSanitizer") || so.String() != string(want) {
		t.Errorf("got:\n%s\n%s", so.String(), se.String())
	}
}

// os.Command.start: output as lines (stdout and stderr together), the exit code, unset, kill of the whole process
// group, lookPath, and a program that does not exist.
func TestProcesses(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	t.Setenv("CGR_X", "bad")
	src := `func main() {
	println(os.lookPath("sh").isSome(), os.lookPath("no-such-program-xyz").isNone(), os.lookPath("/bin/sh").isSome())
	p := os.Command{name: "sh", args: []string{"-c", "echo one; echo two 1>&2; printf 'three\\r\\nfour'; exit 3"}}.start() else {
		panic("start")
	}
	for line := range p {
		println("line:", line)
	}
	println("code", p.wait(), p.running())
	q := os.Command{name: "sh", args: []string{"-c", "echo $CGR_X-$A"}, env: map<string, string>{"A": "a"}, unset: []string{"CGR_X"}}.start() else {
		panic("start2")
	}
	println(q.wait(), q.readLine(), q.readLine())
	r := os.Command{name: "sh", args: []string{"-c", "sleep 30 & sleep 30; echo never"}}.start() else {
		panic("start3")
	}
	run func() {
		time.sleep(200 * time.MILLISECOND)
		println("kill", r.kill())
	}()
	t := time.now()
	println("code", r.wait(), time.since(t) < 5 * time.SECOND, r.readLine())
	switch (os.Command{name: "no-such-program-xyz"}).start() {
	case Ok(_):
		println("??")
	case Err(e):
		println(e)
	}
}
`
	want := `true true true
line: one
line: two
line: three
line: four
code 3 false
0 Some(-a) None
kill Ok(true)
code 143 true None
cannot run "no-such-program-xyz": the file or directory does not exist
`
	if got := runProgram(t, src, ""); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// The module zip against Go's archive/zip: an archive from Go (with data descriptors, as the Wails designer's .gui
// files) is read by cgr, and an archive from cgr is read and checked by Go.
func TestZip(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: "gui.json", Method: zip.Deflate, Modified: time.Date(2025, 3, 4, 5, 6, 8, 0, time.Local)})
	w.Write(bytes.Repeat([]byte(`{"version":1}`), 500))
	w, _ = zw.Create("stored/naïve.txt")
	w.Write([]byte("x"))
	w, _ = zw.CreateHeader(&zip.FileHeader{Name: "empty", Method: zip.Store})
	zw.Close()
	os.WriteFile(filepath.Join(dir, "go.zip"), buf.Bytes(), 0o644)
	src := `func main() {
	b := os.readBytes("` + filepath.ToSlash(dir) + `/go.zip") else {
		panic("readBytes")
	}
	files := zip.read(b) else {
		panic("read")
	}
	for _, f := range files {
		println(f.name, f.data.len(), f.modified.year())
	}
	println(string(files[0].data[..13]), files[0].modified.month(), files[0].modified.second())
	out := zip.write([]zip.File{zip.File{name: "a/b.txt", data: []byte(strings.repeat("ab", 3000))}, zip.File{name: "tiny", data: []byte("t")}})
	os.writeBytes("` + filepath.ToSlash(dir) + `/cgr.zip", out) else {
		panic("write")
	}
	println(zip.read(out[..out.len() - 30]), zip.readLimit(out, 10))
}
`
	want := "gui.json 6500 2025\nstored/naïve.txt 1 1980\nempty 0 1980\n{\"version\":1} 3 8\nErr(zip: it is not a zip archive) Err(zip: a/b.txt is too large)\n"
	got := runProgram(t, src, "")
	got = regexp.MustCompile(`naïve.txt 1 \d+\nempty 0 \d+`).ReplaceAllString(got, "naïve.txt 1 1980\nempty 0 1980")
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	zr, err := zip.OpenReader(filepath.Join(dir, "cgr.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for i, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc) // (checks the CRC-32)
		rc.Close()
		if err != nil || (i == 0 && (f.Name != "a/b.txt" || f.Method != zip.Deflate || string(data) != strings.Repeat("ab", 3000))) ||
			(i == 1 && (f.Name != "tiny" || f.Method != zip.Store || string(data) != "t")) {
			t.Errorf("%d %s: %v %q", i, f.Name, err, data)
		}
	}
}

// else if x := e { ... }: the value of an Option or Result after an else (it was dropped: neither branch ran).
func TestElseIfLet(t *testing.T) {
	src := `func get(n int) Option<int> {
	if n > 0 {
		return Some(n)
	}
	return None
}

func parse(s string) Result<int, string> {
	return strings.atoi(s)
}

func describe(a bool, n int, s string) string {
	if a {
		return "a"
	} else if v := get(n) {
		return "some " + strings.itoa(v)
	} else if w := parse(s) {
		return "parsed " + strings.itoa(w)
	} else if s == "x" {
		return "x"
	} else {
		return "none"
	}
}

func main() {
	println(describe(true, 1, ""), describe(false, 2, ""), describe(false, 0, "7"), describe(false, 0, "x"), describe(false, 0, "y"))
	total := 0
	for i := 0; i < 4; i++ {
		if i == 0 {
			total += 100
		} else if v := get(i - 1) {
			total += v
		}
	}
	println(total)
}
`
	if got := runProgram(t, src, ""); got != "a some 2 parsed 7 x none\n103\n" {
		t.Errorf("got %q", got)
	}
}

// The conveniences of one batch: methods and == of Result and Option, else after an assignment and a return, \x and
// \u{...} escapes, struct literals in the header of if/for, and math.round, trunc and generic min/max.
func TestConveniences(t *testing.T) {
	src := `type P struct {
	x int
}

type Counter struct {
	n int
}

func (c Counter) next() Option<int> {
	if c.n >= 3 {
		return None
	}
	c.n++
	return Some(c.n)
}

func parse(s string) Result<int, string> {
	return strings.atoi(s)
}

func show(s string) string {
	n := parse(s) else err {
		return "bad"
	}
	return strings.itoa(n)
}

func first(a []string) string {
	return a.pop() else {
		return "empty"
	}
}

func main() {
	r := parse("12")
	bad := parse("x")
	println(r.isOk(), r.isErr(), bad.isErr(), r.or(0), bad.or(-1), r.ok(), bad.ok(), bad.err().isSome(), r.err())
	println(r == Ok(12), r != Ok(12), r == Ok(13), bad == r, parse("12") == r)
	var o Option<string> = Some("a")
	p := P{x: 1}
	var op Option<P> = Some(p)
	println(o == Some("a"), o == None, o != None, op == Some(p), op == Some(P{x: 1}))
	port := 8080
	port = strings.atoi("x") else {
		println("keeping", port)
	}
	println(port, show("5"), show("y"), first([]string{}), first([]string{"z"}))
	s := "\x1b[1m\u{263A}\u{1F642}"
	println(s.len(), int(s[0]), s[4..], '\u{e9}', "\x41")
	for x := range Counter{} {
		print(x, " ")
	}
	for x := range Counter{n: 2} {
		print(x, " ")
	}
	if p.x == P{x: 1}.x {
		println("header literal")
	}
	println(math.min(3, 4), math.max(2.5, 1.0), math.min("b", "a"), math.round(2.5), math.round(-2.5), math.round(0.49999999999999994), math.trunc(-2.7))
}
`
	want := "true false true 12 -1 Some(12) None true None\ntrue false false false true\ntrue false true true true\n" +
		"keeping 8080\n8080 5 bad empty z\n6 27 ☺🙂 é A\n1 2 3 3 header literal\n3 2.5 a 3 -3 0 -2\n"
	if got := runProgram(t, src, ""); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A generic function as a value where the function type is known: the parameter and result types bind T.
func TestGenericFunctionValues(t *testing.T) {
	src := `func apply(f func(float, float) float, a, b float) float {
	return f(a, b)
}

func pick<T>(a, b T) T {
	return a
}

func main() {
	var f func(string, string) string = math.max
	println(f("a", "b"), apply(math.min, 2.5, 1.5))
	g := map<string, func(int, int) int>{"pick": pick, "max": math.max}
	g["min"] = math.min
	println(g["pick"](1, 2), g["max"](1, 2), g["min"](1, 2))
}
`
	if got := runProgram(t, src, ""); got != "b 1.5\n1 2 1\n" {
		t.Errorf("got %q", got)
	}
}
