package codegen

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Compiles tests/runtime_fuzz.c with AddressSanitizer and runs the fuzz test of the support forest against a naive
// reachability oracle. On Windows (MinGW-w64) there is no usable sanitizer runtime, so the tests there run without
// one: they still compare with the oracle.
func TestRuntimeFuzz(t *testing.T) {
	cc := os.Getenv("CC")
	if cc == "" {
		cc = "cc"
	}
	cc, err := exec.LookPath(cc)
	if err != nil {
		t.Skip("no C compiler found")
	}
	src, _ := filepath.Abs("../../tests/runtime_fuzz.c")
	csrc, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	windows := runtime.GOOS == "windows"
	// build compiles the fuzz test to an executable named name, with the sanitizers if sanitize is set (and they are
	// available), and returns its path.
	build := func(name string, sanitize bool, flags ...string) string {
		t.Helper()
		exe := filepath.Join(t.TempDir(), name)
		if windows {
			exe += ".exe"
		}
		args := []string{"-g", "-fno-strict-aliasing"}
		if sanitize {
			args = append(args, "-O1")
			if !windows {
				args = append(args, "-fsanitize=address,undefined")
			}
		}
		args = append(args, flags...)
		args = append(args, "-o", exe, src)
		args = append(args, LibsFor(string(csrc), windows)...)
		if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
			t.Fatalf("compilation failed: %v\n%s", err, out)
		}
		return exe
	}
	run := func(what, exe string, env []string, args ...string) {
		t.Helper()
		cmd := exec.Command(exe, args...)
		cmd.Env = append(os.Environ(), env...)
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "ok:") {
			t.Fatalf("%s failed: %v\n%s", what, err, out)
		}
	}

	exe := build("fuzz", true)
	run("fuzz test", exe, nil, "400", "600")

	// The same test with direct freeing disabled: everything goes through the candidate buffer and the flush.
	run("fuzz test without the fast path", exe, []string{"CGR_FASTFREE=0"}, "400", "600")

	// Many slots and a hub object with dozens of parents: exercises the hash index for parents.
	run("fuzz test with hub", build("fuzz_hub", true, "-DNSLOT=48", "-DHUBBIAS"), nil, "60", "1500")

	// Arrays full of the same hub object: duplicate parent entries in the hash index, removed in mixed order.
	run("fuzz test with arrays and hub", build("fuzz_arrhub", true, "-DNSLOT=24", "-DHUBBIAS", "-DARRHUB"), nil, "60", "1500")

	// The same test with the object pool enabled (without a sanitizer): checks the logic of the pool itself.
	run("fuzz test with pool", build("fuzz_pool", false, "-O2"), nil, "400", "600")
}

// The runtime is ASCII (also its comments), so that the C that cgrc writes is ASCII as long as the program is: the port
// of cgrc in selfhost goes through that C with s[i], which is direct only for a string without other characters.
func TestRuntimeASCII(t *testing.T) {
	for i, line := range strings.Split(runtimeC, "\n") {
		for _, c := range line {
			if c > 127 {
				t.Errorf("runtime.h:%d: character %q outside ASCII: %s", i+1, c, line)
				break
			}
		}
	}
}
