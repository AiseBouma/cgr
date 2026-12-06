package check

import (
	"fmt"

	"cgr/internal/ast"
	"cgr/internal/types"
)

// ---------- Array and map literals ----------
//
// []T{a, b, c}, map<K, V>{k: v, ...} and set<T>{a, b, c}. As an element (and as the value of a struct field) {...} without a type is
// allowed; it gets the element type (an array, map or struct): [][]int{{1, 2}, {3}}, []Point{{x: 1}},
// map<string, []int>{"a": {1, 2}}, Student{grades: {8, 7}}.

func (c *checker) literal(e ast.Expr) *types.Type {
	switch e := e.(type) {
	case *ast.ArrayLit:
		at := e.Type() // already filled in for {...} without a type
		if e.Target != nil {
			at = c.resolve(e.Target)
		}
		for i, x := range e.Elems {
			e.Elems[i] = c.element(x, at.Elem)
		}
		return at
	case *ast.MapLit:
		mt := e.Type()
		if e.Target != nil {
			mt = c.resolve(e.Target)
		}
		kt, vt := mt.Struct.MapKey, mt.Struct.MapVal
		seen := map[any]bool{}
		for i, k := range e.Keys {
			markData(k)
			if el, ok := k.(*ast.ElidedLit); ok { // {x: 1, y: 2} as a struct key
				if kt.Kind != types.Struct {
					c.fail(k.Position(), "{...} is not a %s: only a struct key can be written as {...}", kt)
				}
				k = c.fromElided(el, kt)
				e.Keys[i] = k
			}
			c.assignable(kt, c.valueTo(k, kt), k)
			if v, ok := c.eval(k); ok {
				if seen[v] {
					c.fail(k.Position(), "key %s occurs twice in this map literal", showConst(v))
				}
				seen[v] = true
			}
			e.Vals[i] = c.element(e.Vals[i], vt)
		}
		e.MapSet = c.methods[mt.Struct]["set"]
		c.fn.Calls = append(c.fn.Calls, e.MapSet)
		return mt
	case *ast.SetLit:
		st := e.Type()
		if e.Target != nil {
			st = c.resolve(e.Target)
		}
		if !st.IsSet() {
			c.fail(e.Pos, "%s is not a set", st)
		}
		et := st.Struct.SetElem
		seen := map[any]bool{}
		for i, x := range e.Elems {
			markData(x)
			e.Elems[i] = c.element(x, et)
			if v, ok := c.eval(e.Elems[i]); ok {
				if seen[v] {
					c.fail(x.Position(), "%s occurs twice in this set literal", showConst(v))
				}
				seen[v] = true
			}
		}
		e.SetAdd = c.methods[st.Struct]["add"]
		c.fn.Calls = append(c.fn.Calls, e.SetAdd)
		return st
	case *ast.ElidedLit:
		c.fail(e.Pos, "{...} without a type is only allowed as an element of a literal or as the value of a struct field; write the type before it, like []int{1, 2}")
	}
	return nil
}

// element checks an element (or map value) of type t; {...} without a type first becomes a literal of type t.
func (c *checker) element(x ast.Expr, t *types.Type) ast.Expr {
	if el, ok := x.(*ast.ElidedLit); ok {
		x = c.fromElided(el, t)
	}
	c.assignable(t, c.valueTo(x, t), x)
	return x
}

// fromElided turns {...} into a literal of type t.
func (c *checker) fromElided(el *ast.ElidedLit, t *types.Type) ast.Expr {
	b := ast.Base{Pos: el.Pos, T: t}
	switch {
	case t.Kind == types.Array:
		for _, k := range el.Keys {
			if k != nil {
				c.fail(k.Position(), "an array literal holds only values: {a, b, c}")
			}
		}
		return &ast.ArrayLit{Base: b, Elems: el.Vals}
	case t.IsMap():
		for i, k := range el.Keys {
			if k == nil {
				c.fail(el.Vals[i].Position(), "in a map literal every value has a key: {k: v, ...}")
			}
		}
		return &ast.MapLit{Base: b, Keys: el.Keys, Vals: el.Vals}
	case t.IsSet():
		for _, k := range el.Keys {
			if k != nil {
				c.fail(k.Position(), "a set literal holds only values: {a, b, c}")
			}
		}
		return &ast.SetLit{Base: b, Elems: el.Vals}
	case t.Kind == types.Struct:
		comp := &ast.Composite{Base: ast.Base{Pos: el.Pos}, TypeName: t.Struct.Name, Struct: t.Struct}
		for i, k := range el.Keys {
			id, ok := k.(*ast.Ident)
			if !ok {
				c.fail(el.Vals[i].Position(), "in a struct literal every value has a field name: {field: value, ...}")
			}
			comp.Elems = append(comp.Elems, &ast.KeyValue{Pos: id.Pos, Key: id.Name, Value: el.Vals[i]})
		}
		return comp
	}
	c.fail(el.Pos, "{...} cannot be a %s", t)
	return nil
}

func showConst(v any) string {
	switch v := v.(type) {
	case string:
		return "\"" + v + "\""
	case rune:
		return "'" + string(v) + "'"
	}
	return fmtAny(v)
}

func fmtAny(v any) string { return fmt.Sprint(v) }
