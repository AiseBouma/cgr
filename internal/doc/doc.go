// Package doc reads the documentation of a module from its source: the comment at the top of the file, and the
// comment right above every declaration (as Go does). cgrc doc shows it (see cmd/cgrc/tools.go), and the manual takes
// its API reference from it (cgrc doc -json).
package doc

import (
	"fmt"
	"sort"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/lexer"
	"cgr/internal/parser"
)

// Entry is one declaration of a module.
type Entry struct {
	Kind    string `json:"kind"` // "func", "method", "type", "const"
	Name    string `json:"name"`
	Recv    string `json:"recv,omitempty"` // a method: the type it belongs to
	Sig     string `json:"sig"`            // the declaration without body: func split(s, sep string) []string
	Doc     string `json:"doc"`            // the comment above it, without //
	Src     string `json:"-"`              // the whole declaration, with body
	Private bool   `json:"private,omitempty"`
	Line    int    `json:"line"`
}

// Module is the documentation of one module.
type Module struct {
	Name    string   `json:"name"`
	Path    string   `json:"path"` // the import path (or the file)
	Std     bool     `json:"std"`
	Doc     string   `json:"doc"`
	Entries []*Entry `json:"entries"`
}

// Read reads the documentation of a module from its source.
func Read(name, path string, src []byte, std bool) (*Module, error) {
	toks, err := lexer.LexFile(path, src)
	if err != nil {
		return nil, err
	}
	f, err := parser.Parse(toks)
	if err != nil {
		return nil, err
	}
	text := string(src)
	lines := strings.Split(text, "\n")
	m := &Module{Name: name, Path: path, Std: std, Doc: moduleDoc(lines)}
	add := func(e *Entry, line int) {
		e.Line = line
		e.Doc = commentAbove(lines, line)
		if e.Src == "" {
			e.Src = e.Sig
		}
		m.Entries = append(m.Entries, e)
	}
	for _, c := range f.Consts {
		l := strings.TrimSpace(stripComment(lines[c.Pos.Line-1]))
		l = strings.TrimPrefix(l, "private ")
		if !strings.HasPrefix(l, "const ") {
			l = "const " + l
		}
		if strings.HasSuffix(l, "(") { // const ( on its own line: the constant is on a line of its own anyway
			continue
		}
		add(&Entry{Kind: "const", Name: c.Name, Sig: l, Private: c.Private}, c.Pos.Line)
	}
	for _, s := range f.Structs {
		src := block(lines, s.Pos.Line)
		add(&Entry{Kind: "type", Name: s.Name, Sig: src, Src: src, Private: s.Private}, s.Pos.Line)
	}
	for _, i := range f.Ifaces {
		src := block(lines, i.Pos.Line)
		add(&Entry{Kind: "type", Name: i.Name, Sig: src, Src: src, Private: i.Private}, i.Pos.Line)
	}
	for _, fn := range f.Funcs {
		e := &Entry{Kind: "func", Name: fn.Name, Private: fn.Private}
		if fn.Method {
			e.Kind, e.Recv = "method", fn.Params[0].Type.Name
		}
		if fn.Body == nil {
			e.Sig = strings.TrimSpace(stripComment(lines[fn.Pos.Line-1]))
		} else {
			e.Sig, e.Src = header(lines, fn.Pos.Line), block(lines, fn.Pos.Line)
		}
		e.Sig = strings.TrimPrefix(e.Sig, "private ")
		add(e, fn.Pos.Line)
	}
	sort.SliceStable(m.Entries, func(i, j int) bool { return m.Entries[i].Line < m.Entries[j].Line })
	return m, nil
}

// moduleDoc: the comment at the top of the file, if a blank line separates it from what follows.
func moduleDoc(lines []string) string {
	var doc []string
	i := 0
	for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "//"); i++ {
		doc = append(doc, uncomment(lines[i]))
	}
	if next := strings.TrimSpace(lines[min(i, len(lines)-1)]); i < len(lines) && next != "" && !strings.HasPrefix(next, "import") {
		return "" // it belongs to the first declaration
	}
	return strings.TrimSpace(strings.Join(doc, "\n"))
}

// commentAbove: the comment lines right above line (1-based).
func commentAbove(lines []string, line int) string {
	var doc []string
	for i := line - 2; i >= 0; i-- {
		if !strings.HasPrefix(strings.TrimSpace(lines[i]), "//") {
			break
		}
		doc = append([]string{uncomment(lines[i])}, doc...)
	}
	return strings.TrimSpace(strings.Join(doc, "\n"))
}

func uncomment(l string) string {
	l = strings.TrimSpace(l)
	l = strings.TrimPrefix(l, "//")
	if strings.HasPrefix(l, " ") {
		l = l[1:]
	}
	return l
}

// stripComment removes a // comment at the end of a line (not inside a string).
func stripComment(l string) string {
	in := false
	for i := 0; i < len(l); i++ {
		switch {
		case l[i] == '"' && (i == 0 || l[i-1] != '\\'):
			in = !in
		case !in && l[i] == '/' && i+1 < len(l) && l[i+1] == '/':
			return strings.TrimRight(l[:i], " \t")
		}
	}
	return l
}

// header: a function declaration up to the { of its body.
func header(lines []string, line int) string {
	var b strings.Builder
	for i := line - 1; i < len(lines); i++ {
		l := stripComment(lines[i])
		if j := strings.Index(l, "{"); j >= 0 {
			b.WriteString(l[:j])
			break
		}
		b.WriteString(l + " ")
	}
	return strings.TrimSpace(b.String())
}

// block: a declaration from line up to its closing } (or the line itself, if it has no {).
func block(lines []string, line int) string {
	depth, started := 0, false
	var out []string
	for i := line - 1; i < len(lines); i++ {
		l := lines[i]
		out = append(out, l)
		in := false
		code := stripComment(l)
		for j := 0; j < len(code); j++ {
			switch c := code[j]; {
			case c == '"' && (j == 0 || code[j-1] != '\\'):
				in = !in
			case c == '\'' && !in && j+2 < len(code):
				if code[j+1] == '\\' {
					j += 3
				} else {
					j += 2
				}
			case in:
			case c == '{':
				depth++
				started = true
			case c == '}':
				depth--
			}
		}
		if !started || depth <= 0 {
			break
		}
	}
	s := strings.Join(out, "\n")
	return strings.TrimPrefix(s, "private ")
}

// Find returns the entries named name (a function, type or constant), or Type.method; case is ignored when nothing
// matches exactly.
func (m *Module) Find(name string, private bool) []*Entry {
	recv, member := "", name
	if i := strings.Index(name, "."); i >= 0 {
		recv, member = name[:i], name[i+1:]
	}
	match := func(eq func(a, b string) bool) []*Entry {
		var out []*Entry
		for _, e := range m.Entries {
			if e.Private && !private {
				continue
			}
			if recv == "" && e.Kind != "method" && eq(e.Name, member) {
				out = append(out, e)
			}
			if recv != "" && e.Kind == "method" && eq(e.Recv, recv) && eq(e.Name, member) {
				out = append(out, e)
			}
		}
		return out
	}
	if out := match(func(a, b string) bool { return a == b }); len(out) > 0 {
		return out
	}
	return match(strings.EqualFold)
}

// FindAny returns the declarations named name of any kind, also methods (case ignored when nothing matches exactly).
func (m *Module) FindAny(name string, private bool) []*Entry {
	for _, eq := range []func(a, b string) bool{func(a, b string) bool { return a == b }, strings.EqualFold} {
		var out []*Entry
		for _, e := range m.Entries {
			if (private || !e.Private) && eq(e.Name, name) {
				out = append(out, e)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// Methods returns the methods of type t.
func (m *Module) Methods(t string, private bool) []*Entry {
	var out []*Entry
	for _, e := range m.Entries {
		if e.Kind == "method" && e.Recv == t && (private || !e.Private) {
			out = append(out, e)
		}
	}
	return out
}

// Summary: the first sentence of the module documentation (after "name: ").
func (m *Module) Summary() string {
	d := strings.SplitN(m.Doc, "\n\n", 2)[0]
	d = strings.Join(strings.Fields(d), " ")
	d = strings.TrimPrefix(d, m.Name+": ")
	if i := strings.Index(d, ". "); i >= 0 {
		d = d[:i+1]
	}
	return d
}

// Text writes the documentation of the module as cgrc doc shows it: the module comment, then the constants,
// functions and types (with their methods) as one-line declarations; with all, every declaration with its comment.
func (m *Module) Text(all, private bool) string {
	var b strings.Builder
	isProgram := false
	for _, e := range m.Entries {
		isProgram = isProgram || (e.Kind == "func" && e.Name == "main")
	}
	if m.Std {
		fmt.Fprintf(&b, "module %s // the standard library: no import needed\n\n", m.Name)
	} else if isProgram {
		fmt.Fprintf(&b, "program %s\n\n", m.Path)
	} else {
		fmt.Fprintf(&b, "module %s // import %q\n\n", m.Name, strings.TrimSuffix(m.Path, ".cgr"))
	}
	if m.Doc != "" {
		b.WriteString(m.Doc + "\n\n")
	}
	vis := func(e *Entry) bool { return private || !e.Private }
	sections := []struct {
		title string
		kinds string
	}{{"CONSTANTS", "const"}, {"FUNCTIONS", "func"}, {"TYPES", "type"}}
	for _, sec := range sections {
		var es []*Entry
		for _, e := range m.Entries {
			if e.Kind == sec.kinds && vis(e) {
				es = append(es, e)
			}
		}
		if len(es) == 0 {
			continue
		}
		if all {
			b.WriteString(sec.title + "\n\n")
		}
		for _, e := range es {
			if all {
				b.WriteString(e.Text(nil, private, false)) // (nil: without the one-line list of methods)
				if e.Kind == "type" {
					for _, me := range m.Methods(e.Name, private) {
						b.WriteString(me.Text(m, private, false))
					}
				}
				continue
			}
			b.WriteString(oneLine(e) + "\n")
			if e.Kind == "type" {
				for _, me := range m.Methods(e.Name, private) {
					b.WriteString("    " + oneLine(me) + "\n")
				}
			}
		}
		if !all {
			b.WriteString("\n")
		}
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// oneLine: a declaration on one line (a struct or interface as type Name struct{ ... }).
func oneLine(e *Entry) string {
	s := e.Sig
	if e.Kind == "type" {
		first := strings.SplitN(s, "\n", 2)[0]
		if strings.Contains(s, "\n") {
			first = strings.TrimSuffix(strings.TrimSpace(first), "{") + "{ ... }"
		}
		return first
	}
	return strings.Join(strings.Fields(s), " ")
}

// Text writes one declaration with its comment (indented); a type also with its methods. With src the whole source.
func (e *Entry) Text(m *Module, private, src bool) string {
	var b strings.Builder
	if src {
		b.WriteString(e.Src + "\n\n")
		return b.String()
	}
	b.WriteString(e.Sig + "\n")
	if e.Doc != "" {
		for _, l := range strings.Split(e.Doc, "\n") {
			b.WriteString(strings.TrimRight("    "+l, " ") + "\n")
		}
	}
	if e.Kind == "type" && m != nil {
		ms := m.Methods(e.Name, private)
		if len(ms) > 0 {
			b.WriteString("\n")
		}
		for _, me := range ms {
			b.WriteString(oneLine(me) + "\n")
		}
	}
	b.WriteString("\n")
	return b.String()
}

// Names of the declarations of a module (for "did you mean").
func (m *Module) Names() []string {
	var out []string
	for _, e := range m.Entries {
		if e.Private {
			continue
		}
		n := e.Name
		if e.Recv != "" {
			n = e.Recv + "." + n
		}
		out = append(out, n)
	}
	return out
}

var _ = ast.File{}
