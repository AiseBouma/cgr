package check

import (
	"cgr/internal/ast"
	"cgr/internal/types"
)

// ---------- a.contains(x), a.sum(), m.sortedKeys(), ... ----------
//
// These methods of arrays (and sortedKeys of maps) are the generic functions of the module slices
// (internal/std/lib/slices.cgr), with the array as the first argument: a.contains(x) is slices.contains(a, x). The
// type of the elements is known, so the instance is made directly; first the element type is checked here, so that a
// mistake gets a message about the method instead of one from inside the generic function.

// sliceMethods: the methods, with what the elements must be ("eq": == (on content), "num": numbers, "ord": < and >, "key": a map
// key, "any").
var sliceMethods = map[string]string{"contains": "eq", "index": "eq", "count": "eq", "equals": "eq", "reverse": "any",
	"sum": "num", "min": "ord", "max": "ord", "unique": "key", "sortedKeys": "any", "toSet": "key"}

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
	k := elem.Kind
	switch sliceMethods[name] {
	case "eq":
		if !c.equalable(elem) {
			c.fail(sel.Pos, "%s compares the elements with ==, which %s does not have", name, elem)
		}
	case "key":
		if name == "toSet" {
			c.setType(sel.Pos, elem) // (with a message about sets for an element that cannot be in one)
		}
	case "num":
		if !elem.IsNumeric() {
			c.fail(sel.Pos, "sum works on arrays of numbers, not on %s", xt)
		}
	case "ord":
		if !(elem.IsNumeric() || k == types.Char || k == types.String) {
			c.fail(sel.Pos, "%s works on arrays of numbers, char or string, not on %s (sort with a function of your own and take the first element)", name, xt)
		}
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
