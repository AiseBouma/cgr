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
// array. The sorting methods of maps and sets are functions of slices as well (sortedKeys, sortMap, ...): they need an
// order of the keys only when they are used, which a method of Map<K, V> could not wait for.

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

// mapMethods: the methods of maps that are functions of the module slices: m.sortedKeys(), m.sort() (sortMap),
// m.sort(less) (sortMapBy) and m.sortByValue(less) (sortMapByValue).
var mapMethods = map[string]bool{"sortedKeys": true, "sort": true, "sortByValue": true}

// setMethods: the methods of sets that are functions of the module slices: s.sorted() (sortedSet), s.sort()
// (sortSet) and s.sort(less) (sortSetBy).
var setMethods = map[string]bool{"sorted": true, "sort": true}

// setChanges: the methods that change a set (not allowed on a constant).
var setChanges = map[string]bool{"add": true, "addAll": true, "delete": true, "clear": true, "sort": true}

func (c *checker) sliceMethod(e *ast.Call, sel *ast.Selector, xt *types.Type) *types.Type {
	name := sel.Name
	var targs []*types.Type
	elem := xt.Elem
	if xt.IsMap() {
		elem = xt.Struct.MapKey
		targs = []*types.Type{xt.Struct.MapKey, xt.Struct.MapVal}
	} else if xt.IsSet() {
		elem = xt.Struct.SetElem
		targs = []*types.Type{elem}
	} else {
		targs = []*types.Type{xt.Elem}
	}
	// The keys or values in their natural order: with a message about the method rather than about slices.cgr.
	var natural *ast.FuncDecl
	if xt.IsMap() && (name == "sortedKeys" || name == "sort" || name == "sortByValue") && len(e.Args) == 0 {
		t, what, call := xt.Struct.MapKey, "keys", "sort"
		if name == "sortByValue" {
			t, what, call = xt.Struct.MapVal, "values", "sortByValue"
		}
		switch t.Kind {
		case types.Int, types.Byte, types.Uint, types.Float, types.Char, types.String:
		default:
			if t.Kind != types.Struct || c.methods[t.Struct]["less"] == nil {
				c.fail(sel.Pos, "the %s of %s have no natural order: use m.%s(f) with f a func(a, b %s) bool"+structHint(t), what, xt, call, t)
			}
		}
		if name == "sortByValue" {
			natural = c.naturalLess(t, c.naturalOrder(sel, t))
		}
	}
	if xt.IsSet() && len(e.Args) == 0 {
		t := xt.Struct.SetElem
		switch t.Kind {
		case types.Int, types.Byte, types.Uint, types.Char, types.String:
		default:
			if t.Kind != types.Struct || c.methods[t.Struct]["less"] == nil {
				c.fail(sel.Pos, "the elements of %s have no natural order: use s.%s with f a func(a, b %s) bool"+structHint(t), xt,
					map[string]string{"sorted": "values().sort(f)", "sort": "sort(f)"}[name], t)
			}
		}
	}
	fname := name
	if xt.IsSet() {
		switch {
		case name == "sorted":
			fname = "sortedSet"
		case name == "sort" && len(e.Args) == 0:
			fname = "sortSet"
		case name == "sort":
			fname = "sortSetBy"
		}
	}
	if xt.IsMap() {
		switch {
		case name == "sort" && len(e.Args) == 0:
			fname = "sortMap"
		case name == "sort":
			fname = "sortMapBy"
		case name == "sortByValue":
			fname = "sortMapByValue"
		}
	}
	g := scopeOf(c.std["slices"]).genFuncs[fname]
	if g == nil {
		c.fail(sel.Pos, "internal error: slices.%s is missing", name)
	}
	if xt.IsSet() {
		c.ref(sel.NamePos, name, g.decl.Pos, "method", xt.String()+map[string]string{
			"sorted": ".sorted() []T: the elements in their natural order (a new array; the set stays as it is)",
			"sort":   ".sort(less?): puts the elements in their natural order, or that of less(a, b T) bool; gives the set back"}[name])
	} else if xt.IsMap() && name == "sort" {
		c.ref(sel.NamePos, name, g.decl.Pos, "method", xt.String()+".sort(less?): puts the entries in the order of their keys (less(a, b K) bool: your own order); keys added later go at the end")
	} else if d, ok := builtinDocs[name]; ok {
		c.ref(sel.NamePos, name, g.decl.Pos, "method", xt.String()+"."+d)
	}
	fn := c.instFunc(e.Pos, g, targs)
	if natural != nil {
		// m.sortByValue(): sortMapByValue with the natural order of the values as its comparison
		ft := c.funcValue(natural)
		e.Args = append([]ast.Expr{sel.X}, &ast.Ident{Base: ast.Base{Pos: sel.NamePos, T: ft}, Name: "less", FuncRef: natural})
		e.Func = fn
		c.fn.Calls = append(c.fn.Calls, fn)
		return fn.Ret
	}
	if len(e.Args) != len(fn.Params)-1 {
		if xt.IsMap() && name == "sort" {
			c.fail(e.Pos, "sort of a map takes no argument (the order of the keys) or one: a function less(a, b K) bool")
		}
		if xt.IsMap() && name == "sortByValue" {
			c.fail(e.Pos, "sortByValue of a map takes no argument (the order of the values) or one: a function less(a, b V) bool")
		}
		if xt.IsSet() && name == "sort" {
			c.fail(e.Pos, "sort of a set takes no argument (the natural order) or one: a function less(a, b T) bool")
		}
		c.fail(e.Pos, "%s expects %d argument(s), got %d", name, len(fn.Params)-1, len(e.Args))
	}
	for i, a := range e.Args {
		c.assignable(fn.Params[i+1].T, c.valueTo(a, fn.Params[i+1].T), a)
	}
	e.Args = append([]ast.Expr{sel.X}, e.Args...)
	e.Func = fn
	c.fn.Calls = append(c.fn.Calls, fn)
	return fn.Ret
}
