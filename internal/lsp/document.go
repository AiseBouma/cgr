package lsp

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"cgr/internal/format"
	"cgr/internal/lexer"
	"cgr/internal/parser"
)

// document answers the requests about a whole document: formatting (cgrc fmt) and the code lenses above the tests of
// a _test.cgr file ("run test", which the editor runs as cgrc test -run '^name$' file).
func (s *Server) document(method string, raw json.RawMessage) (any, error) {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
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
		return nil, nil
	}
	switch method {
	case "textDocument/formatting":
		out, err := format.Source([]byte(text))
		if err != nil || string(out) == text {
			return []any{}, nil // a file with syntax errors stays as it is (the errors are shown already)
		}
		lines := strings.Count(text, "\n") + 1
		return []any{map[string]any{
			"range":   Range{Start: Position{Line: 0, Character: 0}, End: Position{Line: lines, Character: 0}},
			"newText": string(out),
		}}, nil
	case "textDocument/codeLens":
		if !strings.HasSuffix(path, "_test.cgr") {
			return []any{}, nil
		}
		return testLenses(path, []byte(text)), nil
	}
	return nil, nil
}

// testLenses: a "run test" lens above every test function, and "run all tests" above the first one.
func testLenses(path string, text []byte) []any {
	toks, err := lexer.LexFile("", text)
	if err != nil {
		return []any{}
	}
	f, _ := parser.Parse(toks)
	if f == nil {
		return []any{}
	}
	out := []any{}
	first := true
	for _, fn := range f.Funcs {
		n := fn.Name
		if fn.Method || len(n) <= 4 || !strings.HasPrefix(n, "test") || n[4] < 'A' || n[4] > 'Z' {
			continue
		}
		r := span(text, fn.Pos.Line, fn.Pos.Col)
		if first {
			out = append(out, map[string]any{"range": r, "command": map[string]any{
				"title": "▶ run all tests in " + filepath.Base(path), "command": "cgr.runTest", "arguments": []any{path, ""}}})
			first = false
		}
		out = append(out, map[string]any{"range": r, "command": map[string]any{
			"title": "▶ run test", "command": "cgr.runTest", "arguments": []any{path, n}}})
	}
	return out
}
