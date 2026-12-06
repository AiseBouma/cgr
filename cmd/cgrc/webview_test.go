package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The module webview on Linux, on a virtual display (Xvfb): examples/webview and testdata/webview/wt.cgr must give
// their expected output with every heap object freed, and without a display open must say so. Skipped without
// WebKitGTK (libwebkit2gtk-4.1-dev) or Xvfb.
func TestWebview(t *testing.T) {
	if exec.Command("pkg-config", "--exists", "webkit2gtk-4.1").Run() != nil {
		t.Skip("WebKitGTK (webkit2gtk-4.1) is not installed")
	}
	if _, err := exec.LookPath("Xvfb"); err != nil {
		t.Skip("no Xvfb")
	}
	display := ""
	for n := 90; n < 140; n++ {
		if _, err := os.Stat(fmt.Sprintf("/tmp/.X11-unix/X%d", n)); os.IsNotExist(err) {
			if _, err := os.Stat(fmt.Sprintf("/tmp/.X%d-lock", n)); os.IsNotExist(err) {
				display = fmt.Sprintf(":%d", n)
				break
			}
		}
	}
	xvfb := exec.Command("Xvfb", display, "-screen", "0", "1280x1024x24", "-nolisten", "tcp")
	if err := xvfb.Start(); err != nil {
		t.Skipf("Xvfb: %v", err)
	}
	defer xvfb.Process.Kill()
	for i := 0; i < 50; i++ {
		if _, err := os.Stat("/tmp/.X11-unix/X" + display[1:]); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	dir := t.TempDir()
	build := func(t *testing.T, src string) string {
		t.Helper()
		csrc, _, err := compileProgram(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		cpath := filepath.Join(dir, "p.c")
		os.WriteFile(cpath, []byte(csrc), 0o644)
		exe := filepath.Join(dir, strings.TrimSuffix(filepath.Base(filepath.Dir(src)), "/"))
		if out, err := ccCommand("cc", []string{"-O1", "-g"}, exe, cpath, csrc).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", src, err, out)
		}
		return exe
	}
	run := func(exe, wd string, env []string, args ...string) (string, string, error) {
		var so, se bytes.Buffer
		cmd := exec.Command(exe, args...)
		cmd.Dir = wd
		cmd.Env = append(append(os.Environ(), "CGR_TRACE=1", "LC_ALL=", "LC_MESSAGES=", "LANG=C"), env...)
		cmd.Stdout, cmd.Stderr = &so, &se
		err := cmd.Run()
		return so.String(), se.String(), err
	}
	note := filepath.Join(t.TempDir(), "test-note.txt")
	for _, c := range []struct {
		src, want string
		args      []string
	}{
		{"../../examples/webview/main.cgr", "../../examples/webview/main.out", []string{"--test"}},
		{"../../examples/notes/main.cgr", "../../examples/notes/main.out", []string{"--test", note}},
		{"testdata/webview/wt.cgr", "testdata/webview/wt.out", nil},
		{"testdata/webview/bridge.cgr", "testdata/webview/bridge.out", nil},
		{"testdata/webview/bindall.cgr", "testdata/webview/bindall.out", nil},
		{"testdata/webview/events.cgr", "testdata/webview/events.out", nil},
		{"testdata/webview/windowing.cgr", "testdata/webview/windowing.out", nil},
		{"testdata/webview/features.cgr", "testdata/webview/features.out", nil},
		{"testdata/webview/pdf.cgr", "testdata/webview/pdf.out", nil},
		{"testdata/webview/sound.cgr", "testdata/webview/sound.out", nil},
		{"../../examples/invoice/main.cgr", "../../examples/invoice/main.out", []string{"--test"}},
		{"testdata/webview/theme.cgr", "testdata/webview/theme.out", nil},
	} {
		t.Run(c.src, func(t *testing.T) {
			exe := build(t, c.src)
			want, _ := os.ReadFile(c.want)
			// (without a D-Bus session: the theme comes from GTK, which features.cgr changes)
			out, se, err := run(exe, filepath.Dir(c.src), []string{"DISPLAY=" + display, "WAYLAND_DISPLAY=", "DBUS_SESSION_BUS_ADDRESS="}, c.args...)
			if err != nil || out != string(want) {
				t.Errorf("%v\ngot:\n%s\nexpected:\n%s\n%s", err, out, want, se)
			}
			if !allFreed(se) {
				t.Errorf("objects stay alive: %s", se)
			}
		})
	}
	// the dialogs, answered by xdotool (keys to the focused dialog)
	t.Run("dialogs", func(t *testing.T) {
		if _, err := exec.LookPath("xdotool"); err != nil {
			t.Skip("no xdotool")
		}
		exe := build(t, "testdata/webview/dialogs.cgr")
		files := t.TempDir()
		os.WriteFile(filepath.Join(files, "note.txt"), []byte("hi"), 0o644)
		xdo := func(args ...string) {
			c := exec.Command("xdotool", args...)
			c.Env = append(os.Environ(), "DISPLAY="+display)
			c.Run()
		}
		answer := func(title string, keys func()) {
			for i := 0; i < 50; i++ { // until the dialog is there
				c := exec.Command("xdotool", "search", "--name", "^"+title+"$")
				c.Env = append(os.Environ(), "DISPLAY="+display)
				if out, _ := c.Output(); len(out) > 0 {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			c := exec.Command("xdotool", "search", "--name", "^"+title+"$")
			c.Env = append(os.Environ(), "DISPLAY="+display)
			ids, _ := c.Output()
			for _, id := range strings.Fields(string(ids)) { // (the first may be one that cannot get the focus)
				xdo("windowfocus", id)
			}
			time.Sleep(400 * time.Millisecond)
			keys()
			time.Sleep(400 * time.Millisecond)
		}
		done := make(chan string)
		go func() {
			out, se, err := run(exe, files, []string{"DISPLAY=" + display, "WAYLAND_DISPLAY="})
			done <- fmt.Sprintf("%s\n%s\n%v", out, se, err)
		}()
		answer("Question", func() { xdo("key", "Return") })
		answer("Question 2", func() { xdo("key", "Escape") })
		answer("Info", func() { xdo("key", "Return") })
		answer("Open a note", func() {
			xdo("key", "ctrl+l")
			xdo("type", "--delay", "20", filepath.Join(files, "note.txt"))
			time.Sleep(300 * time.Millisecond)
			xdo("key", "Return")
		})
		answer("Save as", func() {
			xdo("key", "ctrl+a")
			xdo("type", "--delay", "20", filepath.Join(files, "saved.txt"))
			time.Sleep(300 * time.Millisecond)
			xdo("key", "Return")
		})
		answer("Pick", func() { xdo("key", "Escape") })
		answer("Open several", func() {
			xdo("key", "ctrl+l")
			xdo("type", "--delay", "20", filepath.Join(files, "note.txt"))
			time.Sleep(300 * time.Millisecond)
			xdo("key", "Return")
		})
		var out string
		select {
		case out = <-done:
		case <-time.After(60 * time.Second):
			t.Fatal("the dialogs did not finish")
		}
		for _, want := range []string{"confirm: true", "confirm: false", "open: Some(" + filepath.Join(files, "note.txt") + ")",
			"save: Some(" + filepath.Join(files, "saved.txt") + ")", "folder: None", "several: [" + filepath.Join(files, "note.txt") + "]",
			"closed: None false"} {
			if !strings.Contains(out, want) {
				t.Errorf("no %q in:\n%s", want, out)
			}
		}
	})
	// a menu and shortcuts, pressed with xdotool
	t.Run("keys", func(t *testing.T) {
		if _, err := exec.LookPath("xdotool"); err != nil {
			t.Skip("no xdotool")
		}
		exe := build(t, "testdata/webview/keys.cgr")
		done := make(chan string)
		go func() {
			out, se, err := run(exe, ".", []string{"DISPLAY=" + display, "WAYLAND_DISPLAY="})
			done <- fmt.Sprintf("%s\n%s\n%v", out, se, err)
		}()
		xdo := func(args ...string) []byte {
			c := exec.Command("xdotool", args...)
			c.Env = append(os.Environ(), "DISPLAY="+display)
			out, _ := c.Output()
			return out
		}
		var ids []string
		for i := 0; i < 50 && len(ids) < 2; i++ {
			ids = strings.Fields(string(xdo("search", "--name", "^keys$")))
			time.Sleep(200 * time.Millisecond)
		}
		time.Sleep(time.Second)
		for _, id := range ids {
			xdo("windowfocus", id)
		}
		time.Sleep(500 * time.Millisecond)
		for _, k := range []string{"ctrl+o", "F5", "alt+f", "Return", "ctrl+d", "ctrl+q"} {
			xdo("key", k)
			time.Sleep(600 * time.Millisecond)
		}
		select {
		case out := <-done:
			if !strings.HasPrefix(out, "ready\nopen\nF5\nopen\nquit\n") {
				t.Errorf("got:\n%s", out)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("the keys did not arrive")
		}
	})
	// message boxes with buttons of their own, and a context menu (a right click with xdotool)
	t.Run("ask", func(t *testing.T) {
		if _, err := exec.LookPath("xdotool"); err != nil {
			t.Skip("no xdotool")
		}
		exe := build(t, "testdata/webview/ask.cgr")
		done := make(chan string)
		go func() {
			out, se, err := run(exe, ".", []string{"DISPLAY=" + display, "WAYLAND_DISPLAY="})
			done <- fmt.Sprintf("%s\n%s\n%v", out, se, err)
		}()
		xdo := func(args ...string) []byte {
			c := exec.Command("xdotool", args...)
			c.Env = append(os.Environ(), "DISPLAY="+display)
			out, _ := c.Output()
			return out
		}
		find := func(title string) []string {
			var ids []string
			for i := 0; i < 50 && len(ids) == 0; i++ {
				ids = strings.Fields(string(xdo("search", "--name", "^"+title+"$")))
				time.Sleep(100 * time.Millisecond)
			}
			return ids
		}
		answer := func(title, key string) {
			time.Sleep(700 * time.Millisecond)
			for _, id := range find(title) {
				xdo("windowfocus", id)
			}
			time.Sleep(500 * time.Millisecond)
			xdo("key", key)
		}
		answer("Ask", "Return")
		answer("Ask 2", "Escape")
		answer("Ask 3", "Escape")
		time.Sleep(time.Second)
		ids := find("askwin")
		for _, id := range ids {
			xdo("windowfocus", id)
		}
		if len(ids) > 0 {
			xdo("mousemove", "--window", ids[0], "100", "100", "click", "3")
		}
		time.Sleep(800 * time.Millisecond)
		xdo("key", "Down")
		time.Sleep(300 * time.Millisecond)
		xdo("key", "Return")
		want := "Ok(&Save)\nOk(Cancel)\nOk()\nErr(ask: at most 3 buttons)\n" +
			"Err(ask: kind is \"info\", \"question\", \"warning\" or \"error\", not \"odd\")\nmenu now\nmenu for note:7\ncopy note:7\n"
		select {
		case out := <-done:
			if !strings.HasPrefix(out, want) {
				t.Errorf("got:\n%s", out)
			}
		case <-time.After(40 * time.Second):
			t.Fatal("the dialogs or the menu did not finish")
		}
	})
	// the tray and a notification, on a private session bus where sniwatcher.c plays the desktop
	t.Run("tray", func(t *testing.T) {
		if _, err := exec.LookPath("dbus-run-session"); err != nil {
			t.Skip("no dbus-run-session")
		}
		watcher := filepath.Join(dir, "sniwatcher")
		flags, err := exec.Command("pkg-config", "--cflags", "--libs", "gio-2.0").Output()
		if err != nil {
			t.Skip("no gio-2.0")
		}
		if out, err := exec.Command("cc", append([]string{"-o", watcher, "testdata/webview/sniwatcher.c"}, strings.Fields(string(flags))...)...).CombinedOutput(); err != nil {
			t.Fatalf("sniwatcher.c: %v\n%s", err, out)
		}
		exe := build(t, "testdata/webview/tray.cgr")
		c := exec.Command("dbus-run-session", "--", "sh", "-c", watcher+" & sleep 0.5; timeout 30 "+exe+"; kill $! 2>/dev/null")
		c.Env = append(os.Environ(), "DISPLAY="+display, "WAYLAND_DISPLAY=", "CGR_TRACE=1")
		out, _ := c.CombinedOutput()
		for _, want := range []string{"registered a path\ntitle Tray test\nstatus Active\nicon 4x4 64 bytes\n" +
			"menu   _Show\nmenu   ----\nmenu   More\nmenu     Deeper\nmenu   Off (disabled)\n",
			"notification Hello: from the tray\n",
			"Ok(true)\nclicked the icon\nshow\nOk(true)\nErr(the icon of the tray is not an image (PNG))\nOk(true)\n"} {
			if !strings.Contains(string(out), want) {
				t.Errorf("no %q in:\n%s", want, out)
			}
		}
	})
	t.Run("desktop builds", func(t *testing.T) { // (examples/desktop lives in the tray: tried by hand)
		build(t, "../../examples/desktop/main.cgr")
	})
	t.Run("no display", func(t *testing.T) {
		exe := build(t, "../../examples/webview/main.cgr")
		out, _, _ := run(exe, "../../examples/webview", []string{"DISPLAY=", "WAYLAND_DISPLAY="}, "--test")
		if !strings.Contains(out, "error: cannot open a window: there is no display") {
			t.Errorf("got %q", out)
		}
	})
}

// w.bindAll and w.bindAllAs: what cannot be bound is a compile error that names the method.
func TestBindAllErrors(t *testing.T) {
	open := "\nfunc main() {\n\tw := webview.open(\"\", 1, 1) else {\n\t\treturn\n\t}\n\t"
	cases := []struct{ src, want string }{
		{"type A struct { x int }\nfunc (a A) f(c chan int) {}" + open + "w.bindAll(A{})\n}", "bindAll: parameter c of A.f: chan int cannot be converted to JSON"},
		{"type A struct { x int }\nfunc (a A) f() func() { return func() {} }" + open + "w.bindAll(A{})\n}", "bindAll: the result of A.f: func() cannot be converted to JSON"},
		{"type A struct { x int }\nfunc (a A) f() Result<int, int> { return Ok(1) }" + open + "w.bindAll(A{})\n}", "the error of a bound method must be a string"},
		{"type A struct { x int }" + open + "w.bindAll(A{})\n}", "bindAll: A has no public methods for the page to call"},
		{"type A struct { x int }\nprivate func (a A) f() int { return 1 }" + open + "w.bindAll(A{})\n}", "bindAll: A has no public methods"},
		{"func main() {\n\tw := webview.open(\"\", 1, 1) else {\n\t\treturn\n\t}\n\tw.bindAll(5)\n}", "bindAll needs a struct whose methods the page may call, not int"},
		{"type B<T> struct { x T }\nfunc (b B<T>) f() int { return 1 }" + open + "w.bindAll(B<int>{})\n}", "B<int> is an instance of a generic struct"},
		{"type Window struct { x int }\nfunc (w Window) f() int { return 1 }" + open + "w.bindAll(Window{})\n}", "would replace Window of the page itself"},
		{"type A struct { x int }\nfunc (a A) f() int { return 1 }" + open + "n := \"X\"\n\tw.bindAllAs(n, A{})\n}", "bindAllAs: the name must be a string constant"},
		{"type A struct { x int }\nfunc (a A) f() int { return 1 }" + open + "w.bindAllAs(\"a-b\", A{})\n}", "\"a-b\" is not a name in JavaScript"},
		{"type A struct { x int }\nfunc (a A) f() int { return 1 }" + open + "w.bindAll(A{}, 1)\n}", "bindAll expects 1 argument"},
	}
	for _, c := range cases {
		_, err := compile([]byte(c.src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: expected an error with %q, got %v", c.src, c.want, err)
		}
	}
}

// cgrc bindings: testdata/webview/bindings.js is what it writes for bindall.cgr (and node accepts it, if there is node).
func TestBindings(t *testing.T) {
	out := filepath.Join(t.TempDir(), "bindings.js")
	if code := bindingsMain([]string{"-o", out, "testdata/webview/bindall.cgr"}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	got, _ := os.ReadFile(out)
	want, _ := os.ReadFile("testdata/webview/bindings.js")
	if string(got) != string(want) {
		t.Errorf("bindings.js differs:\n%s", got)
	}
	for _, s := range []string{"@typedef {Object} Note", "@property {(boolean|null)} done", "@returns {Promise<Array<Note>>}",
		"App.find = App.find || function (id) {", "Notes.greet", "greet says hello to name."} {
		if !strings.Contains(string(got), s) {
			t.Errorf("bindings.js has no %q", s)
		}
	}
	// TypeScript declarations (checked with tsc if there is one)
	dts := filepath.Join(t.TempDir(), "bindings.d.ts")
	if code := bindingsMain([]string{"-ts", "-o", dts, "testdata/webview/bindall.cgr"}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	gotTS, _ := os.ReadFile(dts)
	wantTS, _ := os.ReadFile("testdata/webview/bindings.d.ts")
	if string(gotTS) != string(wantTS) {
		t.Errorf("bindings.d.ts differs:\n%s", gotTS)
	}
	if tsc, err := exec.LookPath("tsc"); err == nil {
		if out, err := exec.Command(tsc, "--noEmit", "--strict", dts).CombinedOutput(); err != nil {
			t.Errorf("tsc: %v\n%s", err, out)
		}
	}
	// and examples/webview/bindings.js is up to date too
	ex := filepath.Join(t.TempDir(), "example.js")
	if code := bindingsMain([]string{"-o", ex, "../../examples/webview/main.cgr"}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	gotEx, _ := os.ReadFile(ex)
	wantEx, _ := os.ReadFile("../../examples/webview/bindings.js")
	if string(gotEx) != string(wantEx) {
		t.Errorf("examples/webview/bindings.js is not up to date (cgrc bindings main.cgr):\n%s", gotEx)
	}
	if node, err := exec.LookPath("node"); err == nil {
		if out, err := exec.Command(node, "--check", out).CombinedOutput(); err != nil {
			t.Errorf("node: %v\n%s", err, out)
		}
	}
}

// embed.file, embed.text and embed.dir: what cannot be embedded is a compile error.
func TestEmbedErrors(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "bin.dat"), []byte{0xff, 0xfe, 0}, 0o644)
	os.Mkdir(filepath.Join(dir, "empty"), 0o755)
	cases := []struct{ src, want string }{
		{"func main() {\n\tprintln(embed.file(\"missing.txt\"))\n}\n", "embed.file: cannot read missing.txt: no such file or directory"},
		{"func main() {\n\tprintln(embed.text(\"bin.dat\"))\n}\n", "embed.text: bin.dat is not UTF-8 text; use embed.file"},
		{"func main() {\n\tprintln(embed.dir(\"bin.dat\"))\n}\n", "embed.dir: bin.dat is not a directory"},
		{"func main() {\n\tprintln(embed.dir(\"empty\"))\n}\n", "embed.dir: empty contains no files"},
		{"func main() {\n\tp := \"bin.dat\"\n\tprintln(embed.file(p))\n}\n", "embed.file: the path must be a string constant"},
		{"func main() {\n\tprintln(embed.file())\n}\n", "embed.file expects 1 argument"},
	}
	for i, c := range cases {
		f := filepath.Join(dir, fmt.Sprintf("p%d.cgr", i))
		os.WriteFile(f, []byte(c.src), 0o644)
		_, err := compileFile(f)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: expected an error with %q, got %v", c.src, c.want, err)
		}
	}
}
