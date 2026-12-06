package codegen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Compiles tests/runtime_fuzz.c with AddressSanitizer and runs the fuzz test of the
// support forest against a naive reachability oracle.
func TestRuntimeFuzz(t *testing.T) {
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler found")
	}
	src, _ := filepath.Abs("../../tests/runtime_fuzz.c")
	exe := filepath.Join(t.TempDir(), "fuzz")
	if out, err := exec.Command(cc, "-g", "-O1", "-fsanitize=address,undefined", "-fno-strict-aliasing", "-o", exe, src).CombinedOutput(); err != nil {
		t.Fatalf("compilation failed: %v\n%s", err, out)
	}
	cmd := exec.Command(exe, "400", "600")
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "ok:") {
		t.Fatalf("fuzz test failed: %v\n%s", err, out)
	}

	// The same test with direct freeing disabled: everything goes through the candidate buffer and the flush.
	cmd = exec.Command(exe, "400", "600")
	cmd.Env = append(os.Environ(), "CGR_FASTFREE=0")
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "ok:") {
		t.Fatalf("fuzz test without the fast path failed: %v\n%s", err, out)
	}

	// Many slots and a hub object with dozens of parents: exercises the hash index for parents.
	exe3 := filepath.Join(t.TempDir(), "fuzz_hub")
	if out, err := exec.Command(cc, "-g", "-O1", "-fsanitize=address,undefined", "-fno-strict-aliasing", "-DNSLOT=48", "-DHUBBIAS", "-o", exe3, src).CombinedOutput(); err != nil {
		t.Fatalf("compilation failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(exe3, "60", "1500").CombinedOutput(); err != nil || !strings.Contains(string(out), "ok:") {
		t.Fatalf("fuzz test with hub failed: %v\n%s", err, out)
	}

	// Arrays full of the same hub object: duplicate parent entries in the hash index, removed in mixed order.
	exe4 := filepath.Join(t.TempDir(), "fuzz_arrhub")
	if out, err := exec.Command(cc, "-g", "-O1", "-fsanitize=address,undefined", "-fno-strict-aliasing", "-DNSLOT=24", "-DHUBBIAS", "-DARRHUB", "-o", exe4, src).CombinedOutput(); err != nil {
		t.Fatalf("compilation failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(exe4, "60", "1500").CombinedOutput(); err != nil || !strings.Contains(string(out), "ok:") {
		t.Fatalf("fuzz test with arrays and hub failed: %v\n%s", err, out)
	}

	// The same test with the object pool enabled (without a sanitizer): checks the logic of the pool itself.
	exe2 := filepath.Join(t.TempDir(), "fuzz_pool")
	if out, err := exec.Command(cc, "-O2", "-fno-strict-aliasing", "-o", exe2, src).CombinedOutput(); err != nil {
		t.Fatalf("compilation failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(exe2, "400", "600").CombinedOutput(); err != nil || !strings.Contains(string(out), "ok:") {
		t.Fatalf("fuzz test with pool failed: %v\n%s", err, out)
	}
}
