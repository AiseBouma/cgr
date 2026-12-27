package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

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
