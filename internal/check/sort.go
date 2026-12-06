package check

import (
	"regexp"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/std"
	"cgr/internal/types"
)

// ---------- a.sort(...) ----------
//
// a.sort(), a.sort(f), a.sort(stable) and a.sort(f, stable) on a []T. Without f: with < (int, byte, float, char), with
// the method less(other T) bool of a struct, and strings case-insensitively. stable (a bool, default false) selects
// merge sort instead of introsort. The sorting code is written in cgr itself (std/templates/sort.cgr): the compiler
// makes a module of it per element type and kind of comparison (as for map<K, V>) and calls its function sort.

var lessRe = regexp.MustCompile(`LESS\(([^,()]+), ([^()]+?)\)`)

const (
	cmpLess   = iota // x < y
	cmpMethod        // x.less(y)
	cmpFunc          // f(x, y)
)

func (c *checker) sortCall(e *ast.Call, sel *ast.Selector, at *types.Type) *types.Type {
	et := at.Elem
	var f, stable ast.Expr
	args := e.Args
	if len(args) > 2 {
		c.fail(e.Pos, "sort expects at most two arguments: a.sort(), a.sort(f), a.sort(stable) or a.sort(f, stable)")
	}
	cmpT := types.NewFunc([]*types.Type{et, et}, types.TBool)
	for i, a := range args {
		t := c.valueTo(a, cmpT)
		switch {
		case t == types.TBool && i == len(args)-1:
			stable = a
		case t.Kind == types.Func && i == 0:
			if t != cmpT {
				c.fail(a.Position(), "sort expects a comparison %s (is a less than b?), not %s", cmpT, t)
			}
			f = a
		case t == types.TBool:
			c.fail(a.Position(), "the comparison comes first: a.sort(f, true)")
		default:
			what := t.String()
			if t.Kind == types.UntypedInt {
				what = "a number"
			}
			c.fail(a.Position(), "sort expects a comparison %s and/or a bool (stable), not %s", cmpT, what)
		}
	}
	mode := cmpFunc
	if f == nil {
		mode = c.naturalOrder(sel, et)
	}
	fn := c.sortFunc(et, mode)
	if stable == nil {
		stable = &ast.BoolLit{Base: ast.Base{Pos: e.Pos, T: types.TBool}, Value: false}
	}
	e.Args = []ast.Expr{sel.X}
	if f != nil {
		e.Args = append(e.Args, f)
	}
	e.Args = append(e.Args, stable)
	e.Func = fn
	e.Changes = true
	c.fn.Calls = append(c.fn.Calls, fn)
	return at // the array itself, sorted: b := a.sort() (the same array)
}

// naturalOrder: how a.sort() without a comparison orders elements of type t.
func (c *checker) naturalOrder(sel *ast.Selector, t *types.Type) int {
	switch t.Kind {
	case types.Int, types.Byte, types.Uint, types.Float, types.Char, types.String:
		return cmpLess
	case types.Struct:
		if m := c.methods[t.Struct]["less"]; m != nil {
			if len(m.Params) != 2 || m.Params[1].T != t || m.Ret != types.TBool {
				c.fail(sel.Pos, "%s.less must have the form less(other %s) bool to use a.sort()", t, t)
			}
			if m.Private {
				c.fail(sel.Pos, "%s.less is private; make it public to use a.sort(), or pass a function: a.sort(f)", t)
			}
			return cmpMethod
		}
	}
	c.fail(sel.Pos, "%s has no natural order: pass a comparison, a.sort(f) with f a func(a, b %s) bool"+
		structHint(t), t, t)
	return 0
}

func structHint(t *types.Type) string {
	if t.Kind == types.Struct && t.Struct.MapKey == nil && t.Struct.SetElem == nil {
		return ", or give " + t.String() + " a method less(other " + t.String() + ") bool"
	}
	return ""
}

// sortFunc returns the function sort of the sort module for element type t and kind of comparison mode.
func (c *checker) sortFunc(t *types.Type, mode int) *ast.FuncDecl {
	key := sortKey{t, mode}
	if c.inst.sorts == nil {
		c.inst.sorts = map[sortKey]*ast.FuncDecl{}
	}
	if fn := c.inst.sorts[key]; fn != nil {
		return fn
	}
	src := std.SortTemplate()
	switch {
	case mode == cmpLess && t.Kind == types.String: // text: case-insensitive, see textOrder
		src = lessRe.ReplaceAllString(src, "lessText($1, $2)") + textOrder
	case mode == cmpLess:
		src = lessRe.ReplaceAllString(src, "($1 < $2)")
	case mode == cmpMethod:
		src = lessRe.ReplaceAllString(src, "($1).less($2)")
	default:
		src = lessRe.ReplaceAllString(src, "f($1, $2)")
	}
	fparam, farg := "", ""
	if mode == cmpFunc {
		fparam, farg = ", f func(T, T) bool", ", f"
	}
	src = strings.ReplaceAll(strings.ReplaceAll(src, " FPARAM", fparam), " FARG", farg)
	m := c.instantiate("sort", src, map[string]*types.Type{"T": t}, false, nil)
	fn := scopeOf(m).funcs["sort"]
	c.inst.sorts[key] = fn
	return fn
}

// naturalLess returns a function less(a, b T) bool with the order of a.sort() without a comparison (mode: cmpLess or
// cmpMethod), made from the same template code: for m.sortByValue() without a comparison.
func (c *checker) naturalLess(t *types.Type, mode int) *ast.FuncDecl {
	key := sortKey{t, mode + 100}
	if c.inst.sorts == nil {
		c.inst.sorts = map[sortKey]*ast.FuncDecl{}
	}
	if fn := c.inst.sorts[key]; fn != nil {
		return fn
	}
	src := "// The natural order of T (as a.sort() without a comparison), as a function.\nfunc less(a, b T) bool {\n\treturn LESS(a, b)\n}\n"
	switch {
	case mode == cmpLess && t.Kind == types.String:
		src = lessRe.ReplaceAllString(src, "lessText($1, $2)") + textOrder
	case mode == cmpLess:
		src = lessRe.ReplaceAllString(src, "($1 < $2)")
	default:
		src = lessRe.ReplaceAllString(src, "($1).less($2)")
	}
	m := c.instantiate("natural", src, map[string]*types.Type{"T": t}, false, nil)
	fn := scopeOf(m).funcs["less"]
	c.inst.sorts[key] = fn
	return fn
}

// textOrder is the order of strings in a.sort(): first case-insensitively (A-Z counts as a-z, like
// strings.lessFold); if two strings differ only in that, the first difference decides by code point ("Apple" before
// "apple"). That makes it a fixed order, so even the unstable result is always the same.
const textOrder = `
private func lessText(a, b string) bool {
	n := a.len()
	m := b.len()
	first := 0
	for i := 0; i < n && i < m; i++ {
		x := a[i]
		y := b[i]
		if x != y {
			lx := lowerASCII(x)
			ly := lowerASCII(y)
			if lx != ly {
				return lx < ly
			}
			if first == 0 {
				first = 1
				if x < y {
					first = -1
				}
			}
		}
	}
	if n != m {
		return n < m
	}
	return first < 0
}

private func lowerASCII(c char) char {
	if c >= 'A' && c <= 'Z' {
		return char(int(c) + 32)
	}
	return c
}
`

type sortKey struct {
	t    *types.Type
	mode int
}
