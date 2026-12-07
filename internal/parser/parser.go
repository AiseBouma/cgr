// Package parser builds a syntax tree from the tokens by recursive descent.
package parser

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/lexer"
)

type parser struct {
	toks []lexer.Token
	p    int
	// undo: while trying to read type arguments (typeArgs), the tokens closeAngle changed, to put them back.
	undo []undoTok
	// exprLev < 0 in the header of if/for: there Name{...} is not a struct literal (as in Go),
	// unless it is in parentheses.
	exprLev int
	// errs: the errors found so far. After an error the parser skips to the next statement or declaration and goes
	// on, so that one run reports several errors (see recover).
	errs diag.List
	// ntmp numbers the hidden variables of x, y := e1, e2 (#m1, #m2, ...).
	ntmp int
}

// Parse reads a file. On errors it still returns the part it could read, with all errors (at most diag.MaxErrors) as a
// *diag.List.
func Parse(toks []lexer.Token) (f *ast.File, err error) {
	p := &parser{toks: toks}
	f = &ast.File{}
	defer diag.RecoverList(&p.errs, &err)
	p.file(f)
	return f, p.errs.Err()
}

// recover runs f (reading one statement or declaration from token start on). On an error it records it and skips to
// the end of that statement: the next ';' or '}' outside the braces that were opened since start (skipping a '}' only
// if it was opened since then), or for a declaration (top) the next type, func or const at the start of a line.
// It reports whether f went well.
func (p *parser) recover(start int, top bool, f func()) (ok bool) {
	lev := p.exprLev
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		e, isErr := r.(*diag.Error)
		if !isErr {
			panic(r)
		}
		p.errs.Add(e)
		ok = false
		p.exprLev = lev
		p.undo = nil
		if top {
			for {
				t := p.tok()
				if t.Kind == lexer.EOF || (t.Pos.Col == 1 && p.p > start &&
					(t.Kind == lexer.FUNC || t.Kind == lexer.TYPE || t.Kind == lexer.CONST || t.Kind == lexer.PRIVATE ||
						(t.Kind == lexer.IDENT && t.Text == "extern"))) {
					return
				}
				p.next()
			}
		}
		depth := 0 // braces opened since start that are still open
		for i := start; i < p.p; i++ {
			switch p.toks[i].Kind {
			case lexer.LBRACE:
				depth++
			case lexer.RBRACE:
				depth--
			}
		}
		for {
			switch p.tok().Kind {
			case lexer.EOF:
				return
			case lexer.LBRACE:
				depth++
			case lexer.RBRACE:
				if depth <= 0 {
					return
				}
				depth--
			case lexer.SEMI:
				if depth <= 0 {
					p.next()
					return
				}
			}
			p.next()
		}
	}()
	f()
	return true
}

func (p *parser) tok() lexer.Token { return p.toks[p.p] }

// literalAhead: in the header of if/for/switch, is the { a struct literal after all? Yes for T{} followed by a block
// or an operator that compares (T{} {, T{} == x), and for T{name: ...} (a block cannot start with name:, as cgr has no
// labels). P{1, 2} still needs parentheses there: {a, b could start a statement.
func (p *parser) literalAhead() bool {
	switch p.peekKind(1) {
	case lexer.RBRACE:
		switch p.peekKind(2) {
		case lexer.LBRACE, lexer.EQL, lexer.NEQ, lexer.LAND, lexer.LOR:
			return true
		}
	case lexer.IDENT:
		return p.peekKind(2) == lexer.COLON
	}
	return false
}

func (p *parser) peekKind(off int) lexer.Kind {
	if p.p+off < len(p.toks) {
		return p.toks[p.p+off].Kind
	}
	return lexer.EOF
}

func (p *parser) next() lexer.Token {
	t := p.toks[p.p]
	if t.Kind != lexer.EOF {
		p.p++
	}
	return t
}

func (p *parser) accept(k lexer.Kind) bool {
	if p.tok().Kind == k {
		p.next()
		return true
	}
	return false
}

func (p *parser) expect(k lexer.Kind) lexer.Token {
	t := p.tok()
	if t.Kind != k {
		panic(diag.Errorf(t.Pos, "expected '%s', got %s", k, t.Describe()))
	}
	return p.next()
}

func (p *parser) fail(format string, args ...any) {
	panic(diag.Errorf(p.tok().Pos, format, args...))
}

func (p *parser) failAt(pos diag.Pos, format string, args ...any) {
	panic(diag.Errorf(pos, format, args...))
}

// ---------- Declarations ----------

func (p *parser) file(f *ast.File) {
	for p.accept(lexer.SEMI) {
	}
	for p.tok().Kind == lexer.IMPORT { // imports come first
		f.Imports = append(f.Imports, p.importDecl())
		for p.accept(lexer.SEMI) {
		}
	}
	for {
		for p.accept(lexer.SEMI) {
		}
		if p.tok().Kind == lexer.EOF {
			return
		}
		p.recover(p.p, true, func() { p.topDecl(f) })
	}
}

// topDecl reads one declaration at the top of a file.
func (p *parser) topDecl(f *ast.File) {
	{
		private := p.accept(lexer.PRIVATE)
		switch p.tok().Kind {
		case lexer.EOF:
			if private {
				p.fail("private must be followed by func or type")
			}
			return
		case lexer.CONST:
			for _, d := range p.constDecl() {
				d.Private = private
				f.Consts = append(f.Consts, d)
			}
		case lexer.TYPE:
			isEnum := p.peekKind(2) == lexer.IDENT && p.toks[p.p+2].Text == "enum"
			if p.peekKind(2) == lexer.LSS { // type E<T> enum { ... }
				for k := p.p + 3; k < len(p.toks) && p.toks[k].Kind != lexer.SEMI && p.toks[k].Kind != lexer.LBRACE; k++ {
					if p.toks[k].Kind == lexer.IDENT && p.toks[k].Text == "enum" && (p.toks[k-1].Kind == lexer.GTR || p.toks[k-1].Kind == lexer.SHR) {
						isEnum = true
					}
				}
			}
			if isEnum {
				sd := p.enumDecl()
				sd.Private = private
				f.Structs = append(f.Structs, sd)
				break
			}
			if p.peekKind(2) == lexer.IDENT && p.toks[p.p+2].Text == "interface" {
				id := p.interfaceDecl()
				id.Private = private
				f.Ifaces = append(f.Ifaces, id)
				break
			}
			sd := p.structDecl()
			sd.Private = private
			f.Structs = append(f.Structs, sd)
		case lexer.FUNC:
			fd := p.funcDecl()
			fd.Private = private
			f.Funcs = append(f.Funcs, fd)
		case lexer.IMPORT:
			p.fail("imports must be at the top of the file, before the types and functions")
		default:
			if t := p.tok(); t.Kind == lexer.IDENT && t.Text == "extern" && !private &&
				(p.peekKind(1) == lexer.STRING || p.peekKind(1) == lexer.LBRACE) {
				p.externDecl(f)
				break
			}
			p.fail("expected 'type', 'func' or 'const', got %s", p.tok().Describe())
		}
	}
}

// externDecl reads a block with the functions and types of a C library:
//
//	extern "lib" {
//	    header "x.h"
//	    link "-lfoo"          (options for the linker; also cflags "..." for the compiler)
//	    source "helper.c"     (a C file next to the module, compiled with the program)
//	    type T handle "t *" free "t_free"
//	    func f(a int, s string) int = "c_name" free "c_free"
//	}
func (p *parser) externDecl(f *ast.File) {
	pos := p.next().Pos
	ext := &ast.Extern{Pos: pos, Dir: filepath.Dir(pos.File)}
	if abs, err := filepath.Abs(ext.Dir); err == nil {
		ext.Dir = abs
	}
	if t := p.tok(); t.Kind == lexer.STRING {
		p.next()
		ext.Lib = t.Text
	}
	p.expect(lexer.LBRACE)
	str := func(what string) string {
		t := p.tok()
		if t.Kind != lexer.STRING {
			p.fail("%s must be followed by a string in quotes", what)
		}
		p.next()
		return t.Text
	}
	for p.tok().Kind != lexer.RBRACE {
		if p.accept(lexer.SEMI) {
			continue
		}
		if p.tok().Kind == lexer.EOF {
			p.fail("the extern block has no closing }")
		}
		start := p.p
		p.recover(start, false, func() {
			private := p.accept(lexer.PRIVATE)
			t := p.tok()
			switch {
			case t.Kind == lexer.TYPE:
				p.next()
				name := p.expect(lexer.IDENT)
				if w := p.tok(); w.Kind != lexer.IDENT || w.Text != "handle" {
					p.fail("in an extern block a type is a handle: type %s handle \"c_type *\" free \"c_free\"", name.Text)
				}
				p.next()
				h := &ast.Handle{Ext: ext, CType: str("handle")}
				if w := p.tok(); w.Kind == lexer.IDENT && w.Text == "free" {
					p.next()
					h.Free = str("free")
				}
				d := &ast.StructDecl{Pos: t.Pos, NamePos: name.Pos, Name: name.Text, Private: private, Handle: h}
				f.Structs = append(f.Structs, d)
			case t.Kind == lexer.FUNC:
				p.next()
				name := p.expect(lexer.IDENT)
				fn := &ast.FuncDecl{Pos: t.Pos, NamePos: name.Pos, Name: name.Text, Private: private, Extern: true,
					Foreign: &ast.Foreign{Ext: ext}}
				if p.tok().Kind == lexer.LSS {
					p.fail("a C function has no type parameters")
				}
				fn.Params = p.params()
				if k := p.tok().Kind; k != lexer.SEMI && k != lexer.ASSIGN && k != lexer.RBRACE &&
					!(k == lexer.IDENT && p.tok().Text == "free") {
					fn.Result = p.typeRef()
				}
				if p.accept(lexer.ASSIGN) {
					fn.Foreign.CName = str("=")
				}
				if w := p.tok(); w.Kind == lexer.IDENT && w.Text == "free" {
					p.next()
					fn.Foreign.Free = str("free")
				}
				f.Funcs = append(f.Funcs, fn)
			case private:
				p.fail("private must be followed by func or type")
			case t.Kind == lexer.IDENT && (t.Text == "header" || t.Text == "link" || t.Text == "cflags" || t.Text == "source"):
				p.next()
				v := str(t.Text)
				switch t.Text {
				case "header":
					ext.Headers = append(ext.Headers, v)
				case "link":
					ext.Links = append(ext.Links, strings.Fields(v)...)
				case "cflags":
					ext.CFlags = append(ext.CFlags, strings.Fields(v)...)
				case "source":
					ext.Sources = append(ext.Sources, v)
				}
			default:
				p.fail("expected header, link, cflags, source, type or func in the extern block, got %s", t.Describe())
			}
			if p.tok().Kind != lexer.RBRACE {
				p.expect(lexer.SEMI)
			}
		})
	}
	p.expect(lexer.RBRACE)
	if p.tok().Kind != lexer.EOF {
		p.expect(lexer.SEMI)
	}
	f.Externs = append(f.Externs, ext)
}

// importDecl: `import "path"` or `import name "path"`.
func (p *parser) importDecl() *ast.Import {
	imp := &ast.Import{Pos: p.expect(lexer.IMPORT).Pos}
	if p.tok().Kind == lexer.IDENT {
		imp.Alias = p.next().Text
	}
	t := p.tok()
	if t.Kind != lexer.STRING {
		p.fail("import must be followed by a path in quotes: import \"path/to/module\"")
	}
	p.next()
	imp.Path = t.Text
	p.expect(lexer.SEMI)
	return imp
}

func (p *parser) identList() []lexer.Token {
	ids := []lexer.Token{p.expect(lexer.IDENT)}
	for p.accept(lexer.COMMA) {
		ids = append(ids, p.expect(lexer.IDENT))
	}
	return ids
}

func (p *parser) typeRef() *ast.TypeRef {
	if p.tok().Kind == lexer.FUNC { // func(int, string) bool
		pos := p.next().Pos
		tr := &ast.TypeRef{Pos: pos, Name: "func"}
		p.expect(lexer.LPAREN)
		for p.tok().Kind != lexer.RPAREN {
			tr.Args = append(tr.Args, p.typeRef())
			if !p.accept(lexer.COMMA) {
				break
			}
		}
		p.expect(lexer.RPAREN)
		if k := p.tok().Kind; k == lexer.IDENT || k == lexer.LBRACK || k == lexer.FUNC || k == lexer.LPAREN {
			tr.Ret = p.typeRef()
		}
		return tr
	}
	if p.tok().Kind == lexer.LPAREN { // (int, string): a tuple
		pos := p.next().Pos
		tr := &ast.TypeRef{Pos: pos, Name: "()"}
		for p.tok().Kind != lexer.RPAREN {
			tr.Args = append(tr.Args, p.typeRef())
			if !p.accept(lexer.COMMA) {
				break
			}
		}
		p.expect(lexer.RPAREN)
		if len(tr.Args) < 2 {
			p.failAt(pos, "a tuple has at least two elements: (int, string)")
		}
		return tr
	}
	if p.tok().Kind == lexer.LBRACK {
		pos := p.next().Pos
		if p.tok().Kind != lexer.RBRACK {
			p.fail("an array has no fixed length: write []T, optionally with an expected size in the declaration (var a []int(100))")
		}
		p.next()
		return &ast.TypeRef{Pos: pos, Name: "[]", Args: []*ast.TypeRef{p.typeRef()}}
	}
	id := p.expect(lexer.IDENT)
	if id.Text == "chan" || id.Text == "link" { // chan T, link T
		return &ast.TypeRef{Pos: id.Pos, Name: id.Text, Args: []*ast.TypeRef{p.typeRef()}}
	}
	tr := &ast.TypeRef{Pos: id.Pos, Name: id.Text}
	if p.tok().Kind == lexer.DOT { // module.Name
		p.next()
		tr.Module, tr.Name = id.Text, p.expect(lexer.IDENT).Text
	}
	if p.tok().Kind == lexer.LSS { // Option<T>, Result<T, E>, Stack<T>, mod.Pair<A, B>
		p.next()
		for {
			tr.Args = append(tr.Args, p.typeRef())
			if !p.accept(lexer.COMMA) {
				break
			}
		}
		p.closeAngle()
	}
	return tr
}

// closeAngle reads the > at the end of Option<...>. The lexer makes >> a single token (shift); at the end of
// Option<Option<int>> it is two >: the first is used here and one > remains.
func (p *parser) closeAngle() {
	if t := p.tok(); t.Kind == lexer.SHR {
		t.Kind, t.Text = lexer.GTR, ">"
		t.Pos.Col++
		p.undo = append(p.undo, undoTok{p.p, p.toks[p.p]})
		p.toks[p.p] = t
		return
	}
	p.expect(lexer.GTR)
}

type undoTok struct {
	i   int
	tok lexer.Token
}

// typeArgs tries to read type arguments: <T> followed by '(' (a call: f<T>(...)), or <T, ...> followed by '{' (a
// struct literal: Pair<int, string>{...}). If that is not what follows, it was a comparison: everything is put back and
// the result is nil. A call takes one type argument, so that f(a < b, c > (d)) stays two comparisons (as in Go).
func (p *parser) typeArgs() (args []*ast.TypeRef, follow lexer.Kind) {
	start, undo := p.p, p.undo
	p.undo = nil
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(*diag.Error); !ok {
				panic(r)
			}
			for i := len(p.undo) - 1; i >= 0; i-- {
				p.toks[p.undo[i].i] = p.undo[i].tok
			}
			p.p, args = start, nil
		}
		p.undo = undo
	}()
	p.expect(lexer.LSS)
	for {
		args = append(args, p.typeRef())
		if !p.accept(lexer.COMMA) {
			break
		}
	}
	p.closeAngle()
	follow = p.tok().Kind
	if !(follow == lexer.LPAREN && len(args) == 1) && !(follow == lexer.LBRACE && p.exprLev >= 0) && follow != lexer.DOT {
		p.fail("not type arguments")
	}
	return args, follow
}

// constDecl: `const name [type] = value` or a block `const ( ... )`. In a block iota is the number of the line;
// a line without a value repeats the expression (and type) of the previous one: const ( A = iota; B; C ).
func (p *parser) constDecl() []*ast.ConstDecl {
	p.expect(lexer.CONST)
	if !p.accept(lexer.LPAREN) {
		d := p.constSpec(nil)
		d.Iota = 0
		return []*ast.ConstDecl{d}
	}
	var ds []*ast.ConstDecl
	var prev *ast.ConstDecl
	for {
		for p.accept(lexer.SEMI) {
		}
		if p.accept(lexer.RPAREN) {
			break
		}
		d := p.constSpec(prev)
		d.Iota = int64(len(ds))
		ds = append(ds, d)
		prev = d
		if p.tok().Kind != lexer.RPAREN {
			p.expect(lexer.SEMI)
		}
	}
	if len(ds) == 0 {
		p.fail("empty const block")
	}
	return ds
}

func (p *parser) constSpec(prev *ast.ConstDecl) *ast.ConstDecl {
	name := p.expect(lexer.IDENT)
	d := &ast.ConstDecl{Pos: name.Pos, Name: name.Text}
	if k := p.tok().Kind; k != lexer.ASSIGN && k != lexer.SEMI && k != lexer.RPAREN {
		d.Type = p.typeRef()
	}
	if p.accept(lexer.ASSIGN) {
		d.Value = p.expr()
		return d
	}
	if prev == nil || d.Type != nil {
		panic(diag.Errorf(name.Pos, "constant '%s' needs a value: const %s = ...", name.Text, name.Text))
	}
	d.Type, d.Value = prev.Type, prev.Value // repeat the previous line (with a new iota)
	return d
}

// params reads (a, b int, s string).
// enumDecl reads `type Shape enum { Circle(r float); Rect(w, h float); Empty }` and makes the struct that holds it
// (see ast.StructDecl.Enum).
func (p *parser) enumDecl() *ast.StructDecl {
	pos := p.expect(lexer.TYPE).Pos
	name := p.expect(lexer.IDENT)
	tps, cons := p.typeParams()
	p.next() // enum
	p.expect(lexer.LBRACE)
	d := &ast.StructDecl{Pos: pos, NamePos: name.Pos, Name: name.Text, TypeParams: tps, Constraints: cons}
	d.Fields = append(d.Fields, &ast.FieldDecl{Pos: name.Pos, Name: "_tag", Type: &ast.TypeRef{Pos: name.Pos, Name: "int"}})
	seen := map[string]bool{}
	for p.tok().Kind != lexer.RBRACE {
		if p.accept(lexer.SEMI) {
			continue
		}
		vn := p.expect(lexer.IDENT)
		if seen[vn.Text] {
			panic(diag.Errorf(vn.Pos, "variant %s occurs twice in enum %s", vn.Text, name.Text))
		}
		seen[vn.Text] = true
		v := &ast.EnumVariant{Pos: vn.Pos, Name: vn.Text}
		if p.tok().Kind == lexer.LPAREN {
			v.Params = p.params()
			if len(v.Params) == 0 {
				p.failAt(vn.Pos, "a variant without fields is written without (): %s", vn.Text)
			}
		}
		first := len(d.Enum) == 0
		for _, prm := range v.Params {
			field := "_" + vn.Text + "_" + prm.Name
			wrap := !first && prm.Type.Name != "Option"
			t := prm.Type
			if wrap {
				t = &ast.TypeRef{Pos: prm.Type.Pos, Name: "Option", Args: []*ast.TypeRef{prm.Type}}
			}
			d.Fields = append(d.Fields, &ast.FieldDecl{Pos: prm.Pos, Name: field, Type: t})
			v.Fields = append(v.Fields, field)
			v.Wrapped = append(v.Wrapped, wrap)
		}
		d.Enum = append(d.Enum, v)
		if p.tok().Kind != lexer.RBRACE {
			p.expect(lexer.SEMI)
		}
	}
	if len(d.Enum) == 0 {
		p.failAt(name.Pos, "an enum needs at least one variant")
	}
	p.expect(lexer.RBRACE)
	p.expect(lexer.SEMI)
	return d
}

func (p *parser) params() []*ast.Param {
	var ps []*ast.Param
	p.expect(lexer.LPAREN)
	for p.tok().Kind != lexer.RPAREN {
		names := p.identList()
		typ := p.typeRef()
		for _, n := range names {
			ps = append(ps, &ast.Param{Pos: n.Pos, Name: n.Text, Type: typ})
		}
		if !p.accept(lexer.COMMA) {
			break
		}
	}
	p.expect(lexer.RPAREN)
	return ps
}

// interfaceDecl: type Name interface { area() float; scale(f float) }.
// isMethodName: is the token a name, or a keyword used as the name of a method (func (w W) run())?
func (p *parser) isMethodName() bool {
	t := p.tok()
	return t.Kind == lexer.IDENT || (t.Text != "" && lexer.IsKeyword(t.Text))
}

// methodName reads the name of a method: a name, or a keyword (run, select, type, ...), which can be a method name as
// it is always written after a dot (w.run()).
func (p *parser) methodName() lexer.Token {
	if !p.isMethodName() {
		return p.expect(lexer.IDENT)
	}
	t := p.next()
	t.Kind = lexer.IDENT
	return t
}

func (p *parser) interfaceDecl() *ast.InterfaceDecl {
	pos := p.expect(lexer.TYPE).Pos
	name := p.expect(lexer.IDENT)
	p.next() // interface
	p.expect(lexer.LBRACE)
	d := &ast.InterfaceDecl{Pos: pos, NamePos: name.Pos, Name: name.Text}
	for p.tok().Kind != lexer.RBRACE {
		if p.accept(lexer.SEMI) {
			continue
		}
		if !p.isMethodName() || p.peekKind(1) != lexer.LPAREN { // a constraint: int | float
			if d.Terms != nil {
				p.fail("a constraint lists its types on one line: int | float | string")
			}
			d.Terms = p.typeUnion()
			if p.tok().Kind != lexer.RBRACE {
				p.expect(lexer.SEMI)
			}
			continue
		}
		mn := p.methodName()
		m := &ast.IfaceMethodDecl{Pos: mn.Pos, Name: mn.Text, Params: p.params()}
		if k := p.tok().Kind; k != lexer.SEMI && k != lexer.RBRACE {
			m.Result = p.typeRef()
		}
		d.Methods = append(d.Methods, m)
		if p.tok().Kind != lexer.RBRACE {
			p.expect(lexer.SEMI)
		}
	}
	p.expect(lexer.RBRACE)
	return d
}

func (p *parser) structDecl() *ast.StructDecl {
	pos := p.expect(lexer.TYPE).Pos
	name := p.expect(lexer.IDENT)
	tps, cons := p.typeParams()
	prim := false
	if t := p.tok(); t.Kind == lexer.IDENT && t.Text == "primitive" { // type P primitive { x, y int }: a value
		if tps != nil {
			p.fail("a primitive has no type parameters")
		}
		p.next()
		prim = true
	} else {
		p.expect(lexer.STRUCT)
	}
	p.expect(lexer.LBRACE)
	d := &ast.StructDecl{Pos: pos, NamePos: name.Pos, Name: name.Text, TypeParams: tps, Constraints: cons, Primitive: prim}
	for p.tok().Kind != lexer.RBRACE {
		if p.accept(lexer.SEMI) {
			continue
		}
		names := p.identList()
		typ := p.typeRef()
		for _, n := range names {
			d.Fields = append(d.Fields, &ast.FieldDecl{Pos: n.Pos, Name: n.Text, Type: typ})
		}
		if p.tok().Kind != lexer.RBRACE {
			p.expect(lexer.SEMI)
		}
	}
	p.expect(lexer.RBRACE)
	p.expect(lexer.SEMI)
	return d
}

func (p *parser) funcDecl() *ast.FuncDecl {
	pos := p.expect(lexer.FUNC).Pos
	fn := &ast.FuncDecl{Pos: pos}
	if p.accept(lexer.LPAREN) { // method: func (p P) name(...)
		if p.tok().Kind == lexer.RPAREN {
			p.fail("a method needs a receiver: func (p P) name(...)")
		}
		rn := p.expect(lexer.IDENT)
		if p.tok().Kind == lexer.RPAREN {
			p.fail("the receiver needs a name and a type: func (p %s) name(...)", rn.Text)
		}
		fn.Method = true
		fn.Params = append(fn.Params, &ast.Param{Pos: rn.Pos, Name: rn.Text, Type: p.typeRef()})
		p.expect(lexer.RPAREN)
	}
	var name lexer.Token
	if fn.Method {
		name = p.methodName()
	} else {
		name = p.expect(lexer.IDENT)
	}
	fn.Name, fn.NamePos = name.Text, name.Pos
	fn.TypeParams, fn.Constraints = p.typeParams()
	if fn.Method && fn.TypeParams != nil {
		p.failAt(name.Pos, "a method has no type parameters of its own; a generic struct gives its methods its own: func (s Stack<T>) push(x T)")
	}
	fn.Params = append(fn.Params, p.params()...)
	if k := p.tok().Kind; k != lexer.LBRACE && k != lexer.SEMI && k != lexer.EOF {
		fn.Result = p.typeRef()
	}
	if p.tok().Kind != lexer.LBRACE { // no body: written in C (only in the standard library)
		fn.Extern = true
		if p.tok().Kind != lexer.EOF {
			p.expect(lexer.SEMI)
		}
		return fn
	}
	fn.Body = p.block()
	p.expect(lexer.SEMI)
	return fn
}

// ---------- Statements ----------

func (p *parser) block() *ast.Block {
	b := &ast.Block{StmtBase: ast.StmtBase{Pos: p.expect(lexer.LBRACE).Pos}}
	for p.tok().Kind != lexer.RBRACE {
		if p.accept(lexer.SEMI) {
			continue
		}
		if p.tok().Kind == lexer.EOF {
			p.fail("expected '}', got end of file")
		}
		p.recover(p.p, false, func() {
			st := p.stmt()
			if seq, ok := st.(*ast.Seq); ok {
				b.Stmts = append(b.Stmts, seq.Stmts...)
			} else {
				b.Stmts = append(b.Stmts, st)
			}
			if p.tok().Kind != lexer.RBRACE {
				p.expect(lexer.SEMI)
			}
		})
	}
	p.expect(lexer.RBRACE)
	b.Stmts = nestLetElse(b.Stmts)
	return b
}

func (p *parser) stmt() ast.Stmt {
	t := p.tok()
	switch t.Kind {
	case lexer.LBRACE:
		return p.block()
	case lexer.VAR:
		p.next()
		name := p.expect(lexer.IDENT)
		if p.tok().Kind == lexer.COMMA { // var a, b int   /   var a, b = 1, 2
			names := []*ast.Ident{{Base: ast.Base{Pos: name.Pos}, Name: name.Text}}
			for p.accept(lexer.COMMA) {
				n := p.expect(lexer.IDENT)
				names = append(names, &ast.Ident{Base: ast.Base{Pos: n.Pos}, Name: n.Text})
			}
			var typ *ast.TypeRef
			var cap ast.Expr
			if p.tok().Kind != lexer.ASSIGN {
				typ = p.typeRef()
				if typ.Name == "[]" && p.tok().Kind == lexer.LPAREN {
					p.next()
					p.exprLev++
					cap = p.expr()
					p.exprLev--
					p.expect(lexer.RPAREN)
				}
			}
			var init []ast.Expr
			if p.accept(lexer.ASSIGN) {
				init = p.exprList()
				if len(init) != len(names) {
					panic(diag.Errorf(name.Pos, "%d names but %d values", len(names), len(init)))
				}
			}
			return p.multiDecl(names, typ, cap, init)
		}
		d := &ast.VarDecl{StmtBase: ast.StmtBase{Pos: name.Pos}, Name: name.Text}
		if p.tok().Kind != lexer.ASSIGN && p.tok().Kind != lexer.SEMI {
			d.Type = p.typeRef()
			// var a []int(100): an expected size (capacity hint) for an array
			if d.Type.Name == "[]" && p.tok().Kind == lexer.LPAREN {
				p.next()
				p.exprLev++
				d.Cap = p.expr()
				p.exprLev--
				p.expect(lexer.RPAREN)
			}
		}
		if p.accept(lexer.ASSIGN) {
			d.Init = p.expr()
		}
		if d.Type == nil && d.Init == nil {
			panic(diag.Errorf(name.Pos, "variable '%s' needs a type or an initial value", name.Text))
		}
		return d
	case lexer.CONST:
		return &ast.ConstStmt{StmtBase: ast.StmtBase{Pos: t.Pos}, Decls: p.constDecl()}
	case lexer.RETURN:
		p.next()
		r := &ast.Return{StmtBase: ast.StmtBase{Pos: t.Pos}}
		if p.tok().Kind != lexer.SEMI && p.tok().Kind != lexer.RBRACE {
			r.X = p.expr()
			if p.tok().Kind == lexer.COMMA { // return a, b: a tuple
				tl := &ast.TupleLit{Base: ast.Base{Pos: r.X.Position()}, Elems: []ast.Expr{r.X}}
				for p.accept(lexer.COMMA) {
					tl.Elems = append(tl.Elems, p.expr())
				}
				r.X = tl
			}
		}
		if r.X != nil && p.tok().Kind == lexer.ELSE { // return e else { ... }: the value of an Option or Result
			errName, errPos, other := p.letElseTail("return e else { ... }")
			ret := &ast.Return{StmtBase: r.StmtBase, X: &ast.Ident{Base: ast.Base{Pos: r.X.Position()}, Name: "#r"}}
			return letSwitch(ast.LetReturn, t.Pos, nil, r.X, "#r", r.X.Position(), []ast.Stmt{ret}, errName, errPos, other)
		}
		return r
	case lexer.IF:
		return p.ifStmt()
	case lexer.DEFER:
		p.next()
		x := p.expr()
		call, ok := x.(*ast.Call)
		if !ok {
			panic(diag.Errorf(x.Position(), "defer must be followed by a call: defer f(...)"))
		}
		return &ast.DeferStmt{StmtBase: ast.StmtBase{Pos: t.Pos}, Call: call}
	case lexer.RUN, lexer.WORKER:
		p.next()
		x := p.expr()
		call, ok := x.(*ast.Call)
		if !ok {
			panic(diag.Errorf(x.Position(), "%s must be followed by a call: %s f(...)", t.Text, t.Text))
		}
		return &ast.RunStmt{StmtBase: ast.StmtBase{Pos: t.Pos}, Call: call, Worker: t.Kind == lexer.WORKER}
	case lexer.FOR:
		return p.forStmt()
	case lexer.SWITCH:
		return p.switchStmt()
	case lexer.SELECT:
		return p.selectStmt()
	case lexer.BREAK:
		p.next()
		return &ast.Break{StmtBase: ast.StmtBase{Pos: t.Pos}}
	case lexer.CONTINUE:
		p.next()
		return &ast.Continue{StmtBase: ast.StmtBase{Pos: t.Pos}}
	}
	st := p.simpleStmt()
	if es, ok := st.(*ast.ExprStmt); ok && p.tok().Kind == lexer.ELSE { // f() else { ... }: as _ := f() else { ... }
		st = &ast.VarDecl{StmtBase: es.StmtBase, Name: "_", Init: es.X}
	}
	if as, ok := st.(*ast.Assign); ok && as.Op == 0 && p.tok().Kind == lexer.ELSE { // x = e else { ... } (Op 0: plain =)
		errName, errPos, other := p.letElseTail("x = e else { ... }")
		set := &ast.Assign{StmtBase: as.StmtBase, LHS: as.LHS,
			RHS: &ast.Ident{Base: ast.Base{Pos: as.RHS.Position()}, Name: "#v"}}
		return letSwitch(ast.LetAssign, as.Pos, nil, as.RHS, "#v", as.RHS.Position(), []ast.Stmt{set}, errName, errPos, other)
	}
	if d, ok := st.(*ast.VarDecl); ok && p.tok().Kind == lexer.ELSE { // x := e else { ... }
		p.next()
		le := &ast.LetElse{StmtBase: d.StmtBase, Name: d.Name, X: d.Init}
		if p.tok().Kind == lexer.IDENT {
			n := p.next()
			le.ErrName, le.ErrPos = n.Text, n.Pos
		}
		if p.tok().Kind != lexer.LBRACE {
			p.fail("expected '{' after 'else' (x := e else { ... }), got %s", p.tok().Describe())
		}
		le.Else = p.block()
		return le
	}
	return st
}

// letElseTail reads `else { ... }` or `else err { ... }` after a short form: the name of the error (if any) and the
// statements of the block.
func (p *parser) letElseTail(form string) (string, diag.Pos, []ast.Stmt) {
	p.expect(lexer.ELSE)
	name, pos := "", p.tok().Pos
	if p.tok().Kind == lexer.IDENT {
		n := p.next()
		name, pos = n.Text, n.Pos
	}
	if p.tok().Kind != lexer.LBRACE {
		p.fail("expected '{' after 'else' (%s), got %s", form, p.tok().Describe())
	}
	return name, pos, p.block().Stmts
}

// letPattern makes a pattern of a short form: ValuePattern(x), NoValuePattern or ErrorPattern(e).
func letPattern(kind string, pos diag.Pos, name string, namePos diag.Pos) ast.Expr {
	id := &ast.Ident{Base: ast.Base{Pos: pos}, Name: kind}
	if name == "" {
		return id
	}
	return &ast.Call{Base: ast.Base{Pos: pos}, Fun: id, Args: []ast.Expr{&ast.Ident{Base: ast.Base{Pos: namePos}, Name: name}}}
}

// letSwitch makes the switch of a short form: the value goes to name in the first branch, the other branch runs
// when there is none (with the error in errName when it is given).
func letSwitch(form int, pos diag.Pos, init ast.Stmt, x ast.Expr, name string, namePos diag.Pos, then []ast.Stmt,
	errName string, errPos diag.Pos, other []ast.Stmt) *ast.Switch {
	sw := &ast.Switch{StmtBase: ast.StmtBase{Pos: pos}, Init: init, Tag: x, Let: form}
	sw.Clauses = append(sw.Clauses, &ast.CaseClause{Pos: pos, Exprs: []ast.Expr{letPattern(ast.ValuePattern, pos, name, namePos)}, Body: then})
	none := letPattern(ast.NoValuePattern, pos, "", pos)
	if errName != "" {
		none = letPattern(ast.ErrorPattern, errPos, errName, errPos)
	}
	sw.Clauses = append(sw.Clauses, &ast.CaseClause{Pos: pos, Exprs: []ast.Expr{none}, Body: other})
	return sw
}

// nestLetElse turns `x := e else { ... }` in a list of statements into a switch whose first branch holds the
// statements after it: x is then known in exactly those statements, and the else block runs when e has no value.
func nestLetElse(stmts []ast.Stmt) []ast.Stmt {
	for i, st := range stmts {
		le, ok := st.(*ast.LetElse)
		if !ok {
			continue
		}
		if le.Name == "_" { // only a check: the rest does not depend on it, the else block may end normally
			sw := letSwitch(ast.LetCheck, le.Pos, nil, le.X, "_", le.Pos, nil, le.ErrName, le.ErrPos, le.Else.Stmts)
			sw.Clauses[1].Pos = le.Else.Pos
			out := append(append([]ast.Stmt{}, stmts[:i]...), sw)
			return append(out, nestLetElse(stmts[i+1:])...)
		}
		rest := nestLetElse(stmts[i+1:])
		sw := letSwitch(ast.LetElseForm, le.Pos, nil, le.X, le.Name, le.Pos, rest, le.ErrName, le.ErrPos, le.Else.Stmts)
		sw.Clauses[1].Pos = le.Else.Pos
		out := append([]ast.Stmt{}, stmts[:i]...)
		return append(out, sw)
	}
	return stmts
}

var assignOps = map[lexer.Kind]lexer.Kind{
	lexer.ADD_ASSIGN: lexer.ADD, lexer.SUB_ASSIGN: lexer.SUB, lexer.MUL_ASSIGN: lexer.MUL,
	lexer.QUO_ASSIGN: lexer.QUO, lexer.REM_ASSIGN: lexer.REM,
	lexer.AND_ASSIGN: lexer.AND, lexer.OR_ASSIGN: lexer.OR, lexer.XOR_ASSIGN: lexer.XOR,
	lexer.SHL_ASSIGN: lexer.SHL, lexer.SHR_ASSIGN: lexer.SHR, lexer.AND_NOT_ASSIGN: lexer.AND_NOT,
}

// simpleStmt: expression, `:=`, `=`, `op=`, `++` or `--`.
func (p *parser) simpleStmt() ast.Stmt {
	x := p.expr()
	if p.tok().Kind == lexer.COMMA { // a, b = e1, e2   /   a, b := e1, e2
		lhs := []ast.Expr{x}
		for p.accept(lexer.COMMA) {
			lhs = append(lhs, p.expr())
		}
		t := p.tok()
		if t.Kind != lexer.ASSIGN && t.Kind != lexer.DEFINE {
			p.fail("expected = or := after %d names (a, b = 1, 2), got %s", len(lhs), t.Describe())
		}
		p.next()
		rhs := p.exprList()
		if len(rhs) == 1 && len(lhs) > 1 { // a, b := f(): the elements of a tuple
			return p.destructure(lhs, rhs[0], t)
		}
		if len(rhs) != len(lhs) {
			panic(diag.Errorf(t.Pos, "%d on the left but %d on the right of %s", len(lhs), len(rhs), t.Text))
		}
		if t.Kind == lexer.ASSIGN {
			return &ast.MultiAssign{StmtBase: ast.StmtBase{Pos: x.Position()}, LHS: lhs, RHS: rhs}
		}
		var names []*ast.Ident
		for _, l := range lhs {
			id, ok := l.(*ast.Ident)
			if !ok {
				panic(diag.Errorf(l.Position(), "the left side of ':=' must be names"))
			}
			names = append(names, id)
		}
		return p.multiDecl(names, nil, nil, rhs)
	}
	t := p.tok()
	switch t.Kind {
	case lexer.ARROW: // c <- v
		p.next()
		return &ast.Send{StmtBase: ast.StmtBase{Pos: t.Pos}, Chan: x, Value: p.expr()}
	case lexer.DEFINE:
		id, ok := x.(*ast.Ident)
		if !ok {
			panic(diag.Errorf(x.Position(), "the left side of ':=' must be a name"))
		}
		p.next()
		return &ast.VarDecl{StmtBase: ast.StmtBase{Pos: id.Pos}, Name: id.Name, Init: p.expr()}
	case lexer.ASSIGN:
		p.next()
		return &ast.Assign{StmtBase: ast.StmtBase{Pos: x.Position()}, LHS: x, RHS: p.expr()}
	case lexer.INC, lexer.DEC:
		p.next()
		op := lexer.ADD
		if t.Kind == lexer.DEC {
			op = lexer.SUB
		}
		one := &ast.IntLit{Base: ast.Base{Pos: t.Pos}, Value: 1}
		return &ast.Assign{StmtBase: ast.StmtBase{Pos: x.Position()}, LHS: x, RHS: one, Op: op}
	}
	if op, ok := assignOps[t.Kind]; ok {
		p.next()
		return &ast.Assign{StmtBase: ast.StmtBase{Pos: x.Position()}, LHS: x, RHS: p.expr(), Op: op}
	}
	return &ast.ExprStmt{StmtBase: ast.StmtBase{Pos: x.Position()}, X: x}
}

// destructure makes a, b := e and a, b = e for a tuple e: e goes into a hidden variable, then a and b get its
// elements (_ skips one). The selectors carry the number of names, so the checker can say when e is not such a tuple.
func (p *parser) destructure(lhs []ast.Expr, e ast.Expr, op lexer.Token) ast.Stmt {
	p.ntmp++
	tmp := fmt.Sprintf("#d%d", p.ntmp)
	seq := &ast.Seq{StmtBase: ast.StmtBase{Pos: lhs[0].Position()}}
	seq.Stmts = append(seq.Stmts, &ast.VarDecl{StmtBase: ast.StmtBase{Pos: e.Position()}, Name: tmp, Init: e})
	var names []*ast.Ident
	var targets, values []ast.Expr
	for i, l := range lhs {
		sel := &ast.Selector{Base: ast.Base{Pos: e.Position()}, X: &ast.Ident{Base: ast.Base{Pos: e.Position()}, Name: tmp},
			Name: fmt.Sprint(i), NamePos: e.Position(), Unpack: len(lhs)}
		id, isName := l.(*ast.Ident)
		if isName && id.Name == "_" { // skipped, but checked (the number of elements)
			seq.Stmts = append(seq.Stmts, &ast.VarDecl{StmtBase: ast.StmtBase{Pos: id.Pos}, Name: "_", Init: sel})
			continue
		}
		if op.Kind == lexer.DEFINE {
			if !isName {
				panic(diag.Errorf(l.Position(), "the left side of ':=' must be names"))
			}
			names = append(names, id)
			seq.Stmts = append(seq.Stmts, &ast.VarDecl{StmtBase: ast.StmtBase{Pos: id.Pos}, Name: id.Name, Init: sel})
			continue
		}
		targets, values = append(targets, l), append(values, sel)
	}
	seen := map[string]bool{}
	for _, n := range names {
		if seen[n.Name] {
			panic(diag.Errorf(n.Pos, "'%s' occurs twice on the left", n.Name))
		}
		seen[n.Name] = true
	}
	if len(targets) == 1 {
		seq.Stmts = append(seq.Stmts, &ast.Assign{StmtBase: ast.StmtBase{Pos: targets[0].Position()}, LHS: targets[0], RHS: values[0]})
	} else if len(targets) > 1 {
		seq.Stmts = append(seq.Stmts, &ast.MultiAssign{StmtBase: ast.StmtBase{Pos: targets[0].Position()}, LHS: targets, RHS: values})
	}
	return seq
}

func (p *parser) exprList() []ast.Expr {
	list := []ast.Expr{p.expr()}
	for p.accept(lexer.COMMA) {
		list = append(list, p.expr())
	}
	return list
}

// multiDecl makes the declarations of x, y := e1, e2 and var x, y T (= e1, e2): a Seq of ordinary declarations.
// When a value uses one of the names (x, y := y, x in an inner block), the values first go into hidden variables.
func (p *parser) multiDecl(names []*ast.Ident, typ *ast.TypeRef, cap ast.Expr, init []ast.Expr) ast.Stmt {
	seen := map[string]bool{}
	for _, n := range names {
		if seen[n.Name] && n.Name != "_" {
			panic(diag.Errorf(n.Pos, "'%s' occurs twice on the left", n.Name))
		}
		seen[n.Name] = true
	}
	seq := &ast.Seq{StmtBase: ast.StmtBase{Pos: names[0].Pos}}
	if init != nil && ast.Mentions(init, seen) {
		for i, e := range init {
			p.ntmp++
			tmp := fmt.Sprintf("#m%d", p.ntmp)
			seq.Stmts = append(seq.Stmts, &ast.VarDecl{StmtBase: ast.StmtBase{Pos: e.Position()}, Name: tmp, Type: typ, Init: e})
			init[i] = &ast.Ident{Base: ast.Base{Pos: e.Position()}, Name: tmp}
		}
	}
	for i, n := range names {
		d := &ast.VarDecl{StmtBase: ast.StmtBase{Pos: n.Pos}, Name: n.Name, Type: typ}
		if cap != nil {
			d.Cap = ast.Clone(cap)
		}
		if init != nil {
			d.Init = init[i]
		}
		seq.Stmts = append(seq.Stmts, d)
	}
	return seq
}

// condOf takes the condition from a simpleStmt that must be a plain expression.
func (p *parser) condOf(s ast.Stmt) ast.Expr {
	es, ok := s.(*ast.ExprStmt)
	if !ok {
		panic(diag.Errorf(s.Position(), "expected a condition (an expression), not a statement"))
	}
	return es.X
}

func (p *parser) ifStmt() ast.Stmt {
	pos := p.expect(lexer.IF).Pos
	old := p.exprLev
	p.exprLev = -1
	n := &ast.If{StmtBase: ast.StmtBase{Pos: pos}}
	if p.tok().Kind == lexer.LBRACE {
		p.fail("missing condition after 'if'")
	}
	s := p.simpleStmt()
	if p.accept(lexer.SEMI) {
		n.Init = s
		if p.tok().Kind == lexer.LBRACE {
			p.fail("missing condition after 'if'")
		}
		s = p.simpleStmt()
	}
	// if x := e { ... }: the value of an Option or Result
	let, isLet := s.(*ast.VarDecl)
	if !isLet {
		n.Cond = p.condOf(s)
	}
	p.exprLev = old
	n.Then = p.block()
	var errName string
	var errPos diag.Pos
	if p.accept(lexer.ELSE) {
		if isLet && p.tok().Kind == lexer.IDENT { // } else err {
			e := p.next()
			errName, errPos = e.Text, e.Pos
			if p.tok().Kind != lexer.LBRACE {
				p.fail("expected '{' after 'else %s', got %s", errName, p.tok().Describe())
			}
		}
		switch p.tok().Kind {
		case lexer.IF:
			if errName != "" {
				p.fail("'else %s' must be followed by a block, not by if", errName)
			}
			n.Else = p.ifStmt()
			if _, plain := n.Else.(*ast.If); !plain { // else if x := e { ... }: a switch, as a block of its own
				n.Else = &ast.Block{StmtBase: n.Else.(*ast.Switch).StmtBase, Stmts: []ast.Stmt{n.Else}}
			}
		case lexer.LBRACE:
			n.Else = p.block()
		default:
			p.fail("expected 'if' or '{' after 'else', got %s", p.tok().Describe())
		}
	}
	if !isLet {
		return n
	}
	var other []ast.Stmt
	switch e := n.Else.(type) {
	case *ast.Block:
		other = e.Stmts
	case nil:
	default:
		other = []ast.Stmt{e}
	}
	return letSwitch(ast.LetIf, pos, n.Init, let.Init, let.Name, let.Pos, n.Then.Stmts, errName, errPos, other)
}

func (p *parser) forStmt() ast.Stmt {
	pos := p.expect(lexer.FOR).Pos
	old := p.exprLev
	p.exprLev = -1
	// for i, x := range a {   /   for x := range a {
	if p.tok().Kind == lexer.IDENT && ((p.peekKind(1) == lexer.COMMA && p.peekKind(2) == lexer.IDENT && p.peekKind(3) == lexer.DEFINE && p.peekKind(4) == lexer.RANGE) ||
		(p.peekKind(1) == lexer.DEFINE && p.peekKind(2) == lexer.RANGE)) {
		r := &ast.RangeFor{StmtBase: ast.StmtBase{Pos: pos}}
		k := p.next()
		r.Key, r.KeyPos = k.Text, k.Pos
		if p.accept(lexer.COMMA) {
			v := p.expect(lexer.IDENT)
			r.Val, r.ValPos = v.Text, v.Pos
		}
		p.expect(lexer.DEFINE)
		p.expect(lexer.RANGE)
		r.X = p.expr()
		p.exprLev = old
		r.Body = p.block()
		return r
	}
	if p.tok().Kind == lexer.RANGE {
		p.fail("write for x := range a (the values) or for i, x := range a (position and value)")
	}
	n := &ast.For{StmtBase: ast.StmtBase{Pos: pos}}
	if p.tok().Kind != lexer.LBRACE {
		var first ast.Stmt
		if p.tok().Kind != lexer.SEMI {
			first = p.simpleStmt()
		}
		if p.tok().Kind == lexer.SEMI {
			// for init; cond; post {
			n.Init = first
			p.next()
			if p.tok().Kind != lexer.SEMI {
				n.Cond = p.condOf(p.simpleStmt())
			}
			p.expect(lexer.SEMI)
			if p.tok().Kind != lexer.LBRACE {
				n.Post = p.simpleStmt()
			}
		} else if d, ok := first.(*ast.VarDecl); ok {
			// for x := e { ... }: as long as e gives a value
			p.exprLev = old
			body := p.block()
			brk := &ast.Break{StmtBase: ast.StmtBase{Pos: pos}}
			sw := letSwitch(ast.LetFor, pos, nil, d.Init, d.Name, d.Pos, body.Stmts, "", pos, []ast.Stmt{brk})
			n.Body = &ast.Block{StmtBase: body.StmtBase, Stmts: []ast.Stmt{sw}}
			return n
		} else {
			// for cond {
			n.Cond = p.condOf(first)
		}
	}
	p.exprLev = old
	n.Body = p.block()
	return n
}

// ---------- Expressions ----------

func prec(k lexer.Kind) int {
	switch k {
	case lexer.LOR:
		return 1
	case lexer.LAND:
		return 2
	case lexer.EQL, lexer.NEQ, lexer.LSS, lexer.LEQ, lexer.GTR, lexer.GEQ:
		return 3
	case lexer.ADD, lexer.SUB, lexer.OR, lexer.XOR: // as in Go
		return 4
	case lexer.MUL, lexer.QUO, lexer.REM, lexer.SHL, lexer.SHR, lexer.AND, lexer.AND_NOT:
		return 5
	}
	return 0
}

func (p *parser) expr() ast.Expr { return p.binary(1) }

func (p *parser) binary(minPrec int) ast.Expr {
	x := p.unary()
	for {
		pr := prec(p.tok().Kind)
		if pr == 0 || pr < minPrec {
			return x
		}
		op := p.next()
		y := p.binary(pr + 1)
		x = &ast.Binary{Base: ast.Base{Pos: op.Pos}, Op: op.Kind, X: x, Y: y}
	}
}

func (p *parser) unary() ast.Expr {
	if k := p.tok().Kind; k == lexer.SUB || k == lexer.NOT || k == lexer.ARROW || k == lexer.XOR { // -x, !x, <-c, ^x
		op := p.next()
		return &ast.Unary{Base: ast.Base{Pos: op.Pos}, Op: k, X: p.unary()}
	}
	return p.postfix()
}

func (p *parser) postfix() ast.Expr {
	x := p.primary()
	for {
		switch p.tok().Kind {
		case lexer.DOT:
			dot := p.next()
			if p.accept(lexer.LPAREN) { // x.(T) or x.(type)
				ta := &ast.TypeAssert{Base: ast.Base{Pos: dot.Pos}, X: x}
				if p.accept(lexer.TYPE) {
					ta.IsType = true
				} else {
					ta.Target = p.typeRef()
				}
				p.expect(lexer.RPAREN)
				x = ta
				continue
			}
			var id lexer.Token
			if p.tok().Kind == lexer.INT { // t.0: an element of a tuple
				id = p.next()
			} else {
				id = p.expect(lexer.IDENT)
			}
			x = &ast.Selector{Base: ast.Base{Pos: dot.Pos}, X: x, Name: id.Text, NamePos: id.Pos}
		case lexer.LSS:
			// f<T>(...), module.f<T>(...) and Name<T, ...>{...}: type arguments, if that is what follows (otherwise <)
			name, isName := x.(*ast.Ident)
			sel, isSel := x.(*ast.Selector)
			if isSel {
				_, isSel = sel.X.(*ast.Ident)
			}
			if !isName && !isSel {
				return x
			}
			targs, follow := p.typeArgs()
			switch {
			case targs == nil:
				return x
			case follow == lexer.DOT && isName: // Tree<int>.Leaf: a variant of a generic enum
				x = &ast.Ident{Base: name.Base, Name: name.Name, TypeArgs: targs}
			case follow == lexer.DOT:
				x = &ast.Selector{Base: sel.Base, X: sel.X, Name: sel.Name, NamePos: sel.NamePos, TypeArgs: targs}
			case follow == lexer.LPAREN:
				call := p.postfixCall(x)
				call.TypeArgs = targs
				x = call
			case isName:
				lit := p.composite(name, "").(*ast.Composite)
				lit.TypeArgs = targs
				x = lit
			default:
				m := sel.X.(*ast.Ident)
				lit := p.composite(&ast.Ident{Base: ast.Base{Pos: m.Pos}, Name: sel.Name}, m.Name).(*ast.Composite)
				lit.TypeArgs = targs
				x = lit
			}
		case lexer.QUEST:
			q := p.next()
			x = &ast.Question{Base: ast.Base{Pos: q.Pos}, X: x}
		case lexer.LBRACK:
			lb := p.next()
			p.exprLev++
			var i ast.Expr
			if p.tok().Kind != lexer.DOTDOT {
				i = p.expr()
			}
			if p.accept(lexer.DOTDOT) { // a[i..j], a[i..], a[..j], a[..]: a copy
				var hi ast.Expr
				if p.tok().Kind != lexer.RBRACK {
					hi = p.expr()
				}
				p.exprLev--
				p.expect(lexer.RBRACK)
				x = &ast.Slice{Base: ast.Base{Pos: lb.Pos}, X: x, Lo: i, Hi: hi}
				continue
			}
			p.exprLev--
			p.expect(lexer.RBRACK)
			x = &ast.Index{Base: ast.Base{Pos: lb.Pos}, X: x, Index: i}
		case lexer.LPAREN:
			x = p.postfixCall(x)
		case lexer.LBRACE:
			// Name{...} and module.Name{...} are only a struct literal if a (qualified) name comes directly before them.
			if p.exprLev < 0 && !p.literalAhead() {
				return x
			}
			switch n := x.(type) {
			case *ast.Ident:
				x = p.composite(n, "")
			case *ast.Selector:
				m, ok := n.X.(*ast.Ident)
				if !ok {
					return x
				}
				x = p.composite(&ast.Ident{Base: ast.Base{Pos: m.Pos}, Name: n.Name}, m.Name)
			default:
				return x
			}
		default:
			return x
		}
	}
}

func (p *parser) composite(id *ast.Ident, module string) ast.Expr {
	p.expect(lexer.LBRACE)
	c := &ast.Composite{Base: ast.Base{Pos: id.Pos}, Module: module, TypeName: id.Name}
	for {
		for p.accept(lexer.SEMI) {
		}
		if p.tok().Kind == lexer.RBRACE {
			break
		}
		key := p.expect(lexer.IDENT)
		p.expect(lexer.COLON)
		var v ast.Expr
		if p.tok().Kind == lexer.LBRACE { // a field with an array, map or struct: {...} without a type
			pos := p.tok().Pos
			ks, vs := p.litBody()
			v = &ast.ElidedLit{Base: ast.Base{Pos: pos}, Keys: ks, Vals: vs}
		} else {
			v = p.expr()
		}
		c.Elems = append(c.Elems, &ast.KeyValue{Pos: key.Pos, Key: key.Text, Value: v})
		if !p.accept(lexer.COMMA) {
			for p.accept(lexer.SEMI) {
			}
			break
		}
	}
	p.expect(lexer.RBRACE)
	return c
}

// litBody reads the contents of an array or map literal: { a, b } or { k: v, ... }, possibly over several lines; an
// element may itself be {...} without a type. keys[i] is nil for an element without a key.
func (p *parser) litBody() (keys, vals []ast.Expr) {
	p.expect(lexer.LBRACE)
	old := p.exprLev
	p.exprLev = 0 // inside the braces P{...} is an ordinary struct literal again
	item := func() ast.Expr {
		if p.tok().Kind == lexer.LBRACE {
			pos := p.tok().Pos
			ks, vs := p.litBody()
			return &ast.ElidedLit{Base: ast.Base{Pos: pos}, Keys: ks, Vals: vs}
		}
		return p.expr()
	}
	for {
		for p.accept(lexer.SEMI) {
		}
		if p.tok().Kind == lexer.RBRACE {
			break
		}
		x := item()
		if p.accept(lexer.COLON) {
			keys, vals = append(keys, x), append(vals, item())
		} else {
			keys, vals = append(keys, nil), append(vals, x)
		}
		if !p.accept(lexer.COMMA) {
			for p.accept(lexer.SEMI) {
			}
			break
		}
	}
	p.expect(lexer.RBRACE)
	p.exprLev = old
	return keys, vals
}

func (p *parser) primary() ast.Expr {
	t := p.tok()
	switch t.Kind {
	case lexer.INT:
		p.next()
		v, err := strconv.ParseInt(t.Text, 0, 64)
		if u, uerr := strconv.ParseUint(t.Text, 0, 64); err != nil && uerr == nil { // too large for an int: a uint
			return &ast.IntLit{Base: ast.Base{Pos: t.Pos}, Value: int64(u), Unsigned: true}
		}
		if err != nil {
			panic(diag.Errorf(t.Pos, "invalid or too large number %s", t.Text))
		}
		return &ast.IntLit{Base: ast.Base{Pos: t.Pos}, Value: v}
	case lexer.FLOAT:
		p.next()
		v, err := strconv.ParseFloat(t.Text, 64)
		if err != nil {
			panic(diag.Errorf(t.Pos, "invalid or too large float %s", t.Text))
		}
		return &ast.FloatLit{Base: ast.Base{Pos: t.Pos}, Value: v}
	case lexer.STRING:
		p.next()
		return &ast.StringLit{Base: ast.Base{Pos: t.Pos}, Value: []byte(t.Text), Fixed: t.Fixed}
	case lexer.CHAR:
		p.next()
		r, _ := utf8.DecodeRuneInString(t.Text)
		return &ast.CharLit{Base: ast.Base{Pos: t.Pos}, Value: r}
	case lexer.RUN, lexer.WORKER: // done := worker f(x): a channel or link with the result (see ast.RunExpr)
		p.next()
		x := p.expr()
		call, ok := x.(*ast.Call)
		if !ok {
			panic(diag.Errorf(x.Position(), "%s must be followed by a call: %s f(...)", t.Text, t.Text))
		}
		return &ast.RunExpr{Base: ast.Base{Pos: t.Pos}, Call: call, Worker: t.Kind == lexer.WORKER}
	case lexer.FUNC: // an anonymous function: func(x int) int { return x * n }
		p.next()
		lit := &ast.FuncLit{Base: ast.Base{Pos: t.Pos}, Params: p.params()}
		if p.tok().Kind != lexer.LBRACE {
			lit.Result = p.typeRef()
		}
		if p.tok().Kind != lexer.LBRACE {
			p.fail("expected '{' (the body of the function), got %s", p.tok().Describe())
		}
		old := p.exprLev
		p.exprLev = 0
		lit.Body = p.block()
		p.exprLev = old
		return lit
	case lexer.LBRACK:
		// an array literal []T{...}, or a conversion to an array: []byte(s), []char(s)
		typ := p.typeRef()
		if p.tok().Kind == lexer.LBRACE {
			keys, vals := p.litBody()
			for _, k := range keys {
				if k != nil {
					p.failAt(k.Position(), "an array literal holds only values: []T{a, b, c}")
				}
			}
			return &ast.ArrayLit{Base: ast.Base{Pos: t.Pos}, Target: typ, Elems: vals}
		}
		if p.tok().Kind != lexer.LPAREN {
			p.fail("a type cannot be used as a value; did you mean an array literal []T{...} or a conversion like []byte(s)?")
		}
		p.next()
		p.exprLev++
		x := p.expr()
		p.exprLev--
		p.expect(lexer.RPAREN)
		return &ast.Conv{Base: ast.Base{Pos: t.Pos}, Target: typ, X: x}
	case lexer.LPAREN:
		p.next()
		p.exprLev++
		x := p.expr()
		if p.tok().Kind == lexer.COMMA { // (a, b): a tuple
			tl := &ast.TupleLit{Base: ast.Base{Pos: t.Pos}, Elems: []ast.Expr{x}}
			for p.accept(lexer.COMMA) {
				if p.tok().Kind == lexer.RPAREN { // (a, b,)
					break
				}
				tl.Elems = append(tl.Elems, p.expr())
			}
			x = tl
		}
		p.exprLev--
		p.expect(lexer.RPAREN)
		return x
	case lexer.TRUE, lexer.FALSE:
		p.next()
		return &ast.BoolLit{Base: ast.Base{Pos: t.Pos}, Value: t.Kind == lexer.TRUE}
	case lexer.IDENT:
		if t.Text == "map" && p.peekKind(1) == lexer.LSS { // map<K, V>{k: v, ...}
			typ := p.typeRef()
			if p.tok().Kind != lexer.LBRACE {
				p.fail("a type cannot be used as a value; did you mean a map literal %s{k: v, ...}?", "map<K, V>")
			}
			keys, vals := p.litBody()
			for i, k := range keys {
				if k == nil {
					p.failAt(vals[i].Position(), "in a map literal every value has a key: map<K, V>{k: v, ...}")
				}
			}
			return &ast.MapLit{Base: ast.Base{Pos: t.Pos}, Target: typ, Keys: keys, Vals: vals}
		}
		if t.Text == "set" && p.peekKind(1) == lexer.LSS { // set<T>{a, b, ...}
			typ := p.typeRef()
			if p.tok().Kind != lexer.LBRACE {
				p.fail("a type cannot be used as a value; did you mean a set literal %s{a, b, ...}?", "set<T>")
			}
			keys, vals := p.litBody()
			for _, k := range keys {
				if k != nil {
					p.failAt(k.Position(), "a set literal holds only values: set<T>{a, b, c}")
				}
			}
			return &ast.SetLit{Base: ast.Base{Pos: t.Pos}, Target: typ, Elems: vals}
		}
		p.next()
		if t.Text == "make" && p.tok().Kind == lexer.LPAREN {
			p.next()
			elem := p.typeRef()
			var n ast.Expr
			if p.accept(lexer.COMMA) { // the size may be omitted for a channel
				n = p.expr()
			}
			p.expect(lexer.RPAREN)
			return &ast.Make{Base: ast.Base{Pos: t.Pos}, Elem: elem, Len: n}
		}
		return &ast.Ident{Base: ast.Base{Pos: t.Pos}, Name: t.Text}
	}
	if t.Kind == lexer.LBRACE {
		p.fail("{...} without a type is only allowed as an element of a literal or as the value of a struct field; write the type before it, like []int{1, 2}")
	}
	p.fail("expected an expression, got %s", t.Describe())
	return nil
}

// selectStmt: `select { case v := <-c: ... case c <- x: ... default: ... }`.
func (p *parser) selectStmt() ast.Stmt {
	n := &ast.SelectStmt{StmtBase: ast.StmtBase{Pos: p.expect(lexer.SELECT).Pos}}
	p.expect(lexer.LBRACE)
	for p.tok().Kind != lexer.RBRACE {
		if p.accept(lexer.SEMI) {
			continue
		}
		cl := &ast.SelectClause{Pos: p.tok().Pos}
		switch p.tok().Kind {
		case lexer.CASE:
			p.next()
			p.selectCase(cl)
		case lexer.DEFAULT:
			p.next()
			cl.Default = true
		default:
			p.fail("expected 'case' or 'default', got %s", p.tok().Describe())
		}
		p.expect(lexer.COLON)
		for {
			k := p.tok().Kind
			if k == lexer.CASE || k == lexer.DEFAULT || k == lexer.RBRACE {
				break
			}
			if p.accept(lexer.SEMI) {
				continue
			}
			if k == lexer.EOF {
				p.fail("expected '}', got end of file")
			}
			cl.Body = append(cl.Body, p.stmt())
			if k2 := p.tok().Kind; k2 != lexer.RBRACE && k2 != lexer.CASE && k2 != lexer.DEFAULT {
				p.expect(lexer.SEMI)
			}
		}
		cl.Body = nestLetElse(cl.Body)
		n.Clauses = append(n.Clauses, cl)
	}
	p.expect(lexer.RBRACE)
	return n
}

func (p *parser) selectCase(cl *ast.SelectClause) {
	const uitleg = "a case in select is a receive (<-c, v := <-c, v, ok := <-c) or a send (c <- v)"
	if p.tok().Kind == lexer.IDENT && (p.peekKind(1) == lexer.COMMA || p.peekKind(1) == lexer.DEFINE) {
		b := p.next()
		cl.Bind, cl.BindPos = b.Text, b.Pos
		if p.accept(lexer.COMMA) {
			o := p.expect(lexer.IDENT)
			cl.Ok, cl.OkPos = o.Text, o.Pos
		}
		p.expect(lexer.DEFINE)
		x := p.expr()
		u, ok := x.(*ast.Unary)
		if !ok || u.Op != lexer.ARROW {
			panic(diag.Errorf(x.Position(), "%s", uitleg))
		}
		cl.Chan = u.X
		return
	}
	x := p.expr()
	if p.accept(lexer.ARROW) {
		cl.Send, cl.Chan, cl.Value = true, x, p.expr()
		return
	}
	u, ok := x.(*ast.Unary)
	if !ok || u.Op != lexer.ARROW {
		panic(diag.Errorf(x.Position(), "%s", uitleg))
	}
	cl.Chan = u.X
}

// switchStmt: `switch [init;] value { case ...: ... default: ... }`. Whether the switch is pattern matching
// (Option/Result) or a value switch is decided by the checker from the type of the value.
func (p *parser) switchStmt() ast.Stmt {
	pos := p.expect(lexer.SWITCH).Pos
	old := p.exprLev
	p.exprLev = -1
	n := &ast.Switch{StmtBase: ast.StmtBase{Pos: pos}}
	if p.tok().Kind == lexer.LBRACE {
		p.fail("missing value after 'switch'")
	}
	s := p.simpleStmt()
	if p.accept(lexer.SEMI) {
		n.Init = s
		if p.tok().Kind == lexer.LBRACE {
			p.fail("missing value after 'switch'")
		}
		s = p.simpleStmt()
	}
	if d, ok := s.(*ast.VarDecl); ok { // switch c := v.(type) {
		if ta, ok := d.Init.(*ast.TypeAssert); ok && ta.IsType {
			n.TypeBind, n.TypeBindPos, n.Tag = d.Name, d.Pos, ta
		}
	}
	if n.Tag == nil {
		n.Tag = p.condOf(s)
	}
	p.exprLev = old
	p.expect(lexer.LBRACE)
	for p.tok().Kind != lexer.RBRACE {
		if p.accept(lexer.SEMI) {
			continue
		}
		cc := &ast.CaseClause{Pos: p.tok().Pos}
		switch p.tok().Kind {
		case lexer.CASE:
			p.next()
			for {
				if ta, ok := n.Tag.(*ast.TypeAssert); ok && ta.IsType && p.tok().Kind == lexer.IDENT { // a type: also Box<int>
					tr := p.typeRef()
					cc.Exprs = append(cc.Exprs, &ast.TypeCase{Base: ast.Base{Pos: tr.Pos}, Ref: tr})
				} else {
					cc.Exprs = append(cc.Exprs, p.expr())
				}
				if !p.accept(lexer.COMMA) {
					break
				}
			}
		case lexer.DEFAULT:
			p.next()
			cc.Default = true
		default:
			p.fail("expected 'case' or 'default', got %s", p.tok().Describe())
		}
		p.expect(lexer.COLON)
		for {
			k := p.tok().Kind
			if k == lexer.CASE || k == lexer.DEFAULT || k == lexer.RBRACE {
				break
			}
			if p.accept(lexer.SEMI) {
				continue
			}
			if k == lexer.EOF {
				p.fail("expected '}', got end of file")
			}
			cc.Body = append(cc.Body, p.stmt())
			if k2 := p.tok().Kind; k2 != lexer.RBRACE && k2 != lexer.CASE && k2 != lexer.DEFAULT {
				p.expect(lexer.SEMI)
			}
		}
		cc.Body = nestLetElse(cc.Body)
		n.Clauses = append(n.Clauses, cc)
	}
	p.expect(lexer.RBRACE)
	return n
}

// postfixCall reads the arguments of a call of x: (a, b, ...).
func (p *parser) postfixCall(x ast.Expr) *ast.Call {
	lp := p.next()
	p.exprLev++
	var args []ast.Expr
	for p.tok().Kind != lexer.RPAREN {
		args = append(args, p.expr())
		if !p.accept(lexer.COMMA) {
			break
		}
	}
	p.exprLev--
	p.expect(lexer.RPAREN)
	return &ast.Call{Base: ast.Base{Pos: lp.Pos}, Fun: x, Args: args}
}

// typeParams reads the type parameters of a generic struct or function: <T, U> (or nothing).
// typeParams: <T, U> or with constraints <T: Ordered, U: int | float | Stringer>.
func (p *parser) typeParams() ([]string, []*ast.Constraint) {
	if p.tok().Kind != lexer.LSS {
		return nil, nil
	}
	p.next()
	var names []string
	var cons []*ast.Constraint
	has := false
	for {
		names = append(names, p.expect(lexer.IDENT).Text)
		var c *ast.Constraint
		if t := p.tok(); t.Kind == lexer.COLON {
			p.next()
			c = &ast.Constraint{Pos: p.tok().Pos, Terms: p.typeUnion()}
			has = true
		}
		cons = append(cons, c)
		if !p.accept(lexer.COMMA) {
			break
		}
	}
	p.closeAngle()
	if !has {
		cons = nil
	}
	return names, cons
}

// typeUnion: int | float | Stringer (the terms of a constraint).
func (p *parser) typeUnion() []*ast.TypeRef {
	terms := []*ast.TypeRef{p.typeRef()}
	for p.accept(lexer.OR) {
		terms = append(terms, p.typeRef())
	}
	return terms
}
