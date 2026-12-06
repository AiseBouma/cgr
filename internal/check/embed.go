package check

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"cgr/internal/ast"
	"cgr/internal/types"
)

// ---------- embed.file(path), embed.text(path), embed.dir(path) ----------
//
// The compiler reads the files and keeps their contents in the main module (Embeds); the C code gets them as static
// arrays (codegen), and embed.sysBlob(k) makes a []byte of number k. A call becomes the call of a small function made
// from a template: embed.sysBlob(k), string(embed.sysBlob(k)), or a map with one entry per file.

var embedMagic = map[string]bool{"file": true, "text": true, "dir": true}

var embedMagicDetail = map[string]string{
	"file": "func file(path string) []byte", "text": "func text(path string) string", "dir": "func dir(path string) map<string, []byte>",
}

var embedMagicDocs = map[string]string{
	"file": "file gives the contents of the file at path (relative to the source file), read when the program is compiled.",
	"text": "text gives the contents of a UTF-8 text file at path (relative to the source file), read when the program is compiled.",
	"dir": "dir gives every file below the directory at path (relative to the source file) by its name relative to that " +
		"directory, with / (\"index.html\", \"css/app.css\"), except names that start with a dot; read when the program is compiled.",
}

func (c *checker) embedCall(e *ast.Call, name string) *types.Type {
	if len(e.Args) != 1 {
		c.fail(e.Pos, "embed.%s expects 1 argument (a path), got %d", name, len(e.Args))
	}
	markData(e.Args[0])
	c.assignable(types.TString, c.valueTo(e.Args[0], types.TString), e.Args[0])
	lit, ok := e.Args[0].(*ast.StringLit)
	if id, isID := e.Args[0].(*ast.Ident); isID {
		lit, ok = id.Lit.(*ast.StringLit)
	}
	if !ok {
		c.fail(e.Args[0].Position(), "embed.%s: the path must be a string constant (the file is read when the program is compiled)", name)
	}
	rel := string(lit.Value)
	p := rel
	if !filepath.IsAbs(p) {
		p = filepath.Join(filepath.Dir(e.Pos.File), filepath.FromSlash(rel))
	}
	main := c.inst.mainMod
	add := func(data []byte) int {
		main.Embeds = append(main.Embeds, data)
		return len(main.Embeds) - 1
	}
	var src string
	switch name {
	case "file", "text":
		data, err := os.ReadFile(p)
		if err != nil {
			c.fail(e.Args[0].Position(), "embed.%s: cannot read %s: %v", name, rel, unwrapPathErr(err))
		}
		if name == "text" {
			if !utf8.Valid(data) {
				c.fail(e.Args[0].Position(), "embed.text: %s is not UTF-8 text; use embed.file for other data", rel)
			}
			src = fmt.Sprintf("func get() string {\n\treturn string(embed.sysBlob(%d))\n}\n", add(data))
		} else {
			src = fmt.Sprintf("func get() []byte {\n\treturn embed.sysBlob(%d)\n}\n", add(data))
		}
	case "dir":
		st, err := os.Stat(p)
		if err != nil || !st.IsDir() {
			c.fail(e.Args[0].Position(), "embed.dir: %s is not a directory", rel)
		}
		var names []string
		filepath.WalkDir(p, func(f string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if f != p && strings.HasPrefix(d.Name(), ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type().IsRegular() {
				r, _ := filepath.Rel(p, f)
				names = append(names, filepath.ToSlash(r))
			}
			return nil
		})
		sort.Strings(names)
		if len(names) == 0 {
			c.fail(e.Args[0].Position(), "embed.dir: %s contains no files", rel)
		}
		var b strings.Builder
		b.WriteString("func get() map<string, []byte> {\n\tvar m map<string, []byte>\n")
		for _, n := range names {
			data, err := os.ReadFile(filepath.Join(p, filepath.FromSlash(n)))
			if err != nil {
				c.fail(e.Args[0].Position(), "embed.dir: cannot read %s: %v", n, unwrapPathErr(err))
			}
			fmt.Fprintf(&b, "\tm[%s] = embed.sysBlob(%d)\n", cgrString(n), add(data))
		}
		b.WriteString("\treturn m\n}\n")
		src = b.String()
	}
	m := c.instantiate("embedded", src, nil, false, nil)
	fn := scopeOf(m).funcs["get"]
	e.Args = nil
	e.Func = fn
	c.fn.Calls = append(c.fn.Calls, fn)
	return fn.Ret
}

// unwrapPathErr leaves out the path that os.PathError repeats.
func unwrapPathErr(err error) error {
	if pe, ok := err.(*os.PathError); ok {
		return pe.Err
	}
	return err
}

// cgrString writes s as a string literal of cgr.
func cgrString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString("\\n")
		case '\t':
			b.WriteString("\\t")
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
