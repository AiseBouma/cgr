package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"cgr/internal/codegen"
	"cgr/internal/sqlite3"
)

// cCompiler returns the C compiler: the -cc flag, otherwise $CC, otherwise cc (gcc on Windows, where MinGW-w64 has
// no cc).
func cCompiler(flag string) string {
	if flag != "" {
		return flag
	}
	if cc := os.Getenv("CC"); cc != "" {
		return cc
	}
	if runtime.GOOS == "windows" {
		return "gcc"
	}
	return "cc"
}

// windowsTarget reports whether compiler makes Windows programs: on Windows itself, or a MinGW-w64 cross compiler
// (such as x86_64-w64-mingw32-gcc on Linux).
func windowsTarget(compiler string) bool {
	return runtime.GOOS == "windows" || strings.Contains(strings.ToLower(filepath.Base(compiler)), "mingw")
}

// exeName gives a Windows program the .exe it gets anyway (so that cgrc can run it under that name).
func exeName(exe, compiler string) string {
	if windowsTarget(compiler) && !strings.EqualFold(filepath.Ext(exe), ".exe") {
		return exe + ".exe"
	}
	return exe
}

// ccCommand is the command that compiles the C file cpath (with source csrc) into exe with the given options.
func ccCommand(compiler string, opts []string, exe, cpath, csrc string) *exec.Cmd {
	ffi := codegen.ForeignBuild(csrc) // C libraries and C files of extern blocks
	ffiC, ffiL := ffi.Flags()
	args := append(append([]string{}, opts...), "-pthread", "-fno-strict-aliasing", "-Wno-stringop-overflow",
		"-Wno-array-bounds")
	args = append(append(args, ffiC...), "-o", exe, cpath)
	args = append(args, ffi.Sources...)
	libs := append(ffiL, codegen.LibsFor(csrc, windowsTarget(compiler))...)
	if codegen.UsesSQLite(csrc) { // SQLite, compiled once into the cache (see internal/sqlite3)
		if obj, err := sqlite3.Object(compiler); err != nil {
			fmt.Fprintln(os.Stderr, "cgrc:", err)
		} else {
			args = append(args, obj)
		}
	}
	if codegen.UsesWebview(csrc) && !windowsTarget(compiler) {
		libs = append(gtkFlags(), libs...)
	}
	return exec.Command(compiler, append(args, libs...)...)
}

// ccBuild compiles like ccCommand, but takes the program from the build cache when the same C code was compiled
// before with the same compiler and options (cached true): an app that is started again without changes to its cgr
// code (cgrc app dev, cgrc -run) does not wait for the C compiler. The cache keeps the last buildCacheSize programs,
// under CacheDir()/builds; CGR_NOCACHE=1 turns it off. The compiler's own messages go to stderr.
func ccBuild(compiler string, opts []string, exe, cpath, csrc string, stderr io.Writer) (cached bool, err error) {
	cmd := ccCommand(compiler, opts, exe, cpath, csrc)
	cmd.Stderr = stderr
	key := buildKey(cmd, compiler, exe, cpath, csrc)
	if key == "" {
		return false, cmd.Run()
	}
	dir := filepath.Join(sqlite3.CacheDir(), "builds")
	hit := filepath.Join(dir, key)
	if _, err := os.Stat(hit); err == nil {
		os.Remove(exe) // (a copy, not a link: a tool that changes the program in place must not change the cache)
		if copyFile(hit, exe) != nil {
			return false, cmd.Run()
		}
		now := time.Now()
		os.Chtimes(hit, now, now) // (recently used: kept longest)
		return true, nil
	}
	if err := cmd.Run(); err != nil {
		return false, err
	}
	if os.MkdirAll(dir, 0o755) == nil {
		tmp := hit + fmt.Sprintf(".%d.tmp", os.Getpid())
		if copyFile(exe, tmp) == nil && os.Rename(tmp, hit) == nil {
			pruneBuilds(dir)
		} else {
			os.Remove(tmp)
		}
	}
	return false, nil
}

const buildCacheSize = 12

// buildKey identifies a build: the compiler (its path, size and time, so an update of the compiler counts), every
// option except the names of the output and the C file, and the C code (with the name of the C file, which the #line
// directives contain, left out). "" when the cache is off or the compiler is not found.
func buildKey(cmd *exec.Cmd, compiler, exe, cpath, csrc string) string {
	if os.Getenv("CGR_NOCACHE") != "" {
		return ""
	}
	path, err := exec.LookPath(compiler)
	if err != nil {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%d\n%d\n%s\n", path, info.Size(), info.ModTime().UnixNano(), runtime.GOOS)
	for _, a := range cmd.Args[1:] {
		switch a {
		case exe:
			a = "<exe>"
		case cpath:
			a = "<c>"
		}
		fmt.Fprintf(h, "%s\n", a)
	}
	// (only the name in quotes, as in #line 12 "/tmp/x/prog.c": /tmp/x/prog.cgr starts with the same text)
	src := csrc
	if abs, err := filepath.Abs(cpath); err == nil {
		src = strings.ReplaceAll(src, `"`+abs+`"`, `"<c>"`)
	}
	io.WriteString(h, strings.ReplaceAll(src, `"`+cpath+`"`, `"<c>"`))
	key := hex.EncodeToString(h.Sum(nil))[:32]
	if windowsTarget(compiler) {
		key += ".exe"
	}
	return key
}

// pruneBuilds keeps the buildCacheSize most recently used programs in the build cache.
func pruneBuilds(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type built struct {
		path string
		used time.Time
	}
	var all []built
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !e.IsDir() && !strings.HasSuffix(e.Name(), ".tmp") {
			all = append(all, built{filepath.Join(dir, e.Name()), info.ModTime()})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].used.After(all[j].used) })
	for _, b := range all[min(len(all), buildCacheSize):] {
		os.Remove(b.path)
	}
}

// copyFile copies the file from to to (made executable).
func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// gtkFlags are the compiler and linker options for GTK 3 and WebKitGTK (pkg-config webkit2gtk-4.1), for a program
// that opens windows. Without pkg-config the compiler says what is missing (gtk/gtk.h).
func gtkFlags() []string {
	out, err := exec.Command("pkg-config", "--cflags", "--libs", "webkit2gtk-4.1").Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, "cgrc: the program uses webview, which needs WebKitGTK: install libwebkit2gtk-4.1-dev (Debian, Ubuntu) or webkit2gtk4.1-devel (Fedora)")
		return nil
	}
	return strings.Fields(string(out))
}

// ccError describes a failed C compilation of csrc; a compiler that is not there gets a hint where to find one, and
// so does a library the program needs (zlib, OpenSSL) that the compiler cannot find.
func ccError(compiler string, err error, csrc string) string {
	if errors.Is(err, exec.ErrNotFound) {
		hint := "install a C compiler (gcc or clang) or name one with -cc"
		if runtime.GOOS == "windows" {
			hint = "install MinGW-w64 (for example with MSYS2: pacman -S mingw-w64-ucrt-x86_64-gcc) and put its bin directory in PATH, or name a compiler with -cc"
		}
		return fmt.Sprintf("C compiler %q not found: %s", compiler, hint)
	}
	msg := fmt.Sprintf("C compilation failed: %v", err)
	for _, lib := range cLibraries {
		if lib.used(csrc) && !hasHeader(compiler, lib.header) {
			msg += fmt.Sprintf("\ncgrc: the program uses %s, which the C compiler %s cannot find (%s): %s", lib.name,
				compilerPath(compiler), lib.header, libraryHint(compiler, lib))
		}
	}
	return msg
}

// cLibrary is a library that some programs are linked with.
type cLibrary struct {
	name   string // as people know it
	header string // its header, to try with the compiler
	pkg    string // the name of its MSYS2 package, without the prefix of the environment
	linux  string // how to install it on Linux
	used   func(csrc string) bool
}

var cLibraries = []cLibrary{
	{"OpenSSL", "openssl/ssl.h", "openssl", "install libssl-dev (Debian/Ubuntu) or openssl-devel (Fedora)", codegen.UsesOpenSSL},
	{"zlib", "zlib.h", "zlib", "install zlib1g-dev (Debian/Ubuntu) or zlib-devel (Fedora)", codegen.UsesZlib},
}

// compilerPath is where the compiler is, as far as the PATH says.
func compilerPath(compiler string) string {
	if p, err := exec.LookPath(compiler); err == nil {
		return p
	}
	return compiler
}

// hasHeader reports whether the compiler finds header.
func hasHeader(compiler, header string) bool {
	path, err := exec.LookPath(compiler)
	if err != nil {
		return false
	}
	f := filepath.Join(os.TempDir(), fmt.Sprintf("cgrc-header-%d.c", time.Now().UnixNano()))
	os.WriteFile(f, []byte("#include <"+header+">\nint main(void) { return 0; }\n"), 0o644)
	defer os.Remove(f)
	return exec.Command(path, "-fsyntax-only", f).Run() == nil
}

// msysEnvironments: the MSYS2 environments with MinGW-w64, and the prefix of their packages.
var msysEnvironments = []struct{ dir, prefix string }{
	{"ucrt64", "mingw-w64-ucrt-x86_64-"}, {"mingw64", "mingw-w64-x86_64-"}, {"clang64", "mingw-w64-clang-x86_64-"},
}

// msysRoots are the places MSYS2 is usually installed, and the one whose shell tools are in the PATH.
func msysRoots() []string {
	roots := []string{`C:\msys64`, `C:\msys2`, `C:\tools\msys64`}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := os.Stat(filepath.Join(dir, "msys-2.0.dll")); err == nil { // <root>\usr\bin
			roots = append([]string{filepath.Dir(filepath.Dir(dir))}, roots...)
		}
	}
	return roots
}

// msysEnvironmentOf gives the MSYS2 environment directory (C:\msys64\ucrt64) and package prefix of a compiler that
// belongs to one.
func msysEnvironmentOf(compiler string) (string, string) {
	bin := strings.ToLower(filepath.Dir(compilerPath(compiler)))
	for _, root := range msysRoots() {
		for _, env := range msysEnvironments {
			dir := filepath.Join(root, env.dir)
			if bin == strings.ToLower(filepath.Join(dir, "bin")) {
				return dir, env.prefix
			}
		}
	}
	return "", ""
}

// libraryHint says how to get lib for the compiler. On Windows with MSYS2 it names the package of the compiler's own
// environment; for a compiler that is not MSYS2's, it says where the library is installed already (for another gcc)
// and how to use that gcc.
func libraryHint(compiler string, lib cLibrary) string {
	if !windowsTarget(compiler) {
		return lib.linux
	}
	if runtime.GOOS != "windows" {
		return "install " + lib.name + " for the MinGW-w64 cross compiler"
	}
	if _, prefix := msysEnvironmentOf(compiler); prefix != "" {
		return "in the MSYS2 shell: pacman -S " + prefix + lib.pkg
	}
	for _, root := range msysRoots() {
		for _, env := range msysEnvironments {
			dir := filepath.Join(root, env.dir)
			if _, err := os.Stat(filepath.Join(dir, "include", filepath.FromSlash(lib.header))); err != nil {
				continue
			}
			gcc := filepath.Join(dir, "bin", "gcc.exe")
			if _, err := os.Stat(gcc); err == nil {
				return fmt.Sprintf("it is installed for MSYS2's gcc in %s, not for this one. Use that gcc: put %s first in PATH, or set CC=%s",
					dir, filepath.Join(dir, "bin"), gcc)
			}
			return fmt.Sprintf("it is installed for MSYS2's gcc in %s, not for this one, and that gcc is not installed: "+
				"in the MSYS2 shell: pacman -S %sgcc, then put %s first in PATH", dir, env.prefix, filepath.Join(dir, "bin"))
		}
	}
	return "this gcc does not come from MSYS2, whose packages have the libraries. The simplest: install MSYS2, then in its shell " +
		"pacman -S mingw-w64-ucrt-x86_64-gcc mingw-w64-ucrt-x86_64-" + lib.pkg + ", and put C:\\msys64\\ucrt64\\bin first in PATH"
}

// ccBuildParts compiles a program in parts (see codegen.Split): every part into an object file of its own, kept in
// the object cache (CacheDir()/objs, by a hash of its C code, the compiler and the options), and links them. After a
// change only the parts whose C code changed are compiled, at the same time on all cores. raw is the C code from
// Generate, csrc the same after LineDirectives (for the libraries), work a folder for the C files. It gives how many
// parts there were and how many were compiled.
func ccBuildParts(compiler string, opts []string, exe, raw, csrc, work string, stderr io.Writer) (parts, compiled int, err error) {
	path, err := exec.LookPath(compiler)
	if err != nil {
		return 0, 0, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, 0, err
	}
	webview := codegen.UsesWebview(csrc) && !windowsTarget(compiler)
	ffi := codegen.ForeignBuild(csrc) // C libraries and C files of extern blocks
	ffiC, ffiL := ffi.Flags()
	cflags := append(append([]string{}, opts...), "-pthread", "-fno-strict-aliasing", "-Wno-stringop-overflow", "-Wno-array-bounds")
	cflags = append(cflags, ffiC...)
	var gtkC, gtkL []string
	if webview {
		if out, err := exec.Command("pkg-config", "--cflags", "webkit2gtk-4.1").Output(); err == nil {
			gtkC = strings.Fields(string(out))
		}
		if out, err := exec.Command("pkg-config", "--libs", "webkit2gtk-4.1").Output(); err == nil {
			gtkL = strings.Fields(string(out))
		}
	}
	units := codegen.Split(raw, func(name string) string { return filepath.Join(work, name+".c") })
	tmark(fmt.Sprintf("split into %d parts", len(units)))
	for _, src := range ffi.Sources { // the C files of extern blocks: parts of their own (by their full path)
		b, err := os.ReadFile(src)
		if err != nil {
			return 0, 0, err
		}
		units = append(units, codegen.Unit{Name: "#" + src, Src: string(b)})
	}
	dir := filepath.Join(sqlite3.CacheDir(), "objs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, 0, err
	}
	objs := make([]string, len(units))
	var todo []int
	for i, u := range units {
		h := sha256.New()
		fmt.Fprintf(h, "%s\n%d\n%d\n%s\n%s\n", path, info.Size(), info.ModTime().UnixNano(), strings.Join(cflags, " "), strings.Join(gtkC, " "))
		if strings.HasPrefix(u.Name, "#") { // a C file of the program: its path counts (its own #includes)
			fmt.Fprintf(h, "%s\n%s\n%s", u.Name, strings.Join(ffi.Hashes, " "), u.Src)
		} else {
			cpath := filepath.Join(work, u.Name+".c")
			io.WriteString(h, strings.ReplaceAll(u.Src, cstringPath(cpath), `"<c>"`))
		}
		objs[i] = filepath.Join(dir, hex.EncodeToString(h.Sum(nil))[:32]+".o")
		if _, err := os.Stat(objs[i]); err != nil {
			todo = append(todo, i)
		} else {
			now := time.Now()
			os.Chtimes(objs[i], now, now)
		}
	}
	tmark(fmt.Sprintf("cache: %d of %d parts to compile", len(todo), len(units)))
	// compile what is missing, at the same time (as many as there are cores)
	sem := make(chan bool, max(1, runtime.NumCPU()))
	errs := make([]error, len(units))
	outs := make([][]byte, len(units))
	secs := make([]float64, len(units))
	var wg sync.WaitGroup
	for _, i := range todo {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- true
			defer func() { <-sem }()
			u := units[i]
			cpath := filepath.Join(work, u.Name+".c")
			if strings.HasPrefix(u.Name, "#") {
				cpath = u.Name[1:]
			} else if err := os.WriteFile(cpath, []byte(u.Src), 0o644); err != nil {
				errs[i] = err
				return
			}
			tmp := objs[i] + fmt.Sprintf(".%d.tmp", os.Getpid())
			args := append(append(append([]string{}, cflags...), gtkC...), "-c", "-o", tmp, cpath)
			t0 := time.Now()
			out, err := exec.Command(compiler, args...).CombinedOutput()
			secs[i] = time.Since(t0).Seconds()
			outs[i] = out
			if err != nil {
				os.Remove(tmp)
				errs[i] = err
				return
			}
			if err := os.Rename(tmp, objs[i]); err != nil {
				errs[i] = err
			}
		}(i)
	}
	wg.Wait()
	if len(todo) > 0 {
		tmark(fmt.Sprintf("compile %d parts (%d at a time)", len(todo), max(1, runtime.NumCPU())))
		var names []string
		var ts []float64
		for _, i := range todo {
			names = append(names, units[i].Name)
			ts = append(ts, secs[i])
		}
		tparts(names, ts)
	}
	for i := range units {
		if len(outs[i]) > 0 {
			stderr.Write(outs[i])
		}
		if errs[i] != nil {
			name := units[i].Name + ".c"
			if strings.HasPrefix(name, "#") {
				name = units[i].Name[1:]
			}
			return len(units), len(todo), fmt.Errorf("%s: %v", name, errs[i])
		}
	}
	args := append([]string{}, opts...)
	args = append(args, "-pthread", "-o", exe)
	args = append(args, objs...)
	if codegen.UsesSQLite(csrc) {
		obj, err := sqlite3.Object(compiler)
		if err != nil {
			return len(units), len(todo), err
		}
		args = append(args, obj)
	}
	args = append(args, gtkL...)
	args = append(args, ffiL...)
	args = append(args, codegen.LibsFor(csrc, windowsTarget(compiler))...)
	cmd := exec.Command(compiler, args...)
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return len(units), len(todo), err
	}
	tmark("link")
	pruneObjs(dir)
	return len(units), len(todo), nil
}

// cstringPath is a path as LineDirectives writes it in a #line directive.
func cstringPath(p string) string {
	return `"` + strings.ReplaceAll(filepath.ToSlash(p), `\`, `\\`) + `"`
}

const objCacheSize = 400 // object files in the cache (the most recently used)

// pruneObjs keeps the objCacheSize most recently used object files.
func pruneObjs(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= objCacheSize {
		return
	}
	type obj struct {
		path string
		used time.Time
	}
	var all []obj
	for _, e := range entries {
		if info, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), ".o") {
			all = append(all, obj{filepath.Join(dir, e.Name()), info.ModTime()})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].used.After(all[j].used) })
	for _, o := range all[min(len(all), objCacheSize):] {
		os.Remove(o.path)
	}
}
