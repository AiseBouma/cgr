// cgrc: compiler from cgr to C (and then to an executable with the system C compiler).
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/check"
	"cgr/internal/codegen"
	"cgr/internal/lang"
	"cgr/internal/load"
	"cgr/internal/lsp"
	"cgr/internal/pkgs"
)

// compile translates a program without a file (imports are looked up from the current directory).
func compile(src []byte) (string, error) {
	mods, err := load.Source("", src, ".")
	if err != nil {
		return "", err
	}
	return generate(mods)
}

// compileFile translates the program in path with all its modules.
func compileFile(path string) (string, error) {
	csrc, _, err := compileProgram(path)
	return csrc, err
}

// compileProgram is compileFile, and also returns the main module (with the warnings and the translatable strings).
func compileProgram(path string) (string, *ast.Module, error) {
	mods, err := load.Program(path)
	if err != nil {
		return "", nil, err
	}
	csrc, err := generate(mods)
	return csrc, mods[len(mods)-1], err
}

func generate(mods []*ast.Module) (string, error) {
	raw, err := generateRaw(mods)
	if err != nil {
		return "", err
	}
	return codegen.LineDirectives(raw, cfileName), nil
}

// generateRaw is the C code before LineDirectives (with the markers that Split needs).
func generateRaw(mods []*ast.Module) (string, error) {
	all, err := check.Check(mods)
	if err != nil {
		return "", err
	}
	return codegen.Generate(all), nil
}

// compileProgramRaw is compileProgram, also giving the C code before LineDirectives (for a build in parts).
func compileProgramRaw(path string) (raw, csrc string, main *ast.Module, err error) {
	mods, err := load.Program(path)
	if err != nil {
		return "", "", nil, err
	}
	tmark("load (read and parse)")
	all, err := check.Check(mods)
	if err != nil {
		return "", "", nil, err
	}
	tmark("check")
	raw = codegen.Generate(all)
	tmark("generate C")
	csrc = codegen.LineDirectives(raw, cfileName)
	return raw, csrc, mods[len(mods)-1], nil
}

// cfileName is the name of the C file that #line directives return to after a function (set by main).
var cfileName = "program.c"

func die(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func main() {
	pkgs.AutoDownload = true // builds fetch the packages of cgr.mod that are missing (not the language server)
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version", "-version", "--version":
			fmt.Printf("cgrc for cgr %s (%s/%s)\n", lang.Version, runtime.GOOS, runtime.GOARCH)
			if f := pkgs.FindMod("."); f != "" {
				if m, err := pkgs.ParseMod(f); err == nil && m.Lang != "" {
					fmt.Printf("this project (%s) is written for cgr %s\n", f, m.Lang)
				}
			}
			return
		case "get":
			os.Exit(getMain(os.Args[2:]))
		case "fmt":
			os.Exit(fmtMain(os.Args[2:]))
		case "test":
			os.Exit(testMain(os.Args[2:]))
		case "doc":
			os.Exit(docMain(os.Args[2:]))
		case "bindings":
			os.Exit(bindingsMain(os.Args[2:]))
		case "app":
			os.Exit(appMain(os.Args[2:]))
		}
	}
	out := flag.String("o", "", "name of the output file (with -S: the C file)")
	emitC := flag.Bool("S", false, "only generate C code, do not compile")
	run := flag.Bool("run", false, "run the program right after compiling")
	cc := flag.String("cc", "", "C compiler (default: $CC, otherwise cc; gcc on Windows; a MinGW-w64 compiler makes a Windows program)")
	trWarn := flag.Bool("translations", false, "warn about missing translations and about translations of strings the program does not have")
	strs := flag.String("strings", "", "print the translation table for this language (e.g. nl) with all translatable strings, do not compile")
	checkOnly := flag.Bool("check", false, "only check the program and report the errors, do not compile")
	server := flag.Bool("lsp", false, "run as a language server (for an editor) on stdin and stdout")
	flag.Bool("stdio", false, "with -lsp: accepted for editors that add it (the language server always uses stdin and stdout)")
	debug := flag.Bool("g", false, "a build for a debugger: -g -O0 (gdb, lldb and AddressSanitizer show the .cgr lines either way)")
	parts := flag.Bool("parts", false, "compile in parts, with -O0, keeping the object files (as cgrc app dev does): fast after a small change")
	incr := flag.Bool("incremental", false, "compile in parts with -O2 (as -run does): after a change only the modules whose code changed are compiled again")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: cgrc [-S] [-run] [-check] [-g] [-o output] [-cc compiler] [-translations] [-strings language] file.cgr [arguments with -run]")
		fmt.Fprintln(os.Stderr, "       cgrc test [-v] [-run regexp] [path ...]   run the tests in *_test.cgr files")
		fmt.Fprintln(os.Stderr, "       cgrc get [-u] [package[@version] ...]     add, update or fetch the packages of cgr.mod")
		fmt.Fprintln(os.Stderr, "       cgrc fmt [-l] [-w] [-d] [path ...]        format source code")
		fmt.Fprintln(os.Stderr, "       cgrc doc [-all] [-src] [-u] [what]         show documentation (cgrc doc -h)")
		fmt.Fprintln(os.Stderr, "       cgrc bindings [-o file] main.cgr           write bindings.js for the structs bound with w.bindAll")
		fmt.Fprintln(os.Stderr, "       cgrc app new|dev|build|doctor              desktop apps with the module webview (cgrc app)")
		fmt.Fprintln(os.Stderr, "       cgrc version                               the version of the language that this cgrc implements")
		fmt.Fprintln(os.Stderr, "       cgrc -lsp")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *server {
		pkgs.AutoDownload = false
		if err := lsp.Run(os.Stdin, os.Stdout, os.Stderr); err != nil {
			die("%v", err)
		}
		return
	}
	if flag.NArg() != 1 && !(*run && flag.NArg() > 1) { // with -run: the rest are the program's arguments
		flag.Usage()
		os.Exit(2)
	}
	path := flag.Arg(0)
	if *checkOnly {
		mods, err := load.Program(path)
		if err == nil {
			_, err = check.Check(mods)
		}
		if err != nil {
			die("%v", err)
		}
		for _, w := range mods[len(mods)-1].Warnings {
			fmt.Fprintln(os.Stderr, w)
		}
		return
	}
	base := strings.TrimSuffix(path, filepath.Ext(path))
	cpath := base + ".c"
	if *emitC && *out != "" {
		cpath = *out
	}
	cfileName, _ = filepath.Abs(cpath)
	raw, csrc, main, err := compileProgramRaw(path)
	if err != nil {
		die("%v", err)
	}
	for _, w := range main.Warnings {
		fmt.Fprintln(os.Stderr, w)
	}
	if *trWarn {
		for _, w := range main.TableWarnings {
			fmt.Fprintln(os.Stderr, w)
		}
	}
	if *strs != "" {
		table, missing := stringsTable(main, *strs)
		os.Stdout.WriteString(table)
		fmt.Fprintf(os.Stderr, "%d strings, %d without a translation into %s\n", len(main.TextLits), missing, *strs)
		return
	}

	if err := os.WriteFile(cpath, []byte(csrc), 0o644); err != nil {
		die("%v", err)
	}
	tmark(fmt.Sprintf("write C (%d KB)", len(csrc)/1024))
	if *emitC {
		return
	}

	compiler := cCompiler(*cc)
	exe := base
	if *out != "" {
		exe = *out
	}
	exe = exeName(exe, compiler)
	opt := []string{"-O2"}
	if *debug {
		opt = []string{"-g", "-O0"}
	}
	// -run, -incremental and -g build in parts (only the modules whose code changed are compiled, see ccBuildParts), at
	// the same optimisation as the single C file; -parts with -O0 -g as cgrc app dev. CGR_PARTS=0: one C file.
	inParts := *parts || (*run || *debug || *incr) && os.Getenv("CGR_PARTS") != "0"
	if *parts {
		opt = []string{"-O0", "-g"}
	} else if *debug {
		opt = []string{"-O0", "-g"}
	}
	if inParts {
		work, err := os.MkdirTemp("", "cgrc-parts")
		if err != nil {
			die("%v", err)
		}
		_, _, err = ccBuildParts(compiler, opt, exe, raw, csrc, work, os.Stderr)
		if os.Getenv("CGR_KEEP_PARTS") == "" {
			os.RemoveAll(work)
		} else {
			fmt.Fprintln(os.Stderr, "parts in", work)
		}
		if err != nil {
			die("%s", ccError(compiler, err, csrc))
		}
	} else if cached, err := ccBuild(compiler, opt, exe, cpath, csrc, os.Stderr); err != nil {
		die("%s", ccError(compiler, err, csrc))
	} else if cached {
		tmark("C compiler: from the build cache")
	} else {
		tmark("C compiler: " + strings.Join(opt, " ") + ", one file")
	}
	if *run {
		abs, _ := filepath.Abs(exe)
		r := exec.Command(abs, flag.Args()[1:]...)
		r.Stdout, r.Stderr, r.Stdin = os.Stdout, os.Stderr, os.Stdin
		if err := r.Run(); err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				os.Exit(ee.ExitCode())
			}
			die("%v", err)
		}
	}
}

// stringsTable returns a translation table for language lang (translations/<lang>.txt) with every translatable string
// of the program, in order of first appearance: existing translations are kept, missing ones are empty (""), and
// translations of strings that no longer occur are kept as comments at the end.
func stringsTable(main *ast.Module, lang string) (table string, missing int) {
	have := map[string]string{}
	for _, t := range main.Translations {
		if t.Lang == lang {
			have[t.Source] = t.Text
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Translations into %q. Each line is \"source\" = \"translation\"; an empty translation is not used.\n", lang)
	used := map[string]bool{}
	for _, l := range main.TextLits {
		used[l.Source] = true
		if have[l.Source] == "" {
			missing++
		}
		fmt.Fprintf(&b, "\n# %s\n%s = %s\n", l.Pos, quote(l.Source), quote(have[l.Source]))
	}
	first := true
	for _, t := range main.Translations {
		if t.Lang == lang && !used[t.Source] {
			if first {
				b.WriteString("\n# No longer used as text in the program:\n")
				first = false
			}
			fmt.Fprintf(&b, "# %s = %s\n", quote(t.Source), quote(t.Text))
		}
	}
	return b.String(), missing
}

// quote writes s as a cgr string literal.
func quote(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\t", "\\t", "\r", "\\r", "\x00", "\\0")
	return "\"" + r.Replace(s) + "\""
}
