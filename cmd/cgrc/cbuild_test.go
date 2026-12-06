package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The build cache: the same C code again is taken from the cache (also from another C file name, as cgrc app dev
// has), other C code or other options are compiled, CGR_NOCACHE turns it off, and the cache keeps at most
// buildCacheSize programs.
func TestBuildCache(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler")
	}
	t.Setenv("CGR_CACHE", t.TempDir())
	t.Setenv("CGR_NOCACHE", "")
	dir := t.TempDir()
	build := func(src, cname string, opts ...string) (string, bool) {
		t.Helper()
		file := filepath.Join(dir, "p.cgr")
		os.WriteFile(file, []byte(src), 0o644)
		cpath := filepath.Join(dir, cname)
		cfileName = cpath
		csrc, _, err := compileProgram(file)
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(cpath, []byte(csrc), 0o644)
		exe := filepath.Join(dir, "p")
		cached, err := ccBuild("cc", opts, exe, cpath, csrc, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(exe).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out)), cached
	}
	hello := "func main() {\n\tprintln(\"hello\")\n}\n"
	if out, cached := build(hello, "a.c", "-O0"); out != "hello" || cached {
		t.Errorf("first build: %q, cached %v", out, cached)
	}
	if out, cached := build(hello, "b.c", "-O0"); out != "hello" || !cached {
		t.Errorf("the same program from another C file: %q, cached %v", out, cached)
	}
	if out, cached := build(hello, "b.c", "-O1"); out != "hello" || cached {
		t.Errorf("other options: %q, cached %v", out, cached)
	}
	if out, cached := build(strings.Replace(hello, "hello", "bye", 1), "b.c", "-O0"); out != "bye" || cached {
		t.Errorf("another program: %q, cached %v", out, cached)
	}
	if out, cached := build(hello, "b.c", "-O0"); out != "hello" || !cached {
		t.Errorf("back to the first: %q, cached %v", out, cached)
	}
	// the same program in another folder: its #line directives name another .cgr file (a debugger must find it), so
	// it is built again, although the name of its C file (p.c next to p.cgr) is a prefix of that .cgr name
	dir = t.TempDir()
	if out, cached := build(hello, "p.c", "-O0"); out != "hello" || cached {
		t.Errorf("another folder: %q, cached %v", out, cached)
	}
	t.Setenv("CGR_NOCACHE", "1")
	if _, cached := build(hello, "b.c", "-O0"); cached {
		t.Error("CGR_NOCACHE=1 still uses the cache")
	}
	t.Setenv("CGR_NOCACHE", "")
	for i := 0; i < buildCacheSize+3; i++ {
		build(strings.Replace(hello, "hello", strings.Repeat("x", i+1), 1), "b.c", "-O0")
	}
	entries, _ := os.ReadDir(filepath.Join(os.Getenv("CGR_CACHE"), "builds"))
	if len(entries) != buildCacheSize {
		t.Errorf("%d programs in the cache, want %d", len(entries), buildCacheSize)
	}
}

// A build in parts (cgrc app dev, cgrc -parts): the program works as in one C file, a second build compiles nothing,
// and a change in one module compiles only that part.
func TestBuildParts(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler")
	}
	t.Setenv("CGR_CACHE", t.TempDir())
	geo := "type P struct {\n\tx, y int\n}\n\nfunc area(p P) int {\n\treturn p.x * p.y\n}\n"
	main := project(t, map[string]string{
		"lib/geo.cgr": geo,
		"main.cgr": "import \"lib/geo\"\n\ntype Shape interface {\n\tname() string\n}\n\ntype Sq struct {\n\ts int\n}\n\n" +
			"func (q Sq) name() string {\n\treturn \"square\"\n}\n\nconst SIZES = map<string, int>{\"a\": 1}\n\n" +
			"func main() {\n\tvar s Shape = Sq{s: 2}\n\tm := map<string, int>{\"b\": 2}\n\tf := strings.upper\n" +
			"\tprintln(geo.area(geo.P{x: 2, y: 3}), s.name(), m, SIZES[\"a\"], f(\"x\"), json.encode(m), set<int>{1} == set<int>{1})\n" +
			"\tdone := run func() int {\n\t\treturn 7\n\t}()\n\tprintln(<-done)\n}\n",
	})
	dir := filepath.Dir(main)
	build := func() (int, int, string) {
		t.Helper()
		cfileName = filepath.Join(dir, "main.c")
		raw, csrc, _, err := compileProgramRaw(main)
		if err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(dir, "p")
		parts, compiled, err := ccBuildParts("cc", []string{"-O0", "-g"}, exe, raw, csrc, t.TempDir(), io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(exe).CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return parts, compiled, string(out)
	}
	want := "6 square map[b:2] 1 X {\"b\":2} true\nOk(7)\n"
	parts, compiled, out := build()
	if out != want || compiled != parts || parts < 4 {
		t.Errorf("first build: %d of %d parts, %q", compiled, parts, out)
	}
	if _, compiled, out := build(); out != want || compiled != 0 {
		t.Errorf("second build: %d compiled, %q", compiled, out)
	}
	os.WriteFile(filepath.Join(dir, "lib/geo.cgr"), []byte(strings.Replace(geo, "p.x * p.y", "p.x * p.y + 1", 1)), 0o644)
	if _, compiled, out := build(); out != strings.Replace(want, "6 ", "7 ", 1) || compiled != 1 {
		t.Errorf("after a change in lib/geo: %d compiled, %q", compiled, out)
	}
}

// Every example built in parts (with AddressSanitizer) gives its expected output and frees everything: the parts
// share the runtime's variables and the program's computed constants, and nothing is defined twice.
func TestExamplesInParts(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler")
	}
	t.Setenv("CGR_CACHE", t.TempDir())
	files, _ := filepath.Glob("../../examples/*.cgr")
	for _, f := range files {
		want, err := os.ReadFile(strings.TrimSuffix(f, ".cgr") + ".out")
		if err != nil {
			continue
		}
		t.Run(filepath.Base(f), func(t *testing.T) {
			dir := t.TempDir()
			cfileName = filepath.Join(dir, "p.c")
			raw, csrc, _, err := compileProgramRaw(f)
			if err != nil {
				t.Fatal(err)
			}
			exe := filepath.Join(dir, "p")
			var se strings.Builder
			if _, _, err := ccBuildParts("cc", []string{"-O0", "-g", "-fsanitize=address,undefined"}, exe, raw, csrc, dir, &se); err != nil {
				t.Fatalf("%v\n%s", err, se.String())
			}
			var so, pe strings.Builder
			cmd := exec.Command(exe)
			cmd.Env = append(os.Environ(), "CGR_TRACE=1", "LC_ALL=", "LC_MESSAGES=", "LANG=C")
			cmd.Stdout, cmd.Stderr = &so, &pe
			if err := cmd.Run(); err != nil {
				t.Fatalf("program failed: %v\n%s", err, pe.String())
			}
			if so.String() != string(want) {
				t.Errorf("output differs.\ngot:\n%s\nexpected:\n%s", so.String(), want)
			}
			if !allFreed(pe.String()) || strings.Contains(pe.String(), "ERROR: AddressSanitizer") || strings.Contains(pe.String(), "runtime error") {
				t.Errorf("%s", pe.String())
			}
		})
	}
}
