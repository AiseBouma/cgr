package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The Windows port, tested on Linux with a MinGW-w64 cross compiler: every example must compile into a Windows
// program (with -Wall, without warnings from the runtime). If .exe files can be run here (Wine registered with
// binfmt_misc), the programs must also give the expected output, and windows/wintest.cgr must pass.
func TestWindowsCross(t *testing.T) {
	cc := ""
	for _, c := range []string{"x86_64-w64-mingw32-gcc-posix", "x86_64-w64-mingw32-gcc"} {
		if _, err := exec.LookPath(c); err == nil {
			cc = c
			break
		}
	}
	if cc == "" {
		t.Skip("no MinGW-w64 cross compiler")
	}
	dir := t.TempDir()
	build := func(t *testing.T, src string) string {
		t.Helper()
		csrc, _, err := compileProgram(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		cpath := filepath.Join(dir, strings.TrimSuffix(filepath.Base(src), ".cgr")+".c")
		os.WriteFile(cpath, []byte(csrc), 0o644)
		exe := exeName(strings.TrimSuffix(cpath, ".c"), cc)
		if strings.HasSuffix(src, "main.cgr") {
			exe = filepath.Join(dir, filepath.Base(filepath.Dir(src))+".exe")
		}
		out, err := ccCommand(cc, []string{"-O1", "-Wall", "-Wno-unused", "-Wno-unused-but-set-variable", "-Wno-unused-function"}, exe, cpath, csrc).CombinedOutput()
		if err != nil {
			if strings.Contains(string(out), "openssl/ssl.h") || strings.Contains(string(out), "zlib.h") {
				t.Skipf("%s: OpenSSL or zlib for MinGW-w64 is not installed", src)
			}
			t.Fatalf("%s: %v\n%s", src, err, out)
		}
		if strings.Contains(string(out), "warning") {
			t.Errorf("%s: warnings:\n%s", src, out)
		}
		return exe
	}
	// can .exe files run here?
	hello := filepath.Join(dir, "hello.cgr")
	os.WriteFile(hello, []byte("func main() {\n\tprintln(\"hi\")\n}\n"), 0o644)
	canRun := false
	if out, err := exec.Command(build(t, hello)).Output(); err == nil && string(out) == "hi\n" {
		canRun = true
	}
	run := func(t *testing.T, exe, wd string, args ...string) (string, string, error) {
		var so, se bytes.Buffer
		cmd := exec.Command(exe, args...)
		cmd.Dir = wd
		cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "LANG=C", "LC_MESSAGES=")
		cmd.Stdout, cmd.Stderr = &so, &se
		err := cmd.Run()
		return so.String(), se.String(), err
	}
	files, _ := filepath.Glob("../../examples/*.cgr")
	for _, ex := range []string{"modules", "i18n", "tls", "webview", "notes", "desktop"} {
		files = append(files, "../../examples/"+ex+"/main.cgr")
	}
	for _, f := range files {
		f := f
		t.Run(strings.TrimPrefix(f, "../../examples/"), func(t *testing.T) {
			exe := build(t, f)
			// (programs runs Linux commands; webview needs a display and the WebView2 runtime, which Wine lacks)
			if !canRun || strings.HasSuffix(f, "/programs.cgr") || strings.Contains(f, "/webview/") || strings.Contains(f, "/notes/") ||
				strings.Contains(f, "/desktop/") {
				return
			}
			want, _ := os.ReadFile(strings.TrimSuffix(f, ".cgr") + ".out")
			if strings.HasSuffix(f, "main.cgr") {
				want, _ = os.ReadFile(filepath.Join(filepath.Dir(f), "main.out"))
			}
			wd := dir
			if strings.HasSuffix(f, "main.cgr") {
				wd = filepath.Dir(f)
			}
			out, se, err := run(t, exe, wd)
			if err != nil || out != string(want) {
				t.Errorf("%v\ngot:\n%s\nexpected:\n%s\n%s", err, out, want, se)
			}
		})
	}
	t.Run("wintest", func(t *testing.T) {
		exe := build(t, "../../windows/wintest.cgr")
		if !canRun {
			t.Skip("cannot run Windows programs here")
		}
		out, se, err := run(t, exe, dir, "with space", "ünïcode")
		if err != nil || !strings.Contains(out, " passed, 0 failed") {
			t.Errorf("%v\n%s\n%s", err, out, se)
		}
	})
}
