// Package lexer turns source code into tokens. As in Go, a semicolon is inserted automatically after certain
// tokens at the end of a line.
package lexer

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"cgr/internal/diag"
)

type Kind int

const (
	EOF Kind = iota
	IDENT
	INT
	FLOAT
	STRING
	CHAR

	// keywords
	FUNC
	VAR
	TYPE
	STRUCT
	RETURN
	SWITCH
	CASE
	DEFAULT
	TRUE
	FALSE
	IF
	ELSE
	FOR
	BREAK
	CONTINUE
	RANGE
	RUN
	SELECT
	WORKER
	DEFER
	IMPORT
	PRIVATE
	CONST

	// operators and punctuation
	ADD
	SUB
	MUL
	QUO
	REM
	ASSIGN
	DEFINE
	LPAREN
	RPAREN
	LBRACE
	RBRACE
	LBRACK
	RBRACK
	COMMA
	SEMI
	DOT
	DOTDOT
	COLON
	QUEST

	// comparison and logic
	NOT
	EQL
	NEQ
	LSS
	LEQ
	GTR
	GEQ
	LAND
	LOR

	// bit operators
	AND     // &
	OR      // |
	XOR     // ^ (also: unary complement)
	SHL     // <<
	SHR     // >>
	AND_NOT // &^

	// ++ -- and compound assignment
	INC
	DEC
	ADD_ASSIGN
	SUB_ASSIGN
	MUL_ASSIGN
	QUO_ASSIGN
	REM_ASSIGN
	AND_ASSIGN
	OR_ASSIGN
	XOR_ASSIGN
	SHL_ASSIGN
	SHR_ASSIGN
	AND_NOT_ASSIGN
	ARROW // <-
	// COMMENT is a // comment up to the end of the line (only with LexComments, for the formatter)
	COMMENT
)

var kindNames = map[Kind]string{
	EOF: "end of file", COMMENT: "comment", IDENT: "name", INT: "number", FLOAT: "float", STRING: "string", CHAR: "character", RANGE: "range", RUN: "run", SELECT: "select", WORKER: "worker", DEFER: "defer", IMPORT: "import", PRIVATE: "private", CONST: "const", ARROW: "<-",
	FUNC: "func", VAR: "var", TYPE: "type", STRUCT: "struct", RETURN: "return", SWITCH: "switch", CASE: "case", DEFAULT: "default",
	ADD: "+", SUB: "-", MUL: "*", QUO: "/", REM: "%", ASSIGN: "=", DEFINE: ":=",
	LPAREN: "(", RPAREN: ")", LBRACE: "{", RBRACE: "}", LBRACK: "[", RBRACK: "]",
	COMMA: ",", SEMI: ";", DOT: ".", DOTDOT: "..", COLON: ":", QUEST: "?",
	TRUE: "true", FALSE: "false", IF: "if", ELSE: "else", FOR: "for", BREAK: "break", CONTINUE: "continue",
	NOT: "!", EQL: "==", NEQ: "!=", LSS: "<", LEQ: "<=", GTR: ">", GEQ: ">=", LAND: "&&", LOR: "||",
	AND: "&", OR: "|", XOR: "^", SHL: "<<", SHR: ">>", AND_NOT: "&^",
	AND_ASSIGN: "&=", OR_ASSIGN: "|=", XOR_ASSIGN: "^=", SHL_ASSIGN: "<<=", SHR_ASSIGN: ">>=", AND_NOT_ASSIGN: "&^=",
	INC: "++", DEC: "--", ADD_ASSIGN: "+=", SUB_ASSIGN: "-=", MUL_ASSIGN: "*=", QUO_ASSIGN: "/=", REM_ASSIGN: "%=",
}

func (k Kind) String() string { return kindNames[k] }

var keywords = map[string]Kind{
	"func": FUNC, "var": VAR, "type": TYPE, "struct": STRUCT, "return": RETURN, "switch": SWITCH, "case": CASE, "default": DEFAULT,
	"true": TRUE, "false": FALSE, "if": IF, "else": ELSE, "for": FOR, "break": BREAK, "continue": CONTINUE,
	"range": RANGE, "run": RUN, "select": SELECT, "worker": WORKER, "defer": DEFER, "import": IMPORT, "private": PRIVATE, "const": CONST,
}

type Token struct {
	Kind Kind
	Text string
	Pos  diag.Pos
	// Fixed: a string between backquotes (`...`). It is never translated (see the module text); otherwise it is the
	// same as a string between double quotes.
	Fixed bool
	// Off and End: the bytes of the token in the source (src[Off:End] is the text as written; for an implicit ';'
	// Off == End).
	Off, End int
}

// Describe returns a readable description for error messages.
func (t Token) Describe() string {
	switch t.Kind {
	case IDENT:
		return "name '" + t.Text + "'"
	case INT:
		return "number " + t.Text
	case FLOAT:
		return "float " + t.Text
	case STRING:
		return "string"
	case CHAR:
		return "character '" + t.Text + "'"
	case SEMI:
		if t.Text == "\n" {
			return "end of line"
		}
	case EOF:
		return "end of file"
	}
	return "'" + t.Kind.String() + "'"
}

// As in Go: after these tokens at the end of a line an implicit ';' follows.
func needsSemi(k Kind) bool {
	switch k {
	// GTR/SHR: the end of a type like Option<int> or Option<Option<int>> at the end of a line
	case IDENT, INT, FLOAT, STRING, CHAR, RETURN, RPAREN, RBRACK, RBRACE, TRUE, FALSE, BREAK, CONTINUE, INC, DEC, QUEST, GTR, SHR:
		return true
	}
	return false
}

type lexer struct {
	file      string
	src       []byte
	i         int
	line, col int
	toks      []Token
	last      Kind
	start     int  // the byte where the current token starts
	comments  bool // keep comments as COMMENT tokens
}

func Lex(src []byte) (toks []Token, err error) { return LexFile("", src) }

// LexFile is Lex for a file: every position gets the file name (for error messages).
func LexFile(file string, src []byte) (toks []Token, err error) {
	defer diag.Recover(&err)
	l := &lexer{file: file, src: src, line: 1, col: 1, last: SEMI}
	l.run()
	return l.toks, nil
}

// LexComments is LexFile that also returns the comments, as COMMENT tokens (for the formatter). They do not change
// where implicit semicolons go.
func LexComments(file string, src []byte) (toks []Token, err error) {
	defer diag.Recover(&err)
	l := &lexer{file: file, src: src, line: 1, col: 1, last: SEMI, comments: true}
	l.run()
	return l.toks, nil
}

func (l *lexer) pos() diag.Pos { return diag.Pos{File: l.file, Line: l.line, Col: l.col} }

func (l *lexer) peek(off int) byte {
	if l.i+off < len(l.src) {
		return l.src[l.i+off]
	}
	return 0
}

func (l *lexer) advance() byte {
	c := l.src[l.i]
	l.i++
	if c == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return c
}

func (l *lexer) emit(k Kind, text string, p diag.Pos) {
	l.toks = append(l.toks, Token{Kind: k, Text: text, Pos: p, Off: l.start, End: l.i})
	l.last = k
}

func isLetter(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
func isDigit(c byte) bool { return c >= '0' && c <= '9' }

var single = map[byte]Kind{
	'(': LPAREN, ')': RPAREN, '{': LBRACE, '}': RBRACE, '[': LBRACK, ']': RBRACK,
	',': COMMA, ';': SEMI, '.': DOT, '?': QUEST,
}

func (l *lexer) run() {
	for l.i < len(l.src) {
		c := l.src[l.i]
		p := l.pos()
		l.start = l.i
		switch {
		case c == '\n':
			if needsSemi(l.last) {
				l.emit(SEMI, "\n", p)
			}
			l.advance()
		case c == ' ' || c == '\t' || c == '\r':
			l.advance()
		case c == '/' && l.peek(1) == '/':
			for l.i < len(l.src) && l.src[l.i] != '\n' {
				l.advance()
			}
			if l.comments {
				end := l.i
				for end > l.start && (l.src[end-1] == ' ' || l.src[end-1] == '\t' || l.src[end-1] == '\r') {
					end--
				}
				l.toks = append(l.toks, Token{Kind: COMMENT, Text: string(l.src[l.start:end]), Pos: p, Off: l.start, End: end})
			}
		case isLetter(c):
			start := l.i
			for l.i < len(l.src) && (isLetter(l.src[l.i]) || isDigit(l.src[l.i])) {
				l.advance()
			}
			text := string(l.src[start:l.i])
			if k, ok := keywords[text]; ok && l.last != DOT { // (after a dot a keyword is a name: w.run(), p.select)
				l.emit(k, text, p)
			} else {
				l.emit(IDENT, text, p)
			}
		case c == '.' && l.peek(1) == '.': // a[i..j]
			l.advance()
			l.advance()
			l.emit(DOTDOT, "..", p)
		case c == '.' && isDigit(l.peek(1)) && (l.last == IDENT || l.last == RPAREN || l.last == RBRACK || l.last == QUEST ||
			l.last == INT && len(l.toks) >= 2 && l.toks[len(l.toks)-2].Kind == DOT): // (t.1.0)
			l.advance() // t.0: an element of a tuple, not the number .0
			l.emit(DOT, ".", p)
		case isDigit(c), c == '.' && isDigit(l.peek(1)):
			l.number(p)
		case c == '"', c == '`':
			l.str(p)
		case c == '\'':
			l.char(p)
		case c == ':':
			l.advance()
			if l.peek(0) == '=' {
				l.advance()
				l.emit(DEFINE, ":=", p)
			} else {
				l.emit(COLON, ":", p)
			}
		case c == '+' || c == '-' || c == '*' || c == '/' || c == '%' ||
			c == '=' || c == '!' || c == '<' || c == '>' || c == '&' || c == '|' || c == '^':
			l.operator(c, p)
		default:
			k, ok := single[c]
			if !ok {
				if c >= 0x80 { // the whole character, not its first byte
					r, _ := utf8.DecodeRune(l.src[l.i:])
					if unicode.IsLetter(r) {
						panic(diag.Errorf(p, "unexpected character %q: a name consists of ASCII letters, digits and _", r))
					}
					panic(diag.Errorf(p, "unexpected character %q (U+%04X)", r, r))
				}
				panic(diag.Errorf(p, "unexpected character %q", c))
			}
			l.advance()
			l.emit(k, string(c), p)
		}
	}
	l.start = l.i
	if needsSemi(l.last) {
		l.emit(SEMI, "\n", l.pos())
	}
	l.emit(EOF, "", l.pos())
}

// number reads an integer (decimal, or 0x.. / 0o.. / 0b..) or a float: digits with a
// decimal point (`1.5`, `.5`) and/or an exponent (`2e10`, `1.5e-3`). A digit must follow the point.
func (l *lexer) number(p diag.Pos) {
	start := l.i
	digits := func() {
		for l.i < len(l.src) && isDigit(l.src[l.i]) {
			l.advance()
		}
	}
	// Prefixed numbers (0x1F etc.) and whatever letters/digits are attached to them: the parser rejects invalid forms.
	rest := func() {
		for l.i < len(l.src) && (isLetter(l.src[l.i]) || isDigit(l.src[l.i])) {
			l.advance()
		}
	}
	if c := l.peek(1); l.peek(0) == '0' && (c == 'x' || c == 'X' || c == 'o' || c == 'O' || c == 'b' || c == 'B') {
		rest()
		l.emit(INT, string(l.src[start:l.i]), p)
		return
	}
	digits()
	kind := INT
	if l.last == DOT { // t.0.1: elements, not the number 0.1
		l.emit(INT, string(l.src[start:l.i]), p)
		return
	}
	if l.peek(0) == '.' && isDigit(l.peek(1)) {
		kind = FLOAT
		l.advance()
		digits()
	}
	if e := l.peek(0); e == 'e' || e == 'E' {
		off := 1
		if s := l.peek(1); s == '+' || s == '-' {
			off = 2
		}
		if isDigit(l.peek(off)) {
			kind = FLOAT
			for i := 0; i < off; i++ {
				l.advance()
			}
			digits()
		}
	}
	rest()
	l.emit(kind, string(l.src[start:l.i]), p)
}

func (l *lexer) str(p diag.Pos) {
	if l.peek(0) == '"' && l.peek(1) == '"' && l.peek(2) == '"' {
		l.multiline(p)
		return
	}
	quote := l.advance() // opening " or `
	var buf []byte
	if quote == '`' { // a raw string, as in Go: no escapes, may span lines (a \r is left out)
		for {
			if l.i >= len(l.src) {
				panic(diag.Errorf(p, "unterminated raw string (a ` is missing)"))
			}
			c := l.advance()
			if c == '`' {
				break
			}
			if c != '\r' {
				buf = append(buf, c)
			}
		}
		if !utf8.Valid(buf) {
			panic(diag.Errorf(p, "string contains invalid UTF-8 (save the source file as UTF-8)"))
		}
		l.emit(STRING, string(buf), p)
		l.toks[len(l.toks)-1].Fixed = true
		return
	}
	for {
		if l.i >= len(l.src) || l.src[l.i] == '\n' {
			panic(diag.Errorf(p, "unterminated string"))
		}
		c := l.advance()
		if c == quote {
			break
		}
		if c != '\\' {
			buf = append(buf, c)
			continue
		}
		buf = utf8.AppendRune(buf, l.escape(p, "string"))
	}
	if !utf8.Valid(buf) {
		panic(diag.Errorf(p, "string contains invalid UTF-8 (save the source file as UTF-8)"))
	}
	l.emit(STRING, string(buf), p)
	l.toks[len(l.toks)-1].Fixed = quote == '`'
}

// multiline reads a string over several lines, as in Swift:
//
//	text := """
//	    first line
//	      second line, indented two more
//	    """
//
// The text starts on the line after the opening """ and ends before the line with the closing """. The indentation of
// that closing line is removed from every line (a line with text may not be indented less); so the text can be
// indented with the code around it. The last line break (before the closing """) is not part of the text: end with
// an empty line for a final "\n". Escapes work as in "..."; a \ at the end of a line joins it with the next line.
// Inside the text, " and "" need no escape; a line that starts with """ is the end.
func (l *lexer) multiline(p diag.Pos) {
	l.advance()
	l.advance()
	l.advance()
	for l.i < len(l.src) && (l.src[l.i] == ' ' || l.src[l.i] == '\t' || l.src[l.i] == '\r') {
		l.advance()
	}
	if l.i >= len(l.src) || l.src[l.i] != '\n' {
		panic(diag.Errorf(l.pos(), "after an opening \"\"\" the text starts on the next line"))
	}
	l.advance()
	// the lines up to the closing """, as written
	type rawLine struct {
		text string
		pos  diag.Pos
	}
	var lines []rawLine
	indent := ""
	for {
		if l.i >= len(l.src) {
			panic(diag.Errorf(p, "unterminated string: the closing \"\"\" is missing (on a line of its own)"))
		}
		start, lp := l.i, l.pos()
		for l.i < len(l.src) && (l.src[l.i] == ' ' || l.src[l.i] == '\t') {
			l.advance()
		}
		if l.peek(0) == '"' && l.peek(1) == '"' && l.peek(2) == '"' {
			indent = string(l.src[start:l.i])
			l.advance()
			l.advance()
			l.advance()
			break
		}
		for l.i < len(l.src) && l.src[l.i] != '\n' {
			l.advance()
		}
		lines = append(lines, rawLine{strings.TrimSuffix(string(l.src[start:l.i]), "\r"), lp})
		if l.i < len(l.src) {
			l.advance() // the line break
		}
	}
	// remove the indentation of the closing line, then join and read the escapes
	var text []byte
	for i, ln := range lines {
		t := ln.text
		if strings.TrimLeft(t, " \t") == "" {
			t = ""
		} else if !strings.HasPrefix(t, indent) {
			panic(diag.Errorf(ln.pos, "this line of the string is indented less than its closing \"\"\" (or with other whitespace)"))
		} else {
			t = t[len(indent):]
		}
		if i > 0 {
			text = append(text, '\n')
		}
		text = append(text, t...)
	}
	sub := &lexer{src: text, line: 1, col: 1}
	var buf []byte
	for sub.i < len(sub.src) {
		c := sub.advance()
		switch {
		case c != '\\':
			buf = append(buf, c)
		case sub.peek(0) == '\n': // a \ at the end of a line: the line goes on on the next one
			sub.advance()
		default:
			buf = utf8.AppendRune(buf, sub.escape(p, "string"))
		}
	}
	if !utf8.Valid(buf) {
		panic(diag.Errorf(p, "string contains invalid UTF-8 (save the source file as UTF-8)"))
	}
	l.emit(STRING, string(buf), p)
}

// escape reads the characters after a backslash in a string or character.
func (l *lexer) escape(p diag.Pos, what string) rune {
	if l.i >= len(l.src) {
		panic(diag.Errorf(p, "unterminated %s", what))
	}
	switch e := l.advance(); e {
	case 'n':
		return '\n'
	case 't':
		return '\t'
	case 'r':
		return '\r'
	case '0':
		return 0
	case '\\':
		return '\\'
	case '"':
		return '"'
	case '\'':
		return '\''
	case '`':
		return '`'
	case 'x': // \x1b: a character below 0x80 (a string is always valid UTF-8; write others as \u{...} or as themselves)
		v := 0
		for k := 0; k < 2; k++ {
			d := l.hexDigit(p)
			if d < 0 {
				panic(diag.Errorf(p, "\\x needs two hexadecimal digits, as in \\x1b"))
			}
			v = v*16 + d
		}
		if v >= 0x80 {
			panic(diag.Errorf(p, "\\x%02x is not a character on its own (strings are UTF-8): write \\u{%x} or the character itself", v, v))
		}
		return rune(v)
	case 'u': // \u{263A}: a Unicode code point
		if l.i >= len(l.src) || l.src[l.i] != '{' {
			panic(diag.Errorf(p, "write a code point as \\u{263A}"))
		}
		l.advance()
		v, n := 0, 0
		for l.i < len(l.src) && l.src[l.i] != '}' {
			d := l.hexDigit(p)
			if d < 0 || n == 6 {
				panic(diag.Errorf(p, "\\u{...} needs 1 to 6 hexadecimal digits, as in \\u{263A}"))
			}
			v = v*16 + d
			n++
		}
		if l.i >= len(l.src) || n == 0 {
			panic(diag.Errorf(p, "\\u{...} needs 1 to 6 hexadecimal digits, as in \\u{263A}"))
		}
		l.advance() // }
		if v > 0x10FFFF || (v >= 0xD800 && v <= 0xDFFF) {
			panic(diag.Errorf(p, "\\u{%x} is not a valid code point", v))
		}
		return rune(v)
	default:
		panic(diag.Errorf(p, "unknown escape sequence \\%c", e))
	}
}

// hexDigit reads one hexadecimal digit; -1 (and nothing read) when the next character is not one.
func (l *lexer) hexDigit(p diag.Pos) int {
	if l.i >= len(l.src) {
		return -1
	}
	c := l.src[l.i]
	switch {
	case c >= '0' && c <= '9':
		l.advance()
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		l.advance()
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		l.advance()
		return int(c-'A') + 10
	}
	return -1
}

// char reads a character: 'a', 'é', '\n'. Exactly one Unicode character (in UTF-8 in the source).
func (l *lexer) char(p diag.Pos) {
	l.advance() // opening '
	if l.i >= len(l.src) || l.src[l.i] == '\n' {
		panic(diag.Errorf(p, "unterminated character literal"))
	}
	var r rune
	switch l.src[l.i] {
	case '\'':
		panic(diag.Errorf(p, "empty character literal ''"))
	case '\\':
		l.advance()
		r = l.escape(p, "character literal")
	default:
		var n int
		r, n = utf8.DecodeRune(l.src[l.i:])
		if r == utf8.RuneError && n <= 1 {
			panic(diag.Errorf(p, "character literal contains invalid UTF-8 (save the source file as UTF-8)"))
		}
		for k := 0; k < n; k++ {
			l.advance()
		}
	}
	if l.i >= len(l.src) || l.src[l.i] != '\'' {
		panic(diag.Errorf(p, "a character literal between '' holds exactly one character; use \" \" for a string"))
	}
	l.advance()
	l.emit(CHAR, string(r), p)
}

// operator reads one- and two-character operators (+, ++, +=, ==, <=, &&, ...).
func (l *lexer) operator(c byte, p diag.Pos) {
	l.advance()
	n := l.peek(0)
	two := func(k Kind) {
		l.advance()
		l.emit(k, kindNames[k], p)
	}
	one := func(k Kind) { l.emit(k, kindNames[k], p) }
	switch c {
	case '+':
		switch n {
		case '+':
			two(INC)
		case '=':
			two(ADD_ASSIGN)
		default:
			one(ADD)
		}
	case '-':
		switch n {
		case '-':
			two(DEC)
		case '=':
			two(SUB_ASSIGN)
		default:
			one(SUB)
		}
	case '*':
		if n == '=' {
			two(MUL_ASSIGN)
		} else {
			one(MUL)
		}
	case '/':
		if n == '=' {
			two(QUO_ASSIGN)
		} else {
			one(QUO)
		}
	case '%':
		if n == '=' {
			two(REM_ASSIGN)
		} else {
			one(REM)
		}
	case '=':
		if n == '=' {
			two(EQL)
		} else {
			one(ASSIGN)
		}
	case '!':
		if n == '=' {
			two(NEQ)
		} else {
			one(NOT)
		}
	case '<':
		switch n {
		case '<':
			l.advance()
			if l.peek(0) == '=' {
				two(SHL_ASSIGN)
			} else {
				one(SHL)
			}
		case '=':
			two(LEQ)
		case '-': // <- (send/receive); as in Go, `a<-b` is therefore not `a < -b`
			two(ARROW)
		default:
			one(LSS)
		}
	case '>':
		switch n {
		case '=':
			two(GEQ)
		case '>': // >> (the parser splits it into two > at the end of Option<Option<int>>)
			l.advance()
			if l.peek(0) == '=' {
				two(SHR_ASSIGN)
			} else {
				one(SHR)
			}
		default:
			one(GTR)
		}
	case '&':
		switch n {
		case '&':
			two(LAND)
		case '=':
			two(AND_ASSIGN)
		case '^':
			l.advance()
			if l.peek(0) == '=' {
				two(AND_NOT_ASSIGN)
			} else {
				one(AND_NOT)
			}
		default:
			one(AND)
		}
	case '|':
		switch n {
		case '|':
			two(LOR)
		case '=':
			two(OR_ASSIGN)
		default:
			one(OR)
		}
	case '^':
		if n == '=' {
			two(XOR_ASSIGN)
		} else {
			one(XOR)
		}
	}
}

// IsKeyword reports whether s is a keyword (as a method name it is allowed: func (w W) run()).
func IsKeyword(s string) bool {
	_, ok := keywords[s]
	return ok
}
