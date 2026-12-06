package codegen

// ---------- compiling a program in parts ----------
//
// For a quick development build (cgrc app dev) the C code of a program is split into several C files that are
// compiled separately, each into an object file that can be kept: after a change only the files whose text changed
// are compiled again. Thanks to the stable names (see ast.Module.Tag) the C code of a module does not change when the
// rest of the program does, so in practice only the module that was edited and the generic instances are compiled.
//
// Split takes the single C file that Generate makes (with its section markers) apart:
//
//	runtime    the runtime and the C functions of the standard library, with external linkage (one file)
//	embed      the files of embed.file / embed.dir (only when there are any)
//	s_<mod>    the functions of a module of the standard library (only those the program uses)
//	u_<mod>    the functions of a module of the program
//	inst       the instances of templates and generics, and the wrappers of named functions used as values
//	dispatch   the calls of interface methods (they switch on type numbers)
//	main       the main program, the computed constants, the tables and C's main
//
// Every file gets the definitions it needs: the declarations of the runtime (a header made from the runtime: its
// functions as prototypes, its variables as extern), and from the declarations of the program (types, prototypes,
// helpers) those whose names it uses, found by following identifiers. The type numbers are numbers only in main and
// dispatch; elsewhere they are variables (CGR_TID_x is cgr_tidv_x), so that adding a type does not change the text of
// every file.

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Section markers in the output of Generate (comments, so the single file compiles as it is).
const (
	secFlags   = "/*@SEC flags*/"
	secEmbeds  = "/*@SEC embeds*/"
	secRuntime = "/*@SEC runtime*/"
	secDecls   = "/*@SEC decls*/"
	secFuncs   = "/*@SEC funcs*/"
	secTail    = "/*@SEC tail*/"
	secFw      = "/*@SEC fw*/"
	secMain    = "/*@SEC main*/"
	fnMark     = "/*@FN "
)

// Unit is one C file of a program compiled in parts: its name (runtime, main, s_strings, ...) and its C code.
type Unit struct {
	Name, Src string
}

// Split divides the C code from Generate (before LineDirectives) into units; path gives the file name of a unit (for
// its #line directives).
func Split(csrc string, path func(name string) string) []Unit {
	header, rest, _ := strings.Cut(csrc, "\n") // the /*@FILES ...*/ line of LineDirectives
	sec := map[string]string{}
	var funcs []fnChunk
	cur := ""
	var b strings.Builder
	flush := func() {
		if cur != "" {
			sec[cur] += b.String()
		}
		b.Reset()
	}
	tu := ""
	var fb strings.Builder
	flushFn := func() {
		if tu != "" {
			funcs = append(funcs, fnChunk{tu, fb.String()})
		}
		fb.Reset()
		tu = ""
	}
	for _, l := range strings.SplitAfter(rest, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "/*@SEC ") {
			flushFn()
			flush()
			cur = strings.TrimSuffix(strings.TrimPrefix(t, "/*@SEC "), "*/")
			continue
		}
		if cur == "funcs" && strings.HasPrefix(t, fnMark) {
			flushFn()
			tu = strings.TrimSuffix(strings.TrimPrefix(t, fnMark), "*/")
			continue
		}
		if cur == "funcs" && tu != "" {
			fb.WriteString(l)
			continue
		}
		b.WriteString(l)
	}
	flushFn()
	flush()

	flags := sec["flags"]
	embeds := sec["embeds"]
	if strings.Contains(embeds, "#define CGR_EMBED") {
		flags += "#define CGR_EMBED 1\n"
	}
	rtHeader, rtImpl := splitRuntime(sec["runtime"])
	items := declItems(sec["decls"] + sec["tail"])
	fws := declItems(sec["fw"])

	// the functions of the program are defined in one unit and used in others: external linkage
	defined := map[string]bool{}
	for _, f := range funcs {
		for _, n := range definedFuncs(f.src) {
			defined[n] = true
		}
	}
	for _, it := range fws {
		for n := range it.names {
			defined[n] = true
		}
	}

	var units []Unit
	add := func(name, src string) {
		units = append(units, Unit{name, LineDirectives(header+"\n"+src, path(name))})
	}
	// the runtime
	var rt strings.Builder
	rt.WriteString(flags)
	if strings.Contains(flags, "CGR_EMBED") {
		rt.WriteString("#ifndef _GNU_SOURCE\n#define _GNU_SOURCE\n#endif\n#include <stdint.h>\n" +
			"extern const uint8_t *const cgr_embed_data[];\nextern const int64_t cgr_embed_len[];\n")
	}
	rt.WriteString(rtImpl)
	add("runtime", rt.String())
	if embeds != "" {
		add("embed", strings.NewReplacer("static const uint8_t *const cgr_embed_data", "const uint8_t *const cgr_embed_data",
			"static const int64_t cgr_embed_len", "const int64_t cgr_embed_len").Replace(embeds))
	}
	// the units of the functions, in a fixed order
	bodies := map[string]*strings.Builder{}
	var names []string
	for _, f := range funcs {
		if bodies[f.tu] == nil {
			bodies[f.tu] = &strings.Builder{}
			names = append(names, f.tu)
		}
		bodies[f.tu].WriteString(externDef(f.src))
	}
	if bodies["main"] == nil {
		bodies["main"] = &strings.Builder{}
		names = append(names, "main")
	}
	bodies["main"].WriteString(sec["main"])
	if len(fws) > 0 {
		if bodies["inst"] == nil {
			bodies["inst"] = &strings.Builder{}
			names = append(names, "inst")
		}
		for _, it := range fws {
			bodies["inst"].WriteString(unstatic(it.text))
		}
	}
	sort.Strings(names)
	for _, name := range names {
		body := bodies[name].String()
		numbers := name == "main" || name == "dispatch" // (the case labels of dispatch need constant type numbers)
		var u strings.Builder
		u.WriteString(flags)
		u.WriteString(rtHeader)
		u.WriteString(neededDecls(items, body, defined, numbers, name == "main"))
		u.WriteString(body)
		add(name, u.String())
	}
	return units
}

type fnChunk struct {
	tu, src string
}

// declItem is a top-level declaration of the program (or a helper function) and the names it defines.
type declItem struct {
	text  string
	names map[string]bool
	words []string // the identifiers it uses
}

var identRe = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// declItems splits declarations into top-level items.
func declItems(src string) []*declItem {
	var out []*declItem
	for _, t := range topItems(src) {
		if strings.TrimSpace(t) == "" {
			continue
		}
		it := &declItem{text: t, names: map[string]bool{}}
		for _, n := range declNames(t) {
			it.names[n] = true
		}
		it.words = identRe.FindAllString(stripComments(t), -1)
		out = append(out, it)
	}
	return out
}

// neededDecls gives the declarations a unit with this body needs: those whose names it uses, and the ones those use,
// in their original order. Prototypes of the program's functions lose their static (the functions are defined in
// another unit); with numbers the type numbers are constants, otherwise variables (and main defines those variables).
func neededDecls(items []*declItem, body string, defined map[string]bool, numbers, defineTids bool) string {
	need := map[string]bool{}
	for _, w := range identRe.FindAllString(stripComments(body), -1) {
		need[w] = true
	}
	in := make([]bool, len(items))
	for changed := true; changed; {
		changed = false
		for i, it := range items {
			if in[i] {
				continue
			}
			for n := range it.names {
				if need[n] {
					in[i], changed = true, true
					for _, w := range it.words {
						need[w] = true
					}
					break
				}
			}
		}
	}
	var b strings.Builder
	for i, it := range items {
		if !in[i] && !(defineTids && (isTidDefine(it.text) || strings.Contains(it.text, "__attribute__((used))"))) {
			continue // (main keeps the tables for the debugger, cgr_type_cnames)
		}
		t := it.text
		switch {
		case isTidDefine(t):
			name, num := tidDefine(t)
			switch {
			case defineTids:
				fmt.Fprintf(&b, "#define %s %s\nconst int cgr_tidv_%s = %s;\n", name, num, name, num)
			case numbers:
				b.WriteString(t)
			default:
				fmt.Fprintf(&b, "extern const int cgr_tidv_%s;\n#define %s cgr_tidv_%s\n", name, name, name)
			}
		case isSharedVar(t):
			if defineTids { // (main owns the variables of the program: the computed constants)
				b.WriteString(unstatic(t))
			} else {
				b.WriteString(externDecl(unstatic(t)))
			}
		case isPrototype(t) && protoOf(t, defined):
			b.WriteString(unstatic(t))
		default:
			b.WriteString(t)
		}
	}
	return b.String()
}

var tidRe = regexp.MustCompile(`^#define (CGR_TID_\w+) (\d+)\s*$`)

func isTidDefine(t string) bool { return tidRe.MatchString(strings.TrimSpace(t)) }

func tidDefine(t string) (string, string) {
	m := tidRe.FindStringSubmatch(strings.TrimSpace(t))
	return m[1], m[2]
}

// isSharedVar: a variable of the program that is not constant (static CGR_TLS ...: the computed constants).
func isSharedVar(t string) bool {
	t = strings.TrimSpace(t)
	return strings.HasPrefix(t, "static CGR_TLS ") && strings.HasSuffix(t, ";") && !strings.Contains(t, "(")
}

// isPrototype: a function declaration without a body.
func isPrototype(t string) bool {
	t = strings.TrimSpace(stripComments(t))
	return strings.HasPrefix(t, "static ") && strings.HasSuffix(t, ");") && !strings.Contains(t, "{") && !strings.Contains(t, "=")
}

func protoOf(t string, defined map[string]bool) bool {
	for _, n := range declNames(t) {
		if defined[n] {
			return true
		}
	}
	return false
}

// definedFuncs: the names of the functions defined in a chunk of functions.
func definedFuncs(src string) []string {
	var out []string
	for _, l := range strings.Split(src, "\n") {
		if strings.HasPrefix(l, "static ") && strings.HasSuffix(l, "{") {
			if ns := declNames(l); len(ns) > 0 {
				out = append(out, ns[0])
			}
		}
	}
	return out
}

// externDef removes static from the function definitions (lines that start a function) of a chunk.
func externDef(src string) string {
	lines := strings.SplitAfter(src, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "static ") && strings.HasSuffix(strings.TrimRight(l, "\n"), "{") && strings.Contains(l, "(") {
			lines[i] = strings.TrimPrefix(l, "static ")
		}
	}
	return strings.Join(lines, "")
}

// declNames: the names a top-level declaration defines (heuristic, for the declarations Generate writes and those of
// the runtime): #define X, typedef ... X;, typedef R (*X)(...);, struct X {, and the name before the first ( [ = or ;
// of a function or variable.
func declNames(t string) []string {
	s := strings.TrimSpace(stripComments(t))
	if strings.HasPrefix(s, "#define ") {
		f := strings.Fields(s)
		if len(f) > 1 {
			name := f[1]
			if i := strings.IndexByte(name, '('); i >= 0 {
				name = name[:i]
			}
			return []string{name}
		}
		return nil
	}
	if strings.HasPrefix(s, "#") {
		return nil
	}
	var out []string
	if strings.HasPrefix(s, "typedef ") {
		if i := strings.Index(s, "(*"); i >= 0 {
			if m := identRe.FindString(s[i+2:]); m != "" {
				return []string{m}
			}
		}
		body := strings.TrimSuffix(s, ";")
		ws := identRe.FindAllString(body, -1)
		if len(ws) > 0 {
			out = append(out, ws[len(ws)-1])
		}
		return out
	}
	if strings.HasPrefix(s, "struct ") || strings.HasPrefix(s, "union ") || strings.HasPrefix(s, "enum ") {
		head := s
		if i := strings.IndexAny(head, "{;"); i >= 0 {
			head = head[:i]
		}
		ws := identRe.FindAllString(head, -1)
		if len(ws) > 1 {
			out = append(out, ws[1])
		}
		if strings.HasPrefix(s, "enum ") { // the constants of an enum
			if i := strings.IndexByte(s, '{'); i >= 0 {
				for _, part := range strings.Split(s[i+1:], ",") {
					if m := identRe.FindString(part); m != "" {
						out = append(out, m)
					}
				}
			}
		}
		if i := strings.LastIndexByte(s, '}'); i >= 0 { // struct X {...} y;
			for _, w := range identRe.FindAllString(s[i:], -1) {
				out = append(out, w)
			}
		}
		return out
	}
	depth := 0
	last := ""
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			j := i
			for j < len(s) && (s[j] == '_' || s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z' || s[j] >= '0' && s[j] <= '9') {
				j++
			}
			w := s[i:j]
			if depth == 0 && w != "__attribute__" {
				last = w
			}
			if w == "__attribute__" { // skip __attribute__((...))
				k := j
				d := 0
				for k < len(s) {
					if s[k] == '(' {
						d++
					} else if s[k] == ')' {
						d--
						if d == 0 {
							break
						}
					}
					k++
				}
				j = k + 1
			}
			i = j - 1
		case c == '(' && depth == 0 && last != "" && !strings.HasPrefix(s[i:], "(*"):
			return []string{last}
		case c == '(':
			if strings.HasPrefix(s[i:], "(*") { // a function pointer variable: static void (*x)(...)
				if m := identRe.FindString(s[i+2:]); m != "" {
					return []string{m}
				}
			}
			depth++
		case c == ')':
			depth--
		case (c == '[' || c == '=' || c == ';' || c == ',') && depth == 0:
			if last != "" {
				out = append(out, last)
			}
			if c != ',' {
				return out
			}
			last = ""
		}
	}
	return out
}

// externDecl turns a variable definition into an extern declaration: without its initializers.
func externDecl(t string) string {
	s := strings.TrimSpace(stripComments(t))
	var b strings.Builder
	depth := 0
	skip := false
	inStr := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr != 0 {
			if c == '\\' {
				i++
			} else if c == inStr {
				inStr = 0
			}
			if !skip {
				b.WriteByte(c)
			}
			continue
		}
		switch {
		case c == '"' || c == '\'':
			inStr = c
		case c == '(' || c == '{' || c == '[':
			depth++
		case c == ')' || c == '}' || c == ']':
			depth--
		case c == '=' && depth == 0:
			skip = true
			continue
		case (c == ',' || c == ';') && depth == 0:
			skip = false
		}
		if !skip {
			b.WriteByte(c)
		}
	}
	out := strings.TrimSpace(b.String())
	out = strings.ReplaceAll(out, " ,", ",")
	out = strings.ReplaceAll(out, " ;", ";")
	return "extern " + out + "\n"
}

// splitRuntime makes the header (what other units need: types, macros, inline functions, prototypes, extern
// variables) and the implementation (everything, with external linkage) from the runtime.
func splitRuntime(src string) (header, impl string) {
	var h, m strings.Builder
	for _, t := range topItems(src) {
		s := strings.TrimSpace(stripComments(t))
		switch {
		case s == "":
			h.WriteString(t)
			m.WriteString(t)
		case strings.HasPrefix(s, "#"):
			h.WriteString(t)
			m.WriteString(t)
		case strings.HasPrefix(s, "__asm__"): // (code of its own, with global symbols: once)
			m.WriteString(t)
		case strings.HasPrefix(s, "__attribute__((constructor))"):
			m.WriteString(t)
		case hasBody(s):
			if strings.HasPrefix(s, "CGR_HOT") || strings.Contains(s[:strings.IndexByte(s, '{')], "inline") {
				h.WriteString(t)
				m.WriteString(t)
				continue
			}
			def := unstatic(t)
			m.WriteString(def)
			proto := strings.TrimSpace(def[:strings.IndexByte(def, '{')])
			h.WriteString(proto + ";\n")
		case strings.HasPrefix(s, "typedef") || strings.HasPrefix(s, "struct") || strings.HasPrefix(s, "union") ||
			strings.HasPrefix(s, "enum") || strings.HasPrefix(s, "_Static_assert") || strings.HasPrefix(s, "extern") ||
			!strings.HasSuffix(s, ";"): // (also a line of its own such as G_GNUC_BEGIN_IGNORE_DEPRECATIONS)
			h.WriteString(t)
			m.WriteString(t)
		case strings.HasPrefix(s, "static ") || strings.HasPrefix(s, "CGR_COLD "):
			d := unstatic(t)
			if isFuncDecl(s) {
				h.WriteString(d)
				m.WriteString(d)
			} else {
				h.WriteString(externDecl(d))
				m.WriteString(d)
			}
		default: // a prototype of a library function (sqlite3_open_v2(...);)
			h.WriteString(t)
			m.WriteString(t)
		}
	}
	return h.String(), m.String()
}

// unstatic removes static from the start of a declaration or definition (after its comments), and turns CGR_COLD
// (static noinline) into noinline: external linkage.
func unstatic(t string) string {
	i := 0
	for i < len(t) {
		switch {
		case t[i] == ' ' || t[i] == '\t' || t[i] == '\n' || t[i] == '\r':
			i++
		case strings.HasPrefix(t[i:], "/*"):
			j := strings.Index(t[i+2:], "*/")
			if j < 0 {
				return t
			}
			i += j + 4
		case strings.HasPrefix(t[i:], "//"):
			j := strings.IndexByte(t[i:], '\n')
			if j < 0 {
				return t
			}
			i += j + 1
		default:
			switch {
			case strings.HasPrefix(t[i:], "static "):
				return t[:i] + t[i+len("static "):]
			case strings.HasPrefix(t[i:], "CGR_COLD "):
				return t[:i] + "__attribute__((noinline)) " + t[i+len("CGR_COLD "):]
			}
			return t
		}
	}
	return t
}

// hasBody: is s a function definition (a { } block after the parameter list)?
func hasBody(s string) bool {
	i := strings.IndexByte(s, '{')
	if i < 0 || strings.HasPrefix(s, "typedef") || strings.HasPrefix(s, "struct") || strings.HasPrefix(s, "enum") ||
		strings.HasPrefix(s, "union") {
		return false
	}
	head := strings.TrimSpace(s[:i])
	if strings.Contains(head, "=") {
		return false
	}
	return strings.HasSuffix(head, ")") || strings.HasSuffix(head, "))") // (also with attributes after the parameters)
}

// isFuncDecl: is a declaration (without a body) one of a function, not of a variable?
func isFuncDecl(s string) bool {
	ns := declNames(s)
	if len(ns) == 0 {
		return false
	}
	i := strings.Index(s, ns[0])
	rest := strings.TrimSpace(s[i+len(ns[0]):])
	return strings.HasPrefix(rest, "(")
}

// stripComments removes /* */ and // comments (outside strings).
func stripComments(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(s) && s[j] != c {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(s) {
				j = len(s) - 1
			}
			b.WriteString(s[i : j+1])
			i = j
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			j := strings.Index(s[i+2:], "*/")
			if j < 0 {
				return b.String()
			}
			b.WriteByte(' ')
			i += j + 3
		case c == '/' && i+1 < len(s) && s[i+1] == '/':
			j := strings.IndexByte(s[i:], '\n')
			if j < 0 {
				return b.String()
			}
			i += j - 1
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// topItems splits C source into its top-level items: preprocessor lines (with their continuations), declarations
// up to their ; and function definitions up to their }. Comments and blank lines go with the item after them.
func topItems(src string) []string {
	var out []string
	start := 0
	depth := 0
	n := len(src)
	lineStart := true
	sawBody := false // a { } at depth 0 in this item
	for i := 0; i < n; i++ {
		c := src[i]
		if lineStart && depth == 0 {
			// a preprocessor line at the top level: an item of its own (with what came before it, if only space)
			j := i
			for j < n && (src[j] == ' ' || src[j] == '\t') {
				j++
			}
			if j < n && src[j] == '#' {
				if strings.TrimSpace(stripComments(src[start:i])) != "" {
					out = append(out, src[start:i])
					start = i
				}
				k := j
				for k < n {
					if src[k] == '\n' && src[k-1] != '\\' {
						break
					}
					k++
				}
				if k < n {
					k++
				}
				out = append(out, src[start:k])
				start = k
				i = k - 1
				lineStart = true
				continue
			}
			// a line with only an identifier (a macro such as G_GNUC_BEGIN_IGNORE_DEPRECATIONS)
			k := strings.IndexByte(src[i:], '\n')
			if k >= 0 {
				line := strings.TrimSpace(src[i : i+k])
				if line != "" && identRe.FindString(line) == line && strings.TrimSpace(stripComments(src[start:i])) == "" {
					out = append(out, src[start:i+k+1])
					start = i + k + 1
					i = i + k
					lineStart = true
					continue
				}
			}
		}
		lineStart = false
		switch {
		case c == '\n':
			lineStart = true
		case c == '"' || c == '\'':
			j := i + 1
			for j < n && src[j] != c {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			i = j
		case c == '/' && i+1 < n && src[i+1] == '*':
			j := strings.Index(src[i+2:], "*/")
			if j < 0 {
				i = n
			} else {
				i += j + 3
			}
		case c == '/' && i+1 < n && src[i+1] == '/':
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				i = n
			} else {
				i += j - 1
			}
		case c == '{' || c == '(' || c == '[':
			depth++
		case c == '}' || c == ')' || c == ']':
			depth--
			if c == '}' && depth == 0 {
				sawBody = true
				// a function definition ends here; a struct or an initializer goes on to its ;
				if hasBody(strings.TrimSpace(stripComments(src[start : i+1]))) {
					end := i + 1
					if end < n && src[end] == '\n' {
						end++
					}
					out = append(out, src[start:end])
					start = end
					i = end - 1
					lineStart = true
					sawBody = false
				}
			}
		case c == ';' && depth == 0:
			end := i + 1
			// (a comment after it on the same line belongs to it)
			if k := strings.IndexByte(src[end:], '\n'); k >= 0 && strings.TrimSpace(stripComments(src[end:end+k])) == "" &&
				!strings.Contains(src[end:end+k], "/*") || k >= 0 && strings.HasPrefix(strings.TrimSpace(src[end:end+k]), "/*") &&
				strings.HasSuffix(strings.TrimSpace(src[end:end+k]), "*/") && strings.Count(src[end:end+k], "/*") == 1 {
				end += k
			}
			if end < n && src[end] == '\n' {
				end++
			}
			out = append(out, src[start:end])
			start = end
			i = end - 1
			lineStart = true
			sawBody = false
		}
	}
	_ = sawBody
	if start < n {
		out = append(out, src[start:])
	}
	return out
}
