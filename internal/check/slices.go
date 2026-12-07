package check

import (
	"cgr/internal/ast"
	"cgr/internal/types"
)

// ---------- a.contains(x), a.sum(), m.sortedKeys(), ... ----------
//
// The methods of arrays are the public generic functions of the module slices (internal/std/lib/slices.cgr) whose
// first parameter is an array: a.contains(x) is slices.contains(a, x). What the elements must be is the constraint of
// the function (contains<T: Comparable>, sum<T: Number>, ...), so a new function there is a new method of every
// array. The sorting methods of maps and sets are methods of Map<K, V> and Set<K> (std/templates/collections.cgr):
// those that need an order of the keys are checked only when they are used.

// arrayMethods: the names of the methods of arrays that are functions of slices, in the order of slices.cgr.
func (c *checker) arrayMethods() []string {
	var out []string
	sc := scopeOf(c.std["slices"])
	for _, name := range sc.genOrder {
		if c.arrayMethod(name) != nil {
			out = append(out, name)
		}
	}
	return out
}

// arrayMethod: the function of slices that a.name(...) calls, or nil.
func (c *checker) arrayMethod(name string) *genFunc {
	g := scopeOf(c.std["slices"]).genFuncs[name]
	if g == nil || g.decl.Private || len(g.decl.Params) == 0 || g.decl.Params[0].Type.Name != "[]" {
		return nil
	}
	return g
}

// setChanges: the methods that change a set (not allowed on a constant).
var setChanges = map[string]bool{"add": true, "addAll": true, "delete": true, "clear": true, "sort": true}

// sliceMethod: a.name(args) for a function of slices (see arrayMethod), called with the array as its first argument.
func (c *checker) sliceMethod(e *ast.Call, sel *ast.Selector, xt *types.Type) *types.Type {
	g := c.arrayMethod(sel.Name)
	if d, ok := builtinDocs[sel.Name]; ok {
		c.ref(sel.NamePos, sel.Name, g.decl.Pos, "method", xt.String()+"."+d)
	}
	fn := c.instFunc(e.Pos, g, []*types.Type{xt.Elem})
	if len(e.Args) != len(fn.Params)-1 {
		c.fail(e.Pos, "%s expects %d argument(s), got %d", sel.Name, len(fn.Params)-1, len(e.Args))
	}
	for i, a := range e.Args {
		c.assignable(fn.Params[i+1].T, c.valueTo(a, fn.Params[i+1].T), a)
	}
	e.Args = append([]ast.Expr{sel.X}, e.Args...)
	e.Func = fn
	c.fn.Calls = append(c.fn.Calls, fn)
	return fn.Ret
}

// sortWith: m.sort(less), s.sort(less), m.sortByValue(less) and m.sortByValue(): the private methods sortWith and
// sortByValueWith of Map and Set (std/templates/collections.cgr); m.sortByValue() passes the natural order of the
// values. (m.sort(), s.sort(), m.sortedKeys() and s.sorted() are ordinary methods.)
func (c *checker) sortWith(e *ast.Call, sel *ast.Selector, xt *types.Type) *types.Type {
	fn := c.methods[xt.Struct][sel.Name+"With"]
	c.methodUsedAt(fn, sel.Pos)
	if xt.IsSet() {
		c.ref(sel.NamePos, sel.Name, fn.Pos, "method", xt.String()+".sort(less?): puts the elements in their natural order, or that of less(a, b T) bool; gives the set back")
	} else if sel.Name == "sort" {
		c.ref(sel.NamePos, sel.Name, fn.Pos, "method", xt.String()+".sort(less?): puts the entries in the order of their keys (less(a, b K) bool: your own order); keys added later go at the end")
	}
	switch {
	case len(e.Args) == 0: // m.sortByValue(): the natural order of the values
		t := xt.Struct.MapVal
		if !c.hasNaturalOrder(t) {
			c.fail(sel.Pos, "the values of %s have no natural order: use m.sortByValue(f) with f a func(a, b %s) bool"+structHint(t), xt, t)
		}
		natural := c.naturalLess(t, c.naturalOrder(sel, t))
		e.Args = []ast.Expr{&ast.Ident{Base: ast.Base{Pos: sel.NamePos, T: c.funcValue(natural)}, Name: "less", FuncRef: natural}}
	case len(e.Args) > 1 && xt.IsSet():
		c.fail(e.Pos, "sort of a set takes no argument (the natural order) or one: a function less(a, b T) bool")
	case len(e.Args) > 1 && sel.Name == "sort":
		c.fail(e.Pos, "sort of a map takes no argument (the order of the keys) or one: a function less(a, b K) bool")
	case len(e.Args) > 1:
		c.fail(e.Pos, "sortByValue of a map takes no argument (the order of the values) or one: a function less(a, b V) bool")
	default:
		pt := fn.Params[1].T
		c.assignable(pt, c.valueTo(e.Args[0], pt), e.Args[0])
	}
	e.Args = append([]ast.Expr{sel.X}, e.Args...)
	e.Func = fn
	c.fn.Calls = append(c.fn.Calls, fn)
	return fn.Ret
}

// hasNaturalOrder: can values of t be sorted without a function (a.sort())? Numbers, char, string, and structs with a
// method less.
func (c *checker) hasNaturalOrder(t *types.Type) bool {
	switch t.Kind {
	case types.Int, types.Byte, types.Uint, types.Float, types.Char, types.String:
		return true
	}
	return t.Kind == types.Struct && c.methods[t.Struct]["less"] != nil
}
