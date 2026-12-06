package check

import (
	"cgr/internal/ast"
	"cgr/internal/lexer"
)

// This file decides for every pattern switch which bound variables may borrow from the subject (see
// ast.CaseClause.Borrowed). It runs after the purity of all functions is known.

// markBorrows walks through the whole function and fills in Switch.NoRoot and CaseClause.Borrowed.
func markBorrows(body []ast.Stmt) {
	for _, s := range body {
		walkStmts(s, func(st ast.Stmt) {
			sw, ok := st.(*ast.Switch)
			if !ok || !sw.Pattern {
				return
			}
			base, chain := subjectBase(sw.Tag)
			sw.NoRoot = chain
			for _, cc := range sw.Clauses {
				if cc.Bind != nil && cc.Bind.Type.IsHeap() {
					cc.Borrowed = stableBody(cc.Body, cc.Bind, base)
				}
			}
		})
	}
}

// subjectBase: is the subject a variable or a chain of fields of a variable? Then it returns the variable.
func subjectBase(e ast.Expr) (*ast.Var, bool) {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Var, x.Var != nil
	case *ast.Selector:
		return subjectBase(x.X)
	}
	return nil, false
}

// stableBody: can the branch not release the object of v? That is the case if no reference field (or reference in an
// array) is overwritten, no impure function is called, v itself is not assigned again, and the variable that was
// switched on (base) is only assigned as the very last action, without v being used afterwards.
func stableBody(body []ast.Stmt, v *ast.Var, base *ast.Var) bool {
	if v.Assigned {
		return false
	}
	stable := true
	baseAssignedAt := -1
	for i, st := range body {
		top := i
		walkStmts(st, func(s ast.Stmt) {
			switch a := s.(type) {
			case *ast.Assign:
				if sel, ok := a.LHS.(*ast.Selector); ok && sel.Field.Type.IsHeap() {
					stable = false // overwrites a reference field
				}
				if ix, ok := a.LHS.(*ast.Index); ok && ix.Type().IsHeap() {
					stable = false // overwrites a reference in an array
				}
				if id, ok := a.LHS.(*ast.Ident); ok && base != nil && id.Var == base {
					if s != body[top] {
						stable = false // assignment to the subject, not directly in the branch
					} else if baseAssignedAt < 0 {
						baseAssignedAt = top
					}
				}
			}
			if _, ok := s.(*ast.SelectStmt); ok {
				stable = false // can wait
			}
			if _, ok := s.(*ast.Send); ok {
				stable = false // can wait: another coroutine may overwrite a reference meanwhile
			}
			for _, e := range stmtExprs(s) {
				if hasImpureCall(e) || blocks(e) {
					stable = false
				}
			}
		})
	}
	if !stable {
		return false
	}
	if baseAssignedAt >= 0 {
		for j := baseAssignedAt + 1; j < len(body); j++ {
			if stmtRefsVar(body[j], v) {
				return false
			}
		}
	}
	return true
}

// ---------- helpers for walking the syntax tree ----------

// walkStmts calls f for s and all statements nested in it.
func walkStmts(s ast.Stmt, f func(ast.Stmt)) {
	if s == nil {
		return
	}
	f(s)
	switch x := s.(type) {
	case *ast.Block:
		for _, c := range x.Stmts {
			walkStmts(c, f)
		}
	case *ast.Seq:
		for _, c := range x.Stmts {
			walkStmts(c, f)
		}
	case *ast.MultiAssign:
		for _, a := range x.Assigns {
			walkStmts(a, f)
		}
	case *ast.If:
		walkStmts(x.Init, f)
		walkStmts(x.Then, f)
		if x.Else != nil {
			walkStmts(x.Else, f)
		}
	case *ast.For:
		walkStmts(x.Init, f)
		walkStmts(x.Post, f)
		walkStmts(x.Body, f)
	case *ast.RangeFor:
		walkStmts(x.Lowered, f) // the lowered loop also contains the body
	case *ast.SelectStmt:
		for _, cl := range x.Clauses {
			for _, c := range cl.Body {
				walkStmts(c, f)
			}
		}
	case *ast.Switch:
		if x.Lowered != nil { // a type switch: the lowered if chain contains everything
			walkStmts(x.Lowered, f)
			return
		}
		walkStmts(x.Init, f)
		for _, cc := range x.Clauses {
			for _, c := range cc.Body {
				walkStmts(c, f)
			}
		}
	}
}

// stmtExprs returns the expressions directly in this statement (not those of nested statements).
func stmtExprs(s ast.Stmt) []ast.Expr {
	var out []ast.Expr
	add := func(e ast.Expr) {
		if e != nil {
			out = append(out, e)
		}
	}
	switch x := s.(type) {
	case *ast.VarDecl:
		add(x.Init)
		add(x.Cap)
	case *ast.Assign:
		add(x.LHS)
		add(x.RHS)
	case *ast.ExprStmt:
		add(x.X)
	case *ast.Send:
		add(x.Chan)
		add(x.Value)
	case *ast.SelectStmt:
		for _, cl := range x.Clauses {
			add(cl.Chan)
			add(cl.Value)
		}
	case *ast.RunStmt:
		add(x.Call)
	case *ast.DeferStmt:
		add(x.Call)
	case *ast.Return:
		add(x.X)
	case *ast.If:
		add(x.Cond)
	case *ast.For:
		add(x.Cond)
	case *ast.Switch:
		if x.Lowered != nil {
			break
		}
		add(x.Tag)
		for _, cc := range x.Clauses {
			for _, e := range cc.Exprs {
				add(e)
			}
		}
	}
	return out
}

// walkExpr calls f for e and all expressions in it.
func walkExpr(e ast.Expr, f func(ast.Expr)) {
	if e == nil {
		return
	}
	f(e)
	switch x := e.(type) {
	case *ast.Unary:
		if x.Lowered != nil {
			walkExpr(x.Lowered, f)
		} else {
			walkExpr(x.X, f)
		}
	case *ast.Binary:
		if x.Lowered != nil {
			walkExpr(x.Lowered, f)
		} else {
			walkExpr(x.X, f)
			walkExpr(x.Y, f)
		}
	case *ast.Call:
		if x.Value {
			walkExpr(x.Fun, f)
		}
		for _, a := range x.Args {
			walkExpr(a, f)
		}
	case *ast.RunExpr:
		walkExpr(x.Call, f)
	case *ast.Selector:
		if x.Bound != nil {
			walkExpr(x.Bound, f)
		} else {
			walkExpr(x.X, f)
		}
	case *ast.Index:
		walkExpr(x.X, f)
		walkExpr(x.Index, f)
	case *ast.Slice:
		walkExpr(x.X, f)
		walkExpr(x.Lo, f)
		walkExpr(x.Hi, f)
	case *ast.Make:
		walkExpr(x.Len, f)
	case *ast.Conv:
		walkExpr(x.X, f)
	case *ast.Composite:
		for _, kv := range x.Elems {
			walkExpr(kv.Value, f)
		}
	case *ast.TupleLit:
		for _, e := range x.Elems {
			walkExpr(e, f)
		}
	case *ast.ArrayLit:
		for _, e := range x.Elems {
			walkExpr(e, f)
		}
	case *ast.SetLit:
		for _, e := range x.Elems {
			walkExpr(e, f)
		}
	case *ast.MapLit:
		for i := range x.Keys {
			walkExpr(x.Keys[i], f)
			walkExpr(x.Vals[i], f)
		}
	case *ast.Question:
		walkExpr(x.X, f)
	case *ast.TypeAssert:
		walkExpr(x.X, f)
	}
}

// blocks: can e wait (receive from a channel, yield)? Then other coroutines run meanwhile.
func blocks(e ast.Expr) bool {
	found := false
	walkExpr(e, func(x ast.Expr) {
		switch x := x.(type) {
		case *ast.Unary:
			if x.Op == lexer.ARROW {
				found = true
			}
		case *ast.Call:
			if x.Builtin == "yield" || x.Builtin == "#recv" {
				found = true
			}
		}
	})
	return found
}

func hasImpureCall(e ast.Expr) bool {
	found := false
	walkExpr(e, func(x ast.Expr) {
		if c, ok := x.(*ast.Call); ok && c.Func != nil && c.Func.Impure {
			found = true
		}
	})
	return found
}

func stmtRefsVar(s ast.Stmt, v *ast.Var) bool {
	found := false
	walkStmts(s, func(st ast.Stmt) {
		for _, e := range stmtExprs(st) {
			walkExpr(e, func(x ast.Expr) {
				if id, ok := x.(*ast.Ident); ok && id.Var == v {
					found = true
				}
			})
		}
	})
	return found
}
