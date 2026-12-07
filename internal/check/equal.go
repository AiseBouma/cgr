package check

// ---------- == on structs, arrays, maps, sets and interfaces: the content ----------
//
// cgr has no pointers, so == asks whether two values are the same value, not whether two names refer to the same
// object: two structs are equal when all their fields are, two arrays when they have the same length and equal
// elements, two maps when they have the same keys with equal values, two sets when they have the same elements (maps
// and sets in any order), two interface values when they hold the same type with equal content. Only channels (and
// function values inside a value) compare as objects; sameObject(a, b) asks that question for every reference type.
//
// x == y becomes a call of the function eq of a module made for the type (as show.go does for println): one function
// per type that occurs in the value. A struct type that can contain itself (a tree with a parent link, a graph) can
// form cycles, so its function remembers which pairs it is comparing (eqEnter/eqLeave, in the runtime): a pair that
// is met again while it is being compared counts as equal, so the comparison always ends.

import (
	"fmt"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/lexer"
	"cgr/internal/types"
)

// contentEqual lowers x == y (or !=) on two values of type t (an interface type when one side is an interface) to a
// call of the eq function for t.
func (c *checker) contentEqual(e *ast.Binary, t *types.Type, pos diag.Pos) {
	fn := c.eqFunc(pos, t)
	if c.fn != nil {
		c.fn.Calls = append(c.fn.Calls, fn)
	}
	var x ast.Expr = &ast.Call{Base: ast.Base{Pos: e.Pos, T: types.TBool}, Func: fn, Args: []ast.Expr{e.X, e.Y}}
	if e.Op == lexer.NEQ {
		x = &ast.Unary{Base: ast.Base{Pos: e.Pos, T: types.TBool}, Op: lexer.NOT, X: x}
	}
	e.Lowered = x
}

// eqFunc gives the function eq(a, b T) bool for type t, made the first time.
func (c *checker) eqFunc(pos diag.Pos, t *types.Type) *ast.FuncDecl {
	if c.inst.equals == nil {
		c.inst.equals = map[*types.Type]*ast.FuncDecl{}
	}
	if fn := c.inst.equals[t]; fn != nil {
		return fn
	}
	d := c.deriveTypes(t, func(d *derivation, t *types.Type) []part {
		if c.ownMethod(t, "equals", true, types.TBool) != nil { // its own equals: not looked into
			return nil
		}
		return c.contents(d, t, true)
	}, nil)
	list, index, impls, cyclic, aliases := d.list, d.index, d.impls, d.cyclic, d.aliases()
	var b strings.Builder
	b.WriteString("func eq(a, b T0) bool {\n\treturn eq0(a, b)\n}\n")
	// cmp: the comparison of two values of type e (x and y are expressions)
	cmp := func(e *types.Type, x, y string) string {
		if c.ownMethod(e, "equals", true, types.TBool) != nil {
			return fmt.Sprintf("eq%d(%s, %s)", index[e], x, y)
		}
		switch types.EqOf(e) {
		case types.EqIdentity:
			return fmt.Sprintf("sameObject(%s, %s)", x, y) // (no content to compare)
		case types.EqValue:
			return fmt.Sprintf("%s == %s", x, y)
		}
		return fmt.Sprintf("eq%d(%s, %s)", index[e], x, y)
	}
	for i, t := range list {
		w := func(format string, args ...any) { fmt.Fprintf(&b, "\t"+format+"\n", args...) }
		if r := types.EqOf(t); (r == types.EqValue || r == types.EqIdentity) && c.ownMethod(t, "equals", true, types.TBool) == nil {
			continue // compared directly (see cmp)
		}
		fmt.Fprintf(&b, "\nprivate func eq%d(a, b T%d) bool {\n", i, i)
		if c.ownMethod(t, "equals", true, types.TBool) != nil {
			w("return a.equals(b)")
			b.WriteString("}\n")
			continue
		}
		switch t.Shape() {
		case types.ShMap:
			w("if sameObject(a, b) {\n\t\treturn true\n\t}")
			w("if a.len() != b.len() {\n\t\treturn false\n\t}")
			w("for k, v := range a {")
			w("\tswitch b.get(k) {\n\tcase Some(w):\n\t\tif !(%s) {\n\t\t\treturn false\n\t\t}\n\tcase None:\n\t\treturn false\n\t}", cmp(t.Struct.MapVal, "v", "w"))
			w("}")
			w("return true")
		case types.ShSet:
			w("if sameObject(a, b) {\n\t\treturn true\n\t}")
			w("if a.len() != b.len() {\n\t\treturn false\n\t}")
			w("for x := range a {\n\t\tif !b.has(x) {\n\t\t\treturn false\n\t\t}\n\t}")
			w("return true")
		case types.ShTuple:
			var conds []string
			for k, f := range t.Struct.Fields {
				conds = append(conds, cmp(t.Struct.Tuple[k], "a."+f.Name, "b."+f.Name))
			}
			w("return %s", strings.Join(conds, " && "))
		case types.ShStruct, types.ShEnum:
			w("if sameObject(a, b) {\n\t\treturn true\n\t}")
			guard := cyclic(t)
			if guard {
				w("if !eqEnter(a, b) { // (being compared already, further up: equal as far as this pair goes)\n\t\treturn true\n\t}")
			}
			var conds []string
			if t.IsEnum() {
				conds = append(conds, "a._tag == b._tag")
				var alts []string
				for _, v := range t.Struct.Variants {
					var vc []string
					for _, f := range v.Fields {
						vc = append(vc, cmp(f.Type, "a."+f.Name, "b."+f.Name))
					}
					if len(vc) > 0 {
						alts = append(alts, fmt.Sprintf("a._tag == %d && %s", v.Tag, strings.Join(vc, " && ")))
					} else {
						alts = append(alts, fmt.Sprintf("a._tag == %d", v.Tag))
					}
				}
				conds = append(conds, "("+strings.Join(alts, " || ")+")")
			} else {
				for _, f := range t.Struct.Fields {
					conds = append(conds, cmp(f.Type, "a."+f.Name, "b."+f.Name))
				}
			}
			if len(conds) == 0 {
				conds = []string{"true"}
			}
			if guard {
				w("r := %s", strings.Join(conds, " && "))
				w("eqLeave(a, b)")
				w("return r")
			} else {
				w("return %s", strings.Join(conds, " && "))
			}
		case types.ShArray:
			w("if sameObject(a, b) {\n\t\treturn true\n\t}")
			w("n := a.len()")
			w("if n != b.len() {\n\t\treturn false\n\t}")
			w("for i := 0; i < n; i++ {\n\t\tif !(%s) {\n\t\t\treturn false\n\t\t}\n\t}", cmp(t.Elem, "a[i]", "b[i]"))
			w("return true")
		case types.ShOption:
			w("switch a {\n\tcase Some(x):\n\t\tswitch b {\n\t\tcase Some(y):\n\t\t\treturn %s\n\t\tcase None:\n\t\t}\n\tcase None:\n\t\treturn b.isNone()\n\t}", cmp(t.Elem, "x", "y"))
			w("return false")
		case types.ShResult:
			w("switch a {\n\tcase Ok(x):\n\t\tswitch b {\n\t\tcase Ok(y):\n\t\t\treturn %s\n\t\tcase Err(_):\n\t\t}\n\tcase Err(x):\n\t\tswitch b {\n\t\tcase Err(y):\n\t\t\treturn %s\n\t\tcase Ok(_):\n\t\t}\n\t}", cmp(t.Elem, "x", "y"), cmp(t.Err, "x", "y"))
			w("return false")
		case types.ShInterface:
			w("if sameObject(a, b) {\n\t\treturn true\n\t}")
			if len(impls[t]) > 0 {
				w("switch x := a.(type) {")
				for _, s := range impls[t] {
					w("case T%d:\n\t\tswitch b.(T%d) {\n\t\tcase Some(y):\n\t\t\treturn %s\n\t\tcase None:\n\t\t}", index[s.Type], index[s.Type], cmp(s.Type, "x", "y"))
				}
				w("default:\n\t}")
			}
			w("return false")
		default:
			w("return false")
		}
		b.WriteString("}\n")
	}
	m := c.instantiate("equal", b.String(), aliases, false, nil)
	fn := scopeOf(m).funcs["eq"]
	c.inst.equals[t] = fn
	return fn
}
