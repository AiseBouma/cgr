package lsp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"cgr/internal/ast"
	"cgr/internal/check"
	"cgr/internal/diag"
	"cgr/internal/lexer"
	"cgr/internal/parser"
	"cgr/internal/std"
)

// analysis is what the last check of an open file found out about its names, and for which text.
type analysis struct {
	text string
	info *check.Info
}

type position struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	Position Position `json:"position"`
	Context  struct {
		IncludeDeclaration bool `json:"includeDeclaration"`
	} `json:"context"`
	NewName string `json:"newName"`
}

type location struct {
	URI   string `json:"uri"`
	Range Range  `json:"range"`
}

// feature answers the requests about names: hover, definition, references, highlights, rename, completion, symbols.
func (s *Server) feature(method string, raw json.RawMessage) (any, error) {
	var p position
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	path, err := uriToPath(p.TextDocument.URI)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	d := s.docs[path]
	var text string
	if d != nil {
		text = d.text
	}
	s.mu.Unlock()
	if d == nil {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("%s is not open", path)
		}
		text = string(b)
	}
	switch method {
	case "textDocument/documentSymbol":
		return symbols([]byte(text)), nil
	case "textDocument/completion":
		return s.completion(path, text, p.Position), nil
	}
	info := s.infoFor(path, text)
	ref := findRef(info, path, text, p.Position)
	switch method {
	case "textDocument/hover":
		if ref == nil {
			return nil, nil
		}
		return map[string]any{"contents": map[string]any{"kind": "markdown", "value": s.hoverText(ref)},
			"range": refRange(s.overlay(), ref)}, nil
	case "textDocument/definition":
		if ref == nil || ref.Def.Line == 0 {
			return nil, nil
		}
		file := s.realFile(ref.Def.File)
		if file == "" {
			return nil, nil
		}
		return location{URI: pathToURI(file), Range: span(readFile(file, s.overlay()), ref.Def.Line, ref.Def.Col)}, nil
	case "textDocument/references", "textDocument/documentHighlight":
		if ref == nil || ref.Def.Line == 0 {
			return []any{}, nil
		}
		refs := sameSymbol(info, ref)
		if method == "textDocument/documentHighlight" {
			var hs []any
			for _, r := range refs {
				if r.Pos.File == path {
					kind := 2 // read
					if r.IsDef {
						kind = 3 // write: the declaration
					}
					hs = append(hs, map[string]any{"range": refRange(s.overlay(), &r), "kind": kind})
				}
			}
			return orEmpty(hs), nil
		}
		var ls []any
		for _, r := range refs {
			if r.IsDef && !p.Context.IncludeDeclaration {
				continue
			}
			if file := s.realFile(r.Pos.File); file != "" {
				ls = append(ls, location{URI: pathToURI(file), Range: refRange(s.overlay(), &r)})
			}
		}
		return orEmpty(ls), nil
	case "textDocument/prepareRename":
		if why := renamable(ref); why != "" {
			return nil, fmt.Errorf("%s", why)
		}
		return map[string]any{"range": refRange(s.overlay(), ref), "placeholder": ref.Name}, nil
	case "textDocument/rename":
		if why := renamable(ref); why != "" {
			return nil, fmt.Errorf("%s", why)
		}
		if !validName(p.NewName) {
			return nil, fmt.Errorf("%q is not a valid name (a letter or _, then letters, digits and _; not a keyword)", p.NewName)
		}
		changes := map[string][]any{}
		for _, r := range sameSymbol(info, ref) {
			uri := pathToURI(r.Pos.File)
			changes[uri] = append(changes[uri], map[string]any{"range": refRange(s.overlay(), &r), "newText": p.NewName})
		}
		return map[string]any{"changes": changes}, nil
	}
	return nil, nil
}

func orEmpty(xs []any) []any {
	if xs == nil {
		return []any{}
	}
	return xs
}

// overlay: the texts of the open files.
func (s *Server) overlay() map[string][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := map[string][]byte{}
	for p, d := range s.docs {
		o[p] = []byte(d.text)
	}
	return o
}

// infoFor returns the names of the program of path, for exactly this text (analysed again if it changed since).
func (s *Server) infoFor(path, text string) *check.Info {
	s.mu.Lock()
	a := s.cache[path]
	s.mu.Unlock()
	if a != nil && a.text == text {
		return a.info
	}
	o := s.overlay()
	o[path] = []byte(text)
	info := &check.Info{}
	analysisMu.Lock()
	analyze(path, o, info)
	analysisMu.Unlock()
	s.mu.Lock()
	if d := s.docs[path]; d != nil && d.text == text {
		s.cache[path] = &analysis{text: text, info: info}
	}
	s.mu.Unlock()
	return info
}

// findRef: the name at pos in the file at path.
func findRef(info *check.Info, path, text string, pos Position) *check.Ref {
	col := byteCol([]byte(text), pos)
	var best *check.Ref
	for i := range info.Refs {
		r := &info.Refs[i]
		if r.Pos.File != path || r.Pos.Line != pos.Line+1 || col < r.Pos.Col || col > r.Pos.Col+len(r.Name) {
			continue
		}
		if best == nil || (best.Def.Line == 0 && r.Def.Line != 0) {
			best = r
		}
	}
	return best
}

// byteCol: the column (from 1, in bytes) of an LSP position.
func byteCol(text []byte, pos Position) int {
	lines := bytes.Split(text, []byte("\n"))
	if pos.Line >= len(lines) {
		return 1
	}
	l, units, i := lines[pos.Line], 0, 0
	for i < len(l) && units < pos.Character {
		r, size := utf8.DecodeRune(l[i:])
		units += utf16Len([]byte(string(r)))
		i += size
	}
	return i + 1
}

// sameSymbol: every place (uses and declaration) of the thing ref refers to, each place once.
func sameSymbol(info *check.Info, ref *check.Ref) []check.Ref {
	seen := map[diag.Pos]bool{}
	var out []check.Ref
	for _, r := range info.Refs {
		if r.Def == ref.Def && r.Name == ref.Name && !seen[r.Pos] {
			seen[r.Pos] = true
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Pos, out[j].Pos
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
	return out
}

func refRange(overlay map[string][]byte, r *check.Ref) Range {
	text := readFile(r.Pos.File, overlay)
	lines := bytes.Split(text, []byte("\n"))
	if r.Pos.Line < 1 || r.Pos.Line > len(lines) {
		return Range{}
	}
	l := lines[r.Pos.Line-1]
	a := r.Pos.Col - 1
	b := a + len(r.Name)
	if a > len(l) {
		a = len(l)
	}
	if b > len(l) {
		b = len(l)
	}
	return Range{Start: Position{r.Pos.Line - 1, utf16Len(l[:a])}, End: Position{r.Pos.Line - 1, utf16Len(l[:b])}}
}

// renamable: why the name of ref cannot be renamed ("" if it can).
func renamable(ref *check.Ref) string {
	switch {
	case ref == nil:
		return "there is no name here that can be renamed"
	case ref.Def.Line == 0:
		return fmt.Sprintf("'%s' is built in", ref.Name)
	case strings.HasPrefix(ref.Def.File, "std/"):
		return fmt.Sprintf("'%s' belongs to the standard library", ref.Name)
	case ref.Kind == "module":
		return "a module is renamed by renaming its file (or with import name \"path\")"
	}
	return ""
}

var keywords = map[string]bool{"func": true, "var": true, "type": true, "struct": true, "return": true, "switch": true,
	"case": true, "default": true, "true": true, "false": true, "if": true, "else": true, "for": true, "break": true,
	"continue": true, "range": true, "run": true, "select": true, "worker": true, "defer": true, "import": true,
	"private": true, "const": true}

func validName(s string) bool {
	if s == "" || keywords[s] {
		return false
	}
	for i, c := range s {
		if !(c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (i > 0 && c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

// ---------- hover ----------

func (s *Server) hoverText(ref *check.Ref) string {
	var b strings.Builder
	b.WriteString("```cgr\n" + ref.Detail + "\n```")
	if doc := s.docComment(ref.Def); doc != "" {
		b.WriteString("\n\n" + doc)
	}
	if ref.Kind == "module" && ref.Def.Line == 0 {
		b.WriteString("\n\nA module of the standard library: usable without an import.")
	}
	return b.String()
}

// docComment: the comment lines right above a declaration (and a comment at the end of its line).
func (s *Server) docComment(def diag.Pos) string {
	if def.Line == 0 {
		return ""
	}
	text := s.source(def.File)
	if text == nil {
		return ""
	}
	lines := strings.Split(string(text), "\n")
	if def.Line > len(lines) {
		return ""
	}
	var doc []string
	for i := def.Line - 2; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(l, "//") {
			break
		}
		doc = append([]string{strings.TrimSpace(strings.TrimPrefix(l, "//"))}, doc...)
	}
	if i := strings.Index(lines[def.Line-1], "// "); i >= 0 && !strings.Contains(lines[def.Line-1][:i], "\"") {
		doc = append(doc, strings.TrimSpace(lines[def.Line-1][i+3:]))
	}
	return strings.Join(doc, "\n")
}

// source: the text of a file of the program (std/x.cgr: from the standard library).
func (s *Server) source(file string) []byte {
	if strings.HasPrefix(file, "std/") {
		b, ok := std.Read(strings.TrimSuffix(strings.TrimPrefix(file, "std/"), ".cgr"))
		if !ok {
			return nil
		}
		return b
	}
	return readFile(file, s.overlay())
}

// realFile: the path of a file on disk; a module of the standard library is written (read-only) to a directory of
// its own the first time, so the editor can open it. "" if there is no such file.
func (s *Server) realFile(file string) string {
	if !strings.HasPrefix(file, "std/") {
		return file
	}
	b := s.source(file)
	if b == nil {
		return ""
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	p := filepath.Join(dir, "cgr", "std", filepath.FromSlash(strings.TrimPrefix(file, "std/")))
	if old, err := os.ReadFile(p); err != nil || !bytes.Equal(old, b) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.Chmod(p, 0o644)
		if err := os.WriteFile(p, b, 0o444); err != nil {
			return ""
		}
	}
	return p
}

// ---------- completion ----------

// generatedPrefix starts the names of the code cgr GUI Designer generates (gui/gui.cgr): fields such as wgd_state and
// functions such as wgd_strings, which a program does not use itself.
const generatedPrefix = "wgd_"

var completionKinds = map[string]int{"method": 2, "function": 3, "builtin": 3, "field": 5, "variable": 6,
	"interface": 8, "module": 9, "keyword": 14, "constant": 21, "type": 22}

// completion: what can be written at pos. The word at the cursor is replaced by check.Placeholder, and the checker
// reports what it could be there (after a dot: the fields and methods, or what a module offers).
func (s *Server) completion(path, text string, pos Position) any {
	lines := strings.Split(text, "\n")
	if pos.Line >= len(lines) {
		return []any{}
	}
	line := lines[pos.Line]
	col := byteCol([]byte(text), pos) - 1
	if col > len(line) {
		col = len(line)
	}
	start, end := col, col
	for start > 0 && isWordByte(line[start-1]) {
		start--
	}
	for end < len(line) && isWordByte(line[end]) {
		end++
	}
	if start > 0 && strings.Contains(line[:start], "//") { // in a comment
		return []any{}
	}
	for _, variant := range []string{check.Placeholder, check.Placeholder + "()"} {
		if variant != check.Placeholder && end < len(line) && line[end] == '(' {
			break
		}
		lines2 := append([]string{}, lines...)
		lines2[pos.Line] = line[:start] + variant + line[end:]
		o := s.overlay()
		o[path] = []byte(strings.Join(lines2, "\n"))
		info := &check.Info{}
		analysisMu.Lock()
		analyze(path, o, info)
		analysisMu.Unlock()
		if info.Completed {
			items := []any{}
			typed := strings.ToLower(line[start:col])
			for _, m := range info.Completion {
				// Names starting with wgd_ belong to code generated by cgr GUI Designer, not to its user: they are not
				// offered, unless the word being typed starts with wgd.
				if strings.HasPrefix(strings.ToLower(m.Name), generatedPrefix) && !strings.HasPrefix(typed, generatedPrefix[:3]) {
					continue
				}
				kind := completionKinds[m.Kind]
				if kind == 0 {
					kind = 1
				}
				items = append(items, map[string]any{"label": m.Name, "kind": kind, "detail": m.Detail})
			}
			return items
		}
	}
	return []any{}
}

// ---------- document symbols (the outline) ----------

func symbols(text []byte) []any {
	toks, err := lexer.LexFile("", text)
	if err != nil {
		return []any{}
	}
	f, _ := parser.Parse(toks)
	if f == nil {
		return []any{}
	}
	sym := func(name string, kind int, pos diag.Pos, detail string, children []any) map[string]any {
		r := span(text, pos.Line, pos.Col)
		m := map[string]any{"name": name, "kind": kind, "range": r, "selectionRange": r, "detail": detail}
		if children != nil {
			m["children"] = children
		}
		return m
	}
	out := []any{}
	for _, d := range f.Consts {
		out = append(out, sym(d.Name, 14, d.Pos, "", nil))
	}
	for _, sd := range f.Structs {
		if sd.Enum != nil { // an enum: its variants
			var vs []any
			for _, v := range sd.Enum {
				var ps []string
				for _, p := range v.Params {
					ps = append(ps, p.Name+" "+typeName(p.Type))
				}
				detail := ""
				if len(ps) > 0 {
					detail = "(" + strings.Join(ps, ", ") + ")"
				}
				vs = append(vs, sym(v.Name, 22, v.Pos, detail, nil))
			}
			out = append(out, sym(sd.Name, 10, sd.NamePos, "enum", orEmpty(vs)))
			continue
		}
		var fields []any
		for _, fd := range sd.Fields {
			fields = append(fields, sym(fd.Name, 8, fd.Pos, typeName(fd.Type), nil))
		}
		name := sd.Name
		if len(sd.TypeParams) > 0 {
			name += ast.TypeParamsText(sd.TypeParams, sd.Constraints)
		}
		out = append(out, sym(name, 23, sd.NamePos, "struct", orEmpty(fields)))
	}
	for _, id := range f.Ifaces {
		var ms []any
		for _, m := range id.Methods {
			ms = append(ms, sym(m.Name, 6, m.Pos, "", nil))
		}
		out = append(out, sym(id.Name, 11, id.NamePos, "interface", orEmpty(ms)))
	}
	for _, fn := range f.Funcs {
		name, kind := fn.Name, 12
		if fn.Method && len(fn.Params) > 0 {
			name, kind = typeName(fn.Params[0].Type)+"."+fn.Name, 6
		}
		out = append(out, sym(name, kind, fn.NamePos, "", nil))
	}
	return out
}

func typeName(tr *ast.TypeRef) string {
	if tr == nil {
		return ""
	}
	if tr.Module != "" {
		return tr.Module + "." + tr.Name
	}
	if tr.Name == "[]" && len(tr.Args) == 1 {
		return "[]" + typeName(tr.Args[0])
	}
	return tr.Name
}
