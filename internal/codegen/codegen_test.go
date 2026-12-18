package codegen_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cgr/internal/check"
	"cgr/internal/codegen"
	"cgr/internal/load"
)

// generate gives the C of a program (before the line directives).
func generate(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	main := filepath.Join(dir, "main.cgr")
	if err := os.WriteFile(main, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	mods, err := load.Program(main)
	if err != nil {
		t.Fatal(err)
	}
	all, err := check.Check(mods)
	if err != nil {
		t.Fatal(err)
	}
	return codegen.Generate(all)
}

// function gives the C of the function named name (from its marker to the next one).
func function(t *testing.T, code, name string) string {
	t.Helper()
	i := strings.Index(code, " "+name+"(void) {")
	if i < 0 {
		t.Fatalf("no function %s in the C", name)
	}
	j := strings.Index(code[i:], "/*@C*/")
	return code[i : i+j]
}

// The C of a function does not depend on what was generated before it: a statement that releases nothing has no gc
// check, also when it is the first one after a declaration with a value (the gc check that the code before the
// function left pending was once added to it).
func TestFunctionStartsClean(t *testing.T) {
	code := generate(t, "func main() {\n\tx := 5\n\tx = 1\n\tprintln(x)\n}\n")
	if f := function(t, code, "cgr_fn_main"); strings.Contains(f, "cgr_gc();") {
		t.Errorf("a gc check in a function that releases nothing:\n%s", f)
	}
}
