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
