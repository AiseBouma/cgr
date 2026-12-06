package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"cgr/internal/check"
	"cgr/internal/codegen"
	"cgr/internal/format"
	"cgr/internal/lexer"
	"cgr/internal/load"
	"cgr/internal/parser"
	"cgr/internal/pkgs"
)

// ---------- cgrc fmt ----------

// fmtMain is `cgrc fmt [-l] [-w] [-d] [path ...]`, as gofmt: without paths it formats stdin to stdout; a directory
// means every .cgr file in it (and below it).
func fmtMain(args []string) int {
	fl := flag.NewFlagSet("cgrc fmt", flag.ExitOnError)
	list := fl.Bool("l", false, "list the files whose formatting differs")
	write := fl.Bool("w", false, "write the result back to the file instead of to stdout")
	diff := fl.Bool("d", false, "show the changes as a diff")
	fl.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: cgrc fmt [-l] [-w] [-d] [file.cgr or directory ...]")
		fl.PrintDefaults()
	}
	fl.Parse(args)
	if fl.NArg() == 0 {
		src, err := readAll(os.Stdin)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		out, err := format.Source(src)
		if err != nil {
			fmt.Fprintf(os.Stderr, "<stdin>: %v\n", err)
			return 2
		}
		os.Stdout.Write(out)
		return 0
	}
	status := 0
	for _, p := range fl.Args() {
		files, err := cgrFiles(p)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			status = 2
			continue
		}
		for _, f := range files {
			src, err := os.ReadFile(f)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				status = 2
				continue
			}
			out, err := format.Source(src)
			if err != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", f, err)
				status = 2
				continue
			}
			changed := !bytes.Equal(src, out)
			if *list && changed {
				fmt.Println(f)
			}
			if *diff && changed {
				os.Stdout.Write(unifiedDiff(f, src, out))
			}
			if *write && changed {
				st, _ := os.Stat(f)
				if err := os.WriteFile(f, out, st.Mode().Perm()); err != nil {
					fmt.Fprintln(os.Stderr, err)
					status = 2
				}
			}
			if !*list && !*write && !*diff {
				os.Stdout.Write(out)
			}
		}
	}
	return status
}

func readAll(f *os.File) ([]byte, error) {
	var b bytes.Buffer
	_, err := b.ReadFrom(f)
	return b.Bytes(), err
}

// cgrFiles gives the .cgr files of a path: the file itself, or every .cgr file in a directory and below it (except
// directories whose name starts with . or _, as go does).
func cgrFiles(p string) ([]string, error) {
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return []string{p}, nil
	}
	var files []string
	err = filepath.WalkDir(p, func(f string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && f != p && (strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_") || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(f, ".cgr") {
			files = append(files, f)
		}
		return nil
	})
	return files, err
}

// unifiedDiff shows the difference with diff -u (if the system has it).
func unifiedDiff(name string, a, b []byte) []byte {
	dir, err := os.MkdirTemp("", "cgrfmt")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	fa, fb := filepath.Join(dir, "orig"), filepath.Join(dir, "formatted")
	os.WriteFile(fa, a, 0o644)
	os.WriteFile(fb, b, 0o644)
	out, _ := exec.Command("diff", "-u", "--label", name+".orig", "--label", name, fa, fb).Output()
	return out
}

// ---------- cgrc test ----------

type testOpts struct {
	verbose bool
	run     *regexp.Regexp
	timeout time.Duration
	asan    bool
	cc      string
}

// testMain is `cgrc test [-v] [-run regexp] [-timeout d] [-asan] [path ...]`, as go test: it runs the tests in the
// _test.cgr files of the paths (a directory, dir/... for everything below it, or a test file; default .).
func testMain(args []string) int {
	fl := flag.NewFlagSet("cgrc test", flag.ExitOnError)
	verbose := fl.Bool("v", false, "show every test and what it logs, also when it passes")
	run := fl.String("run", "", "only the tests whose name matches this regular expression")
	timeout := fl.Duration("timeout", 10*time.Minute, "stop a test that runs longer than this")
	asan := fl.Bool("asan", false, "build with AddressSanitizer (checks the memory use of the program and the runtime)")
	cc := fl.String("cc", "", "C compiler (default: $CC, otherwise cc; gcc on Windows)")
	fl.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: cgrc test [-v] [-run regexp] [-timeout 10m] [-asan] [directory, dir/..., or file_test.cgr ...]")
		fl.PrintDefaults()
	}
	fl.Parse(args)
	o := testOpts{verbose: *verbose, timeout: *timeout, asan: *asan, cc: *cc}
	if *run != "" {
		re, err := regexp.Compile(*run)
		if err != nil {
			fmt.Fprintf(os.Stderr, "-run: %v\n", err)
			return 2
		}
		o.run = re
	}
	paths := fl.Args()
	if len(paths) == 0 {
		paths = []string{"."}
	}
	var files []string
	for _, p := range paths {
		fs, err := testFiles(p)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		files = append(files, fs...)
	}
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "no test files (*_test.cgr)")
		return 1
	}
	status := 0
	for _, f := range files {
		if !testFile(f, o) {
			status = 1
		}
	}
	return status
}

// testFiles: the _test.cgr files of a path (dir/... includes the subdirectories).
func testFiles(p string) ([]string, error) {
	rec := false
	if strings.HasSuffix(p, "/...") || p == "..." {
		rec = true
		p = strings.TrimSuffix(strings.TrimSuffix(p, "..."), "/")
		if p == "" {
			p = "."
		}
	}
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		if !strings.HasSuffix(p, "_test.cgr") {
			return nil, fmt.Errorf("%s: a test file ends in _test.cgr", p)
		}
		return []string{p}, nil
	}
	var files []string
	if rec {
		all, err := cgrFiles(p)
		if err != nil {
			return nil, err
		}
		for _, f := range all {
			if strings.HasSuffix(f, "_test.cgr") {
				files = append(files, f)
			}
		}
	} else {
		files, _ = filepath.Glob(filepath.Join(p, "*_test.cgr"))
	}
	sort.Strings(files)
	return files, nil
}

// projectRoot is the nearest directory upwards from dir with a main.cgr (where imports are looked up), or dir itself.
func projectRoot(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return dir
	}
	for d := abs; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "main.cgr")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			return abs
		}
	}
}

// testFuncs reads the tests of a test file: functions testXxx(t testing.T) (in source order).
func testFuncs(file string) ([]string, error) {
	src, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	toks, err := lexer.LexFile(file, src)
	if err != nil {
		return nil, err
	}
	f, err := parser.Parse(toks)
	if err != nil {
		return nil, err
	}
	var names []string
	var errs []string
	for _, fn := range f.Funcs {
		if fn.Method || !isTestName(fn.Name) {
			continue
		}
		ok := len(fn.Params) == 1 && fn.Result == nil && len(fn.TypeParams) == 0
		if ok {
			t := fn.Params[0].Type
			ok = t.Name == "T" && t.Module == "testing"
		}
		if !ok {
			errs = append(errs, fmt.Sprintf("%s: test %s must be func %s(t testing.T)", fn.Pos, fn.Name, fn.Name))
			continue
		}
		names = append(names, fn.Name)
	}
	if len(errs) > 0 {
		return nil, errors.New(strings.Join(errs, "\n"))
	}
	return names, nil
}

// isTestName: test followed by a capital (testArea), as Go's TestXxx.
func isTestName(n string) bool {
	return len(n) > 4 && strings.HasPrefix(n, "test") && n[4] >= 'A' && n[4] <= 'Z'
}

// testFile builds the tests of one test file and runs them; false if something failed.
func testFile(file string, o testOpts) bool {
	start := time.Now()
	dir := filepath.Dir(file)
	label := strings.TrimSuffix(file, "_test.cgr")
	names, err := testFuncs(file)
	if err != nil {
		fmt.Printf("%v\nFAIL\t%s [build failed]\n", err, label)
		return false
	}
	var run []string
	for _, n := range names {
		if o.run == nil || o.run.MatchString(n) {
			run = append(run, n)
		}
	}
	if len(run) == 0 {
		fmt.Printf("ok  \t%s\t%.3fs [no tests to run]\n", label, time.Since(start).Seconds())
		return true
	}
	// the module under test: x.cgr next to x_test.cgr
	root := projectRoot(dir)
	absFile, _ := filepath.Abs(file)
	target := strings.TrimSuffix(absFile, "_test.cgr") + ".cgr"
	mainFile, module := "", ""
	if relDir, _ := filepath.Rel(root, filepath.Dir(absFile)); folderModule(root, relDir, target) {
		module = filepath.ToSlash(relDir) // a test file of a folder module belongs to the whole folder
	} else if _, err := os.Stat(target); err == nil {
		rel, _ := filepath.Rel(root, target)
		if rel == "main.cgr" || hasMain(target) {
			mainFile = target
		} else {
			module = filepath.ToSlash(strings.TrimSuffix(rel, ".cgr"))
		}
	}
	// the runner: main calls the test named by the first argument
	prefix := ""
	var b strings.Builder
	if module != "" {
		fmt.Fprintf(&b, "import %q\n\n", module)
		prefix = module[strings.LastIndex(module, "/")+1:] + "."
	}
	b.WriteString("func main() {\n\targs := os.args()\n\tif args.len() < 2 {\n\t\ttesting.unknown(\"\")\n\t}\n")
	b.WriteString("\tt := testing.start(args[1])\n\tswitch args[1] {\n")
	for _, n := range names {
		fmt.Fprintf(&b, "\tcase %q:\n\t\t%s%s(t)\n", n, prefix, n)
	}
	b.WriteString("\tdefault:\n\t\ttesting.unknown(args[1])\n\t}\n\ttesting.finish(t)\n}\n")
	mods, err := load.Tests(root, mainFile, module, absFile, []byte(b.String()))
	if err == nil {
		mods, err = check.Check(mods)
	}
	if err != nil {
		fmt.Printf("%v\nFAIL\t%s [build failed]\n", err, label)
		return false
	}
	tmp, err := os.MkdirTemp("", "cgrtest")
	if err != nil {
		fmt.Println(err)
		return false
	}
	defer os.RemoveAll(tmp)
	cpath := filepath.Join(tmp, "test.c")
	exe := filepath.Join(tmp, "test")
	csrc := codegen.LineDirectives(codegen.Generate(mods), cpath)
	os.WriteFile(cpath, []byte(csrc), 0o644)
	compiler := cCompiler(o.cc)
	exe = exeName(exe, compiler)
	flags := []string{"-O1", "-g"}
	if o.asan {
		flags = []string{"-O0", "-g", "-fsanitize=address,undefined", "-fno-omit-frame-pointer"}
	}
	cmd := ccCommand(compiler, flags, exe, cpath, csrc)
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Printf("%s\n%s\nFAIL\t%s [build failed]\n", out, ccError(compiler, err, csrc), label)
		return false
	}
	failed := false
	for _, n := range run {
		if o.verbose {
			fmt.Printf("=== RUN   %s\n", n)
		}
		ctx, cancel := context.WithTimeout(context.Background(), o.timeout)
		c := exec.CommandContext(ctx, exe, n)
		c.Dir = dir
		// t.tempDir() makes its folders in a folder of this test, which goes afterwards, also after a panic
		testTmp, _ := os.MkdirTemp("", "cgrtest-"+n+"-")
		c.Env = append(os.Environ(), "CGR_TEST_TMP="+filepath.ToSlash(testTmp))
		var out bytes.Buffer
		c.Stdout, c.Stderr = &out, &out
		t0 := time.Now()
		err := c.Run()
		os.RemoveAll(testTmp)
		d := time.Since(t0).Seconds()
		timedOut := ctx.Err() != nil
		cancel()
		code := 0
		if err != nil {
			code = -1
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			}
		}
		result := "PASS"
		switch {
		case timedOut:
			result = "FAIL"
			fmt.Fprintf(&out, "    test timed out after %v\n", o.timeout)
		case code == 0:
		case code == 3:
			result = "SKIP"
		default:
			result = "FAIL"
		}
		if result == "FAIL" {
			failed = true
		}
		text := strings.TrimRight(out.String(), "\n")
		if o.verbose && text != "" {
			fmt.Println(text)
		}
		if result == "FAIL" || o.verbose {
			fmt.Printf("--- %s: %s (%.2fs)\n", result, n, d)
		}
		if !o.verbose && result == "FAIL" && text != "" {
			fmt.Println(text)
		}
	}
	if failed {
		fmt.Printf("FAIL\n%s\t%s\t%.3fs\n", "FAIL", label, time.Since(start).Seconds())
		return false
	}
	if o.verbose {
		fmt.Println("PASS")
	}
	fmt.Printf("ok  \t%s\t%.3fs\n", label, time.Since(start).Seconds())
	return true
}

// hasMain: does the file declare func main (then it is a main program)?
func hasMain(file string) bool {
	src, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	toks, err := lexer.LexFile(file, src)
	if err != nil {
		return false
	}
	f, err := parser.Parse(toks)
	if err != nil {
		return false
	}
	for _, fn := range f.Funcs {
		if fn.Name == "main" && !fn.Method {
			return true
		}
	}
	return false
}

// getMain is cgrc get: the packages of the project (cgr.mod, cgr.sum; see internal/pkgs).
func getMain(args []string) int {
	fl := flag.NewFlagSet("get", flag.ExitOnError)
	update := fl.Bool("u", false, "update every package of cgr.mod to its newest version")
	dir := fl.String("C", ".", "the project directory")
	fl.Usage = func() {
		fmt.Fprintln(os.Stderr, `usage: cgrc get [-u] [-C dir] [package[@version] ...]
  cgrc get github.com/ann/geom          add a package (its newest version tag) to cgr.mod and fetch it
  cgrc get github.com/ann/geom@v1.2.0   a version (a tag), a branch (@main) or a commit (@3f2a9c1)
  cgrc get github.com/ann/geom@none     remove it
  cgrc get                              fetch everything cgr.mod needs (and complete cgr.sum)
  cgrc get -u                           update every package to its newest version`)
		fl.PrintDefaults()
	}
	fl.Parse(args)
	err := pkgs.RunGet(*dir, fl.Args(), pkgs.GetOptions{Update: *update, Out: func(f string, a ...any) { fmt.Printf(f, a...) }})
	if err != nil {
		fmt.Fprintln(os.Stderr, "cgrc get:", err)
		return 1
	}
	return 0
}

// folderModule: is the folder relDir (of the project at root) a module of its own, so that a test file in it belongs to
// the whole folder? Yes when it has .cgr files and either the file x.cgr next to the test file is missing, or a
// program of the project imports the folder (rather than its files one by one).
func folderModule(root, relDir, target string) bool {
	if relDir == "." || strings.HasPrefix(relDir, "..") {
		return false
	}
	entries, _ := os.ReadDir(filepath.Join(root, relDir))
	hasFiles := false
	for _, e := range entries {
		if n := e.Name(); strings.HasSuffix(n, ".cgr") && !strings.HasSuffix(n, "_test.cgr") {
			hasFiles = true
		}
	}
	if !hasFiles {
		return false
	}
	if _, err := os.Stat(target); err != nil {
		return true
	}
	return importedAsFolder(root, filepath.ToSlash(relDir))
}

var importRe = regexp.MustCompile(`(?m)^\s*import\s+(?:[A-Za-z_][A-Za-z0-9_]*\s+)?"([^"]+)"`)

// importedAsFolder: does a .cgr file of the project import the module path p?
func importedAsFolder(root, p string) bool {
	found := false
	filepath.WalkDir(root, func(f string, d fs.DirEntry, err error) error {
		if err != nil || found {
			return filepath.SkipDir
		}
		if d.IsDir() {
			if n := d.Name(); f != root && (strings.HasPrefix(n, ".") || n == "node_modules" || n == "build" || n == "dist") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(f, ".cgr") {
			src, _ := os.ReadFile(f)
			for _, m := range importRe.FindAllSubmatch(src, -1) {
				if string(m[1]) == p {
					found = true
				}
			}
		}
		return nil
	})
	return found
}
