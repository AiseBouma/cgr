package check

import (
	"fmt"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/lexer"
	"cgr/internal/types"
)

// ---------- closures ----------
//
// An anonymous function `func(x int) int { return x + n }` is a closure: it can use the variables of the functions
// around it. A function value is a heap object (types.Func is a reference): a struct with in field #call the C
// function and, for a closure, one field per captured variable. The checker checks the body of a literal as a function
// of its own (lifted: Decl), in which a captured variable is a local variable that starts as the field of the
// closure object (see funcLit and capture). Creating the closure copies the values into the object.
//
// Copying is only correct when the variable does not change afterwards. A variable that is captured AND assigned
// somewhere (in the function or in a closure) is therefore first moved into a cell, a heap object of its own with one
// field v (boxCaptured, before checking): `n := 0` becomes `#cell1 := #cell{v: 0}` and every use of n becomes
// `#cell1.v`. Then the closure copies the reference to the cell, and both sides see every change, as in Go.
//
// A loop variable of `for i := 0; ...; i++` that is captured in the body gets a cell of its own per round (as in Go
// 1.22): the body starts with `#cell1 := #cell{v: i}` and gives the value back to i at the end and before continue.

// ---- boxCaptured: the syntactic pre-pass ----

type binding struct {
	name     string
	level    int // the function (0: the declared function, 1: a literal in it, ...)
	isConst  bool
	captured bool
	assigned bool
	uses     []*ast.Ident
	inBody   map[*ast.Ident]bool // uses inside the body of loop
	outside  bool                // captured outside the body of loop
	// where it is declared
	decl  *ast.VarDecl
	body  *[]ast.Stmt // a parameter, range variable or bound name: the statements in which it exists
	loop  *ast.For    // a variable of the init statement of this for loop
	pos   diag.Pos
	order int
}

type boxer struct {
	scopes []map[string]*binding
	all    []*binding
	loops  []*ast.For // the loops whose body we are in
	n      *int
}

func (b *boxer) push() { b.scopes = append(b.scopes, map[string]*binding{}) }
func (b *boxer) pop()  { b.scopes = b.scopes[:len(b.scopes)-1] }

func (b *boxer) bind(name string, level int, pos diag.Pos) *binding {
	if name == "" || name == "_" {
		return nil
	}
	x := &binding{name: name, level: level, pos: pos, inBody: map[*ast.Ident]bool{}, order: len(b.all)}
	b.scopes[len(b.scopes)-1][name] = x
	b.all = append(b.all, x)
	return x
}

func (b *boxer) resolve(name string) *binding {
	for i := len(b.scopes) - 1; i >= 0; i-- {
		if x := b.scopes[i][name]; x != nil {
			return x
		}
	}
	return nil
}

func (b *boxer) use(id *ast.Ident, level int) {
	x := b.resolve(id.Name)
	if x == nil || x.isConst {
		return
	}
	x.uses = append(x.uses, id)
	if x.loop != nil {
		for _, l := range b.loops {
			if l == x.loop {
				x.inBody[id] = true
			}
		}
	}
	if level > x.level {
		x.captured = true
		if x.loop != nil && !x.inBody[id] {
			x.outside = true
		}
	}
}

func (b *boxer) assigned(e ast.Expr) {
	// p.x = v changes p itself if p is a primitive (a value); the types are not known yet, so every variable whose
	// field is assigned counts (for a struct that only costs a cell)
	for {
		sel, ok := e.(*ast.Selector)
		if !ok {
			break
		}
		e = sel.X
	}
	if id, ok := e.(*ast.Ident); ok {
		if x := b.resolve(id.Name); x != nil {
			x.assigned = true
		}
	}
}

func (b *boxer) fn(params []*ast.Param, body *ast.Block, level int) {
	if body == nil {
		return
	}
	b.push()
	for _, p := range params {
		if x := b.bind(p.Name, level, p.Pos); x != nil {
			x.body = &body.Stmts
		}
	}
	b.stmts(body.Stmts, level) // (b.loops stays: a literal in the body of a loop is in that body)
	b.pop()
}

func (b *boxer) stmts(list []ast.Stmt, level int) {
	for _, s := range list {
		b.stmt(s, level)
	}
}

func (b *boxer) stmt(s ast.Stmt, level int) {
	switch s := s.(type) {
	case nil:
	case *ast.Block:
		b.push()
		b.stmts(s.Stmts, level)
		b.pop()
	case *ast.Seq:
		b.stmts(s.Stmts, level)
	case *ast.VarDecl:
		b.expr(s.Init, level)
		b.expr(s.Cap, level)
		if x := b.bind(s.Name, level, s.Pos); x != nil {
			x.decl = s
		}
	case *ast.Assign:
		b.expr(s.LHS, level)
		b.expr(s.RHS, level)
		b.assigned(s.LHS)
	case *ast.MultiAssign:
		for _, l := range s.LHS {
			b.expr(l, level)
			b.assigned(l)
		}
		for _, r := range s.RHS {
			b.expr(r, level)
		}
	case *ast.ExprStmt:
		b.expr(s.X, level)
	case *ast.Return:
		b.expr(s.X, level)
	case *ast.If:
		b.push()
		b.stmt(s.Init, level)
		b.expr(s.Cond, level)
		b.stmt(s.Then, level)
		b.stmt(s.Else, level)
		b.pop()
	case *ast.For:
		b.push()
		n := len(b.all)
		b.stmt(s.Init, level)
		for _, x := range b.all[n:] {
			x.loop = s
		}
		b.expr(s.Cond, level)
		b.stmt(s.Post, level)
		b.loops = append(b.loops, s)
		b.stmt(s.Body, level)
		b.loops = b.loops[:len(b.loops)-1]
		b.pop()
	case *ast.RangeFor:
		b.expr(s.X, level)
		b.push()
		for _, n := range []struct {
			name string
			pos  diag.Pos
		}{{s.Key, s.KeyPos}, {s.Val, s.ValPos}} {
			if x := b.bind(n.name, level, n.pos); x != nil {
				x.body = &s.Body.Stmts
			}
		}
		b.stmt(s.Body, level)
		b.pop()
	case *ast.RunStmt:
		b.expr(s.Call, level)
	case *ast.DeferStmt:
		b.expr(s.Call, level)
	case *ast.Send:
		b.expr(s.Chan, level)
		b.expr(s.Value, level)
	case *ast.ConstStmt:
		for _, d := range s.Decls {
			b.expr(d.Value, level)
			if x := b.bind(d.Name, level, d.Pos); x != nil {
				x.isConst = true
			}
		}
	case *ast.SelectStmt:
		for _, cl := range s.Clauses {
			b.expr(cl.Chan, level)
			b.expr(cl.Value, level)
			b.push()
			for _, n := range []struct {
				name string
				pos  diag.Pos
			}{{cl.Bind, cl.BindPos}, {cl.Ok, cl.OkPos}} {
				if x := b.bind(n.name, level, n.pos); x != nil {
					x.body = &cl.Body
				}
			}
			b.stmts(cl.Body, level)
			b.pop()
		}
	case *ast.Switch:
		b.push()
		b.stmt(s.Init, level)
		b.expr(s.Tag, level)
		for _, cc := range s.Clauses {
			b.push()
			if s.TypeBind != "" {
				if x := b.bind(s.TypeBind, level, s.TypeBindPos); x != nil {
					x.body = &cc.Body
				}
			}
			for _, e := range cc.Exprs {
				if call, ok := e.(*ast.Call); ok { // a pattern: Some(x), Ok(v), Circle(r), $value(x): binds names
					for _, a := range call.Args {
						if id, ok := a.(*ast.Ident); ok {
							if x := b.bind(id.Name, level, id.Pos); x != nil {
								x.body = &cc.Body
							}
						}
					}
					continue
				}
				if _, ok := e.(*ast.TypeCase); !ok {
					b.expr(e, level)
				}
			}
			b.stmts(cc.Body, level)
			b.pop()
		}
		b.pop()
	}
}

// expr finds the uses of names in an expression (and the functions in it).
func (b *boxer) expr(e ast.Expr, level int) {
	if e == nil {
		return
	}
	ast.Rewrite(&ast.ExprHolder{E: e}, func(e ast.Expr) ast.Expr {
		switch x := e.(type) {
		case *ast.Ident:
			b.use(x, level)
			return x // (a leaf: stop)
		case *ast.FuncLit:
			b.fn(x.Params, x.Body, level+1)
			return x
		case *ast.Call:
			if sel, ok := x.Fun.(*ast.Selector); ok && (sel.Name == "sscanf" || sel.Name == "scanf") {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == "fmt" && b.resolve("fmt") == nil {
					for _, a := range x.Args { // fmt.sscanf fills its variables
						b.assigned(a)
					}
				}
			}
		}
		return nil
	}, func(s ast.Stmt) ast.Stmt { return s })
}

// boxCaptured moves the variables of fn (and of the function literals in it) that are captured by a function literal
// and also assigned into cells (see the top of this file).
func boxCaptured(fn *ast.FuncDecl, counter *int) {
	if fn.Body == nil || !hasFuncLit(fn.Body) {
		return
	}
	b := &boxer{n: counter}
	b.fn(fn.Params, fn.Body, 0)
	uses := map[*ast.Ident]ast.Expr{}
	decls := map[ast.Stmt]ast.Stmt{}
	conts := map[*ast.For]string{} // per-round cells of loops: the cell to give back before continue
	for _, x := range b.all {
		if !x.captured || !x.assigned {
			continue
		}
		*b.n++
		cell := fmt.Sprintf("#cell%d_%s", *b.n, x.name) // (the name is for the debugger: v__hcell3_n_12 holds n)
		ref := func(pos diag.Pos) ast.Expr {
			return &ast.Selector{Base: ast.Base{Pos: pos}, X: &ast.Ident{Base: ast.Base{Pos: pos}, Name: cell}, Name: "v"}
		}
		mk := func(pos diag.Pos, init ast.Expr) *ast.VarDecl {
			return &ast.VarDecl{StmtBase: ast.StmtBase{Pos: pos}, Name: cell, Init: &ast.Composite{Base: ast.Base{Pos: pos}, TypeName: "#cell",
				Elems: []*ast.KeyValue{{Pos: pos, Key: "v", Value: init}}}}
		}
		id := func(pos diag.Pos, name string) *ast.Ident { return &ast.Ident{Base: ast.Base{Pos: pos}, Name: name} }
		switch {
		case x.loop != nil && !x.outside: // a cell per round of the loop
			body := x.loop.Body
			body.Stmts = append([]ast.Stmt{mk(x.pos, id(x.pos, x.name))}, body.Stmts...)
			back := &ast.Assign{StmtBase: ast.StmtBase{Pos: x.pos}, LHS: id(x.pos, x.name), RHS: ref(x.pos)}
			body.Stmts = append(body.Stmts, back)
			conts[x.loop] = conts[x.loop] + "\x00" + x.name + "\x01" + cell
			for _, u := range x.uses {
				if x.inBody[u] {
					uses[u] = ref(u.Pos)
				}
			}
		case x.decl != nil:
			d := x.decl
			if d.Type == nil && d.Cap == nil && d.Init != nil {
				decls[d] = mk(d.Pos, d.Init)
			} else {
				*b.n++
				tmp := fmt.Sprintf("#cell%d", *b.n)
				first := &ast.VarDecl{StmtBase: d.StmtBase, Name: tmp, Type: d.Type, Init: d.Init, Cap: d.Cap}
				decls[d] = &ast.Seq{StmtBase: d.StmtBase, Stmts: []ast.Stmt{first, mk(d.Pos, id(d.Pos, tmp))}}
			}
			for _, u := range x.uses {
				uses[u] = ref(u.Pos)
			}
		case x.body != nil:
			*x.body = append([]ast.Stmt{mk(x.pos, id(x.pos, x.name))}, *x.body...)
			for _, u := range x.uses {
				uses[u] = ref(u.Pos)
			}
		}
	}
	if len(uses) == 0 && len(decls) == 0 {
		return
	}
	// The new declarations take over the initial value of the old ones: the uses of cells in there (t := xs[i] with xs
	// in a cell as well) are replaced first, since Rewrite does not look inside a statement it puts in. So are the
	// declarations in there: a function literal in the initial value can declare a variable that goes into a cell too.
	var repl []ast.Stmt
	for _, r := range decls {
		repl = append(repl, r)
	}
	ast.Rewrite(&ast.Block{Stmts: repl}, func(e ast.Expr) ast.Expr {
		if id, ok := e.(*ast.Ident); ok {
			return uses[id]
		}
		return nil
	}, func(s ast.Stmt) ast.Stmt {
		return decls[s]
	})
	ast.Rewrite(fn.Body, func(e ast.Expr) ast.Expr {
		if id, ok := e.(*ast.Ident); ok {
			return uses[id]
		}
		return nil
	}, func(s ast.Stmt) ast.Stmt {
		return decls[s]
	})
	// continue in a loop with per-round cells: first give the values back (not in loops inside it)
	for loop, list := range conts {
		var backs []ast.Stmt
		for _, pair := range splitPairs(list) {
			pos := loop.Pos
			backs = append(backs, &ast.Assign{StmtBase: ast.StmtBase{Pos: pos}, LHS: &ast.Ident{Base: ast.Base{Pos: pos}, Name: pair[0]},
				RHS: &ast.Selector{Base: ast.Base{Pos: pos}, X: &ast.Ident{Base: ast.Base{Pos: pos}, Name: pair[1]}, Name: "v"}})
		}
		replaceContinues(loop.Body, backs)
	}
}

func splitPairs(s string) [][2]string {
	var out [][2]string
	for _, part := range splitOn(s, '\x00') {
		if part == "" {
			continue
		}
		kv := splitOn(part, '\x01')
		out = append(out, [2]string{kv[0], kv[1]})
	}
	return out
}

func splitOn(s string, sep byte) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == sep {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// replaceContinues puts backs before every continue that belongs to the loop of body (not to loops inside it, and not
// in function literals).
func replaceContinues(body *ast.Block, backs []ast.Stmt) {
	var walk func(s ast.Stmt) ast.Stmt
	walkList := func(list []ast.Stmt) {
		for i, s := range list {
			if r := walk(s); r != nil {
				list[i] = r
			}
		}
	}
	walk = func(s ast.Stmt) ast.Stmt {
		switch s := s.(type) {
		case *ast.Continue:
			return &ast.Block{StmtBase: s.StmtBase, Stmts: append(append([]ast.Stmt{}, backs...), s)}
		case *ast.Block:
			walkList(s.Stmts)
		case *ast.Seq:
			walkList(s.Stmts)
		case *ast.If:
			walk(s.Then)
			if r := walk(s.Else); r != nil {
				s.Else = r
			}
		case *ast.Switch:
			for _, cc := range s.Clauses {
				walkList(cc.Body)
			}
		case *ast.SelectStmt:
			for _, cl := range s.Clauses {
				walkList(cl.Body)
			}
		}
		return nil
	}
	walkList(body.Stmts)
}

// hasFuncLit: is there a function literal in the body?
func hasFuncLit(body *ast.Block) bool {
	found := false
	ast.Rewrite(body, func(e ast.Expr) ast.Expr {
		if _, ok := e.(*ast.FuncLit); ok {
			found = true
			return e
		}
		return nil
	}, func(ast.Stmt) ast.Stmt { return nil })
	return found
}

var _ = lexer.EOF
var _ = types.TInt

// ---- checking function literals ----

// closureFrame is a function literal whose body is being checked: its scopes start at base; caps maps a variable of
// the function around it to the variable in the literal.
type closureFrame struct {
	base  int
	fn    *ast.FuncDecl
	caps  map[*ast.Var]*ast.Var
	outer []*ast.Var // the captured variables as the function around it sees them
	inner []*ast.Var // and as the literal sees them
}

// capture: variable v was found in scope i. If that is outside the function literal being checked, the literal (and
// every literal in between) captures it: it gets a variable of its own that starts with the value.
func (c *checker) capture(v *ast.Var, i int) *ast.Var {
	if len(c.frames) == 0 || v.Const != nil || i >= c.frames[len(c.frames)-1].base {
		return v
	}
	k := len(c.frames) - 1 // the outermost literal that does not contain the scope of v
	for k > 0 && c.frames[k-1].base > i {
		k--
	}
	for ; k < len(c.frames); k++ {
		f := c.frames[k]
		in := f.caps[v]
		if in == nil {
			in = &ast.Var{Pos: v.Pos, Name: v.Name, Type: v.Type, CName: fmt.Sprintf("v_%s_%d", strings.ReplaceAll(v.Name, "#", "_h"), c.nvar)}
			c.nvar++
			f.caps[v] = in
			f.outer = append(f.outer, v)
			f.inner = append(f.inner, in)
			if c.inst.captured == nil {
				c.inst.captured = map[*ast.Var]diag.Pos{}
			}
			if _, ok := c.inst.captured[v]; !ok {
				c.inst.captured[v] = v.Pos
			}
		}
		v = in
	}
	return v
}

// innerName names a function the checker makes inside the current function (a function literal, a helper for a call
// through a function value): after that function and a number that counts within it, so the name is the same in
// every program (the C code of a module does not depend on the rest of the program).
func (c *checker) innerName() string {
	if c.inst.inner == nil {
		c.inst.inner = map[string]int{}
	}
	base := c.mod.CPrefix() + "top"
	if c.fn != nil && c.fn.CName != "" {
		base = strings.TrimPrefix(c.fn.CName, "cgr_")
	}
	c.inst.inner[base]++
	return fmt.Sprintf("%s_%d", base, c.inst.inner[base])
}

// funcLit checks a function literal: its body as a function of its own (with access to the variables around it), and
// makes the struct of its closure object.
func (c *checker) funcLit(e *ast.FuncLit) *types.Type {
	n := c.innerName()
	fn := &ast.FuncDecl{Pos: e.Pos, NamePos: e.Pos, Name: "func", Params: e.Params, Result: e.Result, Body: e.Body,
		Module: c.mod, CName: "cgr_cl_" + n, Shown: fmt.Sprintf("func literal (line %d)", e.Pos.Line)}
	fn.Ret = types.TVoid
	if e.Result != nil {
		fn.Ret = c.resolve(e.Result)
	}
	var ps []*types.Type
	for _, p := range e.Params {
		p.T = c.resolve(p.Type)
		ps = append(ps, p.T)
	}
	ft := types.NewFunc(ps, fn.Ret)
	e.Decl = fn
	frame := &closureFrame{base: len(c.scopes), fn: fn, caps: map[*ast.Var]*ast.Var{}}
	outerFn, loops, hint := c.fn, c.loops, c.hint
	c.frames = append(c.frames, frame)
	func() {
		defer func() {
			c.scopes = c.scopes[:frame.base]
			c.frames = c.frames[:len(c.frames)-1]
			c.fn, c.loops, c.hint = outerFn, loops, hint
		}()
		c.fn, c.loops, c.hint = fn, 0, nil
		c.push()
		for _, p := range fn.Params {
			p.Var = c.declareVar(p.Pos, p.Name, p.T)
		}
		c.block(fn.Body)
		if fn.Ret.Kind != types.Void && !terminates(fn.Body) {
			c.fail(fn.Body.Pos, "the function literal is missing a return at the end")
		}
	}()
	// the closure object: #call, then the captured variables
	si := types.NewStruct("0closure_" + n)
	si.Shown = "func literal"
	if c.mod.ID != 0 {
		si.Module, si.Prefix = c.mod.Name, c.mod.CPrefix()
	}
	si.Fields = append(si.Fields, &types.Field{Name: "#call", Type: types.TInt, CName: "f_call", HeapIdx: -1})
	nheap := 0
	for i, v := range frame.inner {
		idx := -1
		if v.Type.IsHeap() {
			idx = nheap
			nheap++
		}
		si.Fields = append(si.Fields, &types.Field{Name: v.Name, Type: v.Type, CName: fmt.Sprintf("f_c%d", i), HeapIdx: idx})
	}
	c.mod.File.Structs = append(c.mod.File.Structs, &ast.StructDecl{Pos: e.Pos, NamePos: e.Pos, Name: si.Name, Info: si})
	fn.Closure, fn.Captures = si, frame.inner
	e.Captured = frame.outer
	c.mod.File.Funcs = append(c.mod.File.Funcs, fn)
	c.fn.Calls = append(c.fn.Calls, fn)
	s := c.fv()
	s.taken[ft] = append(s.taken[ft], fn) // it can be called through a value of type ft
	e.SetType(ft)
	return ft
}

// cellStruct is the struct of a cell for a captured variable of type t (one field v).
func (c *checker) cellStruct(pos diag.Pos, t *types.Type) *types.StructInfo {
	if c.inst.cells == nil {
		c.inst.cells = map[*types.Type]*types.StructInfo{}
	}
	if si := c.inst.cells[t]; si != nil {
		return si
	}
	si := types.NewStruct(fmt.Sprintf("0cell%d", len(c.inst.cells)+1))
	si.Shown = "cell of " + t.String()
	idx := -1
	if t.IsHeap() {
		idx = 0
	}
	si.Fields = []*types.Field{{Name: "v", Type: t, CName: "f_v", HeapIdx: idx}}
	main := c.inst.all[len(c.inst.all)-1]
	main.File.Structs = append(main.File.Structs, &ast.StructDecl{Pos: pos, NamePos: pos, Name: si.Name, Info: si})
	c.inst.cells[t] = si
	return si
}

// checkCaptured: a captured variable is copied into the closure, so it must not change afterwards. boxCaptured has
// moved every captured variable that is assigned into a cell; this is the check that nothing slipped through.
func (c *checker) checkCaptured() {
	for v, pos := range c.inst.captured {
		if v.Assigned {
			c.errs.Add(&diag.Error{Pos: pos, Msg: fmt.Sprintf("internal: '%s' is captured by a function literal and assigned, but has no cell", v.Name)})
		}
	}
}

// valueStarter turns f(args), a call through a function value (or a literal) in defer, run or worker, into a call of
// a helper function `func #callv(f F, a A, ...) { f(a, ...) }`: those statements work with named functions, whose
// arguments they evaluate right away (also f itself, as in Go).
func (c *checker) valueStarter(e *ast.Call, keep bool) {
	ft := e.Fun.Type()
	pos := e.Pos
	fn := &ast.FuncDecl{Pos: pos, NamePos: pos, Name: "func", Module: c.mod, Ret: types.TVoid,
		CName: "cgr_callv_" + c.innerName(), Shown: "call through a function value"}
	id := func(n string) *ast.Ident { return &ast.Ident{Base: ast.Base{Pos: pos}, Name: n} }
	inner := &ast.Call{Base: ast.Base{Pos: pos}, Fun: id("f")}
	fn.Params = append(fn.Params, &ast.Param{Pos: pos, Name: "f", T: ft})
	for i, t := range ft.Params {
		n := fmt.Sprintf("a%d", i)
		fn.Params = append(fn.Params, &ast.Param{Pos: pos, Name: n, T: t})
		inner.Args = append(inner.Args, id(n))
	}
	var body ast.Stmt = &ast.ExprStmt{StmtBase: ast.StmtBase{Pos: pos}, X: inner}
	if ft.Ret.Kind == types.Result { // a Result that is not used: as a check, so it is not an error
		body = &ast.VarDecl{StmtBase: ast.StmtBase{Pos: pos}, Name: "_", Init: inner}
	}
	if keep && ft.Ret.Kind != types.Void { // done := run f(x): the result is wanted
		fn.Ret = ft.Ret
		body = &ast.Return{StmtBase: ast.StmtBase{Pos: pos}, X: inner}
	}
	fn.Body = &ast.Block{StmtBase: ast.StmtBase{Pos: pos}, Stmts: []ast.Stmt{body}}
	c.mod.File.Funcs = append(c.mod.File.Funcs, fn)
	c.inst.genQueue = append(c.inst.genQueue, genQueued{fn: fn, site: pos})
	e.Args = append([]ast.Expr{e.Fun}, e.Args...)
	e.Func, e.Value = fn, false
	c.fn.Calls = append(c.fn.Calls, fn)
}
