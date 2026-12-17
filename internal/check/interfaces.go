package check

import (
	"fmt"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/lang"
	"cgr/internal/lexer"
	"cgr/internal/types"
)

// ---------- Interfaces ----------
//
// An interface value is a reference to a struct object; which struct type it is, is recorded in the header of the
// object (the type number). A struct belongs to an interface if it has all its methods (as in Go: without saying so).
// That is checked where a struct is used as an interface (assignable); there we also record which structs can end up
// in an interface.
//
// v.m(x) calls a dispatcher: a generated function per (interface, method) that picks the method of the concrete type
// by the type number of v. Only after all functions have been checked is it known which structs that can be
// (finishDispatch); then the dispatcher gets those methods as Calls, so purity and reachability simply follow the
// call graph.

type dispatchState struct {
	impls     map[*types.IfaceInfo][]*types.StructInfo // structs that are used as this interface
	flows     map[*types.IfaceInfo][]*types.IfaceInfo  // interfaces whose values end up in this interface
	byMethod  map[*types.IfaceInfo]map[string]*ast.FuncDecl
	dispatchs []*ast.FuncDecl
	ifaceOf   map[*ast.FuncDecl]*types.IfaceInfo
}

func (c *checker) ds() *dispatchState {
	if c.inst.dispatch == nil {
		c.inst.dispatch = &dispatchState{impls: map[*types.IfaceInfo][]*types.StructInfo{}, flows: map[*types.IfaceInfo][]*types.IfaceInfo{},
			byMethod: map[*types.IfaceInfo]map[string]*ast.FuncDecl{}, ifaceOf: map[*ast.FuncDecl]*types.IfaceInfo{}}
	}
	return c.inst.dispatch
}

// declareIface reads the methods of an interface (in the second round: all type names are known).
func (c *checker) declareIface(d *ast.InterfaceDecl) {
	for _, md := range d.Methods {
		if d.Info.Method(md.Name) != nil {
			c.fail(md.Pos, "method '%s' occurs twice in interface %s", md.Name, d.Name)
		}
		m := &types.IfaceMethod{Pos: md.Pos, Name: md.Name, Ret: types.TVoid}
		for _, p := range md.Params {
			m.Params = append(m.Params, c.resolve(p.Type))
		}
		if md.Result != nil {
			m.Ret = c.resolve(md.Result)
		}
		d.Info.Methods = append(d.Info.Methods, m)
		c.ref(md.Pos, md.Name, md.Pos, "method", m.Signature()+" (method of "+d.Name+")")
	}
	c.ref(d.NamePos, d.Name, d.NamePos, "interface", ifaceDetail(d.Info))
}

// implements: does struct s belong to interface i? If not, the reason.
func (c *checker) implements(s *types.StructInfo, i *types.IfaceInfo) string {
	for _, m := range i.Methods {
		fn := c.methods[s][m.Name]
		if fn == nil || (fn.Private && s.Prefix != i.Prefix) {
			return fmt.Sprintf("%s has no method %s", s.Type, m.Signature())
		}
		ok := len(fn.Params)-1 == len(m.Params) && fn.Ret == m.Ret
		for k := 0; ok && k < len(m.Params); k++ {
			ok = fn.Params[k+1].T == m.Params[k]
		}
		if !ok {
			return fmt.Sprintf("method %s.%s does not have the form %s", s.Type, m.Name, m.Signature())
		}
	}
	return ""
}

// ifaceHas: does interface j have (at least) all methods of i? Then every j value fits in i.
func ifaceHas(j, i *types.IfaceInfo) bool {
	for _, m := range i.Methods {
		mj := j.Method(m.Name)
		if mj == nil || mj.Ret != m.Ret || len(mj.Params) != len(m.Params) {
			return false
		}
		for k := range m.Params {
			if mj.Params[k] != m.Params[k] {
				return false
			}
		}
	}
	return true
}

// toIface checks that a value of type src can be used as interface i, and records that.
func (c *checker) toIface(i *types.IfaceInfo, src *types.Type, e ast.Expr) {
	d := c.ds()
	switch src.Kind {
	case types.Struct:
		if src.Struct.Primitive {
			c.fail(e.Position(), "%s is a primitive, a value: it cannot be an interface value (an interface refers to an object; make %s a struct)", src, src)
		}
		if why := c.implements(src.Struct, i); why != "" {
			c.fail(e.Position(), "%s does not implement interface %s: %s", src, i.Type, why)
		}
		for _, s := range d.impls[i] {
			if s == src.Struct {
				return
			}
		}
		d.impls[i] = append(d.impls[i], src.Struct)
		return
	case types.Interface:
		if !ifaceHas(src.Iface, i) {
			for _, m := range i.Methods {
				if mj := src.Iface.Method(m.Name); mj == nil || mj.Signature() != m.Signature() {
					c.fail(e.Position(), "%s does not fit in %s: %s has no method %s", src, i.Type, src, m.Signature())
				}
			}
		}
		for _, j := range d.flows[i] {
			if j == src.Iface {
				return
			}
		}
		d.flows[i] = append(d.flows[i], src.Iface)
		return
	}
	if src.Kind == types.UntypedInt {
		c.fail(e.Position(), "cannot use an integer constant as %s", i.Type)
	}
	c.fail(e.Position(), "cannot use a value of type %s as %s (only structs with the methods of %s)", src, i.Type, i.Type)
}

// sameObjectKind: can lt and rt be compared with == (the same object)? Two interfaces, or an interface and
// a struct that implements it.
func (c *checker) sameObjectKind(lt, rt *types.Type) bool {
	if lt.Kind == types.Interface && rt.Kind == types.Interface {
		return true
	}
	if lt.Kind != types.Interface {
		lt, rt = rt, lt
	}
	return rt.Kind == types.Struct && c.implements(rt.Struct, lt.Iface) == ""
}

// ifaceCall checks v.m(args) on an interface.
func (c *checker) ifaceCall(e *ast.Call, sel *ast.Selector, i *types.IfaceInfo) *types.Type {
	m := i.Method(sel.Name)
	if m == nil {
		c.fail(sel.Pos, "interface %s has no method '%s'", i.Type, sel.Name)
	}
	c.ref(sel.NamePos, sel.Name, m.Pos, "method", m.Signature()+" (method of "+i.Name+")")
	if len(e.Args) != len(m.Params) {
		c.fail(e.Pos, "%s.%s expects %d argument(s), got %d", i.Type, m.Name, len(m.Params), len(e.Args))
	}
	for k, a := range e.Args {
		c.assignable(m.Params[k], c.valueTo(a, m.Params[k]), a)
	}
	fn := c.dispatcher(i, m)
	e.Args = append([]ast.Expr{sel.X}, e.Args...)
	e.Func = fn
	c.fn.Calls = append(c.fn.Calls, fn)
	return m.Ret
}

// dispatcher returns the function that calls method m on a value of interface i.
func (c *checker) dispatcher(i *types.IfaceInfo, m *types.IfaceMethod) *ast.FuncDecl {
	d := c.ds()
	if fn := d.byMethod[i][m.Name]; fn != nil {
		return fn
	}
	fn := &ast.FuncDecl{Name: m.Name, CName: "cgr_if_" + i.Type.Mangle() + "_" + m.Name, Ret: m.Ret, IsDispatch: true,
		Params: []*ast.Param{{Name: "self", T: i.Type, Var: &ast.Var{Name: "self", Type: i.Type, CName: "self"}}}}
	for k, p := range m.Params {
		n := fmt.Sprintf("a%d", k)
		fn.Params = append(fn.Params, &ast.Param{Name: n, T: p, Var: &ast.Var{Name: n, Type: p, CName: n}})
	}
	if d.byMethod[i] == nil {
		d.byMethod[i] = map[string]*ast.FuncDecl{}
	}
	d.byMethod[i][m.Name] = fn
	d.dispatchs = append(d.dispatchs, fn)
	d.ifaceOf[fn] = i
	return fn
}

// finishDispatch fills the dispatchers with the methods of all structs that can end up in their interface
// (directly, or through another interface). The result is a module with the dispatchers, or nil.
func (c *checker) finishDispatch() *ast.Module {
	d := c.inst.dispatch
	if d == nil || len(d.dispatchs) == 0 {
		return nil
	}
	for _, fn := range d.dispatchs {
		i := d.ifaceOf[fn]
		seenI := map[*types.IfaceInfo]bool{}
		seenS := map[*types.StructInfo]bool{}
		var walk func(i *types.IfaceInfo)
		walk = func(i *types.IfaceInfo) {
			if seenI[i] {
				return
			}
			seenI[i] = true
			for _, s := range d.impls[i] {
				if !seenS[s] {
					seenS[s] = true
					m := c.methods[s][fn.Name]
					fn.Dispatch = append(fn.Dispatch, m)
					fn.DispatchFor = append(fn.DispatchFor, s)
					fn.Calls = append(fn.Calls, m)
				}
			}
			for _, j := range d.flows[i] {
				walk(j)
			}
		}
		walk(i)
	}
	m := &ast.Module{Path: "#interfaces", Name: "interfaces", ID: c.inst.nextID, Tag: "x_interfaces", File: &ast.File{Funcs: d.dispatchs}, Lang: lang.Current}
	c.inst.nextID++
	return m
}

// typeAssert checks x.(T): Option<T>, or internally (Mode 1/2) a test or conversion.
func (c *checker) typeAssert(e *ast.TypeAssert) *types.Type {
	if e.IsType {
		c.fail(e.Pos, "x.(type) is only possible in a switch: switch v := x.(type) { case T: ... }")
	}
	xt := c.value(e.X)
	if xt.Kind != types.Interface {
		c.fail(e.Pos, "x.(T) only works on an interface, not on %s", xt)
	}
	if e.Struct == nil {
		t := c.resolve(e.Target)
		if t.Kind != types.Struct {
			c.fail(e.Target.Pos, "x.(T) works with a struct type, not with %s", t)
		}
		e.Struct = t.Struct
	}
	if why := c.implements(e.Struct, xt.Iface); why != "" {
		c.fail(e.Pos, "%s does not implement %s, so a %s can never be a %s: %s", e.Struct.Type, xt, xt, e.Struct.Type, why)
	}
	switch e.Mode {
	case 1:
		return types.TBool
	case 2:
		return e.Struct.Type
	}
	return types.NewOption(e.Struct.Type)
}

// caseType reads the type in `case Circle:` or `case shape.Circle:` of a type switch.
func caseType(e ast.Expr) (*ast.TypeRef, bool) {
	switch x := e.(type) {
	case *ast.TypeCase:
		return x.Ref, true
	case *ast.Ident:
		return &ast.TypeRef{Pos: x.Pos, Name: x.Name}, true
	case *ast.Selector:
		if m, ok := x.X.(*ast.Ident); ok {
			return &ast.TypeRef{Pos: x.Pos, Module: m.Name, Name: x.Name}, true
		}
	}
	return nil, false
}

// typeSwitch lowers `switch c := v.(type) { case A: ...; case B, C: ...; default: ... }` into (s.Lowered):
//
//	{
//		init                                   // if there is one
//		#ts := v
//		if #ts is A { c := #ts as A; ... }     // TypeAssert Mode 1 and 2
//		else if #ts is B || #ts is C { c := #ts; ... }   // several types: c is the interface
//		else { c := #ts; ... }                 // default
//	}
//
// (c.push() and the init statement have been done by switchStmt.)
func (c *checker) typeSwitch(s *ast.Switch, ta *ast.TypeAssert) {
	pos := s.Pos
	b := func() ast.Base { return ast.Base{Pos: pos} }
	sb := func() ast.StmtBase { return ast.StmtBase{Pos: pos} }
	id := func(n string) *ast.Ident { return &ast.Ident{Base: b(), Name: n} }
	rx := &ast.VarDecl{StmtBase: sb(), Name: "#ts", Init: ta.X}
	c.stmt(rx)
	it := rx.Var.Type
	if it.Kind != types.Interface {
		c.fail(ta.Pos, "a type switch works on an interface, not on %s", it)
	}
	type branch struct {
		cond ast.Expr
		body *ast.Block
	}
	var branches []branch
	var def *ast.Block
	seen := map[*types.StructInfo]bool{}
	bind := func(init ast.Expr) []ast.Stmt {
		if s.TypeBind == "" || s.TypeBind == "_" {
			return nil
		}
		return []ast.Stmt{&ast.VarDecl{StmtBase: ast.StmtBase{Pos: s.TypeBindPos}, Name: s.TypeBind, Init: init}}
	}
	for _, cc := range s.Clauses {
		if cc.Default {
			if def != nil {
				c.fail(cc.Pos, "a switch can have only one default")
			}
			def = &ast.Block{StmtBase: sb(), Stmts: append(bind(id("#ts")), cc.Body...)}
			continue
		}
		var cond ast.Expr
		var only *types.StructInfo
		for _, e := range cc.Exprs {
			tr, ok := caseType(e)
			if !ok {
				c.fail(e.Position(), "a case in a type switch is followed by a type: case Circle:")
			}
			t := c.resolve(tr)
			if t.Kind != types.Struct {
				c.fail(e.Position(), "a case in a type switch is followed by a struct type, not %s", t)
			}
			if why := c.implements(t.Struct, it.Iface); why != "" {
				c.fail(e.Position(), "%s does not implement %s, so this case can never match: %s", t, it, why)
			}
			if seen[t.Struct] {
				c.fail(e.Position(), "type %s occurs twice in this switch", t)
			}
			seen[t.Struct] = true
			test := &ast.TypeAssert{Base: b(), X: id("#ts"), Struct: t.Struct, Mode: 1}
			if cond == nil {
				cond, only = test, t.Struct
			} else {
				cond, only = &ast.Binary{Base: b(), Op: lexer.LOR, X: cond, Y: test}, nil
			}
		}
		var init ast.Expr = id("#ts") // several types: the value stays the interface
		if only != nil {
			init = &ast.TypeAssert{Base: b(), X: id("#ts"), Struct: only, Mode: 2}
		}
		branches = append(branches, branch{cond, &ast.Block{StmtBase: sb(), Stmts: append(bind(init), cc.Body...)}})
	}
	var chain ast.Stmt
	if def != nil {
		chain = def
	}
	for k := len(branches) - 1; k >= 0; k-- {
		chain = &ast.If{StmtBase: sb(), Cond: branches[k].cond, Then: branches[k].body, Else: chain}
	}
	lowered := &ast.Block{StmtBase: sb()}
	if s.Init != nil {
		lowered.Stmts = append(lowered.Stmts, s.Init)
	}
	lowered.Stmts = append(lowered.Stmts, rx)
	if chain != nil {
		c.stmt(chain)
		lowered.Stmts = append(lowered.Stmts, chain)
	}
	s.Lowered = lowered
}

// noDefaultWhy explains why t has no default value.
func noDefaultWhy(t *types.Type) string {
	switch t.Kind {
	case types.Interface:
		return "an interface always points to an object; there is no nil"
	case types.Func:
		return "a function value always is a function; there is no nil"
	case types.Result:
		return "the default value would be Ok(default value of " + t.Elem.String() + ")"
	case types.Struct:
		for _, f := range t.Struct.Fields {
			if !types.HasDefault(f.Type) {
				return fmt.Sprintf("field '%s' is a %s", f.Name, f.Type)
			}
		}
	}
	return "no default value"
}

var _ = diag.Pos{}
