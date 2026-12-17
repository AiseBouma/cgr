package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// client is the editor side of a session with the server.
type client struct {
	t    *testing.T
	in   io.WriteCloser
	out  *bufio.Reader
	msgs chan map[string]any
	id   int
}

func start(t *testing.T) *client {
	ir, iw := io.Pipe()
	or, ow := io.Pipe()
	go func() {
		Run(ir, ow, io.Discard)
		ow.Close()
	}()
	c := &client{t: t, in: iw, out: bufio.NewReader(or), msgs: make(chan map[string]any, 100)}
	go func() {
		for {
			n := -1
			for {
				line, err := c.out.ReadString('\n')
				if err != nil {
					close(c.msgs)
					return
				}
				line = strings.TrimSpace(line)
				if line == "" {
					break
				}
				fmt.Sscanf(line, "Content-Length: %d", &n)
			}
			b := make([]byte, n)
			io.ReadFull(c.out, b)
			var m map[string]any
			json.Unmarshal(b, &m)
			c.msgs <- m
		}
	}()
	return c
}

func (c *client) send(method string, params any, request bool) {
	m := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
	if request {
		c.id++
		m["id"] = c.id
	}
	b, _ := json.Marshal(m)
	fmt.Fprintf(c.in, "Content-Length: %d\r\n\r\n%s", len(b), b)
}

// next waits for a message for which ok holds (others are skipped).
func (c *client) next(ok func(map[string]any) bool) map[string]any {
	c.t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case m, open := <-c.msgs:
			if !open {
				c.t.Fatal("the server stopped")
			}
			if ok(m) {
				return m
			}
		case <-timeout:
			c.t.Fatal("no answer from the server")
		}
	}
}

// diagnostics waits for the diagnostics of path and returns them as "line:col-line:col message" lines.
func (c *client) diagnostics(path string) []string {
	c.t.Helper()
	m := c.next(func(m map[string]any) bool {
		if m["method"] != "textDocument/publishDiagnostics" {
			return false
		}
		return m["params"].(map[string]any)["uri"] == pathToURI(path)
	})
	var out []string
	for _, d := range m["params"].(map[string]any)["diagnostics"].([]any) {
		d := d.(map[string]any)
		r := d["range"].(map[string]any)
		s, e := r["start"].(map[string]any), r["end"].(map[string]any)
		out = append(out, fmt.Sprintf("%v:%v-%v:%v %v", s["line"], s["character"], e["line"], e["character"], d["message"]))
	}
	return out
}

func TestServer(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.cgr")
	lib := filepath.Join(dir, "lib", "calc.cgr")
	alone := filepath.Join(dir, "lib", "extra.cgr")
	os.MkdirAll(filepath.Dir(lib), 0o755)
	os.WriteFile(main, []byte("import \"lib/calc\"\nfunc main() {\n\tprintln(calc.double(2))\n}\n"), 0o644)
	os.WriteFile(lib, []byte("func double(x int) int {\n\treturn x * 2\n}\n"), 0o644)

	c := start(t)
	c.send("initialize", map[string]any{"processId": nil, "rootUri": pathToURI(dir), "capabilities": map[string]any{}}, true)
	init := c.next(func(m map[string]any) bool { return m["id"] != nil })
	if init["result"].(map[string]any)["capabilities"] == nil {
		t.Fatalf("initialize: %v", init)
	}
	c.send("initialized", map[string]any{}, false)

	// an open file with errors (not saved): the place in UTF-16 columns, the length of the name
	text := "func main() {\n\ts := \"é\" + ondefined\n\tx := missing(1)\n\tprintln(x)\n}\n"
	c.send("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main), "languageId": "cgr", "version": 1, "text": text}}, false)
	got := c.diagnostics(main)
	want := []string{"1:12-1:21 unknown name 'ondefined'", "2:6-2:13 unknown function 'missing'"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("open: got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// a module with an error (open, not saved) is reported in the module, through the program that imports it
	c.send("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main), "version": 2},
		"contentChanges": []any{map[string]any{"text": "import \"lib/calc\"\nfunc main() {\n\tprintln(calc.double(2))\n}\n"}}}, false)
	if got := c.diagnostics(main); len(got) != 0 {
		t.Errorf("fixed: got %v", got)
	}
	// a word that is reserved for a later version of the language, as a name (after a dot it may be used)
	c.send("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main), "version": 3},
		"contentChanges": []any{map[string]any{"text": "func main() {\n\tasync := 1\n\tprintln(async)\n}\n"}}}, false)
	got = c.diagnostics(main)
	for i := 0; i < 3 && len(got) == 0; i++ { // (a check of the version before may still come first)
		got = c.diagnostics(main)
	}
	if len(got) != 1 || !strings.HasPrefix(got[0], "1:1-1:6 'async' is reserved") {
		t.Errorf("reserved word: got %v", got)
	}
	c.send("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main), "version": 4},
		"contentChanges": []any{map[string]any{"text": "import \"lib/calc\"\nfunc main() {\n\tprintln(calc.double(2))\n}\n"}}}, false)
	if got := c.diagnostics(main); len(got) != 0 {
		t.Errorf("fixed again: got %v", got)
	}
	c.send("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": pathToURI(lib), "languageId": "cgr", "version": 1,
		"text": "func double(x int) int {\n\treturn x * \"2\"\n}\n"}}, false)
	if got := c.diagnostics(lib); len(got) != 1 || !strings.Contains(got[0], "1:10-1:11") {
		t.Errorf("module: got %v", got)
	}
	// a module that no program imports: checked on its own (without main), syntax errors too
	c.send("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": pathToURI(alone), "languageId": "cgr", "version": 1,
		"text": "func triple(x int) int {\n\treturn x * 3\n}\nfunc bad( {\n}\n"}}, false)
	if got := c.diagnostics(alone); len(got) != 1 || !strings.Contains(got[0], "3:10-3:11 expected 'name', got '{'") {
		t.Errorf("alone: got %v", got)
	}
	c.send("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": pathToURI(alone), "version": 2},
		"contentChanges": []any{map[string]any{"text": "func triple(x int) int {\n\treturn x * 3\n}\n"}}}, false)
	if got := c.diagnostics(alone); len(got) != 0 {
		t.Errorf("alone fixed: got %v", got)
	}
	// closing clears the diagnostics; an unknown request gets an error; shutdown and exit stop the server
	c.send("textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": pathToURI(lib)}}, false)
	if got := c.diagnostics(lib); len(got) != 0 {
		t.Errorf("close: got %v", got)
	}
	c.send("textDocument/formatting", map[string]any{}, true)
	if m := c.next(func(m map[string]any) bool { return m["id"] != nil }); m["error"] == nil {
		t.Errorf("formatting: expected an error, got %v", m)
	}
	c.send("shutdown", nil, true)
	c.next(func(m map[string]any) bool { return m["id"] != nil })
	c.send("exit", nil, false)
	select {
	case _, open := <-c.msgs:
		for open {
			_, open = <-c.msgs
		}
	case <-time.After(5 * time.Second):
		t.Error("the server did not stop")
	}
}

// Hover, definition, references, highlights, rename, completion and the outline, in a program with a module.
func TestFeatures(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.cgr")
	lib := filepath.Join(dir, "lib", "shapes.cgr")
	os.MkdirAll(filepath.Dir(lib), 0o755)
	mainText := `import "lib/shapes"

// MAX is the largest size.
const MAX = 10

type Box struct {
	w, h int
	tags []string
}

// area gives the area of b.
func (b Box) area() int {
	return b.w * b.h
}

func grow(b Box, by int) Box {
	return Box{w: b.w + by, h: b.h}
}

func main() {
	b := Box{w: 2, h: 3}
	b = grow(b, MAX)
	println(b.area(), b.tags.len(), shapes.circle(2.0), math.PI)
	var c shapes.Circle = shapes.Circle{r: 1.0}
	println(c.r)
}
`
	libText := "type Circle struct {\n\tr float\n}\n\n// circle is the area of a circle with radius r.\nfunc circle(r float) float {\n\treturn math.PI * r * r\n}\n"
	os.WriteFile(main, []byte(mainText), 0o644)
	os.WriteFile(lib, []byte(libText), 0o644)

	c := start(t)
	c.send("initialize", map[string]any{"processId": nil, "capabilities": map[string]any{}}, true)
	init := c.next(func(m map[string]any) bool { return m["id"] != nil })
	caps := init["result"].(map[string]any)["capabilities"].(map[string]any)
	for _, k := range []string{"hoverProvider", "definitionProvider", "referencesProvider", "renameProvider", "completionProvider", "documentSymbolProvider"} {
		if caps[k] == nil {
			t.Errorf("capability %s is missing", k)
		}
	}
	c.send("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main), "languageId": "cgr", "version": 1, "text": mainText}}, false)
	if got := c.diagnostics(main); len(got) != 0 {
		t.Fatalf("errors: %v", got)
	}
	// request sends a request about the position of the n-th occurrence of word in the main file
	request := func(method, word string, n int, extra map[string]any) map[string]any {
		t.Helper()
		lines := strings.Split(mainText, "\n")
		for i, l := range lines {
			for off := 0; ; {
				k := strings.Index(l[off:], word)
				if k < 0 {
					break
				}
				if n--; n == 0 {
					p := map[string]any{"textDocument": map[string]any{"uri": pathToURI(main)},
						"position": map[string]any{"line": i, "character": utf16Len([]byte(l[:off+k])) + 1}}
					for k, v := range extra {
						p[k] = v
					}
					c.send(method, p, true)
					id := float64(c.id)
					return c.next(func(m map[string]any) bool { return m["id"] == id })
				}
				off += k + 1
			}
		}
		t.Fatalf("%q not found", word)
		return nil
	}
	hover := func(word string, n int) string {
		r := request("textDocument/hover", word, n, nil)["result"]
		if r == nil {
			return ""
		}
		return r.(map[string]any)["contents"].(map[string]any)["value"].(string)
	}
	for _, h := range []struct {
		word string
		n    int
		want []string
	}{
		{"grow(b, MAX)", 1, []string{"func grow(b Box, by int) Box"}},
		{"MAX)", 1, []string{"const MAX = 10", "MAX is the largest size."}},
		{"area()", 1, []string{"func (b Box) area() int", "area gives the area of b."}},
		{"circle(2.0)", 1, []string{"func circle(r float) float", "circle is the area of a circle with radius r."}},
		{"PI", 1, []string{"const PI = 3.141592653589793"}},
		{"tags.len", 1, []string{"tags []string (field of Box)"}},
		{"len()", 1, []string{"[]string.len() int"}},
		{"shapes.circle", 1, []string{"module shapes (\"lib/shapes\", the project)"}},
		{"b := Box", 1, []string{"b Box"}},
		{"Circle{", 1, []string{"type Circle struct {\n\tr float\n}"}},
	} {
		got := hover(h.word, h.n)
		for _, w := range h.want {
			if !strings.Contains(got, w) {
				t.Errorf("hover %q: got %q, want %q", h.word, got, w)
			}
		}
	}
	// definition: in the same file, in a module, in the standard library (written to a file of its own)
	def := func(word string, n int) (string, float64) {
		r := request("textDocument/definition", word, n, nil)["result"]
		if r == nil {
			return "", -1
		}
		loc := r.(map[string]any)
		path, _ := uriToPath(loc["uri"].(string))
		return path, loc["range"].(map[string]any)["start"].(map[string]any)["line"].(float64)
	}
	if p, l := def("grow(b, MAX)", 1); p != main || l != 15 {
		t.Errorf("definition grow: %s %v", p, l)
	}
	if p, l := def("circle(2.0)", 1); p != lib || l != 5 {
		t.Errorf("definition circle: %s %v", p, l)
	}
	if p, _ := def("PI", 1); !strings.HasSuffix(p, filepath.Join("std", "math.cgr")) {
		t.Errorf("definition PI: %s", p)
	} else if b, err := os.ReadFile(p); err != nil || !strings.Contains(string(b), "const PI") {
		t.Errorf("std file %s: %v", p, err)
	}
	// references and rename: the field w (also in the literal Box{w: ...}), the variable b of main
	refs := request("textDocument/references", "w: 2", 1, map[string]any{"context": map[string]any{"includeDeclaration": true}})["result"].([]any)
	if len(refs) != 5 { // the declaration, b.w (area), Box{w:, b.w (grow), Box{w: (main)
		t.Errorf("references of w: %d: %v", len(refs), refs)
	}
	edit := request("textDocument/rename", "b := Box", 1, map[string]any{"newName": "box"})["result"].(map[string]any)
	edits := edit["changes"].(map[string]any)[pathToURI(main)].([]any)
	if len(edits) != 5 { // b :=, b =, grow(b, b.area, b.tags (and not the other b's)
		var lines []string
		for _, e := range edits {
			lines = append(lines, fmt.Sprint(e.(map[string]any)["range"]))
		}
		t.Errorf("rename b: %d edits\n%s", len(edits), strings.Join(lines, "\n"))
	}
	edit = request("textDocument/rename", "r: 1.0", 1, map[string]any{"newName": "radius"})["result"].(map[string]any)
	if ch := edit["changes"].(map[string]any); len(ch[pathToURI(main)].([]any)) != 2 || len(ch[pathToURI(lib)].([]any)) != 1 {
		t.Errorf("rename r: %v", ch)
	}
	if r := request("textDocument/rename", "PI", 1, map[string]any{"newName": "X"}); r["error"] == nil {
		t.Errorf("renaming PI should not be possible: %v", r)
	}
	if r := request("textDocument/rename", "grow(b, MAX)", 1, map[string]any{"newName": "for"}); r["error"] == nil {
		t.Errorf("renaming to a keyword should not be possible: %v", r)
	}
	hl := request("textDocument/documentHighlight", "MAX)", 1, nil)["result"].([]any)
	if len(hl) != 2 {
		t.Errorf("highlights of MAX: %v", hl)
	}

	// completion: after "b." (fields and methods), after "shapes." (what the module offers), and a name on its own
	complete := func(text string, line, char int) []string {
		t.Helper()
		c.send("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main), "version": 2},
			"contentChanges": []any{map[string]any{"text": text}}}, false)
		c.send("textDocument/completion", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main)},
			"position": map[string]any{"line": line, "character": char}}, true)
		id := float64(c.id)
		var names []string
		for _, it := range c.next(func(m map[string]any) bool { return m["id"] == id })["result"].([]any) {
			names = append(names, it.(map[string]any)["label"].(string))
		}
		return names
	}
	withLine := func(s string) (string, int) {
		lines := strings.Split(mainText, "\n")
		at := len(lines) - 3 // before the last "}"
		lines = append(lines[:at+1], append([]string{"\t" + s}, lines[at+1:]...)...)
		return strings.Join(lines, "\n"), at + 1
	}
	text, line := withLine("b.")
	if got := strings.Join(complete(text, line, 3), " "); got != "area clone copy h tags w" {
		t.Errorf("complete b.: %s", got)
	}
	text, line = withLine("b.ta")
	if got := strings.Join(complete(text, line, 5), " "); got != "area clone copy h tags w" {
		t.Errorf("complete b.ta: %s", got)
	}
	text, line = withLine("shapes.")
	if got := strings.Join(complete(text, line, 8), " "); got != "Circle circle" {
		t.Errorf("complete shapes.: %s", got)
	}
	text, line = withLine("b.tags.")
	if got := strings.Join(complete(text, line, 8), " "); got != "append clone contains copy count equals index join len max min pop reverse shuffle size sort sum toSet truncate unique" {
		t.Errorf("complete b.tags.: %s", got)
	}
	text, line = withLine("gr")
	got := " " + strings.Join(complete(text, line, 3), " ") + " "
	for _, w := range []string{"b", "c", "grow", "MAX", "Box", "shapes", "math", "println", "for"} {
		if !strings.Contains(got, " "+w+" ") {
			t.Errorf("complete a name: %s is missing in%s", w, got)
		}
	}

	// the outline
	c.send("textDocument/documentSymbol", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main)}}, true)
	id := float64(c.id)
	var names []string
	for _, s := range c.next(func(m map[string]any) bool { return m["id"] == id })["result"].([]any) {
		names = append(names, s.(map[string]any)["name"].(string))
	}
	if strings.Join(names, " ") != "MAX Box Box.area grow main" {
		t.Errorf("symbols: %v", names)
	}
}

// TestLetForms: hover, rename and completion on the names of `if x := e {`, `x := e else {` and `for x := e {`.
func TestLetForms(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.cgr")
	text := `type P struct {
	x, y int
}

func find(ps map<string, P>, k string) Result<P, string> {
	p := ps.get(k) else {
		return Err("no " + k)
	}
	return Ok(p)
}

func main() {
	ps := map<string, P>{"a": P{x: 1}}
	if found := ps.get("a") {
		println(found.x)
	} else {
		println("none")
	}
	if q := find(ps, "b") {
		println(q.y)
	} else problem {
		println(problem)
	}
	for item := ps.get("a") {
		println(item.x)
		break
	}
}
`
	os.WriteFile(main, []byte(text), 0o644)
	c := start(t)
	c.send("initialize", map[string]any{"processId": nil, "capabilities": map[string]any{}}, true)
	c.next(func(m map[string]any) bool { return m["id"] != nil })
	c.send("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main), "languageId": "cgr", "version": 1, "text": text}}, false)
	if got := c.diagnostics(main); len(got) != 0 {
		t.Fatalf("errors: %v", got)
	}
	request := func(method, word string, extra map[string]any) map[string]any {
		t.Helper()
		for i, l := range strings.Split(text, "\n") {
			if k := strings.Index(l, word); k >= 0 {
				p := map[string]any{"textDocument": map[string]any{"uri": pathToURI(main)},
					"position": map[string]any{"line": i, "character": utf16Len([]byte(l[:k])) + 1}}
				for k, v := range extra {
					p[k] = v
				}
				c.send(method, p, true)
				id := float64(c.id)
				return c.next(func(m map[string]any) bool { return m["id"] == id })
			}
		}
		t.Fatalf("%q not found", word)
		return nil
	}
	hover := func(word string) string {
		r := request("textDocument/hover", word, nil)["result"]
		if r == nil {
			return ""
		}
		return r.(map[string]any)["contents"].(map[string]any)["value"].(string)
	}
	for word, want := range map[string]string{
		"p := ps":   "p P",
		"found := ": "found P",
		"found.x":   "found P",
		"q := find": "q P",
		"problem {": "problem string",
		"item := ":  "item P",
		"item.x":    "item P",
	} {
		if got := hover(word); !strings.Contains(got, want) {
			t.Errorf("hover %q: got %q, want %q", word, got, want)
		}
	}
	if got := hover("problem)"); !strings.Contains(got, "problem string") {
		t.Errorf("hover problem): %q", got)
	}
	edit := request("textDocument/rename", "found := ", map[string]any{"newName": "hit"})["result"].(map[string]any)
	if edits := edit["changes"].(map[string]any)[pathToURI(main)].([]any); len(edits) != 2 {
		t.Errorf("rename found: %d edits", len(edits))
	}
	edit = request("textDocument/rename", "p := ps", map[string]any{"newName": "pt"})["result"].(map[string]any)
	if edits := edit["changes"].(map[string]any)[pathToURI(main)].([]any); len(edits) != 2 {
		t.Errorf("rename p: %d edits", len(edits))
	}
}

// Format Document (the same as cgrc fmt) and the "run test" lenses of a _test.cgr file.
func TestFormattingAndLenses(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "calc_test.cgr")
	text := "func add(a,b int) int {\nreturn a+b\n}\n\nfunc testAdd(t testing.T) {\nif add(1,2)!=3 {\nt.error(\"bad\")\n}\n}\n\nfunc testOther(t testing.T) {\n}\n"
	c := start(t)
	c.send("initialize", map[string]any{"processId": nil, "capabilities": map[string]any{}}, true)
	init := c.next(func(m map[string]any) bool { return m["id"] != nil })
	caps := init["result"].(map[string]any)["capabilities"].(map[string]any)
	if caps["documentFormattingProvider"] != true || caps["codeLensProvider"] == nil {
		t.Fatalf("capabilities: %v", caps)
	}
	c.send("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": pathToURI(file), "languageId": "cgr", "version": 1, "text": text}}, false)
	req := func(method string) any {
		c.send(method, map[string]any{"textDocument": map[string]any{"uri": pathToURI(file)}, "options": map[string]any{"tabSize": 4, "insertSpaces": false}}, true)
		id := float64(c.id)
		return c.next(func(m map[string]any) bool { return m["id"] == id })["result"]
	}
	edits := req("textDocument/formatting").([]any)
	if len(edits) != 1 {
		t.Fatalf("formatting: %v", edits)
	}
	want := "func add(a, b int) int {\n\treturn a + b\n}\n\nfunc testAdd(t testing.T) {\n\tif add(1, 2) != 3 {\n\t\tt.error(\"bad\")\n\t}\n}\n\nfunc testOther(t testing.T) {\n}\n"
	if got := edits[0].(map[string]any)["newText"]; got != want {
		t.Errorf("formatting:\n%s", got)
	}
	var titles []string
	for _, l := range req("textDocument/codeLens").([]any) {
		cmd := l.(map[string]any)["command"].(map[string]any)
		titles = append(titles, fmt.Sprintf("%s %v", cmd["title"], cmd["arguments"].([]any)[1]))
	}
	if strings.Join(titles, "|") != "▶ run all tests in calc_test.cgr |▶ run test testAdd|▶ run test testOther" {
		t.Errorf("lenses: %v", titles)
	}
	// a file with a syntax error is not changed
	c.send("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": pathToURI(file), "version": 2},
		"contentChanges": []any{map[string]any{"text": "func main() { x := }\n"}}}, false)
	if edits := req("textDocument/formatting").([]any); len(edits) != 0 {
		t.Errorf("formatting a syntax error: %v", edits)
	}
}

// Enums: hover on a variant, definition, rename (of the variant in the declaration, the values and the cases), and the outline.
func TestEnums(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.cgr")
	text := `type Shape enum {
	Circle(r float)
	Empty
}

func area(s Shape) float {
	switch s {
	case Circle(r):
		return r * r
	case Empty:
		return 0.0
	}
}

func main() {
	println(area(Shape.Circle(2.0)), area(Shape.Empty))
}
`
	os.WriteFile(main, []byte(text), 0o644)
	c := start(t)
	c.send("initialize", map[string]any{"processId": nil, "capabilities": map[string]any{}}, true)
	c.next(func(m map[string]any) bool { return m["id"] != nil })
	c.send("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main), "languageId": "cgr", "version": 1, "text": text}}, false)
	if got := c.diagnostics(main); len(got) != 0 {
		t.Fatalf("errors: %v", got)
	}
	request := func(method, word string, extra map[string]any) map[string]any {
		t.Helper()
		for i, l := range strings.Split(text, "\n") {
			if k := strings.Index(l, word); k >= 0 {
				p := map[string]any{"textDocument": map[string]any{"uri": pathToURI(main)},
					"position": map[string]any{"line": i, "character": utf16Len([]byte(l[:k])) + 1}}
				for k, v := range extra {
					p[k] = v
				}
				c.send(method, p, true)
				id := float64(c.id)
				return c.next(func(m map[string]any) bool { return m["id"] == id })
			}
		}
		t.Fatalf("%q not found", word)
		return nil
	}
	hover := request("textDocument/hover", "Circle(2.0)", nil)["result"].(map[string]any)["contents"].(map[string]any)["value"].(string)
	if !strings.Contains(hover, "Shape.Circle(r float)") {
		t.Errorf("hover: %q", hover)
	}
	loc := request("textDocument/definition", "Circle(2.0)", nil)["result"].(map[string]any)
	if line := loc["range"].(map[string]any)["start"].(map[string]any)["line"].(float64); line != 1 {
		t.Errorf("definition: line %v", line)
	}
	edit := request("textDocument/rename", "Circle(2.0)", map[string]any{"newName": "Round"})["result"].(map[string]any)
	if edits := edit["changes"].(map[string]any)[pathToURI(main)].([]any); len(edits) != 3 {
		t.Errorf("rename Circle: %d edits", len(edits))
	}
	c.send("textDocument/documentSymbol", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main)}}, true)
	id := float64(c.id)
	syms := c.next(func(m map[string]any) bool { return m["id"] == id })["result"].([]any)
	first := syms[0].(map[string]any)
	if first["name"] != "Shape" || len(first["children"].([]any)) != 2 {
		t.Errorf("outline: %v", first)
	}
}

// A file of a folder module that uses what another file of the folder declares (as gui/handlers.cgr uses GUI of
// gui/gui.cgr) is checked as part of the program, not on its own.
func TestFolderModuleFile(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, text string) string {
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		return p
	}
	write("main.cgr", "import \"gui\"\nfunc main() {\n\tg := gui.new()\n\tprintln(g.click())\n}\n")
	write("gui/gui.cgr", "type GUI struct {\n\tn int\n}\n\nfunc new() GUI {\n\treturn GUI{n: 1}\n}\n")
	handlers := write("gui/handlers.cgr", "func (g GUI) click() int {\n\treturn g.n + 1\n}\n")
	got := analyze(handlers, map[string][]byte{}, nil)
	for file, ds := range got {
		for _, d := range ds {
			t.Errorf("%s: %d:%d %s", filepath.Base(file), d.Range.Start.Line, d.Range.Start.Character, d.Message)
		}
	}
	// An error in it is still reported in it.
	os.WriteFile(handlers, []byte("func (g GUI) click() int {\n\treturn g.missing\n}\n"), 0o644)
	got = analyze(handlers, map[string][]byte{}, nil)
	if len(got[handlers]) != 1 || !strings.Contains(got[handlers][0].Message, "missing") {
		t.Errorf("error in handlers.cgr: %v", got)
	}
}

// Completion leaves out the names of code generated by cgr GUI Designer (wgd_...), unless they are being typed.
func TestCompletionHidesGenerated(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.cgr")
	text := "type Item struct {\n\twgd_name string\n\tsize     int\n}\n\nfunc (i Item) wgd_raw() int {\n\treturn 1\n}\n\nfunc main() {\n\ti := Item{}\n\ti.\n}\n"
	os.WriteFile(main, []byte(text), 0o644)
	c := start(t)
	c.send("initialize", map[string]any{"processId": nil, "rootUri": pathToURI(dir), "capabilities": map[string]any{}}, true)
	c.next(func(m map[string]any) bool { return m["id"] != nil })
	c.send("initialized", map[string]any{}, false)
	c.send("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main), "languageId": "cgr", "version": 1, "text": text}}, false)
	complete := func(text string, char int) string {
		c.send("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main), "version": 2},
			"contentChanges": []any{map[string]any{"text": text}}}, false)
		c.send("textDocument/completion", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main)},
			"position": map[string]any{"line": 11, "character": char}}, true)
		id := float64(c.id)
		var names []string
		for _, it := range c.next(func(m map[string]any) bool { return m["id"] == id })["result"].([]any) {
			names = append(names, it.(map[string]any)["label"].(string))
		}
		return strings.Join(names, " ")
	}
	if got := complete(text, 3); got != "clone copy size" {
		t.Errorf("i.: %s", got)
	}
	typed := strings.Replace(text, "\ti.\n", "\ti.wgd\n", 1)
	if got := complete(typed, 6); got != "clone copy size wgd_name wgd_raw" { // (the editor keeps those that match)
		t.Errorf("i.wgd: %s", got)
	}
}

// The members of a set: its methods (also sorted and sort from the module slices), not the fields of the template.
func TestCompletionSet(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.cgr")
	text := "func main() {\n\ts := set<int>{1, 2}\n\ts.\n}\n"
	os.WriteFile(main, []byte(text), 0o644)
	c := start(t)
	c.send("initialize", map[string]any{"processId": nil, "rootUri": pathToURI(dir), "capabilities": map[string]any{}}, true)
	c.next(func(m map[string]any) bool { return m["id"] != nil })
	c.send("initialized", map[string]any{}, false)
	c.send("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main), "languageId": "cgr", "version": 1, "text": text}}, false)
	c.send("textDocument/completion", map[string]any{"textDocument": map[string]any{"uri": pathToURI(main)},
		"position": map[string]any{"line": 2, "character": 3}}, true)
	id := float64(c.id)
	var names []string
	for _, it := range c.next(func(m map[string]any) bool { return m["id"] == id })["result"].([]any) {
		names = append(names, it.(map[string]any)["label"].(string))
	}
	got := strings.Join(names, " ")
	want := "add addAll clear clone copy delete difference equals has intersect isSubset len sort sorted union values"
	if got != want {
		t.Errorf("s.: %s", got)
	}
}
