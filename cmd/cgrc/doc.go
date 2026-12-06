package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"cgr/internal/check"
	"cgr/internal/doc"
	"cgr/internal/std"
)

// ---------- cgrc doc ----------

// docMain is `cgrc doc [-all] [-src] [-u] [-json] [module][.name][.method]`, as go doc: the documentation from the
// comments in the source, of the standard library and of your own modules.
func docMain(args []string) int {
	fl := flag.NewFlagSet("cgrc doc", flag.ExitOnError)
	all := fl.Bool("all", false, "show the documentation of every declaration of the module")
	src := fl.Bool("src", false, "show the whole source of the declaration")
	priv := fl.Bool("u", false, "also show private declarations")
	js := fl.Bool("json", false, "write the documentation of the modules as JSON (without arguments: the whole standard library)")
	raw := fl.Bool("raw", false, "write the source file of a module of the standard library as it is (for the debugger)")
	fl.Usage = func() {
		fmt.Fprintln(os.Stderr, `usage: cgrc doc [-all] [-src] [-u] [-json] [-raw] [what]

  cgrc doc                      the modules of the standard library
  cgrc doc strings              a module: its comment and its declarations
  cgrc doc strings.split        a function, type or constant of a module (also: cgrc doc strings split)
  cgrc doc net.Conn.readLine    a method
  cgrc doc split                look it up in every module
  cgrc doc geometry/shape       a module of your own (geometry/shape.cgr, from the current directory)
  cgrc doc main.cgr area        a declaration in a file
  cgrc doc builtin              the built-in functions, types and methods`)
		fl.PrintDefaults()
	}
	fl.Parse(args)
	rest := fl.Args()
	if *js {
		return docJSON(rest)
	}
	if *raw {
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "usage: cgrc doc -raw <module> (a module of the standard library: strings, net, ...)")
			return 2
		}
		b, ok := std.Read(strings.TrimSuffix(strings.TrimPrefix(rest[0], "std/"), ".cgr"))
		if !ok {
			fmt.Fprintf(os.Stderr, "cgrc doc: no module %s in the standard library\n", rest[0])
			return 1
		}
		os.Stdout.Write(b)
		return 0
	}
	if len(rest) == 0 {
		fmt.Println("The standard library (no import needed); cgrc doc <module> for more:")
		fmt.Println()
		for _, p := range std.Paths() {
			m := stdDoc(p)
			if m == nil {
				continue
			}
			fmt.Printf("  %-9s %s\n", m.Name, m.Summary())
		}
		fmt.Println("\n  builtin   the built-in functions (println, make, ...), types and methods (a.len(), o.or(x), ...)")
		return 0
	}
	if len(rest) > 2 {
		fl.Usage()
		return 2
	}
	query := strings.Join(rest, ".")
	if len(rest) == 2 && strings.HasSuffix(rest[0], ".cgr") {
		query = rest[0] + "#" + rest[1]
	}
	if query == "builtin" {
		fmt.Print(builtinDoc)
		return 0
	}
	m, name := findModule(query)
	if m == nil { // a name without a module: look in every module of the standard library and in the current directory
		var hits []string
		for _, mm := range allModules() {
			find := mm.Find
			if !strings.Contains(query, ".") {
				find = mm.FindAny
			}
			for _, e := range find(query, *priv) {
				hits = append(hits, mm.Name)
				fmt.Printf("module %s\n\n%s", mm.Name, e.Text(mm, *priv, *src))
			}
		}
		if len(hits) == 0 {
			fmt.Fprintf(os.Stderr, "cgrc doc: no module and no declaration named %q (cgrc doc lists the modules)\n", query)
			return 1
		}
		return 0
	}
	if name == "" {
		if *src {
			b, _ := moduleSource(m)
			os.Stdout.Write(b)
			return 0
		}
		fmt.Print(m.Text(*all, *priv))
		return 0
	}
	es := m.Find(name, *priv)
	if len(es) == 0 {
		fmt.Fprintf(os.Stderr, "cgrc doc: module %s has no %q", m.Name, name)
		if sugg := similar(m.Names(), name); len(sugg) > 0 {
			fmt.Fprintf(os.Stderr, " (did you mean %s?)", strings.Join(sugg, ", "))
		}
		fmt.Fprintln(os.Stderr)
		return 1
	}
	fmt.Printf("module %s\n\n", m.Name)
	for _, e := range es {
		fmt.Print(e.Text(m, *priv, *src))
	}
	return 0
}

// findModule splits what was asked for into a module and a name in it (or nil: no module).
func findModule(q string) (*doc.Module, string) {
	if i := strings.Index(q, "#"); i >= 0 { // file.cgr name
		return userDoc(q[:i]), q[i+1:]
	}
	// a file or a module path of your own: the longest prefix that is one
	for i := len(q); i > 0; i-- {
		if i < len(q) && q[i] != '.' {
			continue
		}
		p := q[:i]
		if m := folderDoc(p); m != nil { // a folder module
			return m, strings.TrimPrefix(q[i:], ".")
		}
		for _, f := range []string{p, p + ".cgr"} {
			if st, err := os.Stat(f); err == nil && !st.IsDir() && strings.HasSuffix(f, ".cgr") {
				if m := userDoc(f); m != nil {
					return m, strings.TrimPrefix(q[i:], ".")
				}
			}
		}
	}
	parts := strings.SplitN(q, ".", 2)
	for _, p := range std.Paths() {
		if p == parts[0] || filepath.Base(p) == parts[0] {
			if m := stdDoc(p); m != nil {
				if len(parts) == 1 {
					return m, ""
				}
				return m, parts[1]
			}
		}
	}
	return nil, ""
}

// stdDoc reads a module of the standard library, with the functions the compiler writes itself and without what is
// only for the compiler.
func stdDoc(path string) *doc.Module {
	src, ok := std.Read(path)
	if !ok {
		return nil
	}
	m, err := doc.Read(filepath.Base(path), path, src, true)
	if err != nil {
		return nil
	}
	var extra []*doc.Entry
	for _, f := range check.CompilerFuncs(m.Name) {
		name := regexp.MustCompile(`^func (\w+)`).FindStringSubmatch(f[0])[1]
		extra = append(extra, &doc.Entry{Kind: "func", Name: name, Sig: f[0], Doc: f[1], Src: f[0] + " // written by the compiler"})
	}
	var es []*doc.Entry
	for _, e := range m.Entries {
		if strings.HasPrefix(e.Name, "sys") && e.Kind == "func" {
			continue
		}
		if m.Name == "testing" { // start, finish and unknown are for the test runner; the compiler adds at
			if e.Kind == "func" && (e.Name == "start" || e.Name == "finish" || e.Name == "unknown") {
				continue
			}
			e.Sig = strings.Replace(e.Sig, ", at string)", ")", 1)
			if strings.HasSuffix(e.Name, "f") && e.Kind == "method" {
				e.Sig = strings.Replace(e.Sig, "(msg string)", "(format string, args ...)", 1)
			}
			e.Doc = strings.TrimSpace(strings.Replace(e.Doc, "(The compiler adds the place of the call as at.)", "", 1))
		}
		if strings.HasPrefix(e.Doc, "Written in C") {
			e.Doc = ""
		}
		if e.Kind == "type" && opaque[m.Name+"."+e.Name] { // the fields are for the module itself
			first := strings.SplitN(e.Sig, "\n", 2)[0]
			e.Sig = strings.TrimSuffix(strings.TrimSpace(first), "{") + "{ ... }"
		}
		es = append(es, e)
	}
	m.Entries = append(extra, es...)
	return m
}

// types of the standard library whose fields are for the module itself (a handle, a buffer, ...)
var opaque = map[string]bool{"heap.Heap": true, "http.FuncHandler": true, "json.Value": true, "net.Conn": true,
	"net.Listener": true, "net.UDPConn": true, "os.File": true, "random.Rng": true, "time.Time": true, "grid.Grid": true,
	"bigint.Int": true, "testing.T": true}

func userDoc(file string) *doc.Module {
	src, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	m, err := doc.Read(strings.TrimSuffix(filepath.Base(file), ".cgr"), file, src, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cgrc doc: %v\n", err)
		return nil
	}
	return m
}

// folderDoc reads a folder module: the documentation of all its files together (the first module comment counts).
func folderDoc(dir string) *doc.Module {
	if strings.HasSuffix(dir, ".cgr") {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.cgr"))
	var out *doc.Module
	for _, f := range files {
		if strings.HasSuffix(f, "_test.cgr") {
			continue
		}
		m := userDoc(f)
		if m == nil {
			continue
		}
		if out == nil {
			out = &doc.Module{Name: filepath.Base(dir), Path: dir, Doc: m.Doc}
		} else if out.Doc == "" {
			out.Doc = m.Doc
		}
		out.Entries = append(out.Entries, m.Entries...)
	}
	return out
}

func moduleSource(m *doc.Module) ([]byte, bool) {
	if st, err := os.Stat(m.Path); err == nil && st.IsDir() { // a folder module: its files after each other
		files, _ := filepath.Glob(filepath.Join(m.Path, "*.cgr"))
		var all []byte
		for _, f := range files {
			if !strings.HasSuffix(f, "_test.cgr") {
				b, _ := os.ReadFile(f)
				all = append(append(all, b...), '\n')
			}
		}
		return all, true
	}
	if m.Std {
		return std.Read(m.Path)
	}
	b, err := os.ReadFile(m.Path)
	return b, err == nil
}

// allModules: the standard library and the .cgr files in the current directory.
func allModules() []*doc.Module {
	var out []*doc.Module
	for _, p := range std.Paths() {
		if m := stdDoc(p); m != nil {
			out = append(out, m)
		}
	}
	files, _ := filepath.Glob("*.cgr")
	for _, f := range files {
		if m := userDoc(f); m != nil {
			out = append(out, m)
		}
	}
	return out
}

// similar: names that contain the one asked for, or that it contains (case ignored).
func similar(names []string, q string) []string {
	var out []string
	lq := strings.ToLower(q)
	for _, n := range names {
		ln := strings.ToLower(n)
		short := ln[strings.LastIndex(ln, ".")+1:]
		if strings.Contains(ln, lq) || (len(ln) > 2 && strings.Contains(lq, ln)) || editDistance(short, lq) <= 2 {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// docJSON writes the documentation of the modules (default: the whole standard library) as JSON: per module its
// comment and its public declarations. The manual builds its API reference from it.
func docJSON(paths []string) int {
	if len(paths) == 0 {
		paths = std.Paths()
	}
	out := map[string]*doc.Module{}
	for _, p := range paths {
		m := stdDoc(p)
		if m == nil {
			m = userDoc(p)
		}
		if m == nil {
			fmt.Fprintf(os.Stderr, "cgrc doc: no module %q\n", p)
			return 1
		}
		var es []*doc.Entry
		for _, e := range m.Entries {
			if !e.Private {
				es = append(es, e)
			}
		}
		m.Entries = es
		out[m.Name] = m
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	os.Stdout.Write(append(b, '\n'))
	return 0
}

const builtinDoc = `Built in (no module): functions, types and the methods of built-in types.

FUNCTIONS

print(x, ...)            write the values (any type) to standard output
println(x, ...)          the same, separated by spaces, with a newline
panic(message string)    stop the coroutine (in main: the program) with this message
make([]T, n)             an array of n elements with their default value; make(chan T, n), make(link T, n)
yield()                  let the other coroutines that are ready go first
Some(x), None            an Option<T>
Ok(x), Err(e)            a Result<T, E>
int(x), uint(x), byte(x), float(x), char(x)
                         conversions between numbers (and char)
string(x)                a string from a char, []byte or []char; []byte(s), []char(s) the other way round

TYPES

bool, int (64 bit), uint (64 bit, unsigned), byte (8 bit), float (64 bit), char (a Unicode character), string (UTF-8)
[]T, map<K, V>, set<T>, Option<T>, Result<T, E>, chan T, link T, func(params) result
(A, B, ...)   a tuple: (1, "a"), t.0, t.1; a, b := f() takes one apart; it cannot change; == compares the elements
              (for errors use a Result, not a tuple)

METHODS OF BUILT-IN TYPES

string        s.len() (characters), s.size() (bytes), s[i] (a char), s[i..j]
[]T           a.len(), a.size(), a.append(x, ...), a.pop() Option<T>, a.truncate(n), a.sort(less?, stable?),
              a.shuffle(), a.contains(x), a.index(x), a.count(x), a.equals(b), a.reverse(), a.sum(), a.min(),
              a.max(), a.unique(), a.toSet(); []string: a.join(sep)
map<K, V>     m.get(k) Option<V>, m.has(k), m.set(k, v), m.delete(k), m.len(), m.keys(), m.values(), m.sortedKeys(), m.sort(less?), m.sortByValue(less?)
set<T>        s.add(x) bool, s.addAll(xs), s.has(x), s.delete(x) bool, s.len(), s.values(), s.sorted(), s.sort(less?),
              s.clear(), s.union(o), s.intersect(o), s.difference(o), s.isSubset(o), s.equals(o)
Option<T>     o.isSome(), o.isNone(), o.or(default)
chan T, link T  c.len(), c.close()
char          c.digit(): '0'..'9' give 0..9, 'a'..'z' and 'A'..'Z' give 10..35, other characters -1
`

// editDistance: the Levenshtein distance of a and b.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
