package main

import (
	"bytes"
	"embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"

	"cgr/internal/check"
	"cgr/internal/lang"
	"cgr/internal/load"
)

// cgrc app: the tools for desktop apps made with the module webview (as Wails has them).
//
//	cgrc app new <name>    a new project from the template (-template vite: a frontend built with Vite)
//	cgrc app dev [dir]     run it; rebuild and restart on a change in a .cgr file, reload the page on one in frontend/
//	                       (with a dev server in app.json: start it and get the pages from it)
//	cgrc app build [dir]   the release build in build/ (on Windows with icon, version information and manifest)
//	cgrc app doctor        check what is needed to build apps

//go:embed apptemplate
var appTemplate embed.FS

//go:embed apptemplate_vite
var appTemplateVite embed.FS

func appMain(args []string) int {
	if len(args) == 0 {
		appUsage()
		return 2
	}
	switch args[0] {
	case "new":
		return appNew(args[1:])
	case "dev":
		return appDev(args[1:])
	case "build":
		return appBuild(args[1:])
	case "doctor":
		return appDoctor(args[1:])
	}
	appUsage()
	return 2
}

func appUsage() {
	fmt.Fprintln(os.Stderr, `usage: cgrc app new [-template vite] <name>
                                   make a new app (a directory <name> with main.cgr and frontend/);
                                   -template vite: a frontend with Vite (npm), served by its dev server
       cgrc app dev [dir]          run the app: a change in a .cgr file rebuilds and restarts it,
                                   a change in frontend/ reloads the page (or the dev server of the frontend does)
       cgrc app build [dir]        the release build in build/
       cgrc app doctor             check that everything needed to build apps is installed`)
}

// appConfig is app.json.
type appConfig struct {
	Name        string         `json:"name"`
	Title       string         `json:"title"`
	Version     string         `json:"version"`
	Description string         `json:"description"`
	Company     string         `json:"company"`
	Copyright   string         `json:"copyright"`
	Frontend    frontendConfig `json:"frontend"`
}

func readAppConfig(dir string) appConfig {
	c := appConfig{Name: filepath.Base(absPath(dir)), Version: "1.0.0"}
	if data, err := os.ReadFile(filepath.Join(dir, "app.json")); err == nil {
		json.Unmarshal(data, &c)
	}
	if c.Name == "" {
		c.Name = "app"
	}
	if c.Title == "" {
		c.Title = c.Name
	}
	c.Frontend.defaults()
	return c
}

func absPath(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return a
}

// ---------- new ----------

func appNew(args []string) int {
	fl := flag.NewFlagSet("app new", flag.ExitOnError)
	title := fl.String("title", "", "the title of the window (default: the name)")
	tmpl := fl.String("template", "plain", "the template: plain (HTML, CSS and JavaScript in frontend/) or vite (a Vite project)")
	fl.Parse(args)
	if fl.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: cgrc app new [-title title] [-template plain|vite] <name>")
		return 2
	}
	tfs, troot := fs.FS(appTemplate), "apptemplate"
	switch *tmpl {
	case "plain":
	case "vite":
		tfs, troot = appTemplateVite, "apptemplate_vite"
	default:
		fmt.Fprintf(os.Stderr, "cgrc app new: no template %q (there are plain and vite)\n", *tmpl)
		return 2
	}
	dir := fl.Arg(0)
	name := filepath.Base(dir)
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			fmt.Fprintf(os.Stderr, "cgrc app new: %q: use letters, digits, - and _ for the name (it becomes the name of the program)\n", name)
			return 1
		}
	}
	if _, err := os.Stat(dir); err == nil {
		fmt.Fprintf(os.Stderr, "cgrc app new: %s already exists\n", dir)
		return 1
	}
	t := *title
	if t == "" {
		t = name
	}
	repl := strings.NewReplacer("{{name}}", name, "{{title}}", t)
	err := fs.WalkDir(tfs, troot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, troot), "/")
		target := filepath.Join(dir, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if rel == "gitignore" {
			target = filepath.Join(dir, ".gitignore")
		}
		data, _ := fs.ReadFile(tfs, p)
		return os.WriteFile(target, []byte(repl.Replace(string(data))), 0o644)
	})
	conf := readAppConfig(dir)
	if err == nil {
		ensureDist(dir, conf.Frontend) // (main.cgr embeds it: it must exist before the frontend is built)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "appicon.png"), defaultIcon(name), 0o644)
	}
	if err == nil { // the version of the language the project is written for (see the manual, Compatibility)
		err = os.WriteFile(filepath.Join(dir, "cgr.mod"), []byte(newModFile), 0o644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "cgrc app new:", err)
		return 1
	}
	if _, err := writeBindings(dir, false); err != nil {
		fmt.Fprintln(os.Stderr, "cgrc app new:", err)
		return 1
	}
	fmt.Printf("made %s:\n", dir)
	files := []string{"main.cgr", "cgr.mod", "app.json", "appicon.png", "frontend/index.html", "frontend/style.css",
		"frontend/app.js", "frontend/bindings.js", "README.md"}
	if *tmpl == "vite" {
		files = []string{"main.cgr", "cgr.mod", "app.json", "appicon.png", "frontend/package.json", "frontend/vite.config.js",
			"frontend/index.html", "frontend/src/main.js", "frontend/src/style.css", "frontend/src/bindings.js", "README.md"}
	}
	for _, f := range files {
		fmt.Println("  " + f)
	}
	if *tmpl == "vite" {
		fmt.Printf("\nnext: cd %s && cgrc app dev   (the first time it runs %s)\n", dir, conf.Frontend.Install)
	} else {
		fmt.Printf("\nnext: cd %s && cgrc app dev\n", dir)
	}
	return 0
}

// newModFile is the cgr.mod of a new project: the version of the language it is written for.
var newModFile = "// The version of the cgr language this project is written for (and, after cgrc get, the packages it uses).\ncgr " +
	lang.Version + "\n"

// defaultIcon draws a 256 x 256 icon: a rounded square with a gradient and a ring, in a colour derived from name.
func defaultIcon(name string) []byte {
	const n = 256
	h := 0
	for _, r := range name {
		h = h*31 + int(r)
	}
	hue := float64(h%360+360) / 360
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	hsv := func(h, s, v float64) (float64, float64, float64) {
		i := math.Floor(h * 6)
		f := h*6 - i
		p, q, t := v*(1-s), v*(1-f*s), v*(1-(1-f)*s)
		switch int(i) % 6 {
		case 0:
			return v, t, p
		case 1:
			return q, v, p
		case 2:
			return p, v, t
		case 3:
			return p, q, v
		case 4:
			return t, p, v
		}
		return v, p, q
	}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			// a rounded square (radius 48) with soft edges
			dx := math.Max(math.Max(48-float64(x), float64(x)-(n-1-48)), 0)
			dy := math.Max(math.Max(48-float64(y), float64(y)-(n-1-48)), 0)
			a := math.Min(math.Max(48.5-math.Hypot(dx, dy), 0), 1)
			if a == 0 {
				continue
			}
			r, g, b := hsv(hue, 0.55, 0.95-0.35*float64(y)/n)
			// a white ring in the middle
			d := math.Hypot(float64(x)-n/2, float64(y)-n/2)
			ring := math.Min(math.Max(10-math.Abs(d-70), 0), 1)
			r, g, b = r+(1-r)*ring, g+(1-g)*ring, b+(1-b)*ring
			img.SetNRGBA(x, y, color.NRGBA{uint8(r * 255), uint8(g * 255), uint8(b * 255), uint8(a * 255)})
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

// writeBindings writes frontend/bindings.js for the program in dir if it binds structs (and the file changed);
// it reports whether it wrote the file.
func writeBindings(dir string, quiet bool) (bool, error) {
	mods, err := load.Program(filepath.Join(dir, "main.cgr"))
	if err != nil {
		return false, err
	}
	if _, err := check.Check(mods); err != nil {
		return false, err
	}
	main := mods[len(mods)-1]
	if len(main.Bound) == 0 {
		return false, nil
	}
	wrote := false
	for _, f := range []struct {
		name, text string
		always     bool
	}{{"bindings.js", bindingsJS("main.cgr", main), true}, {"bindings.d.ts", bindingsTS("main.cgr", main), false}} {
		rel := filepath.ToSlash(filepath.Join(readAppConfig(dir).Frontend.Bindings, f.name))
		target := filepath.Join(dir, filepath.FromSlash(rel))
		old, err := os.ReadFile(target)
		if err != nil && !f.always { // (bindings.d.ts only when the project has one: cgrc bindings -ts made it)
			continue
		}
		if err == nil && string(old) == f.text {
			continue
		}
		if err := os.WriteFile(target, []byte(f.text), 0o644); err != nil {
			return wrote, err
		}
		wrote = true
		if !quiet {
			fmt.Println("cgrc app: wrote " + rel)
		}
	}
	return wrote, nil
}

// ---------- dev ----------

func appDev(args []string) int {
	fl := flag.NewFlagSet("app dev", flag.ExitOnError)
	cc := fl.String("cc", "", "C compiler (default: $CC, otherwise cc; gcc on Windows)")
	fl.Parse(args)
	dir := "."
	if fl.NArg() > 0 {
		dir = fl.Arg(0)
	}
	mainFile := filepath.Join(dir, "main.cgr")
	if _, err := os.Stat(mainFile); err != nil {
		fmt.Fprintf(os.Stderr, "cgrc app dev: no main.cgr in %s\n", dir)
		return 1
	}
	tmp, err := os.MkdirTemp("", "cgrc-dev")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(tmp)
	conf := readAppConfig(dir)
	fc := conf.Frontend
	frontend := absPath(filepath.Join(dir, fc.Dir))
	var server *devServer
	if fc.Dev != "" { // a frontend with a dev server of its own (Vite, ...): the app gets its pages from it
		if err := installFrontend(dir, fc); err != nil {
			fmt.Fprintln(os.Stderr, "cgrc app dev:", err)
			return 1
		}
		ensureDist(dir, fc)
		s, err := startDevServer(dir, fc)
		if err != nil {
			fmt.Fprintln(os.Stderr, "cgrc app dev:", err)
			return 1
		}
		server = s
		defer server.stop()
	}
	versionFile := filepath.Join(tmp, "version")
	version := 0
	os.WriteFile(versionFile, []byte("0"), 0o644)
	compiler := cCompiler(*cc)

	build := func() (string, bool) {
		start := time.Now()
		if _, err := writeBindings(dir, false); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return "", false
		}
		exe := exeName(filepath.Join(tmp, fmt.Sprintf("app%d", time.Now().UnixNano())), compiler)
		cpath := filepath.Join(tmp, "app.c")
		cfileName = cpath
		raw, csrc, _, err := compileProgramRaw(mainFile)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return "", false
		}
		if os.Getenv("CGR_PARTS") == "0" { // (one C file, as cgrc -g)
			os.WriteFile(cpath, []byte(csrc), 0o644)
			cached, err := ccBuild(compiler, []string{"-O0", "-g"}, exe, cpath, csrc, os.Stderr)
			if err != nil {
				fmt.Fprintln(os.Stderr, ccError(compiler, err, csrc))
				return "", false
			}
			if cached {
				fmt.Printf("cgrc app dev: built in %.1fs (unchanged: from the build cache)\n", time.Since(start).Seconds())
			} else {
				fmt.Printf("cgrc app dev: built in %.1fs\n", time.Since(start).Seconds())
			}
			return exe, true
		}
		// in parts, with -O0: only the parts whose C code changed are compiled (see codegen.Split), at the same time;
		// a GUI does not notice the missing optimisation (cgrc app build makes the release with -O2)
		parts, compiled, err := ccBuildParts(compiler, []string{"-O0", "-g"}, exe, raw, csrc, tmp, os.Stderr)
		if err != nil {
			fmt.Fprintln(os.Stderr, ccError(compiler, err, csrc))
			return "", false
		}
		fmt.Printf("cgrc app dev: built in %.1fs (%d of %d parts compiled)\n", time.Since(start).Seconds(), compiled, parts)
		return exe, true
	}
	var proc *exec.Cmd
	exited := make(chan error, 1)
	var cur chan error
	startApp := func(exe string) {
		proc = exec.Command(exe)
		proc.Dir = dir
		// CGRC: this compiler, for an app that runs cgrc itself (such as cgr GUI Designer), so that it uses the same one
		// and not another, perhaps older, cgrc on the PATH.
		env := os.Environ()
		if self, err := os.Executable(); err == nil {
			env = append(env, "CGRC="+self)
		}
		if server != nil {
			proc.Env = append(env, "CGR_DEV_SERVER="+server.addr)
		} else {
			proc.Env = append(env, "CGR_DEV_ASSETS="+frontend, "CGR_DEV_VERSION="+versionFile)
		}
		proc.Stdout, proc.Stderr, proc.Stdin = os.Stdout, os.Stderr, os.Stdin
		if err := proc.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return
		}
		ch := make(chan error, 1)
		cur = ch
		p := proc
		go func() { err := p.Wait(); ch <- err; exited <- err }()
	}
	stopApp := func() {
		if proc != nil && proc.Process != nil {
			ch := cur
			proc.Process.Kill()
			<-ch
			<-exited
			proc = nil
		}
	}
	exe, ok := build()
	if !ok {
		fmt.Fprintln(os.Stderr, "cgrc app dev: fix the errors; it builds again when a .cgr file changes")
	} else {
		startApp(exe)
	}
	fmt.Println("cgrc app dev: watching", absPath(dir), "(Ctrl+C to stop)")
	cgrState, frontState := devScan(dir, frontend)
	distDir := ""
	if server != nil && fc.Dist != "" {
		distDir = absPath(filepath.Join(dir, fc.Dist))
	}
	distState := dirState(distDir)
	stop := make(chan os.Signal, 1) // Ctrl+C or a kill: the app stops too
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stop)
	var serverDone chan struct{}
	if server != nil {
		serverDone = server.done
	}
	for {
		select {
		case <-stop:
			stopApp()
			fmt.Println("cgrc app dev: stopped")
			return 0
		case <-serverDone:
			stopApp()
			fmt.Fprintln(os.Stderr, "cgrc app dev: the dev server of the frontend has ended")
			return 1
		case err := <-exited:
			proc = nil
			code := 0
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			}
			fmt.Println("cgrc app dev: the app has ended")
			return code
		case <-time.After(300 * time.Millisecond):
		}
		c, f := devScan(dir, frontend)
		if c != cgrState {
			cgrState = c
			fmt.Println("cgrc app dev: a .cgr file changed, building")
			if exe, ok := build(); ok {
				stopApp()
				startApp(exe)
			}
			_, frontState = devScan(dir, frontend) // (bindings.js may have changed: the new program loads it anyway)
		} else if f != frontState && server != nil {
			frontState = f // (the dev server reloads the page itself)
			if d := dirState(distDir); d != distState {
				distState = d
				fmt.Printf("cgrc app dev: %s changed: it is made by the build of the frontend (%s) and only the release build uses it; "+
					"edit the files in %s instead (index.html, src/)\n", fc.Dist, fc.Build, fc.Dir)
			}
		} else if f != frontState {
			frontState = f
			version++
			os.WriteFile(versionFile, []byte(fmt.Sprint(version)), 0o644)
			fmt.Println("cgrc app dev: the frontend changed, reloading the page")
		}
	}
}

// dirState is a fingerprint of the files in dir ("" for none).
func dirState(dir string) string {
	if dir == "" {
		return ""
	}
	var b strings.Builder
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				fmt.Fprintf(&b, "%s %d %d\n", p, info.Size(), info.ModTime().UnixNano())
			}
		}
		return nil
	})
	return b.String()
}

// devScan gives a fingerprint of the .cgr files (outside frontend/ and build/) and one of the files in frontend/. A
// subfolder with an app.json of its own is another app (a project made with the GUI designer inside its folder, an
// example): its files do not belong to this app.
func devScan(dir, frontend string) (string, string) {
	var cgr, front []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != dir && (strings.HasPrefix(name, ".") || name == "build" || name == "node_modules") {
				return filepath.SkipDir
			}
			if p != dir {
				if _, err := os.Stat(filepath.Join(p, "app.json")); err == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		entry := fmt.Sprintf("%s %d %d", p, info.Size(), info.ModTime().UnixNano())
		if strings.HasPrefix(absPath(p), frontend+string(filepath.Separator)) {
			front = append(front, entry)
		} else if strings.HasSuffix(name, ".cgr") {
			cgr = append(cgr, entry)
		}
		return nil
	})
	sort.Strings(cgr)
	sort.Strings(front)
	return strings.Join(cgr, "\n"), strings.Join(front, "\n")
}

// ---------- build ----------

func appBuild(args []string) int {
	fl := flag.NewFlagSet("app build", flag.ExitOnError)
	cc := fl.String("cc", "", "C compiler (default: $CC, otherwise cc; gcc on Windows; a MinGW-w64 compiler makes a Windows program)")
	console := fl.Bool("console", false, "Windows: keep the console window (for println output)")
	out := fl.String("o", "", "the output directory (default: build/ in the project)")
	fl.Parse(args)
	dir := "."
	if fl.NArg() > 0 {
		dir = fl.Arg(0)
	}
	mainFile := filepath.Join(dir, "main.cgr")
	if _, err := os.Stat(mainFile); err != nil {
		fmt.Fprintf(os.Stderr, "cgrc app build: no main.cgr in %s\n", dir)
		return 1
	}
	conf := readAppConfig(dir)
	compiler := cCompiler(*cc)
	win := windowsTarget(compiler)
	outDir := *out
	if outDir == "" {
		outDir = filepath.Join(dir, "build")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	// main.cgr embeds the frontend's dist: it must exist before the program is compiled for its bindings (the build of
	// the frontend replaces the placeholder). A project fresh from git or a zip has no dist yet.
	ensureDist(dir, conf.Frontend)
	if _, err := writeBindings(dir, false); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if fc := conf.Frontend; fc.Build != "" { // the frontend first: main.cgr embeds what it builds
		if err := installFrontend(dir, fc); err != nil {
			fmt.Fprintln(os.Stderr, "cgrc app build:", err)
			return 1
		}
		if err := runFrontend("building the frontend", fc.Build, filepath.Join(dir, fc.Dir)); err != nil {
			fmt.Fprintln(os.Stderr, "cgrc app build:", err)
			return 1
		}
	}
	tmp, _ := os.MkdirTemp("", "cgrc-build")
	defer os.RemoveAll(tmp)
	cpath := filepath.Join(tmp, conf.Name+".c")
	cfileName = cpath
	csrc, _, err := compileProgram(mainFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	os.WriteFile(cpath, []byte(csrc), 0o644)
	exe := exeName(filepath.Join(outDir, conf.Name), compiler)
	opts := []string{"-O2", "-s"}
	icon := filepath.Join(dir, "appicon.png")
	if win {
		res, err := windowsResources(tmp, compiler, conf, icon)
		if err != nil {
			fmt.Fprintln(os.Stderr, "cgrc app build:", err)
			return 1
		}
		opts = append(opts, res)
		if !*console {
			opts = append(opts, "-mwindows")
		}
	}
	cmd := ccCommand(compiler, opts, exe, cpath, csrc)
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(os.Stderr, ccError(compiler, err, csrc))
		return 1
	}
	if !win { // a desktop entry and the icon, for a menu entry on Linux
		if data, err := os.ReadFile(icon); err == nil {
			os.WriteFile(filepath.Join(outDir, conf.Name+".png"), data, 0o644)
		}
		desktop := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=%s\nComment=%s\nExec=%s\nIcon=%s\nTerminal=false\nCategories=Utility;\n",
			conf.Title, conf.Description, absPath(exe), absPath(filepath.Join(outDir, conf.Name+".png")))
		os.WriteFile(filepath.Join(outDir, conf.Name+".desktop"), []byte(desktop), 0o644)
	}
	info, _ := os.Stat(exe)
	size := int64(0)
	if info != nil {
		size = info.Size()
	}
	fmt.Printf("built %s (%s %s, %.1f MB)\n", exe, conf.Title, conf.Version, float64(size)/1e6)
	return 0
}

// windowsResources compiles the icon (appicon.ico next to appicon.png if there is one, otherwise appicon.png made into
// an .ico), the version information and the manifest into an object file with windres, and gives its path.
func windowsResources(tmp, compiler string, conf appConfig, iconPNG string) (string, error) {
	var rc strings.Builder
	if ico, err := os.ReadFile(strings.TrimSuffix(iconPNG, ".png") + ".ico"); err == nil { // drawn per size by hand
		if len(ico) < 6 || ico[0] != 0 || ico[1] != 0 || ico[2] != 1 || ico[3] != 0 {
			return "", fmt.Errorf("%s: not an .ico file", strings.TrimSuffix(iconPNG, ".png")+".ico")
		}
		os.WriteFile(filepath.Join(tmp, "app.ico"), ico, 0o644)
		rc.WriteString("1 ICON \"app.ico\"\n")
	} else if data, err := os.ReadFile(iconPNG); err == nil {
		ico, err := pngToICO(data)
		if err != nil {
			return "", fmt.Errorf("%s: %v", iconPNG, err)
		}
		os.WriteFile(filepath.Join(tmp, "app.ico"), ico, 0o644)
		rc.WriteString("1 ICON \"app.ico\"\n")
	}
	manifest := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="` + xmlEscape(conf.Name) + `" version="` + winVersion(conf.Version) + `"/>
  <dependency><dependentAssembly>
    <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
  </dependentAssembly></dependency>
  <application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings>
    <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
    <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness>
    <activeCodePage xmlns="http://schemas.microsoft.com/SMI/2019/WindowsSettings">UTF-8</activeCodePage>
  </windowsSettings></application>
</assembly>
`
	os.WriteFile(filepath.Join(tmp, "app.manifest"), []byte(manifest), 0o644)
	rc.WriteString("1 24 \"app.manifest\"\n")
	v := strings.ReplaceAll(winVersion(conf.Version), ".", ",")
	fmt.Fprintf(&rc, `1 VERSIONINFO
FILEVERSION %s
PRODUCTVERSION %s
BEGIN
  BLOCK "StringFileInfo"
  BEGIN
    BLOCK "040904B0"
    BEGIN
      VALUE "CompanyName", "%s"
      VALUE "FileDescription", "%s"
      VALUE "FileVersion", "%s"
      VALUE "InternalName", "%s"
      VALUE "LegalCopyright", "%s"
      VALUE "OriginalFilename", "%s.exe"
      VALUE "ProductName", "%s"
      VALUE "ProductVersion", "%s"
    END
  END
  BLOCK "VarFileInfo"
  BEGIN
    VALUE "Translation", 0x409, 1200
  END
END
`, v, v, rcEscape(conf.Company), rcEscape(conf.Description), rcEscape(conf.Version), rcEscape(conf.Name), rcEscape(conf.Copyright),
		rcEscape(conf.Name), rcEscape(conf.Title), rcEscape(conf.Version))
	rcFile := filepath.Join(tmp, "app.rc")
	os.WriteFile(rcFile, []byte(rc.String()), 0o644)
	obj := filepath.Join(tmp, "app_res.o")
	windres := windresFor(compiler)
	cmd := exec.Command(windres, "-c", "65001", "-O", "coff", "-o", obj, rcFile)
	cmd.Dir = tmp
	if out, err := cmd.CombinedOutput(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", fmt.Errorf("%s not found (it comes with MinGW-w64, next to gcc)", windres)
		}
		return "", fmt.Errorf("%s: %v\n%s", windres, err, out)
	}
	return obj, nil
}

// windresFor: the resource compiler that belongs to compiler (x86_64-w64-mingw32-gcc-posix: x86_64-w64-mingw32-windres).
func windresFor(compiler string) string {
	base := filepath.Base(compiler)
	if i := strings.Index(base, "gcc"); i > 0 {
		return filepath.Join(filepath.Dir(compiler), base[:i]+"windres")
	}
	if i := strings.Index(base, "clang"); i > 0 {
		return filepath.Join(filepath.Dir(compiler), base[:i]+"windres")
	}
	return "windres"
}

// winVersion makes "1.2" into "1.2.0.0" (four numbers, as Windows wants them).
func winVersion(v string) string {
	parts := strings.Split(v, ".")
	var nums []string
	for _, p := range parts {
		n := 0
		for _, r := range p {
			if r < '0' || r > '9' {
				break
			}
			n = n*10 + int(r-'0')
		}
		nums = append(nums, fmt.Sprint(n%65536))
	}
	for len(nums) < 4 {
		nums = append(nums, "0")
	}
	return strings.Join(nums[:4], ".")
}

func rcEscape(s string) string { return strings.NewReplacer(`"`, `""`, `\`, `\\`).Replace(s) }

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// pngToICO makes an .ico from a PNG: the image itself (scaled down to 256 x 256 if it is larger), and 48, 32 and 16
// pixel versions, all stored as PNG (Windows Vista and later read that).
func pngToICO(data []byte) ([]byte, error) {
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var images [][]byte
	var sizes []int
	for _, size := range []int{256, 48, 32, 16} {
		img := scaleImage(src, size)
		var buf bytes.Buffer
		png.Encode(&buf, img)
		images = append(images, buf.Bytes())
		sizes = append(sizes, size)
	}
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, []uint16{0, 1, uint16(len(images))})
	offset := 6 + 16*len(images)
	for i, img := range images {
		s := uint8(sizes[i])
		if sizes[i] >= 256 {
			s = 0
		}
		out.Write([]byte{s, s, 0, 0})
		binary.Write(&out, binary.LittleEndian, []uint16{1, 32})
		binary.Write(&out, binary.LittleEndian, []uint32{uint32(len(img)), uint32(offset)})
		offset += len(img)
	}
	for _, img := range images {
		out.Write(img)
	}
	return out.Bytes(), nil
}

// scaleImage scales src to size x size, averaging the pixels that fall on one (a box filter).
func scaleImage(src image.Image, size int) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	w, h := b.Dx(), b.Dy()
	for y := 0; y < size; y++ {
		y0, y1 := b.Min.Y+y*h/size, b.Min.Y+(y+1)*h/size
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < size; x++ {
			x0, x1 := b.Min.X+x*w/size, b.Min.X+(x+1)*w/size
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, a, n uint64
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					c := color.NRGBAModel.Convert(src.At(xx, yy)).(color.NRGBA)
					r += uint64(c.R) * uint64(c.A)
					g += uint64(c.G) * uint64(c.A)
					bl += uint64(c.B) * uint64(c.A)
					a += uint64(c.A)
					n++
				}
			}
			if a > 0 {
				dst.SetNRGBA(x, y, color.NRGBA{uint8(r / a), uint8(g / a), uint8(bl / a), uint8(a / n)})
			}
		}
	}
	return dst
}

// ---------- doctor ----------

func appDoctor(args []string) int {
	fl := flag.NewFlagSet("app doctor", flag.ExitOnError)
	cc := fl.String("cc", "", "C compiler to check (default: $CC, otherwise cc; gcc on Windows)")
	fl.Parse(args)
	problems := 0
	report := func(ok bool, what, detail, hint string) {
		if ok {
			fmt.Printf("  ok       %s%s\n", what, detail)
		} else {
			problems++
			fmt.Printf("  MISSING  %s%s\n           %s\n", what, detail, hint)
		}
	}
	compiler := cCompiler(*cc)
	win := windowsTarget(compiler)
	fmt.Printf("cgrc app doctor (%s/%s, building for %s)\n", runtime.GOOS, runtime.GOARCH, map[bool]string{true: "Windows", false: "Linux"}[win])
	path, err := exec.LookPath(compiler)
	version := ""
	if err == nil {
		out, _ := exec.Command(path, "--version").Output()
		version = " (" + strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]) + ")"
	}
	hint := "install gcc or clang (Debian/Ubuntu: sudo apt install build-essential)"
	if win {
		hint = "install MinGW-w64, for example with MSYS2: pacman -S mingw-w64-ucrt-x86_64-gcc (see README-windows.md)"
	}
	report(err == nil, "C compiler "+compiler, version, hint)
	// headers the programs may need: try them with the compiler
	header := func(name, code, args, hint string) {
		if path == "" {
			return
		}
		f := filepath.Join(os.TempDir(), fmt.Sprintf("cgrc-doctor-%d.c", time.Now().UnixNano()))
		os.WriteFile(f, []byte(code+"\nint main(void) { return 0; }\n"), 0o644)
		defer os.Remove(f)
		cmdArgs := append([]string{"-fsyntax-only", f}, strings.Fields(args)...)
		err := exec.Command(path, cmdArgs...).Run()
		report(err == nil, name, "", hint)
	}
	if win {
		header("Windows headers (WebView2 through COM, dialogs)", "#include <windows.h>\n#include <objbase.h>\n#include <commdlg.h>\n#include <shlobj.h>",
			"", "reinstall MinGW-w64")
		w, werr := exec.LookPath(windresFor(compiler))
		report(werr == nil, "windres (icon and version information for cgrc app build)", " "+w, "it comes with MinGW-w64 binutils")
		if runtime.GOOS == "windows" {
			report(webview2Installed(), "Microsoft Edge WebView2 Runtime", "", "install it from https://developer.microsoft.com/microsoft-edge/webview2 (Windows 10 and 11 normally have it)")
		}
	} else {
		out, perr := exec.Command("pkg-config", "--modversion", "webkit2gtk-4.1").Output()
		report(perr == nil, "WebKitGTK (webkit2gtk-4.1)", " "+strings.TrimSpace(string(out)),
			"install libwebkit2gtk-4.1-dev (Debian/Ubuntu) or webkit2gtk4.1-devel (Fedora); pkg-config is needed too")
		display := os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
		report(display, "a display to run apps on", "", "DISPLAY or WAYLAND_DISPLAY is not set (building works without one)")
	}
	header("OpenSSL (TLS, https; needed by programs that use http)", "#include <openssl/ssl.h>", "", libraryHint(compiler, cLibraries[0]))
	header("zlib (gzip, zip)", "#include <zlib.h>", "", libraryHint(compiler, cLibraries[1]))
	if node, err := exec.LookPath("node"); err == nil { // (only for frontends with their own tools: not a problem)
		out, _ := exec.Command(node, "--version").Output()
		fmt.Printf("  ok       Node.js %s (for frontends with a dev server, such as cgrc app new -template vite)\n", strings.TrimSpace(string(out)))
	} else {
		fmt.Println("  note     no Node.js: only needed for frontends with their own tools (cgrc app new -template vite)")
	}
	if problems == 0 {
		fmt.Println("everything needed is there")
		return 0
	}
	fmt.Printf("%d problem(s)\n", problems)
	return 1
}

// webview2Installed looks for the Edge WebView2 Runtime in the registry (as the program itself does).
func webview2Installed() bool {
	for _, root := range []string{`HKLM\SOFTWARE\WOW6432Node`, `HKLM\SOFTWARE`, `HKCU\SOFTWARE`} {
		key := root + `\Microsoft\EdgeUpdate\ClientState\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
		if exec.Command("reg", "query", key, "/v", "EBWebView").Run() == nil {
			return true
		}
	}
	return false
}
