package check

import (
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/lexer"
	"cgr/internal/types"
)

// The methods of a Result (r.isOk(), r.isErr(), r.or(d), r.ok(), r.err()) and == / != on Option and Result are
// functions of a small module made from a template per type (like sort and the maps): written in cgr, with a switch.

const resultOpsTemplate = `
func isOk(r Result<T, E>) bool {
	switch r {
	case Ok(_):
		return true
	case Err(_):
		return false
	}
}

func isErr(r Result<T, E>) bool {
	switch r {
	case Ok(_):
		return false
	case Err(_):
		return true
	}
}

func or(r Result<T, E>, d T) T {
	switch r {
	case Ok(v):
		return v
	case Err(_):
		return d
	}
}

` + resultOkFunc + resultErrFunc

const resultOkFunc = `
func ok(r Result<T, E>) Option<T> {
	switch r {
	case Ok(v):
		return Some(v)
	case Err(_):
		return None
	}
}
`

const resultErrFunc = `
func err(r Result<T, E>) Option<E> {
	switch r {
	case Ok(_):
		return None
	case Err(e):
		return Some(e)
	}
}
`

const optionEqTemplate = `
func equal(a, b Option<T>) bool {
	switch a {
	case Some(x):
		switch b {
		case Some(y):
			return x == y
		case None:
			return false
		}
	case None:
		return b.isNone()
	}
}
`

const resultEqTemplate = `
func equal(a, b Result<T, E>) bool {
	switch a {
	case Ok(x):
		switch b {
		case Ok(y):
			return x == y
		case Err(_):
			return false
		}
	case Err(x):
		switch b {
		case Ok(_):
			return false
		case Err(y):
			return x == y
		}
	}
}
`

// opsFunc gives function name of the template module for type t (instantiated once per type and template).
func (c *checker) opsFunc(t *types.Type, template, name string) *ast.FuncDecl {
	type key struct {
		t        *types.Type
		template string
	}
	if c.inst.ops == nil {
		c.inst.ops = map[any]*ast.Module{}
	}
	k := key{t, template}
	m := c.inst.ops[k]
	if m == nil {
		aliases := map[string]*types.Type{"T": t.Elem}
		if t.Kind == types.Result {
			aliases["E"] = t.Err
		}
		src := template
		if template == resultOpsTemplate { // (no ok() or err() that would give an Option<Option<...>>)
			if t.Elem.Kind == types.Option {
				src = strings.Replace(src, resultOkFunc, "", 1)
			}
			if t.Err.Kind == types.Option {
				src = strings.Replace(src, resultErrFunc, "", 1)
			}
		}
		m = c.instantiate("resultops", src, aliases, false, nil)
		c.inst.ops[k] = m
	}
	fn := scopeOf(m).funcs[name]
	if c.fn != nil {
		c.fn.Calls = append(c.fn.Calls, fn)
	}
	return fn
}

// resultMethod checks r.isOk(), r.isErr(), r.or(d), r.ok() and r.err() on a Result xt.
func (c *checker) resultMethod(e *ast.Call, sel *ast.Selector, xt *types.Type) *types.Type {
	var ret *types.Type
	switch sel.Name {
	case "isOk", "isErr":
		ret = types.TBool
	case "ok":
		if xt.Elem.Kind == types.Option {
			c.fail(sel.Pos, "r.ok() is not possible on a %s: it would be an Option<Option<...>>; use a switch, or r.or(None)", xt)
		}
		ret = types.NewOption(xt.Elem)
	case "err":
		if xt.Err.Kind == types.Option {
			c.fail(sel.Pos, "r.err() is not possible on a %s: it would be an Option<Option<...>>; use a switch", xt)
		}
		ret = types.NewOption(xt.Err)
	case "or":
		if len(e.Args) != 1 {
			c.fail(e.Pos, "or expects one argument, the value for Err: r.or(0)")
		}
		c.assignable(xt.Elem, c.valueTo(e.Args[0], xt.Elem), e.Args[0])
		ret = xt.Elem
	default:
		c.fail(sel.Pos, "type %s has no method '%s' (available: isOk, isErr, ok, err, or); unpack the value with a switch, "+
			"x := r else err { ... }, or pass the error on with ?", xt, sel.Name)
	}
	if sel.Name != "or" && len(e.Args) != 0 {
		c.fail(e.Pos, "%s takes no arguments", sel.Name)
	}
	e.Func = c.opsFunc(xt, resultOpsTemplate, sel.Name)
	e.Args = append([]ast.Expr{sel.X}, e.Args...)
	return ret
}

// equalable: can values of t be compared with == (as the payload of an Option or Result)?
func (c *checker) equalable(t *types.Type) bool { return types.Comparable(t) }

// optionEqual lowers x == y (or !=) on two values of the Option or Result type t to a call of its equal function: two
// Some (or Ok, or Err) with equal values, or two None.
func (c *checker) optionEqual(e *ast.Binary, t *types.Type, pos diag.Pos) {
	if !c.equalable(t) {
		c.fail(pos, "%s cannot be compared with %s: the values in it cannot be compared; use a switch", t, e.Op)
	}
	template := optionEqTemplate
	if t.Kind == types.Result {
		template = resultEqTemplate
	}
	fn := c.opsFunc(t, template, "equal")
	var x ast.Expr = &ast.Call{Base: ast.Base{Pos: e.Pos, T: types.TBool}, Func: fn, Args: []ast.Expr{e.X, e.Y}}
	if e.Op == lexer.NEQ {
		x = &ast.Unary{Base: ast.Base{Pos: e.Pos, T: types.TBool}, Op: lexer.NOT, X: x}
	}
	e.Lowered = x
}
