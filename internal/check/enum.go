package check

import (
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/types"
)

// ---------- enums ----------
//
//	type Shape enum {
//		Circle(r float)
//		Rect(w, h float)
//		Empty
//	}
//
// The parser makes a struct of an enum (see ast.StructDecl.Enum): a field _tag with the number of the variant and a
// field per field of a variant. Here:
//
//	Shape.Circle(2.0)       a literal Shape{_tag: 0, _Circle_r: 2.0} (the fields of later variants are Options: Some(x))
//	Shape.Empty             the same, without fields
//	switch s {              the value goes into #es; then a switch on #es._tag, where every branch first binds its
//	case Circle(r): ...     names to the fields: r := #es._Circle_r (#unwrap(...) for a field that is an Option)
//	}
//	a == b                  only for an enum without data (Dir.North): the tags are compared
//
// A switch on an enum must name every variant (or have a default), as a switch on an Option.

// enumNamed: the enum that the expression e names as a type (Shape, or geo.Shape for one from a module), or nil. A
// generic enum gets its type arguments from e (Tree<int>) or, without them, from the type that is expected (hint).
func (c *checker) enumNamed(e ast.Expr, hint *types.Type) (*types.StructInfo, string) {
	switch x := e.(type) {
	case *ast.Ident:
		if c.lookup(x.Name) != nil {
			return nil, ""
		}
		if g := c.genericStruct(x.Pos, "", x.Name); g != nil && g.decl.Enum != nil && !(c.aliases[x.Name] != nil) {
			return c.genericEnum(x.Pos, g, x.Name, x.TypeArgs, hint), ""
		}
		if len(x.TypeArgs) > 0 {
			return nil, ""
		}
		if t := c.aliases[x.Name]; t != nil && t.IsEnum() { // T3 in the JSON conversion (a template)
			return t.Struct, ""
		}
		if si := c.structs[x.Name]; si != nil && si.Variants != nil {
			c.ref(x.Pos, x.Name, si.Pos, "type", "type "+si.Display()+" enum")
			return si, ""
		}
	case *ast.Selector:
		if dep := c.importedModule(x.X); dep != nil {
			if g := scopeOf(dep).genStructs[x.Name]; g != nil && g.decl.Enum != nil {
				if g.decl.Private {
					c.fail(x.Pos, "type %s.%s is private: it can only be used in module %s", dep.Name, x.Name, dep.Name)
				}
				c.refModule(x.X.(*ast.Ident), dep)
				return c.genericEnum(x.Pos, g, dep.Name+"."+x.Name, x.TypeArgs, hint), x.X.(*ast.Ident).Name
			}
			if si := scopeOf(dep).structs[x.Name]; si != nil && si.Variants != nil {
				if si.Private {
					c.fail(x.Pos, "type %s.%s is private: it can only be used in module %s", dep.Name, x.Name, dep.Name)
				}
				c.refModule(x.X.(*ast.Ident), dep)
				c.ref(x.NamePos, x.Name, si.Pos, "type", "type "+si.Display()+" enum")
				return si, x.X.(*ast.Ident).Name
			}
		}
	}
	return nil, ""
}

// genericEnum: the instance of generic enum g that Tree<int>.Leaf names, or that the expected type is (Tree.Leaf).
func (c *checker) genericEnum(pos diag.Pos, g *genStruct, name string, targs []*ast.TypeRef, hint *types.Type) *types.StructInfo {
	if len(targs) > 0 {
		var args []*types.Type
		for _, a := range targs {
			args = append(args, c.resolve(a))
		}
		return c.instStruct(pos, g, args).Struct
	}
	if hint != nil && hint.Kind == types.Struct && hint.Struct.Generic == g {
		return hint.Struct
	}
	c.fail(pos, "%s is generic: give the type arguments, like %s<%s>.%s (or use it where the type is known)", name, name,
		strings.Join(g.decl.TypeParams, ", "), g.decl.Enum[0].Name)
	return nil
}

func variantNames(si *types.StructInfo) string {
	var ns []string
	for _, v := range si.Variants {
		ns = append(ns, v.Name)
	}
	return strings.Join(ns, ", ")
}

// enumValue makes the value Shape.Circle(args) (args nil and parens false: Shape.Empty).
func (c *checker) enumValue(pos diag.Pos, si *types.StructInfo, module, name string, namePos diag.Pos, args []ast.Expr, parens bool) ast.Expr {
	if name == Placeholder {
		var ms []Member
		for _, v := range si.Variants {
			ms = append(ms, Member{Name: v.Name, Kind: "variant", Detail: si.Display() + "." + variantSig(v)})
		}
		c.complete(ms)
	}
	v := si.Variant(name)
	if v == nil {
		c.fail(namePos, "enum %s has no variant '%s' (variants: %s)", si.Display(), name, variantNames(si))
	}
	c.ref(namePos, name, v.Pos, "variant", si.Display()+"."+variantSig(v))
	if len(args) != len(v.Params) || (len(v.Params) > 0 && !parens) {
		if len(v.Params) == 0 {
			c.fail(pos, "%s.%s has no fields: write %s.%s", si.Display(), name, si.Display(), name)
		}
		c.fail(pos, "%s.%s has %d field(s): %s.%s, got %d value(s)", si.Display(), name, len(v.Params), si.Display(), variantSig(v), len(args))
	}
	b := ast.Base{Pos: pos}
	lit := &ast.Composite{Base: b, Module: module, TypeName: si.Name, Enum: true, Struct: si}
	lit.Elems = append(lit.Elems, &ast.KeyValue{Pos: pos, Key: "_tag", Value: &ast.IntLit{Base: b, Value: int64(v.Tag)}})
	for i, a := range args {
		var val ast.Expr = a
		if v.Wrapped[i] {
			val = &ast.Call{Base: ast.Base{Pos: a.Position()}, Fun: &ast.Ident{Base: ast.Base{Pos: a.Position()}, Name: "Some"}, Args: []ast.Expr{a}}
		}
		lit.Elems = append(lit.Elems, &ast.KeyValue{Pos: a.Position(), Key: v.Fields[i].Name, Value: val})
	}
	c.value(lit)
	return lit
}

// enumSwitch checks a switch on an enum and lowers it into s.Lowered (see above). The value has been checked: x.
func (c *checker) enumSwitch(s *ast.Switch, tt *types.Type) {
	si := tt.Struct
	pos := s.Pos
	b := func(p diag.Pos) ast.Base { return ast.Base{Pos: p} }
	es := c.declareVar(pos, "#es", tt)
	rx := &ast.VarDecl{StmtBase: ast.StmtBase{Pos: pos}, Name: "#es", Init: s.Tag, Var: es}
	tag := &ast.Selector{Base: b(pos), X: &ast.Ident{Base: b(pos), Name: "#es"}, Name: "_tag"}
	inner := &ast.Switch{StmtBase: ast.StmtBase{Pos: pos}, Tag: tag}
	seen := map[string]bool{}
	hasDefault := false
	for _, cc := range s.Clauses {
		ic := &ast.CaseClause{Pos: cc.Pos, Default: cc.Default}
		if cc.Default {
			if hasDefault {
				c.fail(cc.Pos, "a switch can have only one default")
			}
			hasDefault = true
			ic.Body = cc.Body
			inner.Clauses = append(inner.Clauses, ic)
			continue
		}
		var binds []ast.Stmt
		for _, e := range cc.Exprs {
			var name string
			var npos diag.Pos
			var args []ast.Expr
			parens := false
			switch p := e.(type) {
			case *ast.Ident:
				name, npos = p.Name, p.Pos
			case *ast.Call:
				id, ok := p.Fun.(*ast.Ident)
				if !ok {
					c.fail(e.Position(), "a case of a switch on %s is a variant: case Circle(r): or case Empty:", si.Display())
				}
				name, npos, args, parens = id.Name, id.Pos, p.Args, true
			case *ast.Selector: // case Shape.Circle: is also fine
				if en, _ := c.enumNamed(p.X, tt); en == si {
					name, npos = p.Name, p.NamePos
					break
				}
				c.fail(e.Position(), "a case of a switch on %s is a variant: case Circle(r): or case Empty:", si.Display())
			default:
				c.fail(e.Position(), "a case of a switch on %s is a variant: case Circle(r): or case Empty:", si.Display())
			}
			v := si.Variant(name)
			if v == nil {
				c.fail(npos, "enum %s has no variant '%s' (variants: %s)", si.Display(), name, variantNames(si))
			}
			c.ref(npos, name, v.Pos, "variant", si.Display()+"."+variantSig(v))
			if seen[name] {
				c.fail(npos, "variant %s occurs twice in this switch", name)
			}
			seen[name] = true
			if parens && len(args) != len(v.Params) {
				if len(v.Params) == 0 {
					c.fail(npos, "%s has no fields: write case %s:", name, name)
				}
				c.fail(npos, "%s has %d field(s), so the pattern has %d name(s): case %s (use _ for a field you do not need)",
					name, len(v.Params), len(v.Params), variantSig(v))
			}
			for i, a := range args {
				id, ok := a.(*ast.Ident)
				if !ok {
					c.fail(a.Position(), "a pattern has names (or _) between the parentheses: case %s", variantSig(v))
				}
				if id.Name == "_" {
					continue
				}
				if len(cc.Exprs) > 1 {
					c.fail(id.Pos, "a case with several variants cannot bind names; give each variant a case of its own")
				}
				var init ast.Expr = &ast.Selector{Base: b(id.Pos), X: &ast.Ident{Base: b(id.Pos), Name: "#es"}, Name: v.Fields[i].Name}
				if v.Wrapped[i] {
					init = &ast.Call{Base: b(id.Pos), Fun: &ast.Ident{Base: b(id.Pos), Name: "#unwrap"}, Args: []ast.Expr{init}}
				}
				binds = append(binds, &ast.VarDecl{StmtBase: ast.StmtBase{Pos: id.Pos}, Name: id.Name, Init: init})
			}
			ic.Exprs = append(ic.Exprs, &ast.IntLit{Base: b(npos), Value: int64(v.Tag)})
		}
		ic.Body = append(binds, cc.Body...)
		inner.Clauses = append(inner.Clauses, ic)
	}
	if !hasDefault {
		var missing []string
		for _, v := range si.Variants {
			if !seen[v.Name] {
				missing = append(missing, v.Name)
			}
		}
		if len(missing) > 0 {
			c.fail(s.Pos, "the switch on %s is not complete: %s missing (or add a default)", si.Display(), strings.Join(missing, ", ")+map[bool]string{true: " is", false: " are"}[len(missing) == 1])
		}
	}
	s.Pattern = true // complete: for "missing return", every branch counts
	c.stmt(inner)
	lowered := &ast.Block{StmtBase: ast.StmtBase{Pos: pos}}
	if s.Init != nil {
		lowered.Stmts = append(lowered.Stmts, s.Init)
	}
	lowered.Stmts = append(lowered.Stmts, rx, inner)
	s.Lowered = lowered
}

// enumCompare: a == b on an enum without fields compares the variants. (With fields == compares the variant and its
// values, see equal.go.)
func (c *checker) enumCompare(e *ast.Binary, t *types.Type) {
	si := t.Struct
	f := si.Field("_tag")
	e.X = &ast.Selector{Base: ast.Base{Pos: e.X.Position(), T: types.TInt}, X: e.X, Name: "_tag", Field: f}
	e.Y = &ast.Selector{Base: ast.Base{Pos: e.Y.Position(), T: types.TInt}, X: e.Y, Name: "_tag", Field: f}
}

// variantCompare: a == Shape.Empty (or Shape.Empty == a) on an enum with fields compares only the variant of a, if the
// variant on the other side has no fields: a._tag == its tag. That spares making the value Shape.Empty and the call of
// the eq function (see equal.go), which compares the same. False, and nothing changed, if neither side is such a
// variant, or if the enum has its own equals.
func (c *checker) variantCompare(e *ast.Binary, t *types.Type) bool {
	if c.ownMethod(t, "equals", true, types.TBool) != nil {
		return false
	}
	tag := func(x ast.Expr) *ast.IntLit {
		sel, ok := x.(*ast.Selector)
		if !ok || sel.Lit == nil {
			return nil
		}
		lit, ok := sel.Lit.(*ast.Composite)
		if !ok || !lit.Enum || len(lit.Elems) != 1 || lit.Elems[0].Key != "_tag" {
			return nil
		}
		n, _ := lit.Elems[0].Value.(*ast.IntLit)
		return n
	}
	x, n := e.X, tag(e.Y)
	if n == nil {
		x, n = e.Y, tag(e.X)
		if n == nil {
			return false
		}
	}
	e.X = &ast.Selector{Base: ast.Base{Pos: x.Position(), T: types.TInt}, X: x, Name: "_tag", Field: t.Struct.Field("_tag")}
	e.Y = &ast.IntLit{Base: ast.Base{Pos: n.Pos, T: types.TInt}, Value: n.Value}
	return true
}
