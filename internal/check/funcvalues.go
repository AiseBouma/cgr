package check

import (
	"fmt"

	"cgr/internal/ast"
	"cgr/internal/lang"
	"cgr/internal/types"
)

// ---------- Function values ----------
//
// A named function can be used as a value (f := double, strings.upper as an argument); in C that is a function
// pointer. There are no anonymous functions, so a function value captures no variables and is not a heap object.
// Like an interface, a function type has no default value (there is no nil).
//
// For f(x) through a value the compiler does not know which function it is. For the analysis (purity, reachability)
// the call gets a helper function per function type, which after checking gets all functions of that type that are
// ever used as a value as Calls: if one of them is impure, so is the call.

type funcValState struct {
	pseudo map[*types.Type]*ast.FuncDecl
	taken  map[*types.Type][]*ast.FuncDecl // functions used as a value, per type
	order  []*types.Type
}

func (c *checker) fv() *funcValState {
	if c.inst.funcVals == nil {
		c.inst.funcVals = &funcValState{pseudo: map[*types.Type]*ast.FuncDecl{}, taken: map[*types.Type][]*ast.FuncDecl{}}
	}
	return c.inst.funcVals
}

// funcType is the type of function fn as a value.
func funcType(fn *ast.FuncDecl) *types.Type {
	var ps []*types.Type
	for _, p := range fn.Params {
		ps = append(ps, p.T)
	}
	return types.NewFunc(ps, fn.Ret)
}

// funcValue: function fn is used as a value.
func (c *checker) funcValue(fn *ast.FuncDecl) *types.Type {
	if fn.Method {
		c.fail(fn.Pos, "a method cannot be used as a value")
	}
	t := funcType(fn)
	s := c.fv()
	found := false
	for _, f := range s.taken[t] {
		found = found || f == fn
	}
	if !found {
		s.taken[t] = append(s.taken[t], fn)
	}
	c.fn.Calls = append(c.fn.Calls, fn) // the function must exist (and can be called)
	return t
}

// valueCall checks f(args) with f a function value of type ft (e.Fun has already been checked).
func (c *checker) valueCall(e *ast.Call, ft *types.Type) *types.Type {
	if ft.Kind != types.Func {
		c.fail(e.Pos, "%s is not a function and cannot be called", ft)
	}
	if len(e.Args) != len(ft.Params) {
		c.fail(e.Pos, "this %s expects %d argument(s), got %d", ft, len(ft.Params), len(e.Args))
	}
	for i, a := range e.Args {
		c.assignable(ft.Params[i], c.valueTo(a, ft.Params[i]), a)
	}
	s := c.fv()
	p := s.pseudo[ft]
	if p == nil {
		p = &ast.FuncDecl{Name: fmt.Sprintf("<call of %s>", ft), CName: "#value", Ret: ft.Ret, Extern: true}
		s.pseudo[ft] = p
		s.order = append(s.order, ft)
	}
	e.Value = true
	e.Func = p
	c.fn.Calls = append(c.fn.Calls, p)
	return ft.Ret
}

// finishFuncValues gives every helper function the functions that can be behind a value of its type.
func (c *checker) finishFuncValues() *ast.Module {
	s := c.inst.funcVals
	if s == nil || len(s.order) == 0 {
		return nil
	}
	var fns []*ast.FuncDecl
	for _, t := range s.order {
		p := s.pseudo[t]
		p.Calls = append(p.Calls, s.taken[t]...)
		fns = append(fns, p)
	}
	m := &ast.Module{Path: "#funcvalues", Name: "funcvalues", ID: c.inst.nextID, Tag: "x_funcvalues", File: &ast.File{Funcs: fns}, Lang: lang.Current}
	c.inst.nextID++
	return m
}

// boundMethod makes x.m (a method used as a value) into
//
//	func(#r R) func(#p0 P0, ...) T { return func(#p0 P0, ...) T { return #r.m(#p0, ...) } }(x)
//
// so the receiver is taken now (as in Go), and the result is an ordinary closure.
func (c *checker) boundMethod(e *ast.Selector, xt *types.Type, params []*types.Type, ret *types.Type) *types.Type {
	pos := e.Pos
	b := ast.Base{Pos: pos}
	tref := func(t *types.Type) *ast.TypeRef { return &ast.TypeRef{Pos: pos, Name: t.String(), Resolved: t} }
	var inner []*ast.Param
	var args []ast.Expr
	for i, t := range params {
		name := fmt.Sprintf("#p%d", i)
		inner = append(inner, &ast.Param{Pos: pos, Name: name, Type: tref(t)})
		args = append(args, &ast.Ident{Base: b, Name: name})
	}
	call := &ast.Call{Base: b, Fun: &ast.Selector{Base: b, X: &ast.Ident{Base: b, Name: "#r"}, Name: e.Name, NamePos: e.NamePos}, Args: args}
	var body ast.Stmt = &ast.ExprStmt{StmtBase: ast.StmtBase{Pos: pos}, X: call}
	var result *ast.TypeRef
	if ret.Kind != types.Void {
		body = &ast.Return{StmtBase: ast.StmtBase{Pos: pos}, X: call}
		result = tref(ret)
	}
	ft := types.NewFunc(params, ret)
	closure := &ast.FuncLit{Base: b, Params: inner, Result: result, Body: &ast.Block{StmtBase: ast.StmtBase{Pos: pos}, Stmts: []ast.Stmt{body}}}
	outer := &ast.FuncLit{Base: b, Params: []*ast.Param{{Pos: pos, Name: "#r", Type: tref(xt)}}, Result: tref(ft),
		Body: &ast.Block{StmtBase: ast.StmtBase{Pos: pos}, Stmts: []ast.Stmt{&ast.Return{StmtBase: ast.StmtBase{Pos: pos}, X: closure}}}}
	e.Bound = &ast.Call{Base: b, Fun: outer, Args: []ast.Expr{e.X}}
	return c.value(e.Bound)
}
