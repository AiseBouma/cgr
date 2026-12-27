package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"cgr/internal/codegen"
)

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

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
