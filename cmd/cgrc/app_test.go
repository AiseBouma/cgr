package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

// cgrc app new, build and doctor: the template is a working program (checked, its bindings.js up to date), the
// release build works (for Windows with resources and as a GUI program, if there is a MinGW-w64 cross compiler), and
// the icon becomes a valid .ico.
func TestAppNewBuild(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "testapp")
	if code := appMain([]string{"new", "-title", "Test App", dir}); code != 0 {
		t.Fatalf("app new: exit code %d", code)
	}
	for _, f := range []string{"main.cgr", "app.json", "appicon.png", ".gitignore", "README.md", "frontend/index.html",
		"frontend/style.css", "frontend/app.js", "frontend/bindings.js"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("app new made no %s", f)
		}
	}
	html, _ := os.ReadFile(filepath.Join(dir, "frontend/index.html"))
	if !strings.Contains(string(html), "<title>Test App</title>") {
		t.Errorf("the title is not in index.html")
	}
	js, _ := os.ReadFile(filepath.Join(dir, "frontend/bindings.js"))
	if !strings.Contains(string(js), "App.greet = App.greet || function (name)") {
		t.Errorf("bindings.js:\n%s", js)
	}
	if appMain([]string{"new", dir}) == 0 {
		t.Errorf("app new over an existing directory worked")
	}
	if code := appMain([]string{"new", filepath.Join(t.TempDir(), "bad name")}); code == 0 {
		t.Errorf("a name with a space was accepted")
	}
	png, _ := os.ReadFile(filepath.Join(dir, "appicon.png"))
	ico, err := pngToICO(png)
	if err != nil || len(ico) < 1000 || ico[2] != 1 || ico[4] != 4 {
		t.Errorf("pngToICO: %v (%d bytes)", err, len(ico))
	}
	if winVersion("2.1") != "2.1.0.0" || winVersion("1.2.3-beta") != "1.2.3.0" {
		t.Errorf("winVersion")
	}
	appMain([]string{"doctor"}) // (only that it runs: what is installed differs)

	if exec.Command("pkg-config", "--exists", "webkit2gtk-4.1").Run() == nil {
		if code := appMain([]string{"build", dir}); code != 0 {
			t.Fatalf("app build: exit code %d", code)
		}
		for _, f := range []string{"build/testapp", "build/testapp.desktop", "build/testapp.png"} {
			if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
				t.Errorf("app build made no %s", f)
			}
		}
	}
	for _, cc := range []string{"x86_64-w64-mingw32-gcc-posix", "x86_64-w64-mingw32-gcc"} {
		if _, err := exec.LookPath(cc); err != nil {
			continue
		}
		if code := appMain([]string{"build", "-cc", cc, dir}); code != 0 {
			t.Fatalf("app build for Windows: exit code %d", code)
		}
		exe, _ := os.ReadFile(filepath.Join(dir, "build/testapp.exe"))
		utf16 := func(s string) string {
			var b strings.Builder
			for _, r := range s {
				b.WriteRune(r)
				b.WriteByte(0)
			}
			return b.String()
		}
		if !strings.Contains(string(exe), utf16("Test App")) || !strings.Contains(string(exe), "PerMonitorV2") ||
			strings.Count(string(exe), "\x89PNG") < 4 {
			t.Errorf("the Windows program lacks its version information, manifest or icon")
		}
		if out, err := exec.Command("x86_64-w64-mingw32-objdump", "-p", filepath.Join(dir, "build/testapp.exe")).Output(); err == nil &&
			!strings.Contains(string(out), "(Windows GUI)") {
			t.Errorf("not a GUI program")
		}
		// an appicon.ico next to appicon.png is used as it is (one image of 1x1, with a marker in its data)
		marker := "cgr-ico-marker-1234567"
		img := []byte("\x89PNG" + marker)
		ico := []byte{0, 0, 1, 0, 1, 0, 1, 1, 0, 0, 1, 0, 32, 0}
		ico = binary.LittleEndian.AppendUint32(ico, uint32(len(img)))
		ico = binary.LittleEndian.AppendUint32(ico, 22)
		os.WriteFile(filepath.Join(dir, "appicon.ico"), append(ico, img...), 0o644)
		if code := appMain([]string{"build", "-cc", cc, dir}); code != 0 {
			t.Fatalf("app build with appicon.ico: exit code %d", code)
		}
		if exe, _ := os.ReadFile(filepath.Join(dir, "build/testapp.exe")); !strings.Contains(string(exe), marker) {
			t.Errorf("appicon.ico is not the icon of the program")
		}
		os.WriteFile(filepath.Join(dir, "appicon.ico"), []byte("not an icon"), 0o644)
		if code := appMain([]string{"build", "-cc", cc, dir}); code == 0 {
			t.Errorf("an invalid appicon.ico was accepted")
		}
		os.Remove(filepath.Join(dir, "appicon.ico"))
		break
	}
}

// cgrc app dev on a virtual display: a change in frontend/ reloads the page (from disk, without a build), a change
// in main.cgr rebuilds and restarts the program. The app reports every load; the second version closes its window.
func TestAppDev(t *testing.T) {
	if exec.Command("pkg-config", "--exists", "webkit2gtk-4.1").Run() != nil {
		t.Skip("no WebKitGTK")
	}
	if _, err := exec.LookPath("Xvfb"); err != nil {
		t.Skip("no Xvfb")
	}
	display := ""
	for n := 140; n < 190; n++ {
		if _, err := os.Stat(fmt.Sprintf("/tmp/.X11-unix/X%d", n)); os.IsNotExist(err) {
			display = fmt.Sprintf(":%d", n)
			break
		}
	}
	xvfb := exec.Command("Xvfb", display, "-screen", "0", "1024x768x24", "-nolisten", "tcp")
	if err := xvfb.Start(); err != nil {
		t.Skip(err)
	}
	defer xvfb.Process.Kill()
	time.Sleep(time.Second)
	t.Setenv("DISPLAY", display)
	t.Setenv("WAYLAND_DISPLAY", "")

	dir := filepath.Join(t.TempDir(), "devapp")
	if appMain([]string{"new", dir}) != 0 {
		t.Fatal("app new failed")
	}
	main := filepath.Join(dir, "main.cgr")
	src, _ := os.ReadFile(main)
	v1 := strings.Replace(string(src), "\tw.loadAsset(\"index.html\")", "\tw.on(\"loaded\", func(t json.Value) {\n\t\tprintln(\"v1 loaded:\", t.stringOr(\"\"))\n\t})\n\tw.loadAsset(\"index.html\")", 1)
	os.WriteFile(main, []byte(v1), 0o644)
	appjs := filepath.Join(dir, "frontend/app.js")
	js, _ := os.ReadFile(appjs)
	os.WriteFile(appjs, append(js, "\ncgr.emit('loaded', document.title);\n"...), 0o644)

	// the output of cgrc app dev and of the app (which inherits stdout) through a pipe
	r, w, _ := os.Pipe()
	saved := os.Stdout
	os.Stdout = w
	done := make(chan int)
	go func() { done <- appMain([]string{"dev", dir}) }()
	lines := make(chan string, 100)
	go func() {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	var log []string
	waitFor := func(want string) {
		deadline := time.After(60 * time.Second)
		for {
			select {
			case l := <-lines:
				log = append(log, l)
				if strings.Contains(l, want) {
					return
				}
			case <-deadline:
				os.Stdout = saved
				t.Fatalf("no %q in:\n%s", want, strings.Join(log, "\n"))
			}
		}
	}
	waitFor("v1 loaded: devapp")
	time.Sleep(700 * time.Millisecond) // (the page has asked for the version of the frontend once)
	html := filepath.Join(dir, "frontend/index.html")
	h, _ := os.ReadFile(html)
	os.WriteFile(html, []byte(strings.Replace(string(h), "<title>devapp</title>", "<title>devapp changed</title>", 1)), 0o644)
	waitFor("v1 loaded: devapp changed")
	v2 := strings.Replace(v1, "\t\tprintln(\"v1 loaded:\", t.stringOr(\"\"))", "\t\tprintln(\"v2 loaded:\", t.stringOr(\"\"))\n\t\tw.close()", 1)
	os.WriteFile(main, []byte(v2), 0o644)
	waitFor("v2 loaded: devapp changed")
	select {
	case code := <-done:
		os.Stdout = saved
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
	case <-time.After(30 * time.Second):
		os.Stdout = saved
		t.Fatalf("cgrc app dev did not end with the app:\n%s", strings.Join(log, "\n"))
	}
	w.Close()
}

// cgrc app new -template vite, dev and build with a Vite frontend: npm install, the dev server, the pages through it
// (with its hot reload), a rebuild of the program, the end of the dev server with the app, and the release build of
// the frontend embedded. Needs npm and the npm registry (otherwise skipped), WebKitGTK and Xvfb.
func TestAppVite(t *testing.T) {
	if _, err := exec.LookPath("npm"); err != nil {
		t.Skip("no npm")
	}
	if exec.Command("pkg-config", "--exists", "webkit2gtk-4.1").Run() != nil {
		t.Skip("no WebKitGTK")
	}
	if _, err := exec.LookPath("Xvfb"); err != nil {
		t.Skip("no Xvfb")
	}
	dir := filepath.Join(t.TempDir(), "viteapp")
	if appMain([]string{"new", "-template", "vite", dir}) != 0 {
		t.Fatal("app new -template vite failed")
	}
	for _, f := range []string{"frontend/package.json", "frontend/vite.config.js", "frontend/src/main.js", "frontend/src/bindings.js",
		"frontend/dist/index.html", ".gitignore"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatalf("app new made no %s", f)
		}
	}
	install := exec.Command("npm", "install", "--no-audit", "--no-fund")
	install.Dir = filepath.Join(dir, "frontend")
	if out, err := install.CombinedOutput(); err != nil {
		t.Skipf("npm install does not work here: %v\n%s", err, out)
	}
	display := ""
	for n := 190; n < 240; n++ {
		if _, err := os.Stat(fmt.Sprintf("/tmp/.X11-unix/X%d", n)); os.IsNotExist(err) {
			display = fmt.Sprintf(":%d", n)
			break
		}
	}
	xvfb := exec.Command("Xvfb", display, "-screen", "0", "1024x768x24", "-nolisten", "tcp")
	if err := xvfb.Start(); err != nil {
		t.Skip(err)
	}
	defer xvfb.Process.Kill()
	time.Sleep(time.Second)
	t.Setenv("DISPLAY", display)
	t.Setenv("WAYLAND_DISPLAY", "")

	main := filepath.Join(dir, "main.cgr")
	src, _ := os.ReadFile(main)
	v1 := strings.Replace(string(src), "\tw.loadAsset(\"index.html\")", "\tw.on(\"loaded\", func(t json.Value) {\n\t\tprintln(\"v1 loaded:\", t.stringOr(\"\"))\n\t})\n\tw.loadAsset(\"index.html\")", 1)
	os.WriteFile(main, []byte(v1), 0o644)
	mainjs := filepath.Join(dir, "frontend/src/main.js")
	js, _ := os.ReadFile(mainjs)
	os.WriteFile(mainjs, append(js, "\ncgr.emit('loaded', document.title + ' ' + location.protocol)\n"...), 0o644)

	r, w, _ := os.Pipe()
	saved := os.Stdout
	os.Stdout = w
	done := make(chan int)
	go func() { done <- appMain([]string{"dev", dir}) }()
	lines := make(chan string, 200)
	go func() {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	var log []string
	waitFor := func(want string) {
		deadline := time.After(90 * time.Second)
		for {
			select {
			case l := <-lines:
				log = append(log, l)
				if strings.Contains(l, want) {
					return
				}
			case <-deadline:
				os.Stdout = saved
				t.Fatalf("no %q in:\n%s", want, strings.Join(log, "\n"))
			}
		}
	}
	waitFor("cgrc app dev: the frontend is served at http://localhost:5173")
	waitFor("v1 loaded: viteapp cgr:") // (the page has the address of the app, through the proxy)
	time.Sleep(2 * time.Second)        // (until the hot reload of the page has connected to Vite)
	css := filepath.Join(dir, "frontend/src/style.css")
	c, _ := os.ReadFile(css)
	os.WriteFile(css, append(c, "\nh1 { color: red }\n"...), 0o644)
	waitFor("hmr update /src/style.css") // (Vite has sent it to the page over its websocket)
	time.Sleep(time.Second)
	html := filepath.Join(dir, "frontend/index.html")
	h, _ := os.ReadFile(html)
	os.WriteFile(html, []byte(strings.Replace(string(h), "<title>viteapp</title>", "<title>viteapp changed</title>", 1)), 0o644)
	waitFor("v1 loaded: viteapp changed cgr:") // (Vite reloads the page; it comes through the proxy again)
	dist := filepath.Join(dir, "frontend/dist/index.html")
	d, _ := os.ReadFile(dist)
	os.WriteFile(dist, append(d, "<!-- edited -->"...), 0o644)
	waitFor("cgrc app dev: frontend/dist changed: it is made by the build of the frontend")
	v2 := strings.Replace(v1, "\t\tprintln(\"v1 loaded:\", t.stringOr(\"\"))", "\t\tprintln(\"v2 loaded:\", t.stringOr(\"\"))\n\t\tw.close()", 1)
	os.WriteFile(main, []byte(v2), 0o644)
	waitFor("v2 loaded: viteapp changed cgr:")
	select {
	case code := <-done:
		os.Stdout = saved
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
	case <-time.After(30 * time.Second):
		os.Stdout = saved
		t.Fatalf("cgrc app dev did not end with the app:\n%s", strings.Join(log, "\n"))
	}
	w.Close()
	if out, _ := exec.Command("pgrep", "-f", filepath.Join(dir, "frontend")).Output(); len(out) > 0 {
		t.Errorf("the dev server still runs: %s", out)
	}

	// A project fresh from git or a zip has no dist (it is in .gitignore): the build makes it all the same.
	os.RemoveAll(filepath.Join(dir, "frontend/dist"))
	if code := appMain([]string{"build", dir}); code != 0 {
		t.Fatalf("app build: exit code %d", code)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "frontend/dist/assets"))
	if len(entries) < 2 {
		t.Errorf("vite build made no assets: %v", entries)
	}
	if _, err := os.Stat(filepath.Join(dir, "build/viteapp")); err != nil {
		t.Errorf("no build/viteapp: %v", err)
	}
}

// The GUI designer (designer/): its cgr tests, with this cgrc on the PATH so that a generated project is compiled
// too; and with npm, WebKitGTK and Xvfb the end-to-end test designer/e2e.cgr: the built frontend of the designer with
// its backend opens a project, shows and saves its design, and builds it with cgrc app build.
func TestDesigner(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler")
	}
	bin := t.TempDir()
	if out, err := exec.Command("go", "build", "-o", filepath.Join(bin, "cgrc"), ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	designer, _ := filepath.Abs("../../designer")
	test := exec.Command(filepath.Join(bin, "cgrc"), "test", "./...")
	test.Dir = designer
	out, err := test.CombinedOutput()
	if err != nil || strings.Contains(string(out), "FAIL") || strings.Count(string(out), "\nok ")+boolInt(strings.HasPrefix(string(out), "ok ")) != 3 {
		t.Fatalf("cgrc test ./... in designer: %v\n%s", err, out)
	}

	if _, err := exec.LookPath("npm"); err != nil {
		t.Skip("no npm: the end-to-end test is skipped")
	}
	if exec.Command("pkg-config", "--exists", "webkit2gtk-4.1").Run() != nil {
		t.Skip("no WebKitGTK: the end-to-end test is skipped")
	}
	if _, err := exec.LookPath("Xvfb"); err != nil {
		t.Skip("no Xvfb: the end-to-end test is skipped")
	}
	// A copy of the designer without what npm and Vite made, with its frontend built.
	dir := filepath.Join(t.TempDir(), "designer")
	filepath.WalkDir(designer, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(designer, p)
		if err != nil || strings.HasPrefix(rel, filepath.Join("frontend", "node_modules")) || strings.HasPrefix(rel, filepath.Join("frontend", "dist")) {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dir, rel), 0o755)
		}
		data, _ := os.ReadFile(p)
		return os.WriteFile(filepath.Join(dir, rel), data, 0o644)
	})
	install := []string{"ci", "--no-audit", "--no-fund"} // (exactly the versions of package-lock.json, when there is one)
	if _, err := os.Stat(filepath.Join(dir, "frontend", "package-lock.json")); err != nil {
		install[0] = "install"
	}
	for _, args := range [][]string{install, {"run", "build"}} {
		npm := exec.Command("npm", args...)
		npm.Dir = filepath.Join(dir, "frontend")
		if out, err := npm.CombinedOutput(); err != nil {
			t.Skipf("npm %s does not work here: %v\n%s", args[0], err, out)
		}
	}
	display := ""
	for n := 240; n < 290; n++ {
		if _, err := os.Stat(fmt.Sprintf("/tmp/.X11-unix/X%d", n)); os.IsNotExist(err) {
			display = fmt.Sprintf(":%d", n)
			break
		}
	}
	xvfb := exec.Command("Xvfb", display, "-screen", "0", "1280x1024x24", "-nolisten", "tcp")
	if err := xvfb.Start(); err != nil {
		t.Skip(err)
	}
	defer xvfb.Process.Kill()
	time.Sleep(time.Second)
	exe := filepath.Join(bin, "e2e")
	build := exec.Command(filepath.Join(bin, "cgrc"), "-o", exe, "e2e.cgr")
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("e2e.cgr: %v\n%s", err, out)
	}
	run := exec.Command(exe)
	run.Dir = dir
	// NO_AT_BRIDGE=1: without an accessibility bus (as under Xvfb) GTK prints a warning that it cannot reach one.
	run.Env = append(os.Environ(), "DISPLAY="+display, "WAYLAND_DISPLAY=", "CGR_E2E_BUILD=1", "TMPDIR="+t.TempDir(),
		"NO_AT_BRIDGE=1")
	out, err = run.CombinedOutput()
	// Messages of libraries (libEGL, Mesa, and GTK's dbind should NO_AT_BRIDGE not be honoured) are not the output.
	got := regexp.MustCompile(`(?m)^(libEGL|MESA-EGL|.*dbind-WARNING).*\n`).ReplaceAllString(string(out), "")
	want := "designer: true\nproject shown: true\nitems: 10\nsaved: true\nhandlers.cgr: 5\nbuild: true\nprogram: true\n"
	if err != nil || got != want {
		t.Errorf("e2e: %v\n%s", err, out)
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// A program that needs zlib, with a C compiler that lacks it: the failed build and cgrc app doctor say which library
// and what to do (here a compiler whose zlib.h stops with an error).
func TestMissingLibraryHint(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the compiler")
	}
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler")
	}
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "inc"), 0o755)
	os.WriteFile(filepath.Join(dir, "inc", "zlib.h"), []byte("#error no zlib here\n"), 0o644)
	cc := filepath.Join(dir, "nozlib-cc")
	os.WriteFile(cc, []byte("#!/bin/sh\nexec cc -I"+filepath.Join(dir, "inc")+" \"$@\"\n"), 0o755)
	src := filepath.Join(dir, "gz.cgr")
	os.WriteFile(src, []byte("func main() {\n\tprintln(gzip.compressText(\"x\").len())\n}\n"), 0o644)
	csrc, _, err := compileProgram(src)
	if err != nil {
		t.Fatal(err)
	}
	cpath := filepath.Join(dir, "gz.c")
	os.WriteFile(cpath, []byte(csrc), 0o644)
	err = ccCommand(cc, []string{"-O1"}, filepath.Join(dir, "gz"), cpath, csrc).Run()
	if err == nil {
		t.Fatal("the build should fail")
	}
	want := "cgrc: the program uses zlib, which the C compiler " + cc + " cannot find (zlib.h): install zlib1g-dev"
	if msg := ccError(cc, err, csrc); !strings.Contains(msg, want) || strings.Contains(msg, "OpenSSL") {
		t.Errorf("got %q", msg)
	}
	if hasHeader(cc, "stdio.h") != true || hasHeader(cc, "zlib.h") != false {
		t.Error("hasHeader")
	}
}
