package check

import (
	"fmt"

	"cgr/internal/ast"
	"cgr/internal/lexer"
	"cgr/internal/types"
)

// ---------- operators through methods ----------
//
// A struct or enum can give itself the arithmetic operators and the ordering with methods of these names:
//
//	a + b   a.add(b)        a - b   a.sub(b)        -a   a.neg()
//	a * b   a.mul(b)        a / b   a.div(b)        a % b   a.rem(b)
//	a < b   a.cmp(b) < 0    (also <=, >, >=; cmp returns a negative number, 0 or a positive number)
//
// The parameter of the method decides what the right side can be (func (v Vec) mul(k float) Vec makes v * 2.5
// possible), its result what the expression gives. a += b is a = a.add(b) (also -=, *=, /=, %=, ++ and --). == and !=
// are equality as for every type (a method equals decides, see equal.go).
//
// An int on either side (or an integer constant) becomes a value of the type when its module has a function
// of(n int) T: bigint.Int has that, so a * 2, 1 + a and a == 0 work. bigint.Int is no special case: its operators are
// these methods. The checker writes the call into Binary.Lowered or Unary.Lowered (comparisons: the cmp call as the
// left side, 0 as the right side), which codegen generates instead of the operator.

var opMethods = map[lexer.Kind]string{lexer.ADD: "add", lexer.SUB: "sub", lexer.MUL: "mul", lexer.QUO: "div", lexer.REM: "rem"}

// opMethod: the method name of t that gives an operator (with nparams parameters including the receiver), or nil.
func (c *checker) opMethod(t *types.Type, name string, nparams int) *ast.FuncDecl {
	if t == nil || (t.Shape() != types.ShStruct && t.Shape() != types.ShEnum && t.Shape() != types.ShPrimitive) {
		return nil
	}
	fn := c.methods[t.Struct][name]
	if fn == nil || len(fn.Params) != nparams || fn.Ret.Kind == types.Void || fn.Private && fn.Module != c.mod {
		return nil
	}
	if name == "cmp" && fn.Ret != types.TInt {
		return nil
	}
	return fn
}

// hasOperators: does t have at least one operator method?
func (c *checker) hasOperators(t *types.Type) bool {
	for _, n := range []string{"add", "sub", "mul", "div", "rem", "cmp"} {
		if c.opMethod(t, n, 2) != nil {
			return true
		}
	}
	return c.opMethod(t, "neg", 1) != nil
}

// isBig: is t bigint.Int? (Only for messages and the constraints Number and Integer.)
func isBig(t *types.Type) bool {
	return t != nil && t.Kind == types.Struct && t.String() == "bigint.Int"
}

// ofFunc: the function of(n int) T of the module of t, or nil.
func (c *checker) ofFunc(t *types.Type) *ast.FuncDecl {
	if t.Kind != types.Struct {
		return nil
	}
	for _, m := range c.inst.all {
		sc, ok := m.Scope.(*modScope)
		if !ok || sc.structs[t.Struct.Name] != t.Struct {
			continue
		}
		fn := sc.funcs["of"]
		if fn != nil && len(fn.Params) == 1 && fn.Params[0].T == types.TInt && fn.Ret == t && (!fn.Private || m == c.mod) {
			return fn
		}
	}
	return nil
}

// opCall makes a call of fn with these arguments.
func (c *checker) opCall(pos ast.Expr, fn *ast.FuncDecl, args ...ast.Expr) *ast.Call {
	c.fn.Calls = append(c.fn.Calls, fn)
	return &ast.Call{Base: ast.Base{Pos: pos.Position(), T: fn.Ret}, Func: fn, Args: args}
}

// fromInt: x (an int, byte or integer constant) as a value of type t through of(n), or nil if that is not possible.
func (c *checker) fromInt(x ast.Expr, xt, t *types.Type) ast.Expr {
	of := c.ofFunc(t)
	if of == nil {
		return nil
	}
	switch xt.Kind {
	case types.Int, types.UntypedInt:
		if xt.Kind == types.UntypedInt {
			x.SetType(types.TInt)
		}
		return c.opCall(x, of, x)
	case types.Byte:
		conv := &ast.Call{Base: ast.Base{Pos: x.Position(), T: types.TInt}, Builtin: "int", Args: []ast.Expr{x}}
		return c.opCall(x, of, conv)
	}
	return nil
}

// operand: y (of type yt) as the argument of the operator method fn: as it is, a constant of the parameter's type, or an
// int converted with of(n).
func (c *checker) operand(e *ast.Binary, fn *ast.FuncDecl, y ast.Expr, yt, xt *types.Type) ast.Expr {
	pt := fn.Params[1].T
	if pt == xt && yt != xt {
		if conv := c.fromInt(y, yt, xt); conv != nil {
			return conv
		}
	}
	if yt != pt && !(yt.Kind == types.UntypedInt && (pt.IsNumeric() || pt.Kind == types.Char)) {
		shown, hint := yt.String(), ""
		if yt.Kind == types.UntypedInt {
			shown = "int"
		}
		switch {
		case pt == xt && c.ofFunc(xt) != nil:
			hint = "; an int works: it becomes of(n)"
		case pt == xt && (yt.IsInteger() || yt.Kind == types.UntypedInt):
			hint = fmt.Sprintf("; an int becomes a %s when its module has func of(n int) %s", xt, xt)
		}
		c.fail(e.Pos, "operator %s cannot combine %s with %s (%s.%s takes a %s%s)", e.Op, xt, shown, xt, fn.Name, pt, hint)
	}
	if yt.Kind == types.UntypedInt {
		c.assignable(pt, yt, y)
	}
	return y
}

// opBinary: x op y where a side has operator methods (both sides have been checked). ok false: not an operator
// that a method gives (the caller goes on as usual).
func (c *checker) opBinary(e *ast.Binary, lt, rt *types.Type) (t *types.Type, ok bool) {
	x, y := e.X, e.Y
	if !c.hasOperators(lt) { // 2 * a: the int becomes a value of the type of a
		conv := c.fromInt(x, lt, rt)
		if conv == nil {
			if name, isOp := opMethods[e.Op]; isOp && c.opMethod(rt, name, 2) != nil {
				c.fail(e.Pos, "operator %s cannot combine %s with %s (the method %s of %s needs the %s on the left)", e.Op, lt, rt, name, rt, rt)
			}
			return nil, false
		}
		x, lt = conv, rt
	}
	switch e.Op {
	case lexer.ADD, lexer.SUB, lexer.MUL, lexer.QUO, lexer.REM:
		name := opMethods[e.Op]
		fn := c.opMethod(lt, name, 2)
		if fn == nil {
			c.fail(e.Pos, "operator %s is not defined on %s (it needs a method %s)", e.Op, lt, name)
		}
		e.Lowered = c.opCall(e, fn, x, c.operand(e, fn, y, rt, lt))
		return fn.Ret, true
	case lexer.LSS, lexer.LEQ, lexer.GTR, lexer.GEQ:
		fn := c.opMethod(lt, "cmp", 2)
		if fn == nil {
			c.fail(e.Pos, "operator %s is not defined on %s (it needs a method cmp(o %s) int)", e.Op, lt, lt)
		}
		e.X = c.opCall(e, fn, x, c.operand(e, fn, y, rt, lt))
		e.Y = &ast.IntLit{Base: ast.Base{Pos: e.Pos, T: types.TInt}, Value: 0}
		return types.TBool, true
	case lexer.EQL, lexer.NEQ: // with an int on one side: that int as a value of the type, then == as usual
		if lt != rt {
			if conv := c.fromInt(y, rt, lt); conv != nil {
				y = conv
			}
		}
		e.X, e.Y = x, y
		c.comparable(e.Pos, e.Op, e.X, e.Y, lt, e.Y.Type(), e)
		return types.TBool, true
	}
	c.fail(e.Pos, "operator %s is not defined on %s (methods can give + - * / %%, unary - and < <= > >=)", e.Op, lt)
	return nil, false
}

// opUnary: -a through a.neg().
func (c *checker) opUnary(e *ast.Unary, t *types.Type) (*types.Type, bool) {
	if e.Op != lexer.SUB {
		return nil, false
	}
	fn := c.opMethod(t, "neg", 1)
	if fn == nil {
		if c.hasOperators(t) {
			c.fail(e.Pos, "operator - is not defined on %s (it needs a method neg())", t)
		}
		return nil, false
	}
	e.Lowered = c.opCall(e, fn, e.X)
	return fn.Ret, true
}

// arithType: does t have the methods of the arithmetic (add, sub, mul, div and cmp; integer: also rem)? For the
// constraints Number and Integer.
func (c *checker) arithType(t *types.Type, integer bool) bool {
	for _, n := range []string{"add", "sub", "mul", "div", "cmp"} {
		if c.opMethod(t, n, 2) == nil {
			return false
		}
	}
	return !integer || c.opMethod(t, "rem", 2) != nil
}
