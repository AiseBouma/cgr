// Package load reads a program with all its modules: the main file and (recursively) everything it imports.
//
// An import path like "geometry/shape" refers to geometry/shape.cgr, looked up from the directory of the main file
// (the project directory), or to a module of the standard library. If the path exists in both places, that is an
// error: an import must be unambiguous. A module of the standard library only imports from the standard library.
// Modules must not import each other cyclically (directly or through others).
//
// The standard library is always loaded completely: its modules can be used without an import (strings.split(...)).
// Therefore a file in the project directory must not have the name of a standard library module, and a module of
// the project in a subdirectory with such a name must get another name when it is imported.
package load

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/lang"
	"cgr/internal/lexer"
	"cgr/internal/parser"
	"cgr/internal/pkgs"
	"cgr/internal/std"
)

type loader struct {
	root    string
	trs     []ast.Translation // the translation tables of the program
	byKey   map[string]*ast.Module
	state   map[*ast.Module]int // 1 = busy (on the path), 2 = done
	stack   []*ast.Module
	order   []*ast.Module // dependencies first, the main program last
	pending map[*ast.Module][]*ast.Import
	errs    diag.List              // syntax errors of all files (the loader reads on, to report them together)
	overlay map[string][]byte      // files whose content is given (an editor with unsaved changes), by path
	extra   map[string]string      // for cgr test: module file -> its test file, which becomes part of the module
	pkgs    *pkgs.BuildList        // the packages of the project (cgr.mod), or nil
	rootOf  map[*ast.Module]string // the directory the imports of a module of a package are looked up in
	pkgOf   map[*ast.Module]*pkgs.Package
	// folders: the folder modules (a folder whose .cgr files form one module) by directory; files: the module of every
	// file of the project that has been read, so that one file cannot be part of two modules
	folders map[string]*ast.Module
	files   map[string]*ast.Module
	// lang: the language version of the project (its cgr.mod); pkgLang: that of each package, by directory
	lang    lang.V
	pkgLang map[string]lang.V
}

// initPkgs reads the packages of the project (cgr.mod): fetched when they are missing if pkgs.AutoDownload is set.
func (l *loader) initPkgs() error {
	l.rootOf, l.pkgOf = map[*ast.Module]string{}, map[*ast.Module]*pkgs.Package{}
	mode := pkgs.Offline
	if pkgs.AutoDownload {
		mode = pkgs.Download
	}
	b, err := pkgs.Load(l.root, mode)
	if err != nil {
		return err
	}
	l.pkgs = b
	l.lang, l.pkgLang = lang.Current, map[string]lang.V{}
	if b != nil && b.Mod.Lang != "" {
		v, _ := lang.Parse(b.Mod.Lang) // (checked when cgr.mod was read)
		if err := lang.Check(v); err != nil {
			return fmt.Errorf("%s: the project is %v", b.Mod.File, err)
		}
		l.lang = v
	}
	return nil
}

// langOf gives the language version of a file of the project or of a package (the version in the cgr.mod of the
// package; the current one without it). pos is where a package that is too new is reported.
func (l *loader) langOf(file string, pos diag.Pos) lang.V {
	if l.pkgs != nil {
		for _, p := range l.pkgs.Pkgs {
			if !strings.HasPrefix(file, p.Dir+string(filepath.Separator)) {
				continue
			}
			v, ok := l.pkgLang[p.Dir]
			if !ok {
				v = lang.Current
				if s := pkgs.LangOf(p.Dir); s != "" {
					if pv, err := lang.Parse(s); err == nil {
						v = pv
					}
				}
				l.pkgLang[p.Dir] = v
			}
			if err := lang.Check(v); err != nil {
				panic(diag.Errorf(pos, "package %s %s is %v", p.Path, p.Version, err))
			}
			return v
		}
	}
	return l.lang
}

// Program reads the main file at path and all modules it needs. The result is in dependency order: a module
// comes after everything it imports; the main program is the last one.
func Program(path string) ([]*ast.Module, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Source(path, src, filepath.Dir(path))
}

// Source is Program for source code that is already in memory (name is the file name for error messages, root the
// project directory in which imports are looked up).
func Source(name string, src []byte, root string) (mods []*ast.Module, err error) {
	return SourceWith(name, src, root, nil)
}

// SourceWith is Source where the files in overlay (by path, as filepath.Join(root, ...) gives it) are read from there
// instead of from the disk: for an editor with files that have not been saved yet.
func SourceWith(name string, src []byte, root string, overlay map[string][]byte) (mods []*ast.Module, err error) {
	l := &loader{root: root, byKey: map[string]*ast.Module{}, state: map[*ast.Module]int{}, overlay: overlay}
	defer diag.RecoverList(&l.errs, &err)
	if err := l.initPkgs(); err != nil {
		return nil, err
	}
	for _, p := range std.Paths() {
		if f := filepath.Join(root, filepath.FromSlash(path.Base(p))+".cgr"); exists(f) {
			return nil, fmt.Errorf("the file %s has the same name as module %s of the standard library; give it another name", f, path.Base(p))
		}
	}
	langs, trs := readTranslations(root)
	l.trs = trs
	main := l.parse(name, src, l.lang)
	main.Name = "main"
	main.Translations, main.TableLangs = trs, langs
	// First the whole standard library (usable without an import), then the main program with its modules.
	for _, p := range std.Paths() {
		if m := l.module("std:"+p, "std/"+p+".cgr", p, true); l.state[m] == 0 {
			l.visit(m)
		}
	}
	l.visit(main)
	if err := l.errs.Err(); err != nil {
		return nil, err
	}
	for i, m := range l.order {
		m.ID = len(l.order) - 1 - i // the main program gets 0
		setTag(m)
	}
	return l.order, nil
}

func (l *loader) parse(file string, src []byte, v lang.V) *ast.Module {
	f := &ast.File{}
	toks, err := lexer.LexFile(file, src)
	if err == nil {
		reservedNames(toks, v, &l.errs)
	}
	if err != nil {
		l.errs.Add(err.(*diag.Error))
	} else if f, err = parser.Parse(toks); err != nil { // the part that could be read is used (for its imports)
		for _, e := range err.(*diag.List).Errs {
			l.errs.Add(e)
		}
		if err.(*diag.List).TooMany {
			l.errs.TooMany = true
			panic(diag.TooMany{})
		}
	}
	f.Name = file
	return &ast.Module{File: f, Deps: map[*ast.Import]*ast.Module{}, Lang: v}
}

// reservedNames reports the words that are reserved for later versions of the language (see package lang) where they
// are used as a name, once per word: after a dot they may be used (x.try()), and so may the name of a method
// (func (j Job) try()), which is only used after a dot.
func reservedNames(toks []lexer.Token, v lang.V, errs *diag.List) {
	seen := map[string]bool{}
	for i, t := range toks {
		if t.Kind != lexer.IDENT || seen[t.Text] || i > 0 && toks[i-1].Kind == lexer.DOT || isMethodName(toks, i) {
			continue
		}
		if msg := lang.ReservedIn(t.Text, v); msg != "" {
			seen[t.Text] = true
			errs.Add(diag.Errorf(t.Pos, "%s", msg))
		}
	}
}

// isMethodName: is token i the name in func (receiver) name?
func isMethodName(toks []lexer.Token, i int) bool {
	if i == 0 || toks[i-1].Kind != lexer.RPAREN {
		return false
	}
	depth := 0
	for j := i - 1; j >= 0; j-- {
		switch toks[j].Kind {
		case lexer.RPAREN:
			depth++
		case lexer.LPAREN:
			depth--
			if depth == 0 {
				return j > 0 && toks[j-1].Kind == lexer.FUNC
			}
		}
	}
	return false
}

// visit loads the imports of m (depth first) and then appends m to the order. A module that is already on the current
// path means a cycle.
func (l *loader) visit(m *ast.Module) {
	l.state[m] = 1
	l.stack = append(l.stack, m)
	for _, imp := range m.File.Imports {
		dep := l.resolve(m, imp)
		m.Deps[imp] = dep
		switch l.state[dep] {
		case 1:
			var names []string
			for i := len(l.stack) - 1; i >= 0; i-- {
				names = append([]string{display(l.stack[i])}, names...)
				if l.stack[i] == dep {
					break
				}
			}
			panic(diag.Errorf(imp.Pos, "modules must not import each other cyclically: %s -> %s", strings.Join(names, " -> "), display(dep)))
		case 0:
			l.visit(dep)
		}
	}
	l.stack = l.stack[:len(l.stack)-1]
	l.state[m] = 2
	l.order = append(l.order, m)
}

func display(m *ast.Module) string {
	if m.Path == "" {
		return "the main program"
	}
	return "\"" + m.Path + "\""
}

func (l *loader) resolve(from *ast.Module, imp *ast.Import) *ast.Module {
	p := imp.Path
	if p == "" || path.IsAbs(p) || strings.HasSuffix(p, ".cgr") || path.Clean(p) != p || strings.HasPrefix(p, "..") {
		panic(diag.Errorf(imp.Pos, "invalid import path \"%s\": write a path from the project directory without .cgr, like \"geometry/shape\"", p))
	}
	name := imp.Alias
	if name == "" {
		name = path.Base(p)
		if !isIdent(name) {
			panic(diag.Errorf(imp.Pos, "\"%s\" is not a valid module name; give it a name: import name \"%s\"", name, p))
		}
	}
	if !from.Std && pkgs.IsPackagePath(p) { // a module of a package (cgr.mod)
		return l.resolvePkg(imp, p, name)
	}
	_, inStd := std.Read(p)
	base, pkg := l.root, l.pkgOf[from] // (inside a package: its own files)
	if pkg != nil {
		base = l.rootOf[from]
	}
	projFile := filepath.Join(base, filepath.FromSlash(p)+".cgr")
	_, open := l.overlay[projFile]
	inProj := !from.Std && (open || exists(projFile))
	projDir := filepath.Join(base, filepath.FromSlash(p))
	var dirFiles []string
	if !from.Std {
		dirFiles = l.folderFiles(projDir)
	}
	switch {
	case (inProj || len(dirFiles) > 0) && std.IsName(name) && imp.Alias == "":
		panic(diag.Errorf(imp.Pos, "module \"%s\" has the same name as module %s of the standard library; give it another name: import name \"%s\"", p, name, p))
	case inStd && (inProj || len(dirFiles) > 0):
		panic(diag.Errorf(imp.Pos, "import \"%s\" is ambiguous: it is a module of the standard library and also %s", p, projFile))
	case inProj && len(dirFiles) > 0:
		panic(diag.Errorf(imp.Pos, "import \"%s\" is ambiguous: there is a file %s and a folder %s with .cgr files (a module of its own); rename one of them",
			p, filepath.Base(projFile), filepath.Base(projDir)+string(filepath.Separator)))
	case len(dirFiles) > 0: // a folder: all its .cgr files form one module
		if std.IsName(name) {
			panic(diag.Errorf(imp.Pos, "'%s' is the name of a module of the standard library; choose another name", name))
		}
		key := "proj:" + p
		if pkg != nil {
			key = "pkg:" + pkg.Path + "@" + pkg.Version + ":" + p
			p = pkg.Path + "/" + p
		}
		m := l.folderModule(imp, key, projDir, dirFiles, p)
		if pkg != nil {
			l.rootOf[m], l.pkgOf[m] = base, pkg
		}
		return m
	case inStd:
		return l.module("std:"+p, "std/"+p+".cgr", p, true)
	case inProj:
		if std.IsName(name) {
			if imp.Alias == "" {
				panic(diag.Errorf(imp.Pos, "module \"%s\" has the same name as module %s of the standard library; give it another name: import name \"%s\"", p, name, p))
			}
			panic(diag.Errorf(imp.Pos, "'%s' is the name of a module of the standard library; choose another name", name))
		}
		if pkg != nil {
			m := l.module("pkg:"+pkg.Path+"@"+pkg.Version+":"+p, projFile, pkg.Path+"/"+p, false)
			l.rootOf[m], l.pkgOf[m] = base, pkg
			return m
		}
		return l.module("proj:"+p, projFile, p, false)
	default:
		if p == "conv" {
			panic(diag.Errorf(imp.Pos, "the module conv is no more: itoa, atoi, utoa, atou, ftoa and atof are in strings now, which needs no import: strings.itoa(n), strings.atoi(s)"))
		}
		panic(diag.Errorf(imp.Pos, "module \"%s\" not found (looked in: %s and the standard library)", p, projFile))
	}
}

// resolvePkg finds the module of import path p in the packages of the project.
func (l *loader) resolvePkg(imp *ast.Import, p, name string) *ast.Module {
	if l.pkgs == nil {
		panic(diag.Errorf(imp.Pos, "import \"%s\" is a package, but the project has no cgr.mod: run cgrc get %s", p, guessPkg(p)))
	}
	pkg, rest := l.pkgs.Lookup(p)
	if pkg == nil {
		panic(diag.Errorf(imp.Pos, "import \"%s\": no package of cgr.mod has it: run cgrc get %s", p, guessPkg(p)))
	}
	file := pkgs.ModuleFile(pkg, rest)
	_, open := l.overlay[file]
	if dir := strings.TrimSuffix(file, ".cgr"); !open && !exists(file) && len(l.folderFiles(dir)) > 0 { // a folder module
		if std.IsName(name) && imp.Alias == "" {
			panic(diag.Errorf(imp.Pos, "module \"%s\" has the same name as module %s of the standard library; give it another name: import name \"%s\"", p, name, p))
		}
		m := l.folderModule(imp, "pkg:"+pkg.Path+"@"+pkg.Version+":"+rest, dir, l.folderFiles(dir), p)
		l.rootOf[m], l.pkgOf[m] = pkg.Dir, pkg
		return m
	}
	if !open && !exists(file) {
		what := "has no " + filepath.ToSlash(strings.TrimPrefix(file, pkg.Dir+string(filepath.Separator)))
		panic(diag.Errorf(imp.Pos, "import \"%s\": package %s %s %s", p, pkg.Path, pkg.Version, what))
	}
	if std.IsName(name) {
		if imp.Alias == "" {
			panic(diag.Errorf(imp.Pos, "module \"%s\" has the same name as module %s of the standard library; give it another name: import name \"%s\"", p, name, p))
		}
		panic(diag.Errorf(imp.Pos, "'%s' is the name of a module of the standard library; choose another name", name))
	}
	m := l.module("pkg:"+pkg.Path+"@"+pkg.Version+":"+rest, file, p, false)
	l.rootOf[m], l.pkgOf[m] = pkg.Dir, pkg
	return m
}

// guessPkg: the package an import path probably belongs to (host/owner/repository for the usual hosts).
func guessPkg(p string) string {
	parts := strings.Split(p, "/")
	if len(parts) > 3 {
		parts = parts[:3]
	}
	return strings.Join(parts, "/")
}

// folderFiles gives the .cgr files of a folder module in dir (sorted, without test files): from the disk and the
// overlay. None when dir is not a folder or has no .cgr files.
func (l *loader) folderFiles(dir string) []string {
	seen := map[string]bool{}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if n := e.Name(); !e.IsDir() && strings.HasSuffix(n, ".cgr") && !strings.HasSuffix(n, "_test.cgr") && !strings.HasPrefix(n, ".") {
				seen[filepath.Join(dir, n)] = true
			}
		}
	}
	for f := range l.overlay {
		if filepath.Dir(f) == dir && strings.HasSuffix(f, ".cgr") && !strings.HasSuffix(f, "_test.cgr") {
			seen[f] = true
		}
	}
	var files []string
	for f := range seen {
		files = append(files, f)
	}
	sort.Strings(files)
	return files
}

// folderModule returns the module of the folder dir, made of its files: one namespace, so that a file can use what
// another declares (also private names) and add methods to its structs. The imports of all files count for all.
func (l *loader) folderModule(imp *ast.Import, key, dir string, files []string, p string) *ast.Module {
	if m := l.byKey[key]; m != nil {
		return m
	}
	var m *ast.Module
	for _, f := range files {
		if other := l.files[f]; other != nil {
			panic(diag.Errorf(imp.Pos, "%s is part of the folder module \"%s\", but it is also imported as a module of its own (%s): import only the folder",
				filepath.Base(f), p, display(other)))
		}
		part := l.parseFile(f)
		if m == nil {
			m = part
		} else {
			l.merge(m, part, false)
		}
	}
	if tf, ok := l.extra[dir]; ok { // cgr test: a test file of the folder
		l.merge(m, l.parseFile(tf), false)
	}
	m.Path, m.Name = p, path.Base(p)
	m.Parts = files
	l.byKey[key] = m
	if l.folders == nil {
		l.folders, l.files = map[string]*ast.Module{}, map[string]*ast.Module{}
	}
	l.folders[dir] = m
	for _, f := range files {
		l.files[f] = m
	}
	return m
}

// module returns the module with this key; the first time it is read and parsed.
func (l *loader) module(key, file, p string, isStd bool) *ast.Module {
	if m := l.byKey[key]; m != nil {
		return m
	}
	if f := l.folders[filepath.Dir(file)]; f != nil && !isStd {
		panic(diag.Errorf(diag.Pos{File: file}, "%s is part of the folder module %s: import the folder, not the file", filepath.Base(file), display(f)))
	}
	var src []byte
	if isStd {
		src, _ = std.ReadWith(p, l.trs)
	} else if b, ok := l.overlay[file]; ok {
		src = b
	} else {
		b, err := os.ReadFile(file)
		if err != nil {
			panic(diag.Errorf(diag.Pos{File: file}, "%v", err))
		}
		src = b
	}
	v := lang.Current // (the standard library is always of the current version)
	if !isStd {
		v = l.langOf(file, diag.Pos{File: file})
	}
	m := l.parse(file, src, v)
	if tf, ok := l.extra[file]; ok {
		l.merge(m, l.parseFile(tf), false)
	}
	m.Path, m.Name, m.Std = p, path.Base(p), isStd
	l.byKey[key] = m
	if !isStd {
		if l.files == nil {
			l.folders, l.files = map[string]*ast.Module{}, map[string]*ast.Module{}
		}
		l.files[file] = m
	}
	return m
}

func (l *loader) parseFile(file string) *ast.Module {
	src, ok := l.overlay[file]
	if !ok {
		b, err := os.ReadFile(file)
		if err != nil {
			panic(diag.Errorf(diag.Pos{File: file}, "%v", err))
		}
		src = b
	}
	return l.parse(file, src, l.langOf(file, diag.Pos{File: file}))
}

// merge adds the declarations of the file of other to module m (a test file becomes part of the module it tests). With
// dropMain the function main of m goes (the test runner has its own).
func (l *loader) merge(m, other *ast.Module, dropMain bool) {
	f, o := m.File, other.File
	if dropMain {
		funcs := f.Funcs[:0]
		for _, fn := range f.Funcs {
			if fn.Name != "main" || fn.Method {
				funcs = append(funcs, fn)
			}
		}
		f.Funcs = funcs
	}
	for _, imp := range o.Imports {
		dup := false
		for _, have := range f.Imports {
			if have.Path == imp.Path && have.Alias == imp.Alias {
				dup = true
			}
		}
		if !dup {
			f.Imports = append(f.Imports, imp)
		}
	}
	f.Structs = append(f.Structs, o.Structs...)
	f.Funcs = append(f.Funcs, o.Funcs...)
	f.Consts = append(f.Consts, o.Consts...)
	f.Ifaces = append(f.Ifaces, o.Ifaces...)
}

// Tests loads a program for cgrc test. The test file testFile becomes part of the module it tests: with module ""
// that is the main program in mainFile (its function main is replaced by the one of runner), otherwise the module
// with this import path, which runner (then the main program) imports. Without a mainFile the test file is the
// main program itself (with runner). root is the project directory.
func Tests(root, mainFile, module, testFile string, runner []byte) (mods []*ast.Module, err error) {
	l := &loader{root: root, byKey: map[string]*ast.Module{}, state: map[*ast.Module]int{}, extra: map[string]string{}}
	defer diag.RecoverList(&l.errs, &err)
	if err := l.initPkgs(); err != nil {
		return nil, err
	}
	langs, trs := readTranslations(root)
	l.trs = trs
	var main *ast.Module
	switch {
	case module != "":
		l.extra[filepath.Join(root, filepath.FromSlash(module)+".cgr")] = testFile
		l.extra[filepath.Join(root, filepath.FromSlash(module))] = testFile // (a folder module)
		main = l.parse("cgr test runner", runner, lang.Current)
	case mainFile != "":
		main = l.parseFile(mainFile)
		l.merge(main, l.parseFile(testFile), true)
		l.merge(main, l.parse("cgr test runner", runner, lang.Current), false)
	default:
		main = l.parseFile(testFile)
		l.merge(main, l.parse("cgr test runner", runner, lang.Current), true)
	}
	main.Name = "main"
	main.Translations, main.TableLangs = trs, langs
	for _, p := range std.Paths() {
		if m := l.module("std:"+p, "std/"+p+".cgr", p, true); l.state[m] == 0 {
			l.visit(m)
		}
	}
	l.visit(main)
	if err := l.errs.Err(); err != nil {
		return nil, err
	}
	for i, m := range l.order {
		m.ID = len(l.order) - 1 - i
		setTag(m)
	}
	return l.order, nil
}

func exists(f string) bool {
	st, err := os.Stat(f)
	return err == nil && !st.IsDir()
}

func isIdent(s string) bool {
	for i, c := range s {
		if !(c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (i > 0 && c >= '0' && c <= '9')) {
			return false
		}
	}
	return s != ""
}

// TranslationDir is the directory (next to the main file) with the translation tables of a program.
const TranslationDir = "translations"

// readTranslations reads the translation tables of the program: root/translations/<language>.txt, with lines
// "source" = "translation" (strings as in cgr, with the same escapes) and comment lines starting with #. An empty
// translation counts as missing.
func readTranslations(root string) (langs []string, trs []ast.Translation) {
	files, _ := filepath.Glob(filepath.Join(root, TranslationDir, "*.txt"))
	sort.Strings(files)
	for _, f := range files {
		lang := strings.TrimSuffix(filepath.Base(f), ".txt")
		langs = append(langs, lang)
		if !validLanguage(lang) {
			panic(diag.Errorf(diag.Pos{File: f}, "the name of a translation table is a language code of lowercase letters, like nl.txt or de.txt"))
		}
		src, err := os.ReadFile(f)
		if err != nil {
			panic(diag.Errorf(diag.Pos{File: f}, "%v", err))
		}
		// comment lines become empty lines (so the line numbers stay right); the rest is read by the lexer
		lines := strings.Split(string(src), "\n")
		for i, line := range lines {
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				lines[i] = ""
			}
		}
		toks, err := lexer.LexFile(f, []byte(strings.Join(lines, "\n")))
		if err != nil {
			panic(err)
		}
		seen := map[string]diag.Pos{}
		for i := 0; toks[i].Kind != lexer.EOF; {
			if toks[i].Kind == lexer.SEMI {
				i++
				continue
			}
			if i+3 >= len(toks) || toks[i].Kind != lexer.STRING || toks[i+1].Kind != lexer.ASSIGN || toks[i+2].Kind != lexer.STRING ||
				(toks[i+3].Kind != lexer.SEMI && toks[i+3].Kind != lexer.EOF) {
				panic(diag.Errorf(toks[i].Pos, "a line of a translation table is \"source\" = \"translation\""))
			}
			src, text, pos := toks[i].Text, toks[i+2].Text, toks[i].Pos
			if p, dup := seen[src]; dup {
				panic(diag.Errorf(pos, "%q is already translated on line %d", src, p.Line))
			}
			seen[src] = pos
			if text != "" {
				trs = append(trs, ast.Translation{Lang: lang, Source: src, Text: text, Pos: pos})
			}
			i += 3
		}
	}
	return langs, trs
}

func validLanguage(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

// setTag gives a module its Tag: s_<path> in the standard library, u_<path> otherwise (see ast.Module).
func setTag(m *ast.Module) {
	if m.Std {
		m.Tag = "s_" + ast.CTag(m.Path)
	} else {
		m.Tag = "u_" + ast.CTag(m.Path)
	}
}
