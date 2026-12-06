package check

// Tuples: (int, string) is a value of two (or more) elements, made with (a, b), read with t.0 and t.1 or taken apart
// with a, b := t. A function returns several values as a tuple: func f() (int, string) { return 1, "a" }.
//
// A tuple type is a struct made from a template (as map<K, V>), with fields e0, e1, ... and, when its elements can be
// compared, a function same for ==. A tuple cannot change (t.0 = x is an error), so sharing the object is the same as
// copying it; == compares the elements. For errors a function returns a Result, not a tuple.

import (
	"fmt"
	"strconv"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/lexer"
	"cgr/internal/types"
)

// tupleType gives the tuple type with these elements (one type per combination).
func (c *checker) tupleType(pos diag.Pos, elems []*types.Type) *types.Type {
	if len(elems) < 2 {
		c.fail(pos, "a tuple has at least two elements")
	}
	var key strings.Builder
	for i, e := range elems {
		switch e.Kind {
		case types.Void:
			c.fail(pos, "element %d of a tuple has no value", i)
		case types.UntypedInt:
			elems[i] = types.TInt
		}
		fmt.Fprintf(&key, "%p,", elems[i])
	}
	if c.inst.tuples == nil {
		c.inst.tuples = map[string]*types.StructInfo{}
		c.inst.tupleEq = map[*types.StructInfo]*ast.FuncDecl{}
	}
	if si := c.inst.tuples[key.String()]; si != nil {
		return si.Type
	}
	var src strings.Builder
	aliases := map[string]*types.Type{}
	src.WriteString("type Tuple struct {\n")
	same := true
	var conds []string
	for i, e := range elems {
		fmt.Fprintf(&src, "\te%d T%d\n", i, i)
		aliases[fmt.Sprintf("T%d", i)] = e
		same = same && c.equalable(e)
		conds = append(conds, fmt.Sprintf("a.e%d == b.e%d", i, i))
	}
	src.WriteString("}\n")
	if same {
		fmt.Fprintf(&src, "\nfunc same(a, b Tuple) bool {\n\treturn %s\n}\n", strings.Join(conds, " && "))
	}
	var si *types.StructInfo
	m := c.instantiate("tuple", src.String(), aliases, false, func() {
		si = c.structs["Tuple"]
		si.Tuple = append([]*types.Type(nil), elems...)
		si.Shown = si.Type.String()
		c.inst.tuples[key.String()] = si
	})
	if same {
		c.inst.tupleEq[si] = scopeOf(m).funcs["same"]
	}
	return si.Type
}

// tupleLit checks (a, b, ...): with a tuple of the same size expected, its element types; otherwise those of the
// values. The literal becomes a struct literal of the tuple type (Lit).
func (c *checker) tupleLit(e *ast.TupleLit, hint *types.Type) *types.Type {
	var want []*types.Type
	if hint != nil && hint.IsTuple() && len(hint.Struct.Tuple) == len(e.Elems) {
		want = hint.Struct.Tuple
	}
	elems := make([]*types.Type, len(e.Elems))
	for i, x := range e.Elems {
		if want != nil {
			e.Elems[i] = c.element(x, want[i])
			elems[i] = want[i]
			continue
		}
		t := c.value(x)
		if t.Kind == types.UntypedInt {
			t = types.TInt
			x.SetType(t)
		}
		if t.Kind == types.Void {
			c.fail(x.Position(), "element %d of the tuple has no value", i)
		}
		elems[i] = t
	}
	tt := c.tupleType(e.Pos, elems)
	si := tt.Struct
	lit := &ast.Composite{Base: ast.Base{Pos: e.Pos, T: tt}, Struct: si}
	for i, x := range e.Elems {
		lit.Elems = append(lit.Elems, &ast.KeyValue{Pos: x.Position(), Key: si.Fields[i].Name, Value: x, Field: si.Fields[i]})
	}
	e.Lit = lit
	return tt
}

// tupleElem checks t.0, t.1, ... (and the selectors that a, b := e makes, Unpack); nil if e is not about a tuple.
func (c *checker) tupleElem(e *ast.Selector, xt *types.Type) *types.Type {
	n, numeric := strconv.Atoi(e.Name)
	isNum := numeric == nil
	if e.Unpack > 0 && !xt.IsTuple() {
		c.fail(e.Pos, "%d names on the left need a tuple on the right (as a function that returns (int, string)), not %s", e.Unpack, xt)
	}
	if !xt.IsTuple() {
		if isNum {
			c.fail(e.Pos, "%s has no element %s: only a tuple has elements (t.0, t.1, ...)", xt, e.Name)
		}
		return nil
	}
	size := len(xt.Struct.Tuple)
	if e.Unpack > 0 && e.Unpack != size {
		c.fail(e.Pos, "the tuple %s has %d elements, but there are %d names on the left", xt, size, e.Unpack)
	}
	if !isNum {
		if c.mod.Std { // the template itself (a.e0), and printing and map keys made by the compiler
			return nil
		}
		c.fail(e.Pos, "a tuple has no fields or methods: its elements are t.0 to t.%d", size-1)
	}
	if n < 0 || n >= size {
		c.fail(e.Pos, "the tuple %s has %d elements: t.0 to t.%d", xt, size, size-1)
	}
	f := xt.Struct.Fields[n]
	e.Field = f
	return f.Type
}

// tupleEqual lowers x == y (or !=) on two tuples of type t to a call of its function same.
func (c *checker) tupleEqual(e *ast.Binary, t *types.Type, pos diag.Pos) {
	fn := c.inst.tupleEq[t.Struct]
	if fn == nil {
		c.fail(pos, "%s cannot be compared with %s: an element cannot be compared", t, e.Op)
	}
	if c.fn != nil {
		c.fn.Calls = append(c.fn.Calls, fn)
	}
	var x ast.Expr = &ast.Call{Base: ast.Base{Pos: e.Pos, T: types.TBool}, Func: fn, Args: []ast.Expr{e.X, e.Y}}
	if e.Op == lexer.NEQ {
		x = &ast.Unary{Base: ast.Base{Pos: e.Pos, T: types.TBool}, Op: lexer.NOT, X: x}
	}
	e.Lowered = x
}

// tupleFrozen refuses a change of an element of a tuple (t.0 = x, t.0 += 1).
func (c *checker) tupleFrozen(lhs ast.Expr) {
	if sel, ok := lhs.(*ast.Selector); ok && sel.X.Type() != nil && sel.X.Type().IsTuple() {
		c.fail(sel.Pos, "a tuple cannot change: make a new one, as t = (x, t.1)")
	}
}
