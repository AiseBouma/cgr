// Package format formats cgr source code in one fixed style, as gofmt does for Go (cgrc fmt, and the language server
// for "Format Document").
//
// The formatter works on the tokens (with the comments), not on the syntax tree: the line breaks of the source stay
// where they are, and so do the comments. What it decides:
//
//   - indentation with tabs: one level per block or bracket that stays open at the end of a line, case and default at
//     the level of their switch, one extra level for a line that continues an expression (after a binary operator);
//   - the spaces between tokens: around binary operators and :=, after commas and keywords, none inside brackets,
//     around a dot or a .., between a function name and its arguments, or around the < > of a generic type;
//   - alignment (with spaces) of the types of struct fields, the = of constants in a block, the values in a multi-line
//     literal (key: value) and comments at the end of consecutive lines;
//   - at most one empty line in a row, no empty lines at the start and end, no ; at the end of a line, one newline at
//     the end of the file.
//
// The result has the same tokens as the source (checked: if not, Source gives an error and the source stays as it is).
package format

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"

	"cgr/internal/diag"
	"cgr/internal/lexer"
	"cgr/internal/parser"
)

type tok = lexer.Token

// Source formats a cgr source file.
func Source(src []byte) ([]byte, error) {
	src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	toks, err := lexer.LexComments("", src)
	if err != nil {
		return nil, err
	}
	// as gofmt: only a program without syntax errors is formatted
	plain, _ := lexer.LexFile("", src)
	if _, err := parser.Parse(plain); err != nil {
		if l, ok := err.(*diag.List); ok && len(l.Errs) > 0 {
			return nil, l.Errs[0]
		}
		return nil, err
	}
	f := &formatter{src: src}
	f.prepare(toks)
	out := f.format()
	if err := sameTokens(src, out); err != nil {
		return nil, err
	}
	return out, nil
}

// bracket is an open (, [ or { while formatting.
type bracket struct {
	kind      lexer.Kind
	counts    bool   // it gave the lines after it one level of indentation
	role      string // "switch" (switch/select body), "struct", "decl" (const ( ... )), "lit" (a composite literal) or ""
	contAfter int    // the continuation indentation of the statement around it (restored when it closes)
	stmtBlock bool   // the { of the block of a statement (if, for, func, ...), not of a literal or a function literal
}

// line is a line of source with its tokens (without implicit semicolons).
type line struct {
	col     int   // the column of its first token
	toks    []int // indexes into f.toks
	blank   bool  // one or more empty lines came before it
	comment string
}

type formatter struct {
	src   []byte
	toks  []tok
	lines []line
	// codeToks: the tokens without comments, in order (indexes into toks); codePos: per token, its index in codeToks
	// (-1 for a comment). Both are computed once in prepare: tupleType and matchingTok need a token's position for
	// every ( and }, and rebuilding and searching the list each time made the formatter quadratic.
	codeToks []int
	codePos  []int
	// per token (index into toks)
	generic  map[int]bool       // a < > >> of a generic type
	unary    map[int]bool       // a prefix operator
	lit      map[int]bool       // a { of a composite literal
	headerKw map[int]lexer.Kind // the keyword of the statement whose block a { opens
	funcBody map[int]bool       // a { that opens the body of a function literal
	mlIndent map[int]int        // a """ string: the indentation of the line it starts on (in the output)
	endsStmt map[int]bool       // an implicit semicolon follows the token
}

func (f *formatter) text(i int) string {
	t := f.toks[i]
	if t.Kind == lexer.COMMENT {
		return t.Text
	}
	raw := string(f.src[t.Off:t.End])
	if ind, ok := f.mlIndent[i]; ok && strings.Contains(raw, "\n") {
		return f.shift(t, raw, ind)
	}
	return raw
}

// shift moves the lines of a """ string along with the line it starts on, which gets ind tabs: the indentation of
// that line in the source is replaced by the new one on every line, so the text (relative to the closing """) stays
// the same. If a line does not start with the old indentation, the string stays as it was.
func (f *formatter) shift(t tok, raw string, ind int) string {
	ls := bytes.LastIndexByte(f.src[:t.Off], '\n') + 1
	old := ""
	for j := ls; j < t.Off && (f.src[j] == ' ' || f.src[j] == '\t'); j++ {
		old += string(f.src[j])
	}
	lines := strings.Split(raw, "\n")
	for j := 1; j < len(lines); j++ {
		if strings.TrimLeft(lines[j], " \t\r") == "" {
			lines[j] = ""
		} else if !strings.HasPrefix(lines[j], old) {
			return raw
		} else {
			lines[j] = strings.Repeat("\t", ind) + lines[j][len(old):]
		}
	}
	return strings.Join(lines, "\n")
}

func (f *formatter) kind(i int) lexer.Kind {
	if i < 0 || i >= len(f.toks) {
		return lexer.EOF
	}
	return f.toks[i].Kind
}

// prepare keeps the tokens that are written (not the implicit semicolons and EOF), splits them into lines and
// classifies the tokens whose spacing depends on their role.
func (f *formatter) prepare(all []tok) {
	f.endsStmt = map[int]bool{}
	for _, t := range all {
		if t.Kind == lexer.SEMI && t.Off == t.End { // an implicit ; ends the statement of the token before it
			for j := len(f.toks) - 1; j >= 0; j-- {
				if f.toks[j].Kind != lexer.COMMENT {
					f.endsStmt[j] = true
					break
				}
			}
			continue
		}
		if t.Kind == lexer.EOF {
			continue
		}
		f.toks = append(f.toks, t)
	}
	prevLine := 0 // the line where the previous token ends (a """ string goes over several lines)
	for i, t := range f.toks {
		if len(f.lines) == 0 || t.Pos.Line != prevLine {
			f.lines = append(f.lines, line{col: t.Pos.Col, blank: len(f.lines) > 0 && t.Pos.Line > prevLine+1})
		}
		l := &f.lines[len(f.lines)-1]
		if t.Kind == lexer.COMMENT {
			l.comment = t.Text
		} else {
			l.toks = append(l.toks, i)
		}
		prevLine = t.Pos.Line + bytes.Count(f.src[t.Off:t.End], []byte("\n"))
	}
	// a ; at the end of a line goes (what follows on the line is at most a comment)
	for li := range f.lines {
		l := &f.lines[li]
		for len(l.toks) > 0 && f.kind(l.toks[len(l.toks)-1]) == lexer.SEMI {
			l.toks = l.toks[:len(l.toks)-1]
		}
	}
	f.codeToks = f.code()
	f.codePos = make([]int, len(f.toks))
	for i := range f.codePos {
		f.codePos[i] = -1
	}
	for j, i := range f.codeToks {
		f.codePos[i] = j
	}
	f.methodNames()
	f.generic = map[int]bool{}
	f.unary = map[int]bool{}
	f.lit = map[int]bool{}
	f.headerKw = map[int]lexer.Kind{}
	f.funcBody = map[int]bool{}
	f.mlIndent = map[int]int{}
	f.classify()
}

// methodNames treats a keyword that is the name of a method as a name: func (w W) run() (after the receiver) and
// run() in an interface. (After a dot the lexer already makes it a name.)
func (f *formatter) methodNames() {
	c := f.code()
	var braces []bool // per open {: is it the body of an interface?
	for j, i := range c {
		t := f.toks[i]
		switch t.Kind {
		case lexer.LBRACE:
			braces = append(braces, j > 0 && f.toks[c[j-1]].Kind == lexer.IDENT && f.toks[c[j-1]].Text == "interface")
		case lexer.RBRACE:
			if len(braces) > 0 {
				braces = braces[:len(braces)-1]
			}
		}
		if !isKeyword(t.Kind) || j+1 >= len(c) || f.toks[c[j+1]].Kind != lexer.LPAREN || f.toks[c[j+1]].Off != t.End || j == 0 {
			continue
		}
		prev := f.toks[c[j-1]]
		inIface := len(braces) > 0 && braces[len(braces)-1] && (prev.Kind == lexer.LBRACE || prev.Pos.Line < t.Pos.Line)
		if prev.Kind == lexer.RPAREN || inIface {
			f.toks[i].Kind = lexer.IDENT
		}
	}
}

// openParen gives the code position of the ( that the ) at code position j closes, or -1.
func (f *formatter) openParen(c []int, j int) int {
	d := 0
	for e := j; e >= 0; e-- {
		switch f.toks[c[e]].Kind {
		case lexer.RPAREN:
			d++
		case lexer.LPAREN:
			d--
			if d == 0 {
				return e
			}
		}
	}
	return -1
}

// paramList: is the ( at code position m the start of the parameters of a function (func f(, func (r R) m(, func(,
// func f<T>(, or a method of an interface)?
func (f *formatter) paramList(c []int, m int) bool {
	k := func(j int) lexer.Kind {
		if j < 0 || j >= len(c) {
			return lexer.EOF
		}
		return f.toks[c[j]].Kind
	}
	p := m - 1
	if (k(p) == lexer.GTR || k(p) == lexer.SHR) && f.generic[c[p]] { // func f<T>(
		d := 0
		for ; p >= 0; p-- {
			if k(p) == lexer.GTR {
				d++
			} else if k(p) == lexer.SHR {
				d += 2
			} else if k(p) == lexer.LSS {
				d--
				if d <= 0 {
					break
				}
			}
		}
		p--
	}
	switch k(p) {
	case lexer.FUNC:
		return true
	case lexer.IDENT:
		switch k(p - 1) {
		case lexer.FUNC:
			return true
		case lexer.RPAREN: // func (r R) m(
			o := f.openParen(c, p-1)
			return o > 0 && k(o-1) == lexer.FUNC
		}
		return f.toks[c[p]].Pos.Line > f.toks[c[p-1]].Pos.Line && f.inInterface(c, p) // m( in an interface
	}
	return false
}

// inInterface: is code position j inside the body of an interface?
func (f *formatter) inInterface(c []int, j int) bool {
	d := 0
	for e := j; e >= 0; e-- {
		switch f.toks[c[e]].Kind {
		case lexer.RBRACE:
			d++
		case lexer.LBRACE:
			if d == 0 {
				return e > 0 && f.toks[c[e-1]].Kind == lexer.IDENT && f.toks[c[e-1]].Text == "interface"
			}
			d--
		}
	}
	return false
}

// tupleType: does the ( at b (after a) start a tuple type, so that it gets a space: the result of a function
// (func f() (int, string)), a parameter, field or variable of a tuple type (p (int, int), var t (int, int)), chan
// (int, bool)?
func (f *formatter) tupleType(a, b int) bool {
	c := f.codeToks
	j := f.codePos[a]
	if j < 0 {
		return false
	}
	ka := f.toks[a].Kind
	if ka == lexer.RPAREN {
		o := f.openParen(c, j)
		return o >= 0 && f.paramList(c, o)
	}
	if ka != lexer.IDENT {
		return false
	}
	if t := f.toks[a].Text; t == "chan" || t == "link" {
		return true
	}
	if j == 0 {
		return false
	}
	switch f.toks[c[j-1]].Kind {
	case lexer.VAR:
		return true
	case lexer.LPAREN, lexer.COMMA: // a parameter: name (int, int)
		d := 0
		for e := j - 1; e >= 0; e-- {
			switch f.toks[c[e]].Kind {
			case lexer.RPAREN, lexer.RBRACK, lexer.RBRACE:
				d++
			case lexer.LBRACK, lexer.LBRACE:
				d--
			case lexer.LPAREN:
				if d == 0 {
					return f.paramList(c, e)
				}
				d--
			}
			if d < 0 {
				return false
			}
		}
	case lexer.LBRACE, lexer.SEMI, lexer.IDENT, lexer.RBRACE, lexer.RPAREN, lexer.RBRACK, lexer.INT, lexer.STRING:
		// a field at the start of a line in a struct: x (int, int)
		if f.toks[c[j-1]].Pos.Line < f.toks[a].Pos.Line {
			d := 0
			for e := j - 1; e >= 0; e-- {
				switch f.toks[c[e]].Kind {
				case lexer.RBRACE:
					d++
				case lexer.LBRACE:
					if d == 0 {
						return e > 0 && (f.toks[c[e-1]].Kind == lexer.STRUCT || f.isPrimitiveKw(c[e-1]))
					}
					d--
				}
			}
		}
	}
	return false
}

// code: the tokens without comments, in order (the indexes of f.toks).
func (f *formatter) code() []int {
	var c []int
	for _, l := range f.lines {
		c = append(c, l.toks...)
	}
	return c
}

func isOperand(k lexer.Kind) bool {
	switch k {
	case lexer.IDENT, lexer.INT, lexer.FLOAT, lexer.STRING, lexer.CHAR, lexer.RPAREN, lexer.RBRACK, lexer.RBRACE,
		lexer.TRUE, lexer.FALSE, lexer.QUEST, lexer.INC, lexer.DEC:
		return true
	}
	return false
}

func isKeyword(k lexer.Kind) bool {
	switch k {
	case lexer.FUNC, lexer.VAR, lexer.TYPE, lexer.STRUCT, lexer.RETURN, lexer.SWITCH, lexer.CASE, lexer.DEFAULT, lexer.IF,
		lexer.ELSE, lexer.FOR, lexer.BREAK, lexer.CONTINUE, lexer.RANGE, lexer.RUN, lexer.SELECT, lexer.WORKER, lexer.DEFER,
		lexer.IMPORT, lexer.PRIVATE, lexer.CONST:
		return true
	}
	return false
}

// classify finds the generic brackets, the prefix operators and the braces of composite literals.
func (f *formatter) classify() {
	c := f.code()
	k := func(j int) lexer.Kind {
		if j < 0 || j >= len(c) {
			return lexer.EOF
		}
		return f.toks[c[j]].Kind
	}
	// generic types: Name<...> where everything up to the matching > can be a type, and a fitting token follows
	for j := range c {
		if k(j) != lexer.LSS || k(j-1) != lexer.IDENT || f.generic[c[j]] {
			continue
		}
		depth, end := 1, -1
	scan:
		for e := j + 1; e < len(c); e++ {
			switch k(e) {
			case lexer.IDENT, lexer.DOT, lexer.COMMA, lexer.LBRACK, lexer.RBRACK, lexer.FUNC, lexer.LPAREN, lexer.RPAREN:
			case lexer.COLON, lexer.OR: // constraints: func max<T: Ordered>, type Set<T: int | string>
				if kd := k(j - 2); kd != lexer.FUNC && kd != lexer.TYPE {
					break scan
				}
			case lexer.LSS:
				depth++
			case lexer.GTR:
				depth--
			case lexer.SHR:
				depth -= 2
			default:
				break scan
			}
			if depth <= 0 {
				end = e
				break
			}
		}
		if end < 0 {
			continue
		}
		switch k(end + 1) {
		case lexer.LPAREN, lexer.LBRACE, lexer.RPAREN, lexer.COMMA, lexer.SEMI, lexer.RBRACK, lexer.ASSIGN, lexer.DOT,
			lexer.GTR, lexer.SHR, lexer.RBRACE, lexer.EOF, lexer.COLON, lexer.LBRACK, lexer.STRUCT:
		default:
			if k(end+1) == lexer.IDENT && (f.text(c[end+1]) == "interface" || f.text(c[end+1]) == "enum") || f.endsStmt[c[end]] {
				break
			}
			if f.toks[c[end]].Pos.Line == f.toks[c[end+1]].Pos.Line {
				continue
			}
		}
		for e := j; e <= end; e++ {
			if kk := k(e); kk == lexer.LSS || kk == lexer.GTR || kk == lexer.SHR {
				f.generic[c[e]] = true
			}
		}
	}
	// prefix operators: not after an operand
	for j := range c {
		switch k(j) {
		case lexer.SUB, lexer.ADD, lexer.NOT, lexer.XOR, lexer.ARROW:
			p := k(j - 1)
			if j == 0 || f.endsStmt[c[j-1]] || !(isOperand(p) || (f.generic[c[j-1]] && p != lexer.LSS)) {
				f.unary[c[j]] = true
			}
		}
	}
	// function literals: func in an expression (after =, :=, (, a comma outside < >, return, :, run, defer, ...; not
	// after a name or ] where it is a type); the first { after its parameters is its body
	gdepth, braces := 0, 0
	for j := range c {
		switch k(j) {
		case lexer.LBRACE:
			braces++
		case lexer.RBRACE:
			braces--
		}
		// (at the start of a statement inside a function, func( is a literal that is called: func() { ... }();
		// at the top it is a method: func (p P) m())
		stmtStart := j > 0 && f.endsStmt[c[j-1]]
		switch kk := k(j); {
		case (kk == lexer.LSS) && f.generic[c[j]]:
			gdepth++
		case kk == lexer.GTR && f.generic[c[j]]:
			gdepth--
		case kk == lexer.SHR && f.generic[c[j]]:
			gdepth -= 2
		case kk == lexer.FUNC && j > 0 && (!stmtStart || braces > 0) && k(j+1) == lexer.LPAREN:
			switch p := k(j - 1); {
			case p == lexer.IDENT || p == lexer.RBRACK || p == lexer.LSS || p == lexer.GTR:
				continue // a type: f func(int), []func(), chan func(), Option<func()>
			case p == lexer.COMMA && gdepth > 0:
				continue // map<K, func()>
			}
			d := 0
			for e := j + 1; e < len(c); e++ {
				switch k(e) {
				case lexer.LPAREN, lexer.LBRACK:
					d++
				case lexer.RPAREN, lexer.RBRACK:
					d--
				case lexer.LBRACE:
					if d == 0 {
						f.funcBody[c[e]] = true
					}
				}
				if (k(e) == lexer.LBRACE && d == 0) || (d == 0 && f.endsStmt[c[e]]) {
					break
				}
			}
		}
	}
	// braces: a block or a composite literal. In the header of if/for/switch (and after func, type, struct, else) a {
	// at bracket depth 0 is the block, unless it follows an array or map type ([]T{...}, map<K, V>{...}).
	var kw lexer.Kind // the keyword that started the current statement
	start := true
	depth := 0
	// the body of a function literal inside an expression (switch testing.catch(func() { ... }) {) is a block of its
	// own: the statement around it goes on after its }
	type outer struct {
		kw    lexer.Kind
		depth int
	}
	var saved []outer
	inner := map[int]bool{}
	for j := range c {
		kk := k(j)
		if j > 0 && f.endsStmt[c[j-1]] {
			start, kw, depth = true, 0, 0
		}
		if start && kk != lexer.RBRACE && kk != lexer.PRIVATE { // (private func, private type, private const: the keyword after it)
			kw, start = kk, false
		}
		switch kk {
		case lexer.COLON:
			if depth <= 0 && (kw == lexer.CASE || kw == lexer.DEFAULT) { // case x: a statement follows
				start, kw = true, 0
			}
		case lexer.LPAREN, lexer.LBRACK:
			depth++
		case lexer.RPAREN, lexer.RBRACK:
			depth--
		case lexer.SEMI: // an explicit ; (in the header of a for it does not end the statement)
			if kw != lexer.FOR && kw != lexer.IF && kw != lexer.SWITCH { // if x := f(); x > 0 {
				start, kw, depth = true, 0, 0
			}
		case lexer.LBRACE:
			p := k(j - 1)
			header := depth <= 0 && (kw == lexer.IF || kw == lexer.FOR || kw == lexer.SWITCH || kw == lexer.SELECT ||
				kw == lexer.FUNC || kw == lexer.TYPE || kw == lexer.ELSE)
			isLit := false
			switch {
			case p == lexer.STRUCT || p == lexer.RPAREN || p == lexer.ELSE || isKeyword(p) || p == lexer.EOF:
			case p == lexer.IDENT && f.text(c[j-1]) == "interface":
			case p == lexer.IDENT && f.text(c[j-1]) == "extern" && (j == 1 || f.endsStmt[c[j-2]]): // extern { (a C library block)
			case p == lexer.IDENT || p == lexer.RBRACK || (p == lexer.GTR || p == lexer.SHR) && f.generic[c[j-1]]:
				// in a func or type declaration the { after a type is the body; in the header of if/for/switch
				// only an array or map type can have a literal
				decl := kw == lexer.FUNC || kw == lexer.TYPE
				isLit = !header || (!decl && f.arrayOrMapType(c, j-1))
				// T{} { and T{name: ...} are literals in a header too (the same rule as the parser's literalAhead)
				if header && !decl && p == lexer.IDENT && ((k(j+1) == lexer.RBRACE && (k(j+2) == lexer.LBRACE || k(j+2) == lexer.EQL ||
					k(j+2) == lexer.NEQ || k(j+2) == lexer.LAND || k(j+2) == lexer.LOR)) || (k(j+1) == lexer.IDENT && k(j+2) == lexer.COLON)) {
					isLit = true
				}
			case p == lexer.LBRACE || p == lexer.LPAREN || p == lexer.COMMA || p == lexer.COLON || p == lexer.LBRACK:
				isLit = true // an element of another literal: {1, 2}
			}
			if p == lexer.IDENT && k(j-2) == lexer.ELSE { // x := e else err { ... }
				isLit = false
			}
			if p == lexer.RPAREN { // []func(int){...}: a literal of an array (or map) of functions
				d, e := 0, j-1
				for ; e >= 0; e-- {
					if k(e) == lexer.RPAREN {
						d++
					} else if k(e) == lexer.LPAREN {
						d--
						if d == 0 {
							break
						}
					}
				}
				if e >= 2 && k(e-1) == lexer.FUNC && (k(e-2) == lexer.RBRACK || (k(e-2) == lexer.GTR || k(e-2) == lexer.SHR) && f.generic[c[e-2]]) {
					isLit = true
				}
				if e >= 2 && k(e-1) == lexer.RBRACK && k(e-2) == lexer.LBRACK { // [](string, int){...}: an array of tuples
					isLit = true
				}
			}
			if f.funcBody[c[j]] {
				isLit = false
			}
			if isLit {
				f.lit[c[j]] = true
				depth++
			} else if f.funcBody[c[j]] && depth > 0 {
				saved = append(saved, outer{kw, depth})
				inner[c[j]] = true
				f.headerKw[c[j]] = lexer.FUNC
				start, kw, depth = true, 0, 0
			} else {
				f.headerKw[c[j]] = kw
				start, kw, depth = true, 0, 0
			}
		case lexer.RBRACE:
			m := f.matching(c, j)
			if inner[m] && len(saved) > 0 {
				o := saved[len(saved)-1]
				saved = saved[:len(saved)-1]
				start, kw, depth = false, o.kw, o.depth
			} else if !f.lit[m] {
				start, kw, depth = true, 0, 0
			} else {
				depth--
			}
		}
	}
}

// matchingTok gives the { (a token index) that the } at token index t closes.
func (f *formatter) matchingTok(t int) int {
	if j := f.codePos[t]; j >= 0 {
		return f.matching(f.codeToks, j)
	}
	return -1
}

// matching gives the token (index into f.toks) of the { that the } at c[j] closes.
func (f *formatter) matching(c []int, j int) int {
	d := 0
	for e := j; e >= 0; e-- {
		switch f.toks[c[e]].Kind {
		case lexer.RBRACE:
			d++
		case lexer.LBRACE:
			d--
			if d == 0 {
				return c[e]
			}
		}
	}
	return -1
}

// arrayOrMapType: does the type that ends at c[j] start with [] or map< or set<?
func (f *formatter) arrayOrMapType(c []int, j int) bool {
	for j >= 0 {
		t := f.toks[c[j]]
		switch {
		case (t.Kind == lexer.GTR || t.Kind == lexer.SHR) && f.generic[c[j]]:
			d := 0
			for ; j >= 0; j-- {
				switch f.toks[c[j]].Kind {
				case lexer.GTR:
					d++
				case lexer.SHR:
					d += 2
				case lexer.LSS:
					d--
				}
				if d <= 0 {
					break
				}
			}
			j-- // the name before <
			if j >= 0 && (f.text(c[j]) == "map" || f.text(c[j]) == "set") {
				return true
			}
			continue
		case t.Kind == lexer.IDENT || t.Kind == lexer.DOT:
			if t.Kind == lexer.IDENT && j > 0 && f.toks[c[j-1]].Kind == lexer.DOT {
				j--
				continue
			}
			if t.Kind == lexer.DOT {
				j--
				continue
			}
			j--
			return j >= 1 && f.toks[c[j]].Kind == lexer.RBRACK && f.toks[c[j-1]].Kind == lexer.LBRACK
		default:
			return false
		}
	}
	return false
}

// space: is there a space between token a and token b (indexes into f.toks) on one line?
func (f *formatter) space(a, b int) bool {
	ka, kb := f.toks[a].Kind, f.toks[b].Kind
	ta := f.text(a)
	switch {
	case kb == lexer.COMMENT:
		return true
	case f.unary[a]:
		return false
	case ka == lexer.LPAREN || ka == lexer.LBRACK || ka == lexer.DOT || ka == lexer.DOTDOT:
		return false
	case kb == lexer.SEMI && (isKeyword(ka) || ka == lexer.SEMI): // for ; i < n; i++ and for i := 0; ; i++
		return true
	case kb == lexer.RPAREN || kb == lexer.RBRACK || kb == lexer.COMMA || kb == lexer.SEMI || kb == lexer.DOT ||
		kb == lexer.COLON || kb == lexer.INC || kb == lexer.DEC || kb == lexer.QUEST || kb == lexer.DOTDOT:
		return false
	case f.generic[a] && ka == lexer.LSS, f.generic[b]:
		return false
	case f.generic[a]: // after the closing > of a generic type: like after a name
		return !(kb == lexer.LPAREN || kb == lexer.LBRACE && f.lit[b] || kb == lexer.LBRACK && f.kind(b+1) != lexer.RBRACK)
	case ka == lexer.LBRACE:
		return !f.lit[a] && kb != lexer.RBRACE
	case kb == lexer.RBRACE:
		return ka != lexer.LBRACE && !f.litClose(b)
	case kb == lexer.LBRACE:
		return !f.lit[b] || !(ka == lexer.IDENT || ka == lexer.RBRACK || ka == lexer.RPAREN) // (RPAREN: []func(int){})
	case kb == lexer.LPAREN:
		if ka == lexer.FUNC { // func (p P) m() is a method, func(int) a function type: keep what was written
			return f.toks[a].End < f.toks[b].Off
		}
		if ka == lexer.RBRACE && f.funcBody[f.matchingTok(a)] { // func() { ... }(): a call of a function literal
			return false
		}
		if (ka == lexer.IDENT || ka == lexer.RPAREN) && f.tupleType(a, b) {
			return true
		}
		return !(ka == lexer.IDENT || ka == lexer.RPAREN || ka == lexer.RBRACK || ka == lexer.STRING)
	case kb == lexer.LBRACK:
		if f.kind(b+1) == lexer.RBRACK { // the start of an array type []T
			return !(ka == lexer.RBRACK || ka == lexer.LPAREN || ka == lexer.LBRACK)
		}
		return !(ka == lexer.IDENT || ka == lexer.RPAREN || ka == lexer.RBRACK || ka == lexer.STRING)
	case ka == lexer.RBRACK && f.toks[a].Off > 0 && f.prevIsOpenBrack(a): // [] directly followed by the element type
		return false
	case ka == lexer.ARROW && f.unary[a]:
		return false
	}
	_ = ta
	return true
}

// prevIsOpenBrack: is the token before a ] its [ (so that [] is the start of an array type)?
func (f *formatter) prevIsOpenBrack(a int) bool {
	return a > 0 && f.toks[a-1].Kind == lexer.LBRACK
}

// litClose: is the } at b the end of a composite literal?
func (f *formatter) litClose(b int) bool {
	d := 0
	for e := b; e >= 0; e-- {
		switch f.toks[e].Kind {
		case lexer.RBRACE:
			d++
		case lexer.LBRACE:
			d--
			if d == 0 {
				return f.lit[e]
			}
		}
	}
	return false
}

// outLine is a line of output: indentation, cells (aligned in columns, see align) and a comment.
type outLine struct {
	indent int
	cells  []string
	blank  bool // an empty line comes before it
	empty  bool // a line without code (only a comment)
}

func (f *formatter) format() []byte {
	var stack []bracket
	cont := 0 // extra indentation of a continued statement
	var outs []outLine
	var roles []string // per output line: the role of the innermost bracket ("" if none)
	pendingComments := []int{}
	pcLine := map[int]int{} // output line of a comment -> its line in f.lines
	for li, l := range f.lines {
		if len(l.toks) == 0 { // only a comment: indented like the next line with code (see below)
			outs = append(outs, outLine{cells: []string{l.comment}, blank: l.blank, empty: true})
			pcLine[len(outs)-1] = li
			roles = append(roles, "")
			pendingComments = append(pendingComments, len(outs)-1)
			continue
		}
		// closing brackets at the start of the line close before the indentation is decided
		depthBefore := cont
		for _, b := range stack {
			if b.counts {
				depthBefore++
			}
		}
		i := 0
		for i < len(l.toks) {
			k := f.toks[l.toks[i]].Kind
			if k != lexer.RPAREN && k != lexer.RBRACK && k != lexer.RBRACE || len(stack) == 0 {
				break
			}
			cont = stack[len(stack)-1].contAfter
			stack = stack[:len(stack)-1]
			i++
		}
		indent := cont
		lineCont := cont // the continuation indentation of this line
		for _, b := range stack {
			if b.counts {
				indent++
			}
		}
		first := f.toks[l.toks[0]].Kind
		inSwitch := len(stack) > 0 && stack[len(stack)-1].role == "switch"
		if inSwitch && (first == lexer.CASE || first == lexer.DEFAULT) {
			indent--
		}
		for _, pc := range pendingComments { // comments directly above take this indentation
			outs[pc].indent = indent
			// a comment at the end of a block (before its } or the next case) stays inside the block if it was
			// written further to the right than the line after it
			if f.lines[pcLine[pc]].col > f.toks[l.toks[0]].Pos.Col {
				switch {
				case first == lexer.CASE || first == lexer.DEFAULT:
					outs[pc].indent = indent + 1
				case i > 0:
					outs[pc].indent = depthBefore
				}
			}
		}
		pendingComments = pendingComments[:0]
		role := ""
		if len(stack) > 0 {
			role = stack[len(stack)-1].role
		}
		// the rest of the line: brackets that open (and close again)
		opened := len(stack)
		lineStart := len(stack)
		for _, ti := range l.toks[i:] {
			t := f.toks[ti]
			switch t.Kind {
			case lexer.LPAREN, lexer.LBRACK, lexer.LBRACE:
				b := bracket{kind: t.Kind, contAfter: cont}
				if t.Kind == lexer.LBRACE && !f.lit[ti] && !f.funcBody[ti] { // the block of a statement: it ends the
					b.contAfter = 0 // continued statement (its } is at the level of the statement)
					b.stmtBlock = true
				}
				switch {
				case t.Kind == lexer.LBRACE && f.lit[ti]:
					b.role = "lit"
				case t.Kind == lexer.LBRACE && ti > 0 && (f.toks[ti-1].Kind == lexer.STRUCT || f.isPrimitiveKw(ti-1)):
					b.role = "struct"
				case t.Kind == lexer.LBRACE && (f.headerKw[ti] == lexer.SWITCH || f.headerKw[ti] == lexer.SELECT):
					b.role = "switch"
				case t.Kind == lexer.LPAREN && ti > 0 && f.toks[ti-1].Kind == lexer.CONST:
					b.role = "decl"
				}
				stack = append(stack, b)
			case lexer.RPAREN, lexer.RBRACK, lexer.RBRACE:
				if len(stack) > 0 {
					cont = stack[len(stack)-1].contAfter
					stack = stack[:len(stack)-1]
				}
				if len(stack) < opened {
					opened = len(stack)
				}
			}
		}
		// of the brackets this line leaves open, the last one indents the lines after it
		if len(stack) > opened || len(stack) > lineStart {
			for j := max(opened, 0); j < len(stack); j++ {
				stack[j].counts = j == len(stack)-1
			}
			top := stack[len(stack)-1]
			cont = 0
			if !(top.kind == lexer.LBRACE && top.role != "lit" && top.stmtBlock) {
				cont = lineCont // inside a bracket on a continued line: one level deeper than that line
			}
		} else {
			last := f.toks[l.toks[len(l.toks)-1]]
			switch {
			case continues(last.Kind) && !f.generic[l.toks[len(l.toks)-1]]:
				if cont == 0 {
					cont = 1
				}
			case last.Kind == lexer.COMMA && len(stack) > 0 && stack[len(stack)-1].kind != lexer.LBRACE:
			default:
				cont = 0
			}
		}
		for _, ti := range l.toks {
			if f.toks[ti].Kind == lexer.STRING {
				f.mlIndent[ti] = max(indent, 0)
			}
		}
		outs = append(outs, outLine{indent: max(indent, 0), cells: f.cells(l.toks, role), blank: l.blank})
		if l.comment != "" {
			outs[len(outs)-1].cells = append(outs[len(outs)-1].cells, l.comment)
		}
		roles = append(roles, role)
	}
	for _, pc := range pendingComments { // comments at the end of the file
		outs[pc].indent = 0
	}
	align(outs)
	var b bytes.Buffer
	for i, o := range outs {
		// no empty line at the start of a block or before its end
		if o.blank && i > 0 && !strings.HasSuffix(strings.Join(outs[i-1].cells, ""), "{") && !strings.HasPrefix(o.cells[0], "}") {
			b.WriteByte('\n')
		}
		b.WriteString(strings.Repeat("\t", o.indent))
		b.WriteString(strings.Join(o.cells, ""))
		b.WriteByte('\n')
	}
	return b.Bytes()
}

// continues: does a line that ends with a token of kind k continue on the next line (a binary operator, =, := ...)?
func continues(k lexer.Kind) bool {
	switch k {
	case lexer.ADD, lexer.SUB, lexer.MUL, lexer.QUO, lexer.REM, lexer.AND, lexer.OR, lexer.XOR, lexer.SHL, lexer.SHR,
		lexer.AND_NOT, lexer.LAND, lexer.LOR, lexer.EQL, lexer.NEQ, lexer.LSS, lexer.LEQ, lexer.GTR, lexer.GEQ,
		lexer.ASSIGN, lexer.DEFINE, lexer.ADD_ASSIGN, lexer.SUB_ASSIGN, lexer.MUL_ASSIGN, lexer.QUO_ASSIGN,
		lexer.REM_ASSIGN, lexer.AND_ASSIGN, lexer.OR_ASSIGN, lexer.XOR_ASSIGN, lexer.SHL_ASSIGN, lexer.SHR_ASSIGN,
		lexer.AND_NOT_ASSIGN, lexer.ARROW, lexer.DOT:
		return true
	}
	return false
}

// join writes tokens with the spaces between them.
func (f *formatter) join(ts []int) string {
	var b strings.Builder
	for j, ti := range ts {
		if j > 0 && f.space(ts[j-1], ti) {
			b.WriteByte(' ')
		}
		b.WriteString(f.text(ti))
	}
	return b.String()
}

// cells splits the code of a line into the columns that are aligned with the lines around it (see align): a struct
// field (names, type), a constant in a block (name, type, = value) and a key: value in a multi-line literal.
func (f *formatter) cells(ts []int, role string) []string {
	k := func(j int) lexer.Kind { return f.toks[ts[j]].Kind }
	switch role {
	case "struct":
		j := 0
		if k(0) == lexer.IDENT {
			for j = 1; j+1 < len(ts) && k(j) == lexer.COMMA && k(j+1) == lexer.IDENT; j += 2 {
			}
			tuple := j < len(ts) && k(j) == lexer.LPAREN && f.toks[ts[j]].Off > f.toks[ts[j-1]].End // a field pos (int, int)
			if j < len(ts) && k(j) != lexer.SEMI && (k(j) != lexer.LPAREN || tuple) && k(j) != lexer.RBRACE {
				return []string{f.join(ts[:j]) + " ", f.join(ts[j:])}
			}
		}
	case "decl":
		if k(0) == lexer.IDENT && len(ts) > 1 {
			eq := -1
			for j := range ts {
				if k(j) == lexer.ASSIGN {
					eq = j
					break
				}
			}
			switch {
			case eq == 1:
				return []string{f.join(ts[:1]) + " ", f.join(ts[1:])}
			case eq > 1:
				return []string{f.join(ts[:1]) + " ", f.join(ts[1:eq]) + " ", f.join(ts[eq:])}
			}
		}
	case "lit":
		d := 0
		for j := range ts {
			switch k(j) {
			case lexer.LPAREN, lexer.LBRACK, lexer.LBRACE:
				d++
			case lexer.RPAREN, lexer.RBRACK, lexer.RBRACE:
				d--
			case lexer.COLON:
				if d == 0 && j+1 < len(ts) {
					return []string{f.join(ts[:j+1]) + " ", f.join(ts[j+1:])}
				}
			}
		}
	}
	// a function on one line: func f() int { return 1 } (the bodies of consecutive ones line up)
	if k(0) == lexer.FUNC || k(0) == lexer.PRIVATE && len(ts) > 1 && k(1) == lexer.FUNC {
		for j := range ts {
			if k(j) == lexer.LBRACE && !f.lit[ts[j]] {
				if j > 0 && k(len(ts)-1) == lexer.RBRACE && f.closes(ts, j) {
					return []string{f.join(ts[:j]) + " ", f.join(ts[j:])}
				}
				break
			}
		}
	}
	return []string{f.join(ts)}
}

// closes: does the last token of ts close the { at ts[j]?
func (f *formatter) closes(ts []int, j int) bool {
	d := 0
	for e := j; e < len(ts); e++ {
		switch f.toks[ts[e]].Kind {
		case lexer.LBRACE:
			d++
		case lexer.RBRACE:
			d--
			if d == 0 {
				return e == len(ts)-1
			}
		}
	}
	return false
}

// align pads the cells as a tabwriter does: column c of a run of consecutive lines (with the same indentation, no
// empty line between them) that all have a cell after column c, gets the width of the widest cell in the run. A
// comment at the end of a line is its last cell, so comments of consecutive lines line up.
func align(outs []outLine) {
	// every cell but the last gets one space after it (a code cell of a line with a comment)
	for i := range outs {
		o := &outs[i]
		if !o.empty && len(o.cells) >= 2 && !strings.HasSuffix(o.cells[len(o.cells)-2], " ") {
			o.cells[len(o.cells)-2] += " "
		}
	}
	for col := 0; ; col++ {
		any := false
		for i := 0; i < len(outs); {
			if outs[i].empty || len(outs[i].cells) <= col+1 {
				i++
				continue
			}
			any = true
			j := i + 1
			for j < len(outs) && !outs[j].empty && !outs[j].blank && outs[j].indent == outs[i].indent && len(outs[j].cells) > col+1 {
				j++
			}
			w := 0
			for k := i; k < j; k++ {
				w = max(w, width(outs[k].cells[col]))
			}
			for k := i; k < j; k++ {
				if n := width(outs[k].cells[col]); n < w {
					outs[k].cells[col] += strings.Repeat(" ", w-n)
				}
			}
			i = j
		}
		if !any {
			break
		}
	}
}

// width is the width of the last line of s (a """ string goes over several).
func width(s string) int {
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return utf8.RuneCountInString(s)
}

// sameTokens checks that the formatted code has the same tokens (and comments) as the source.
func sameTokens(src, out []byte) error {
	a, err := lexer.LexComments("", src)
	if err != nil {
		return err
	}
	b, err := lexer.LexComments("", out)
	if err != nil {
		return fmt.Errorf("format: the result does not read back: %v", err)
	}
	strip := func(ts []tok) []string {
		var r []string
		for _, t := range ts {
			if t.Kind == lexer.SEMI || t.Kind == lexer.EOF {
				continue
			}
			r = append(r, fmt.Sprintf("%d %s", t.Kind, t.Text))
		}
		return r
	}
	x, y := strip(a), strip(b)
	if len(x) != len(y) {
		return fmt.Errorf("format: internal error: %d tokens became %d", len(x), len(y))
	}
	for i := range x {
		if x[i] != y[i] {
			return fmt.Errorf("format: internal error: token %d changed from %q to %q", i, x[i], y[i])
		}
	}
	return nil
}

// isPrimitiveKw: is token i the word primitive of type P primitive { ... }?
func (f *formatter) isPrimitiveKw(i int) bool {
	return i >= 2 && f.toks[i].Kind == lexer.IDENT && f.toks[i].Text == "primitive" && f.toks[i-1].Kind == lexer.IDENT &&
		f.toks[i-2].Kind == lexer.TYPE
}
