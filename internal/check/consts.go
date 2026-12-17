package check

import (
	"math"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/lexer"
	"cgr/internal/types"
)

// ---------- Constants ----------
//
// A constant of a simple type (int, byte, float, bool, char, string) whose value can be computed from literals and
// other such constants is evaluated at compile time. After that it is a literal: every place that uses it gets that
// literal (Ident.Lit / Selector.Lit), so the code generator does not need to know about it.
//
// Any other constant at the top of a module (a struct, array or map, or a value that needs a function) is computed
// when the program starts: its expression becomes the body of a function (ConstDecl.InitFn), whose result is kept in
// a thread-local variable and frozen (a change panics; a direct change like X[0] = 1 is already an error here). Its
// uses get a ConstRef as Lit. Workers get a copy. See orderConsts for the order of computing. The arithmetic follows
// exactly the rules of the program itself (int wraps on overflow, int(f) rounds, shifting past 63 gives 0), so an
// expression has the same value as a constant as it has at run time.

// constType: the types a constant can have.
func constType(t *types.Type) bool {
	switch t.Kind {
	case types.Int, types.Byte, types.UntypedInt, types.Float, types.Bool, types.Char, types.String:
		return true
	}
	return false
}

// topConst returns the constant d at the top of module m, and evaluates it the first time (in the context of m: a
// constant may refer to constants later in the file, or in another module).
func (c *checker) topConst(m *ast.Module, d *ast.ConstDecl) *ast.Var {
	if d.Var != nil {
		return d.Var
	}
	if d.Failed {
		panic(silent{})
	}
	if d.Busy {
		c.fail(d.Pos, "constant '%s' refers to itself (through other constants)", d.Name)
	}
	d.Busy = true
	if c.trace != nil {
		c.traceBegin("const", m.Name+"."+d.Name, d.Pos)
		defer c.traceEnd()
	}
	saved := *c
	defer func() {
		*c = saved // (also the count of variables: those of the constant's function count within it)
		d.Busy = false
		if r := recover(); r != nil {
			d.Failed = true
			panic(r)
		}
	}()
	c.enter(m)
	c.scopes, c.loops, c.hint, c.nvar = nil, 0, nil, 0
	c.push()
	// the function that computes the constant if it is not known at compile time (the calls are recorded in it)
	c.fn = &ast.FuncDecl{Pos: d.Pos, Name: d.Name, Module: m, Const: d, Ret: types.TVoid,
		CName: "cgr_kinit_" + m.CPrefix() + d.Name}
	v := c.evalConst(d, true)
	d.Var = v
	return v
}

// localConst declares a constant inside a function (in the current block).
func (c *checker) localConst(d *ast.ConstDecl) {
	top := c.scopes[len(c.scopes)-1]
	if top[d.Name] != nil {
		c.fail(d.Pos, "'%s' is already declared in this block", d.Name)
	}
	if reserved[d.Name] {
		c.fail(d.Pos, "'%s' is a reserved name", d.Name)
	}
	c.noShadow(d.Pos, d.Name)
	top[d.Name] = c.evalConst(d, false) // visible only afterwards: const x = x + 1 refers to an outer x
}

// evalConst checks and computes the value of d. top: a constant at the top of a module, which may also be computed
// when the program starts (c.fn is then its InitFn).
func (c *checker) evalConst(d *ast.ConstDecl, top bool) *ast.Var {
	saveIota, saveIn := c.iota, c.inConst
	c.iota, c.inConst = d.Iota, true
	defer func() { c.iota, c.inConst = saveIota, saveIn }()
	var t *types.Type
	if d.Type != nil {
		t = c.resolve(d.Type)
		if !constType(t) && !top {
			c.fail(d.Type.Pos, "a constant inside a function is an int, byte, float, bool, char or string, not %s; "+
				"put the constant at the top of the module", t)
		}
	}
	vt := c.valueTo(d.Value, t)
	if t != nil {
		c.assignable(t, vt, d.Value)
	} else {
		t = vt
		if t.Kind == types.Void {
			c.fail(d.Value.Position(), "constant '%s' has no value: the function returns nothing", d.Name)
		}
		if !constType(t) && !top {
			c.fail(d.Value.Position(), "a constant inside a function is an int, byte, float, bool, char or string, not %s; "+
				"put the constant at the top of the module", t)
		}
	}
	if val, ok := c.eval(d.Value); ok && constType(t) {
		v := &ast.Var{Pos: d.Pos, Name: d.Name, Type: t, Const: makeLit(d.Pos, t, val)}
		c.refVar(d.Pos, d.Name, v)
		return v
	}
	if !top {
		c.fail(d.Value.Position(), "the value of constant '%s' is not known at compile time "+
			"(use numbers, strings, chars, true/false, other constants, operators and int()/byte()/float()); "+
			"a constant computed when the program starts belongs at the top of the module", d.Name)
	}
	// computed when the program starts
	if t.Kind == types.UntypedInt {
		t = types.TInt
	}
	switch {
	case t.Kind == types.Chan || t.Kind == types.Link:
		c.fail(d.Value.Position(), "a constant cannot be a %s: a channel or link changes when it is used", t)
	case t.Kind == types.Result:
		c.fail(d.Value.Position(), "a constant cannot be a %s: unpack it first (with ? in a function, or a switch)", t)
	case c.notSendable(t) != "":
		c.fail(d.Value.Position(), "constant '%s' cannot be of type %s: every worker gets a copy of a constant, and %s", d.Name, t, c.notSendable(t))
	}
	fn := c.fn
	fn.Ret = t
	ret := &ast.Return{StmtBase: ast.StmtBase{Pos: d.Value.Position()}, X: d.Value, Func: fn}
	fn.Body = &ast.Block{StmtBase: ast.StmtBase{Pos: d.Pos}, Stmts: []ast.Stmt{ret}}
	d.Runtime, d.InitFn = true, fn
	d.CName = "cgr_k_" + d.Module.CPrefix() + d.Name
	d.Module.File.Funcs = append(d.Module.File.Funcs, fn)
	v := &ast.Var{Pos: d.Pos, Name: d.Name, Type: t, Const: &ast.ConstRef{Base: ast.Base{Pos: d.Pos, T: t}, Decl: d}}
	c.refVar(d.Pos, d.Name, v)
	return v
}

// useConst records that the current function reads a constant that is computed at start-up.
func (c *checker) useConst(v *ast.Var) {
	if r, ok := v.Const.(*ast.ConstRef); ok && c.fn != nil {
		c.fn.Consts = append(c.fn.Consts, r.Decl)
	}
}

// constBase: the constant (computed at start-up) that an assignment target or the receiver of a changing method
// belongs to (X in X[0], X.field.items[i], mod.X.f), or "".
func constBase(e ast.Expr) string {
	for {
		switch x := e.(type) {
		case *ast.Index:
			e = x.X
		case *ast.Selector:
			if _, ok := x.Lit.(*ast.ConstRef); ok {
				if m, ok := x.X.(*ast.Ident); ok {
					return m.Name + "." + x.Name
				}
				return x.Name
			}
			e = x.X
		case *ast.Ident:
			if _, ok := x.Lit.(*ast.ConstRef); ok {
				return x.Name
			}
			return ""
		default:
			return ""
		}
	}
}

// noChange fails if e (a target that is written, or a receiver that is changed) is (part of) a constant.
func (c *checker) noChange(e ast.Expr) {
	if name := constBase(e); name != "" {
		c.fail(e.Position(), "'%s' is a constant and cannot change", name)
	}
}

// orderConsts determines the order in which the constants computed at start-up are computed: each one after the
// constants that its expression reads, also through the functions it calls. A constant that needs itself that way is
// an error.
func (c *checker) orderConsts(mods []*ast.Module) []*ast.ConstDecl {
	deps := func(d *ast.ConstDecl) []*ast.ConstDecl {
		seen := map[*ast.FuncDecl]bool{}
		var out []*ast.ConstDecl
		var walk func(fn *ast.FuncDecl)
		walk = func(fn *ast.FuncDecl) {
			if seen[fn] {
				return
			}
			seen[fn] = true
			out = append(out, fn.Consts...)
			for _, callee := range fn.Calls {
				walk(callee)
			}
		}
		walk(d.InitFn)
		return out
	}
	state := map[*ast.ConstDecl]int{}
	var order []*ast.ConstDecl
	var visit func(d *ast.ConstDecl)
	visit = func(d *ast.ConstDecl) {
		switch state[d] {
		case 2:
			return
		case 1:
			c.fail(d.Pos, "constant '%s' needs itself to be computed (through other constants or the functions it calls)", d.Name)
		}
		state[d] = 1
		for _, dep := range deps(d) {
			visit(dep)
		}
		state[d] = 2
		order = append(order, d)
	}
	for _, m := range mods {
		for _, d := range m.File.Consts {
			if d.Runtime && d.InitFn.Reached {
				visit(d)
			}
		}
	}
	return order
}

// makeLit makes a literal with value v and type t (v comes from eval).
func makeLit(pos diag.Pos, t *types.Type, v any) ast.Expr {
	b := ast.Base{Pos: pos, T: t}
	var lit ast.Expr
	switch t.Kind {
	case types.Float:
		lit = &ast.FloatLit{Base: b, Value: toFloat(v)}
	case types.Bool:
		lit = &ast.BoolLit{Base: b, Value: v.(bool)}
	case types.Char:
		lit = &ast.CharLit{Base: b, Value: v.(rune)}
	case types.String:
		lit = &ast.StringLit{Base: b, Value: []byte(v.(string))}
	default: // int, byte, untyped int
		lit = &ast.IntLit{Base: b, Value: v.(int64)}
	}
	return lit
}

func toFloat(v any) float64 {
	if i, ok := v.(int64); ok {
		return float64(i)
	}
	return v.(float64)
}

// constVal evaluates untyped constant integer expressions (literals, constants and what is made from them).
func (c *checker) constVal(e ast.Expr) (int64, bool) {
	if e.Type() == nil || e.Type().Kind != types.UntypedInt {
		return 0, false
	}
	v, ok := c.eval(e)
	if !ok {
		return 0, false
	}
	i, ok := v.(int64)
	return i, ok
}

// eval computes an (already checked) expression if that is possible at compile time. The result is an int64 (int,
// byte, untyped int), float64, bool, rune (char) or string.
func (c *checker) eval(e ast.Expr) (any, bool) {
	switch e := e.(type) {
	case *ast.IntLit:
		if e.Unsigned { // a uint: not computed at compile time
			return nil, false
		}
		return e.Value, true
	case *ast.FloatLit:
		return e.Value, true
	case *ast.BoolLit:
		return e.Value, true
	case *ast.CharLit:
		return e.Value, true
	case *ast.StringLit:
		return string(e.Value), true
	case *ast.Ident:
		if e.Lit != nil {
			return c.eval(e.Lit)
		}
	case *ast.Selector:
		if e.Lit != nil {
			return c.eval(e.Lit)
		}
	case *ast.Unary:
		x, ok := c.eval(e.X)
		if !ok {
			return nil, false
		}
		switch e.Op {
		case lexer.NOT:
			return !x.(bool), true
		case lexer.SUB:
			if f, ok := x.(float64); ok {
				return -f, true
			}
			return wrapConst(e.Type(), -x.(int64)), true
		case lexer.XOR:
			return wrapConst(e.Type(), ^x.(int64)), true
		}
	case *ast.Binary:
		x, ok1 := c.eval(e.X)
		if !ok1 {
			return nil, false
		}
		if e.Op == lexer.LAND && !x.(bool) { // as at run time: the right side only when needed
			return false, true
		}
		if e.Op == lexer.LOR && x.(bool) {
			return true, true
		}
		y, ok2 := c.eval(e.Y)
		if !ok2 {
			return nil, false
		}
		return c.evalBinary(e, x, y)
	case *ast.Call:
		if len(e.Args) != 1 {
			return nil, false
		}
		switch e.Builtin {
		case "int", "byte", "float":
			x, ok := c.eval(e.Args[0])
			if !ok {
				return nil, false
			}
			var i int64
			switch x := x.(type) {
			case float64:
				if e.Builtin == "float" {
					return x, true
				}
				i = f2i(x)
			case rune:
				i = int64(x)
			case int64:
				i = x
			}
			switch e.Builtin {
			case "float":
				return float64(i), true
			case "byte":
				return int64(uint8(i)), true
			}
			return i, true
		}
	}
	return nil, false
}

func (c *checker) evalBinary(e *ast.Binary, x, y any) (any, bool) {
	switch e.Op {
	case lexer.LAND, lexer.LOR:
		return y.(bool), true
	}
	// strings and chars
	if xs, ok := x.(string); ok {
		switch ys := y.(type) {
		case string:
			return compareOrCat(e.Op, xs, ys)
		case rune:
			return xs + string(ys), true
		}
	}
	if xc, ok := x.(rune); ok {
		switch yc := y.(type) {
		case string:
			return string(xc) + yc, true
		case rune:
			return compareOrd(e.Op, int64(xc), int64(yc))
		}
	}
	if xb, ok := x.(bool); ok {
		switch e.Op {
		case lexer.EQL:
			return xb == y.(bool), true
		case lexer.NEQ:
			return xb != y.(bool), true
		}
		return nil, false
	}
	// numbers: an untyped int next to a float counts as a float
	_, xf := x.(float64)
	_, yf := y.(float64)
	if xf || yf {
		a, b := toFloat(x), toFloat(y)
		switch e.Op {
		case lexer.ADD:
			return a + b, true
		case lexer.SUB:
			return a - b, true
		case lexer.MUL:
			return a * b, true
		case lexer.QUO:
			return a / b, true
		case lexer.EQL:
			return a == b, true
		case lexer.NEQ:
			return a != b, true
		case lexer.LSS:
			return a < b, true
		case lexer.LEQ:
			return a <= b, true
		case lexer.GTR:
			return a > b, true
		case lexer.GEQ:
			return a >= b, true
		}
		return nil, false
	}
	a, b := x.(int64), y.(int64)
	var r int64
	switch e.Op {
	case lexer.EQL, lexer.NEQ, lexer.LSS, lexer.LEQ, lexer.GTR, lexer.GEQ:
		return compareOrd(e.Op, a, b)
	case lexer.ADD:
		r = a + b
	case lexer.SUB:
		r = a - b
	case lexer.MUL:
		r = a * b
	case lexer.QUO, lexer.REM:
		if b == 0 {
			c.fail(e.Y.Position(), "division by constant zero")
		}
		switch {
		case b == -1 && e.Op == lexer.QUO:
			r = -a // wraps, like cgr_div
		case b == -1:
			r = 0
		case e.Op == lexer.QUO:
			r = a / b
		default:
			r = a % b
		}
	case lexer.AND:
		r = a & b
	case lexer.OR:
		r = a | b
	case lexer.XOR:
		r = a ^ b
	case lexer.AND_NOT:
		r = a &^ b
	case lexer.SHL, lexer.SHR:
		if b < 0 {
			c.fail(e.Y.Position(), "negative shift count %d", b)
		}
		r = shift(e.Op, a, b)
	default:
		return nil, false
	}
	return wrapConst(e.Type(), r), true
}

// shift shifts like the runtime (cgr_shl/cgr_shr): 64 or more to the left gives 0, to the right 0 or -1 (the sign).
func shift(op lexer.Kind, a, n int64) int64 {
	if op == lexer.SHL {
		if n >= 64 {
			return 0
		}
		return int64(uint64(a) << uint(n))
	}
	if n >= 64 {
		if a < 0 {
			return -1
		}
		return 0
	}
	return a >> uint(n)
}

// wrapConst: a byte result wraps to 0..255, as at run time.
func wrapConst(t *types.Type, v int64) int64 {
	if t != nil && t.Kind == types.Byte {
		return int64(uint8(v))
	}
	return v
}

func compareOrd(op lexer.Kind, a, b int64) (any, bool) {
	switch op {
	case lexer.EQL:
		return a == b, true
	case lexer.NEQ:
		return a != b, true
	case lexer.LSS:
		return a < b, true
	case lexer.LEQ:
		return a <= b, true
	case lexer.GTR:
		return a > b, true
	case lexer.GEQ:
		return a >= b, true
	}
	return nil, false
}

// compareOrCat: + concatenates strings; comparing goes by code points (with UTF-8 the same order as by bytes).
func compareOrCat(op lexer.Kind, a, b string) (any, bool) {
	if op == lexer.ADD {
		return a + b, true
	}
	return compareOrd(op, int64(strings.Compare(a, b)), 0)
}

// f2i is int(f) like cgr_f2i: round (half away from zero), saturate at the limits, NaN becomes 0.
func f2i(v float64) int64 {
	switch {
	case math.IsNaN(v):
		return 0
	case v >= 9223372036854775808.0:
		return math.MaxInt64
	case v < -9223372036854775808.0:
		return math.MinInt64
	}
	t := int64(v)
	frac := v - float64(t)
	if frac >= 0.5 && t < math.MaxInt64 {
		t++
	} else if frac <= -0.5 && t > math.MinInt64 {
		t--
	}
	return t
}

// ---------- Bit operators ----------

// bitop checks & | ^ &^ : two integers of the same type (a constant adapts).
func (c *checker) bitop(pos diag.Pos, op lexer.Kind, x, y ast.Expr, lt, rt *types.Type) *types.Type {
	if !lt.IsInteger() || !rt.IsInteger() {
		c.fail(pos, "operator %s works on int, uint and byte, not on %s and %s", op, lt, rt)
	}
	return c.arith(pos, op, x, y, lt, rt)
}

// shift checks << and >>: on the left an integer (that decides the type), on the right a count (int or byte, not
// negative). A constant on the left with a variable count on the right becomes an int: 1 << n.
func (c *checker) shift(pos diag.Pos, op lexer.Kind, y ast.Expr, lt, rt *types.Type) *types.Type {
	if !lt.IsInteger() || !rt.IsInteger() {
		c.fail(pos, "operator %s works on int, uint and byte, not on %s and %s", op, lt, rt)
	}
	if v, ok := c.eval(y); ok {
		if n, ok := v.(int64); ok && n < 0 {
			c.fail(y.Position(), "negative shift count %d", n)
		}
	}
	if lt.Kind == types.UntypedInt && rt.Kind != types.UntypedInt {
		return types.TInt
	}
	return lt
}

// binop checks a binary operator that produces a number (also for x op= y).
func (c *checker) binop(pos diag.Pos, op lexer.Kind, x, y ast.Expr, lt, rt *types.Type) *types.Type {
	switch op {
	case lexer.AND, lexer.OR, lexer.XOR, lexer.AND_NOT:
		return c.bitop(pos, op, x, y, lt, rt)
	case lexer.SHL, lexer.SHR:
		return c.shift(pos, op, y, lt, rt)
	}
	return c.arith(pos, op, x, y, lt, rt)
}
