package check

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/lexer"
	"cgr/internal/types"
)

// ---------- fmt.printf(format, ...), fmt.sprintf(format, ...) ----------
//
// The format must be a constant, so the compiler checks it as Go's vet does, but as an error: every verb must fit
// the type of its argument, and the number of arguments must match. The call then becomes the concatenation of the
// text between the verbs (string literals) and one "#fmt" builtin per verb, which codegen turns into a call of a
// cgr_fmt_* function of the runtime. printf is print(that string), sprintf the string itself (Builtin "#str").

var fmtMagic = map[string]bool{"printf": true, "sprintf": true, "sscanf": true, "scanf": true}

var fmtDocs = map[string]string{
	"printf":  "func printf(format string, args ...)\n\nprintf writes the arguments formatted as the format says (as Go's fmt.Printf): %v, %d, %s, %q, %f, %x, ... with flags, width and precision (%-8s, %06.2f, %*d from an argument), and argument indexes (%[2]d).",
	"sprintf": "func sprintf(format string, args ...) string\n\nsprintf gives the arguments formatted as the format says (as Go's fmt.Sprintf).",
	"sscanf":  "func sscanf(text string, format string, variables ...) Result<int, string>\n\nsscanf reads values from text into the variables (fields, array elements) when the whole text matches the format: Ok(the number of values), otherwise Err(where it went wrong).",
	"scanf":   "func scanf(format string, variables ...) Result<int, string>\n\nscanf reads one line of standard input as sscanf does.",
}

// fmtPiece is text from the format (verb nil) or a verb with the places of its arguments: arg for the value, and for
// a width or precision from the arguments (* in the format) widthArg and precArg (otherwise -1).
type fmtPiece struct {
	text              string
	verb              *ast.FmtVerb
	arg               int
	widthArg, precArg int
}

// fmtFormat is a parsed format: its pieces, the number of arguments it uses, and whether it uses * or [n] (then the
// arguments are evaluated first, see fmtCall).
type fmtFormat struct {
	pieces  []fmtPiece
	nargs   int
	star    bool
	indexed bool
}

// parseFormat splits a format into text and verbs, or gives an error message. As in Go, [n] chooses argument n
// (from 1) for the * or verb that follows, and the ones after it go on from there.
func parseFormat(f string) (fmtFormat, string) {
	var out fmtFormat
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			out.pieces = append(out.pieces, fmtPiece{text: text.String()})
			text.Reset()
		}
	}
	argNum := 0
	use := func() int {
		n := argNum
		argNum++
		if argNum > out.nargs {
			out.nargs = argNum
		}
		return n
	}
	for i := 0; i < len(f); {
		if f[i] != '%' {
			text.WriteByte(f[i])
			i++
			continue
		}
		start := i
		i++
		if i < len(f) && f[i] == '%' {
			text.WriteByte('%')
			i++
			continue
		}
		v := &ast.FmtVerb{Width: -1, Prec: -1}
		piece := fmtPiece{widthArg: -1, precArg: -1}
	flags:
		for ; i < len(f); i++ {
			switch f[i] {
			case '-':
				v.Flags |= ast.FmtMinus
			case '+':
				v.Flags |= ast.FmtPlus
			case ' ':
				v.Flags |= ast.FmtSpace
			case '0':
				v.Flags |= ast.FmtZero
			case '#':
				v.Flags |= ast.FmtSharp
			default:
				break flags
			}
		}
		num := func() int {
			n := -1
			for i < len(f) && f[i] >= '0' && f[i] <= '9' {
				if n < 0 {
					n = 0
				}
				if n < 1000000 {
					n = n*10 + int(f[i]-'0')
				}
				i++
			}
			return n
		}
		index := func() string { // [n]
			if i >= len(f) || f[i] != '[' {
				return ""
			}
			i++
			n := num()
			if i >= len(f) || f[i] != ']' || n < 1 {
				return fmt.Sprintf("%s: an argument index is [n] with n from 1, as in %%[2]d", f[start:min(i+1, len(f))])
			}
			i++
			argNum = n - 1
			out.indexed = true
			return ""
		}
		if msg := index(); msg != "" {
			return out, msg
		}
		if i < len(f) && f[i] == '*' {
			i++
			v.Width = ast.FmtStar
			piece.widthArg = use()
			out.star = true
		} else {
			v.Width = num()
		}
		if i < len(f) && f[i] == '.' {
			i++
			if msg := index(); msg != "" {
				return out, msg
			}
			if i < len(f) && f[i] == '*' {
				i++
				v.Prec = ast.FmtStar
				piece.precArg = use()
				out.star = true
			} else {
				v.Prec = num()
				if v.Prec < 0 {
					v.Prec = 0 // %.f is precision 0, as in Go
				}
			}
		}
		if msg := index(); msg != "" {
			return out, msg
		}
		if i >= len(f) {
			return out, fmt.Sprintf("the format ends in the middle of a verb (%q); write %%%% for a %% sign", f[start:])
		}
		r, size := utf8.DecodeRuneInString(f[i:])
		i += size
		v.Verb = r
		flush()
		piece.verb = v
		piece.arg = use()
		out.pieces = append(out.pieces, piece)
	}
	flush()
	return out, ""
}

// verbsFor gives the verbs that can format a value of type t, or "" if none can.
func verbsFor(t *types.Type) string {
	switch {
	case t.Kind == types.Int, t.Kind == types.UntypedInt, t.Kind == types.Byte, t.Kind == types.Uint:
		return "vdboOxXcqU"
	case t.Kind == types.Float:
		return "veEfFgG"
	case t.Kind == types.Bool:
		return "vt"
	case t.Kind == types.String, t == types.TBytes:
		return "vsqxX"
	case t.Kind == types.Char:
		return "vcqUdboOxX"
	case t.Kind == types.Array:
		if w := verbsFor(t.Elem); w != "" && t.Elem.Kind != types.Array {
			return w
		}
	}
	return ""
}

func describeVerb(r rune) string {
	switch r {
	case 'd', 'b', 'o', 'O', 'x', 'X':
		return "an integer"
	case 'e', 'E', 'f', 'F', 'g', 'G':
		return "a float"
	case 's', 'q':
		return "a string"
	case 't':
		return "a bool"
	case 'c', 'U':
		return "a char or integer"
	}
	return ""
}

// fmtCall checks fmt.printf and fmt.sprintf and turns the call into its parts.
func (c *checker) fmtCall(e *ast.Call, sel *ast.Selector) *types.Type {
	name := sel.Name
	if name == "sscanf" || name == "scanf" {
		return c.scanCall(e, sel)
	}
	if sel.NamePos.Line > 0 {
		c.ref(sel.NamePos, name, diag.Pos{}, "function", fmtDocs[name])
	}
	if len(e.TypeArgs) != 0 {
		c.fail(e.Pos, "fmt.%s takes no type arguments", name)
	}
	if len(e.Args) == 0 {
		c.fail(e.Pos, "fmt.%s expects a format: fmt.%s(\"%%d items\\n\", n)", name, name)
	}
	format := e.Args[0]
	markData(format)
	if t := c.value(format); t.Kind != types.String {
		c.fail(format.Position(), "the format of fmt.%s must be a string, not %s", name, t)
	}
	fv, ok := c.eval(format)
	fs, isStr := fv.(string)
	if !ok || !isStr {
		c.fail(format.Position(), "the format of fmt.%s must be a constant (a literal or const), so that the compiler can check it; "+
			"for text that is only known at run time use fmt.%s(\"%%s\", text)", name, name)
	}
	ff, msg := parseFormat(fs)
	if msg != "" {
		c.fail(format.Position(), "fmt.%s: %s", name, msg)
	}
	pieces := ff.pieces
	args := e.Args[1:]
	if ff.indexed { // with [n] every argument must be used, and no index may go past the last
		if ff.nargs > len(args) {
			c.fail(format.Position(), "fmt.%s: the format uses argument %d but there are %d argument(s)", name, ff.nargs, len(args))
		}
		used := make([]bool, len(args))
		for _, p := range pieces {
			if p.verb != nil {
				used[p.arg] = true
				if p.widthArg >= 0 {
					used[p.widthArg] = true
				}
				if p.precArg >= 0 {
					used[p.precArg] = true
				}
			}
		}
		for i, u := range used {
			if !u {
				c.fail(args[i].Position(), "fmt.%s: argument %d is not used by the format", name, i+1)
			}
		}
	} else if ff.nargs != len(args) {
		where := e.Pos
		if len(args) > ff.nargs {
			where = args[ff.nargs].Position()
		}
		if ff.star {
			c.fail(where, "fmt.%s: the format takes %d argument(s) (its verbs and *) but there are %d", name, ff.nargs, len(args))
		}
		c.fail(where, "fmt.%s: the format has %d verb(s) but there are %d argument(s)", name, ff.nargs, len(args))
	}
	// the types of the arguments, in their order
	argTypes := make([]*types.Type, len(args))
	for i, a := range args {
		t := c.value(a)
		if t.Kind == types.UntypedInt {
			t = types.TInt
			a.SetType(t)
		}
		argTypes[i] = t
	}
	// with * or [n] the arguments are evaluated first, once, left to right ("#fmtargs"); the verbs refer to them
	ref := func(i int) ast.Expr {
		if !ff.star && !ff.indexed {
			return args[i]
		}
		return &ast.Call{Base: ast.Base{Pos: args[i].Position(), T: argTypes[i]}, Builtin: "#fmtarg", ArgIndex: i}
	}
	// the parts, from left to right
	var parts []ast.Expr
	lit := func(s string) ast.Expr {
		return &ast.StringLit{Base: ast.Base{Pos: format.Position(), T: types.TString}, Value: []byte(s), Data: true}
	}
	for _, p := range pieces {
		if p.verb == nil {
			parts = append(parts, lit(p.text))
			continue
		}
		a, t := ref(p.arg), argTypes[p.arg]
		v := p.verb
		var extra []ast.Expr // the width and precision from the arguments
		for _, w := range []int{p.widthArg, p.precArg} {
			if w < 0 {
				continue
			}
			if argTypes[w].Kind != types.Int {
				c.fail(args[w].Position(), "fmt.%s: a width or precision from the arguments (*) must be an int, not %s", name, argTypes[w])
			}
			extra = append(extra, ref(w))
		}
		if p.widthArg >= 0 && p.precArg < 0 {
			extra = append(extra, &ast.IntLit{Base: ast.Base{Pos: a.Position(), T: types.TInt}, Value: -1})
		} else if p.widthArg < 0 && p.precArg >= 0 {
			extra = append([]ast.Expr{&ast.IntLit{Base: ast.Base{Pos: a.Position(), T: types.TInt}, Value: -1}}, extra...)
		}
		if v.Verb == 'T' { // the type of the argument
			parts = append(parts, &ast.Call{Base: ast.Base{Pos: a.Position(), T: types.TString}, Builtin: "#fmt", Args: append([]ast.Expr{a}, extra...), Verb: v})
			continue
		}
		verbs := verbsFor(t)
		if v.Verb == 'v' && !plainShow(t) { // %v and %+v of a struct, Option, map, ...: its text form, then the width
			sv := *v
			sv.Flags &^= ast.FmtPlus
			parts = append(parts, &ast.Call{Base: ast.Base{Pos: a.Position(), T: types.TString}, Builtin: "#fmt",
				Args: append([]ast.Expr{c.showCall(a, t, v.Flags&ast.FmtPlus != 0)}, extra...), Verb: &sv})
			continue
		}
		if verbs == "" {
			hint := ""
			switch t.Kind {
			case types.Struct, types.Interface:
				hint = "; use %v (or %+v with the field names), or format its fields"
			case types.Option:
				hint = "; use %v, or unpack it first (if x := o { ... }) or use o.or(default)"
			}
			c.fail(args[p.arg].Position(), "fmt.%s: %%%c cannot format %s%s", name, v.Verb, t, hint)
		}
		if !strings.ContainsRune(verbs, v.Verb) {
			want := describeVerb(v.Verb)
			if want == "" {
				c.fail(format.Position(), "fmt.%s: unknown verb %%%c (use %%v, %%d, %%s, %%q, %%f, %%x, %%c, %%t, %%T, ...)", name, v.Verb)
			}
			c.fail(args[p.arg].Position(), "fmt.%s: %%%c needs %s, not %s (for %s use %%%s)", name, v.Verb, want, t, t, suggestVerb(t))
		}
		parts = append(parts, &ast.Call{Base: ast.Base{Pos: a.Position(), T: types.TString}, Builtin: "#fmt", Args: append([]ast.Expr{a}, extra...), Verb: v})
	}
	var s ast.Expr
	if len(parts) == 0 {
		s = lit("")
	}
	for _, p := range parts {
		if s == nil {
			s = p
		} else {
			s = &ast.Binary{Base: ast.Base{Pos: p.Position(), T: types.TString}, Op: lexer.ADD, X: s, Y: p}
		}
	}
	if ff.star || ff.indexed {
		s = &ast.Call{Base: ast.Base{Pos: e.Pos, T: types.TString}, Builtin: "#fmtargs", Args: append(append([]ast.Expr{}, args...), s)}
	}
	if name == "printf" {
		e.Builtin = "print"
		e.Args = []ast.Expr{s}
		return types.TVoid
	}
	e.Builtin = "#str"
	e.Args = []ast.Expr{s}
	return types.TString
}

func suggestVerb(t *types.Type) string {
	switch {
	case t.Kind == types.Float:
		return "f, %g or %v"
	case t.Kind == types.String, t == types.TBytes:
		return "s or %q"
	case t.Kind == types.Bool:
		return "t or %v"
	case t.Kind == types.Char:
		return "c or %q"
	case t.Kind == types.Array:
		return "v"
	}
	return "d or %v"
}

// ---------- t.error(...), t.errorf(...), ... of the module testing ----------

// testingMsg are the methods of testing.T that report a message: the compiler adds the place of the call (file:line)
// as their last argument, and for the f-forms it formats the arguments first, as fmt.sprintf.
var testingMsg = map[string]bool{"error": true, "errorf": true, "fatal": true, "fatalf": true, "log": true, "logf": true,
	"skip": true, "skipf": true, "panics": true, "panicsWith": true}

func (c *checker) testingCall(e *ast.Call, sel *ast.Selector) (checked bool) {
	name := sel.Name
	at := fmt.Sprintf("%s:%d", filepathBase(e.Pos.File), e.Pos.Line)
	atLit := &ast.StringLit{Base: ast.Base{Pos: e.Pos, T: types.TString}, Value: []byte(at), Data: true}
	if strings.HasSuffix(name, "f") {
		if len(e.Args) == 0 {
			c.fail(e.Pos, "t.%s expects a format: t.%s(\"got %%d, want %%d\", got, want)", name, name)
		}
		f := &ast.Call{Base: ast.Base{Pos: e.Pos}, Args: e.Args}
		t := c.fmtCall(f, &ast.Selector{Name: "sprintf"})
		f.SetType(t)
		e.Args = []ast.Expr{f, atLit}
		return true
	}
	switch {
	case name == "panics" && len(e.Args) != 1:
		c.fail(e.Pos, "t.panics expects one argument, a function without parameters: t.panics(divideByZero)")
	case name == "panicsWith" && len(e.Args) != 2:
		c.fail(e.Pos, "t.panicsWith expects a function without parameters and a text: t.panicsWith(divideByZero, \"division by zero\")")
	case name != "panics" && name != "panicsWith" && len(e.Args) != 1:
		c.fail(e.Pos, "t.%s expects one argument, the message (t.%sf formats one: t.%sf(\"got %%d\", n))", name, name, name)
	}
	e.Args = append(e.Args, atLit)
	return false
}

func filepathBase(f string) string {
	if i := strings.LastIndexAny(f, "/\\"); i >= 0 {
		return f[i+1:]
	}
	return f
}

// ---------- fmt.sscanf(text, format, variables...), fmt.scanf(format, variables...) ----------
//
// The format is a constant: every verb is checked against the type of its variable, and the call becomes Builtin
// "#sscanf" with the text, the spec for cgr_scan in the runtime (see there) and the variables; Func is
// fmt.scanResult, which makes the Result. Codegen evaluates the places of the variables first (as &x in C), scans,
// and stores the values only when the whole text matched.

func (c *checker) scanCall(e *ast.Call, sel *ast.Selector) *types.Type {
	name := sel.Name
	if sel.NamePos.Line > 0 {
		c.ref(sel.NamePos, name, diag.Pos{}, "function", fmtDocs[name])
	}
	fm := c.std["fmt"]
	args := e.Args
	var text ast.Expr
	if name == "sscanf" {
		if len(args) < 2 {
			c.fail(e.Pos, "fmt.sscanf expects the text, a format and the variables: fmt.sscanf(line, \"%%d,%%d\", x, y)")
		}
		text, args = args[0], args[1:]
		markData(text)
		if t := c.value(text); t.Kind != types.String {
			c.fail(text.Position(), "fmt.sscanf reads from a string, not from %s", t)
		}
	} else {
		if len(args) < 1 {
			c.fail(e.Pos, "fmt.scanf expects a format and the variables: fmt.scanf(\"%%d %%d\", x, y)")
		}
		fn := scopeOf(fm).funcs["stdinLine"]
		c.fn.Calls = append(c.fn.Calls, fn)
		c.fn.Impure = true
		text = &ast.Call{Base: ast.Base{Pos: e.Pos, T: fn.Ret}, Func: fn}
	}
	format := args[0]
	markData(format)
	if t := c.value(format); t.Kind != types.String {
		c.fail(format.Position(), "the format of fmt.%s must be a string, not %s", name, t)
	}
	fv, ok := c.eval(format)
	fs, isStr := fv.(string)
	if !ok || !isStr {
		c.fail(format.Position(), "the format of fmt.%s must be a constant (a literal or const), so that the compiler can check it", name)
	}
	ff, msg := parseFormat(fs)
	if msg != "" {
		c.fail(format.Position(), "fmt.%s: %s", name, msg)
	}
	if ff.star || ff.indexed {
		c.fail(format.Position(), "fmt.%s: * and [n] are not supported when reading", name)
	}
	pieces := ff.pieces
	targets := args[1:]
	var spec strings.Builder
	k := 0
	for _, p := range pieces {
		if p.verb == nil {
			space := false
			for _, r := range p.text {
				switch {
				case r == ' ' || r == '\t' || r == '\n' || r == '\r':
					space = true
				default:
					if space {
						spec.WriteByte(' ')
						space = false
					}
					if r == '%' {
						spec.WriteString("%%")
					} else {
						spec.WriteRune(r)
					}
				}
			}
			if space {
				spec.WriteByte(' ')
			}
			continue
		}
		v := p.verb
		if v.Flags != 0 || v.Width >= 0 || v.Prec >= 0 {
			c.fail(format.Position(), "fmt.%s: flags, widths and precisions (%%5d) are not supported when reading", name)
		}
		if k >= len(targets) {
			k++
			continue
		}
		a := targets[k]
		k++
		t := c.scanTarget(name, a)
		kind := byte(0)
		switch v.Verb {
		case 'd', 'v':
			kind = map[types.Kind]byte{types.Int: 'i', types.Byte: 'b', types.Uint: 'u'}[t.Kind]
		case 'x':
			kind = map[types.Kind]byte{types.Int: 'x', types.Uint: 'U'}[t.Kind]
		}
		switch {
		case kind != 0:
		case (v.Verb == 'f' || v.Verb == 'v') && t.Kind == types.Float:
			kind = 'f'
		case (v.Verb == 's' || v.Verb == 'v') && t.Kind == types.String:
			kind = 's'
		case (v.Verb == 'c' || v.Verb == 'v') && t.Kind == types.Char:
			kind = 'c'
		case (v.Verb == 't' || v.Verb == 'v') && t.Kind == types.Bool:
			kind = 't'
		case !strings.ContainsRune("dxfsctv", v.Verb):
			c.fail(format.Position(), "fmt.%s: unknown verb %%%c for reading (use %%d, %%x, %%f, %%s, %%c, %%t or %%v)", name, v.Verb)
		default:
			c.fail(a.Position(), "fmt.%s: %%%c cannot read into %s (%%d and %%x for int, byte and uint, %%f for float, %%s for string, %%c for char, %%t for bool, %%v for any of those)", name, v.Verb, t)
		}
		spec.WriteByte('%')
		spec.WriteByte(kind)
	}
	if k != len(targets) {
		c.fail(e.Pos, "fmt.%s: the format has %d verb(s) but there are %d variable(s)", name, k, len(targets))
	}
	res := scopeOf(fm).funcs["scanResult"]
	if c.scanBool[e] { // if fmt.sscanf(...) {: true when the text matched
		res = scopeOf(fm).funcs["scanMatched"]
	}
	c.fn.Calls = append(c.fn.Calls, res)
	specLit := &ast.StringLit{Base: ast.Base{Pos: format.Position(), T: types.TString}, Value: []byte(spec.String()), Data: true}
	e.Builtin = "#sscanf"
	e.Func = res
	e.Args = append([]ast.Expr{text, specLit}, targets...)
	return res.Ret
}

// boolScan marks a call of fmt.sscanf or fmt.scanf that is used as a bool (the condition of if or for, an operand of
// !, && and ||): it then gives true when the text matched instead of a Result.
func (c *checker) boolScan(e ast.Expr) {
	call, ok := e.(*ast.Call)
	if !ok {
		return
	}
	if sel, ok := call.Fun.(*ast.Selector); ok && (sel.Name == "sscanf" || sel.Name == "scanf") {
		if id, ok := sel.X.(*ast.Ident); ok && id.Name == "fmt" {
			if c.scanBool == nil {
				c.scanBool = map[*ast.Call]bool{}
			}
			c.scanBool[call] = true
		}
	}
}

// scanTarget checks a variable that sscanf fills: a variable, a field or an array element (not a constant, not a
// map element, not a character of a string).
func (c *checker) scanTarget(name string, a ast.Expr) *types.Type {
	switch x := a.(type) {
	case *ast.Ident, *ast.Selector, *ast.Index:
		if ix, ok := x.(*ast.Index); ok {
			c.value(ix.X)
			if xt := ix.X.Type(); xt.IsMap() || xt.Kind == types.String {
				c.fail(a.Position(), "fmt.%s cannot fill a map element or a character of a string: read into a variable and store that", name)
			}
		}
	default:
		c.fail(a.Position(), "fmt.%s fills variables (as &x in C): give a variable, a field or an array element, not an expression", name)
	}
	t := c.value(a)
	switch l := a.(type) {
	case *ast.Ident:
		if l.Lit != nil || l.Var == nil {
			c.fail(l.Pos, "'%s' is a constant and cannot change", l.Name)
		}
		l.Var.Assigned = true
	case *ast.Selector:
		if l.Lit != nil || l.Field == nil {
			c.fail(l.Pos, "fmt.%s fills variables, fields or array elements", name)
		}
		if l.Field.Type.IsHeap() {
			c.fn.Impure = true
		}
	case *ast.Index:
		if t.IsHeap() {
			c.fn.Impure = true
		}
	}
	c.noChange(a)
	return t
}
