package check

import (
	"fmt"
	"sort"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/types"
)

// ---------- the text form of any value: println(x) and %v ----------
//
// println and %v of fmt show numbers, bool, char, string and arrays of those directly (in the runtime). For every
// other type the compiler writes the conversion, as for json.encode: a module (in cgr) with a function show<i> per
// type that the value contains. The forms follow Go's %v:
//
//	struct      {1 ann [2 3]}, with %+v {x:1 name:ann tags:[2 3]}; a struct with a method toString() string
//	            shows as its result (as Go's String(): bigint.Int, time.Time, json.Value)
//	array       [a b c]
//	map         map[a:1 b:2] (in the order of the map)
//	Option      Some(3), None; Result: Ok(3), Err(no such file)
//	interface   the value of the struct inside it (or its toString)
//	enum        Circle(1.5), Rect(2, 3), Empty; with %+v Circle(r:1.5)
//	function    <func>, a channel <chan int>, a link <link int>
//
// Structs can refer to themselves (a list, a tree, a cycle): from 20 levels deep a value shows as {...}.

// plainShow: types the runtime shows itself (println and the cgr_fmt_* functions).
func plainShow(t *types.Type) bool {
	switch {
	case t.IsNumeric(), t.Kind == types.Bool, t.Kind == types.Char, t.Kind == types.String, t.Kind == types.UntypedInt:
		return true
	case t.Kind == types.Array:
		e := t.Elem
		return e.IsNumeric() || e.Kind == types.Bool || e.Kind == types.Char || e.Kind == types.String
	}
	return false
}

// showCall gives a call that turns the value a (of type t) into its text form; plus: with the names of struct fields.
func (c *checker) showCall(a ast.Expr, t *types.Type, plus bool) ast.Expr {
	m := c.showModule(a.Position(), t)
	name := "show"
	if plus {
		name = "showPlus"
	}
	fn := scopeOf(m).funcs[name]
	c.fn.Calls = append(c.fn.Calls, fn)
	return &ast.Call{Base: ast.Base{Pos: a.Position(), T: types.TString}, Func: fn, Args: []ast.Expr{a}}
}

// stringer: the method toString() string of a struct, if it has one.
func (c *checker) stringer(s *types.StructInfo) *ast.FuncDecl {
	fn := c.methods[s]["toString"]
	if fn != nil && len(fn.Params) == 1 && fn.Ret == types.TString {
		return fn
	}
	return nil
}

// implementers: the structs of the program that implement interface i (sorted by name, for a stable result).
func (c *checker) implementers(i *types.IfaceInfo) []*types.StructInfo {
	var out []*types.StructInfo
	seen := map[*types.StructInfo]bool{}
	add := func(s *types.StructInfo) {
		if s != nil && !seen[s] && s.Type != nil && !s.Type.IsMapOrSet() && !s.Primitive && c.implements(s, i) == "" {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, m := range c.inst.all {
		if sc, ok := m.Scope.(*modScope); ok {
			for _, s := range sc.structs {
				add(s)
			}
		}
	}
	for _, s := range c.inst.byTypes {
		add(s)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Display() < out[b].Display() })
	return out
}

func (c *checker) showModule(pos diag.Pos, t *types.Type) *ast.Module {
	if t.Kind == types.UntypedInt {
		t = types.TInt
	}
	if c.inst.shows == nil {
		c.inst.shows = map[*types.Type]*ast.Module{}
	}
	if m := c.inst.shows[t]; m != nil {
		return m
	}
	d := c.deriveTypes(t, func(d *derivation, t *types.Type) []part {
		switch t.Shape() {
		case types.ShEnum, types.ShStruct, types.ShTuple, types.ShPrimitive:
			if c.stringer(t.Struct) != nil { // its own toString: not looked into
				return nil
			}
		case types.ShInterface:
			if t.Iface.Method("toString") != nil {
				return nil
			}
		}
		return c.contents(d, t, false)
	}, nil)
	list, index, impls, aliases := d.list, d.index, d.impls, d.aliases()
	var b strings.Builder
	b.WriteString(`func show(x T0) string {
	return show0(x, false, 0)
}

func showPlus(x T0) string {
	return show0(x, true, 0)
}
`)
	for i, t := range list {
		fmt.Fprintf(&b, "\nprivate func show%d(x T%d, plus bool, depth int) string {\n", i, i)
		w := func(format string, args ...any) { fmt.Fprintf(&b, "\t"+format+"\n", args...) }
		sub := func(e *types.Type, expr string) string {
			return fmt.Sprintf("show%d(%s, plus, depth + 1)", index[e], expr)
		}
		switch {
		case t.IsMap():
			w("if depth > 20 {\n\t\treturn \"map[...]\"\n\t}")
			w("parts := []string{}")
			w("for k, v := range x {")
			w("\tparts.append(%s + \":\" + %s)", sub(t.Struct.MapKey, "k"), sub(t.Struct.MapVal, "v"))
			w("}")
			w(`return "map[" + parts.join(" ") + "]"`)
		case t.IsSet(): // set[1 2 3], in insertion order
			w("parts := []string{}")
			w("for v := range x {")
			w("\tparts.append(%s)", sub(t.Struct.SetElem, "v"))
			w("}")
			w(`return "set[" + parts.join(" ") + "]"`)
		case t.IsEnum() && c.stringer(t.Struct) == nil: // Circle(1.5), Empty; with %+v Circle(r:1.5)
			w("if depth > 20 {\n\t\treturn \"...\"\n\t}")
			w("switch x._tag {")
			for _, v := range t.Struct.Variants {
				w("case %d:", v.Tag)
				if len(v.Params) == 0 {
					w("\treturn %q", v.Name)
					continue
				}
				w("\tparts := []string{}")
				for i, p := range v.Params {
					label := fmt.Sprintf("if plus {\n\t\t\tparts.append(%q + %%s)\n\t\t} else {\n\t\t\tparts.append(%%s)\n\t\t}", p+":")
					if v.Wrapped[i] {
						w("\tswitch x.%s {\n\tcase Some(v):", v.Fields[i].Name)
						w("\t\t"+strings.ReplaceAll(label, "\n\t\t", "\n\t\t\t"), sub(v.Types[i], "v"), sub(v.Types[i], "v"))
						w("\tcase None:\n\t}")
					} else {
						w("\t"+label, sub(v.Types[i], "x."+v.Fields[i].Name), sub(v.Types[i], "x."+v.Fields[i].Name))
					}
				}
				w("\treturn %q + parts.join(\", \") + \")\"", v.Name+"(")
			}
			w("}")
			w(`return "?"`)
		case t.Info().Opaque && (t.Kind != types.Struct || c.stringer(t.Struct) == nil): // functions, channels, links, handles
			w("return %q", "<"+t.String()+">")
		case t.IsTuple(): // (1, a)
			w("parts := []string{}")
			for _, f := range t.Struct.Fields {
				w("parts.append(%s)", sub(f.Type, "x."+f.Name))
			}
			w(`return "(" + parts.join(", ") + ")"`)
		case t.Kind == types.Struct:
			if c.stringer(t.Struct) != nil {
				w("return x.toString()")
				break
			}
			w("if depth > 20 {\n\t\treturn \"{...}\"\n\t}")
			w("parts := []string{}")
			for _, f := range t.Struct.Fields {
				w("if plus {\n\t\tparts.append(%q + %s)\n\t} else {\n\t\tparts.append(%s)\n\t}", f.Name+":", sub(f.Type, "x."+f.Name), sub(f.Type, "x."+f.Name))
			}
			w(`return "{" + parts.join(" ") + "}"`)
		case t.Kind == types.Array:
			w("if depth > 20 {\n\t\treturn \"[...]\"\n\t}")
			w("parts := []string{}")
			w("for _, e := range x {")
			w("\tparts.append(%s)", sub(t.Elem, "e"))
			w("}")
			w(`return "[" + parts.join(" ") + "]"`)
		case t.Kind == types.Option:
			w("switch x {\n\tcase Some(v):\n\t\treturn \"Some(\" + %s + \")\"\n\tcase None:\n\t}", sub(t.Elem, "v"))
			w(`return "None"`)
		case t.Kind == types.Result:
			w("switch x {\n\tcase Ok(v):\n\t\treturn \"Ok(\" + %s + \")\"\n\tcase Err(e):\n\t\treturn \"Err(\" + %s + \")\"\n\t}", sub(t.Elem, "v"), sub(t.Err, "e"))
		case t.Kind == types.Interface:
			if t.Iface.Method("toString") != nil {
				w("return x.toString()")
				break
			}
			if len(impls[t]) > 0 {
				w("switch v := x.(type) {")
				for _, s := range impls[t] {
					w("case T%d:\n\t\treturn %s", index[s.Type], sub(s.Type, "v"))
				}
				w("default:\n\t}")
			}
			w("return %q", "<"+t.String()+">")
		case t.Kind == types.Int:
			w("return strings.itoa(x)")
		case t.Kind == types.Byte:
			w("return strings.itoa(int(x))")
		case t.Kind == types.Uint:
			w("return strings.utoa(x)")
		case t.Kind == types.Float:
			w("return strings.ftoa(x)")
		case t.Kind == types.Bool:
			w("if x {\n\t\treturn \"true\"\n\t}\n\treturn \"false\"")
		case t.Kind == types.Char:
			w("return string(x)")
		case t.Kind == types.String:
			w("return x")
		default:
			w("return %q", "<"+t.String()+">")
		}
		b.WriteString("}\n")
	}
	m := c.instantiate("show", b.String(), aliases, false, nil)
	c.inst.shows[t] = m
	return m
}
