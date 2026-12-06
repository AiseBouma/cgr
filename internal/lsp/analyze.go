package lsp

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"cgr/internal/check"
	"cgr/internal/diag"
	"cgr/internal/load"
)

// Position and Range are as in LSP: lines from 0, columns in UTF-16 code units from 0.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Diagnostic is an error (Severity 1) or warning (2) at a range of a file.
type Diagnostic struct {
	Range    Range  `json:"range"`
	Severity int    `json:"severity"`
	Source   string `json:"source"`
	Message  string `json:"message"`
}

var mainFunc = regexp.MustCompile(`(?m)^func\s+main\s*\(`)

// projectRoot is the project directory of a file: the nearest directory upwards with a main.cgr (imports are paths
// from there), otherwise the directory of the file itself.
func projectRoot(path string, overlay map[string][]byte) string {
	for dir := filepath.Dir(path); ; {
		m := filepath.Join(dir, "main.cgr")
		if _, ok := overlay[m]; ok || fileExists(m) {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return filepath.Dir(path)
		}
		dir = up
	}
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// analyze checks the file at path and returns the diagnostics per file. A file with a function main is checked as a
// program. Another file in a project with a main.cgr is checked as part of that program (so errors in its use show
// too); if the program does not import it (yet), or there is no main.cgr, it is checked as a module on its own.
// The names of the program (info) are collected too, for hover, definition, references, rename and completion.
func analyze(path string, overlay map[string][]byte, info *check.Info) map[string][]Diagnostic {
	out := map[string][]Diagnostic{}
	text := readFile(path, overlay)
	root := projectRoot(path, overlay)
	if mainFunc.Match(text) {
		run(path, root, false, overlay, out, info)
		return out
	}
	entry := filepath.Join(root, "main.cgr")
	if entry != path && (fileExists(entry) || overlay[entry] != nil) {
		loaded := run(entry, root, false, overlay, out, info)
		if loaded[path] {
			return out
		}
	}
	run(path, root, true, overlay, out, info)
	return out
}

// run checks the program (or with library a module on its own) with entry as its main file and adds the errors to out.
// The result is the set of project files it read (nil if the syntax was wrong).
func run(entry, root string, library bool, overlay map[string][]byte, out map[string][]Diagnostic, info *check.Info) (loaded map[string]bool) {
	defer func() {
		if r := recover(); r != nil {
			add(out, overlay, entry, &diag.Error{Pos: diag.Pos{File: entry, Line: 1, Col: 1},
				Msg: fmt.Sprintf("internal error of the compiler: %v", r)})
		}
	}()
	mods, err := load.SourceWith(entry, readFile(entry, overlay), root, overlay)
	if err == nil {
		loaded = map[string]bool{}
		for _, m := range mods {
			if !m.Std {
				loaded[m.File.Name] = true
				for _, f := range m.Parts {
					loaded[f] = true
				}
			}
		}
		if info == nil {
			info = &check.Info{}
		}
		_, err = check.CheckInfo(mods, library, info)
	}
	switch e := err.(type) {
	case nil:
	case *diag.List:
		for _, x := range e.Errs {
			add(out, overlay, entry, x)
		}
		if e.TooMany {
			last := e.Errs[len(e.Errs)-1]
			add(out, overlay, entry, &diag.Error{Pos: last.Pos, Msg: fmt.Sprintf("too many errors: the compiler stopped after %d", diag.MaxErrors)})
		}
	case *diag.Error:
		add(out, overlay, entry, e)
	default: // an error without a place (a file that cannot be read, ...)
		add(out, overlay, entry, &diag.Error{Pos: diag.Pos{File: entry, Line: 1, Col: 1}, Msg: err.Error()})
	}
	return loaded
}

// add converts an error of the compiler into a diagnostic of its file. Errors in the standard library (which can only
// be internal) are shown at the start of the file that was checked.
func add(out map[string][]Diagnostic, overlay map[string][]byte, entry string, e *diag.Error) {
	file, line, col := e.Pos.File, e.Pos.Line, e.Pos.Col
	if file == "" || strings.HasPrefix(file, "std/") || !filepath.IsAbs(file) {
		if file != "" && !filepath.IsAbs(file) && !strings.HasPrefix(file, "std/") {
			file, _ = filepath.Abs(file)
		} else {
			file, line, col = entry, 1, 1
		}
	}
	if line < 1 {
		line = 1
	}
	if col < 1 {
		col = 1
	}
	out[file] = append(out[file], Diagnostic{Range: span(readFile(file, overlay), line, col), Severity: 1, Source: "cgr", Message: e.Msg})
}

// span is the range of an error at line and col (from 1, col in bytes as the lexer counts): the word (a name or number)
// that starts there, otherwise one character.
func span(text []byte, line, col int) Range {
	lines := bytes.Split(text, []byte("\n"))
	if line > len(lines) {
		return Range{Start: Position{Line: line - 1}, End: Position{Line: line - 1}}
	}
	l := bytes.TrimSuffix(lines[line-1], []byte("\r"))
	start := col - 1
	if start > len(l) {
		start = len(l)
	}
	end := start
	for end < len(l) && isWordByte(l[end]) {
		end++
	}
	if end == start && end < len(l) {
		_, size := utf8.DecodeRune(l[end:])
		end += size
	}
	return Range{Start: Position{line - 1, utf16Len(l[:start])}, End: Position{line - 1, utf16Len(l[:end])}}
}

func isWordByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// utf16Len: the number of UTF-16 code units in b (LSP counts columns that way).
func utf16Len(b []byte) int {
	n := 0
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		b = b[size:]
		n += len(utf16.Encode([]rune{r}))
	}
	return n
}
