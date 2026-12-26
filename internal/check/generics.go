package check

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/types"
)

// ---------- generic functions and structs ----------
//
// `func max<T>(a, b T) T` and `type Stack<T> struct { items []T }` (with methods `func (s Stack<T>) push(x T)`). A
// generic declaration is not checked or generated itself: for every combination of type arguments that is used the
// checker makes an instance, a copy of the declaration (ast.Clone) in which T stands for the type argument, in the
// module of the declaration (so it sees that module's names, also the private ones). An instance is then an ordinary
// function or struct: memory management, JSON, sorting and workers work with it as with any other.
//
// The body of an instance is checked with its type arguments filled in (as templates in C++): `a < b` works for
// max<int> and is an error for max<Point>, at the place of the call and with the line in max. Type arguments of a call
// are inferred from the arguments (max(3, 7)), or given: max<float>(1, 2).

// genStruct is a generic struct with its methods; genFunc a generic function. inst: the instances by type arguments.
type genStruct struct {
	decl    *ast.StructDecl
	methods []*ast.FuncDecl
	mod     *ast.Module
	inst    map[string]*types.StructInfo
	cons    typeParamCons
}

type genFunc struct {
	decl *ast.FuncDecl
	mod  *ast.Module
	inst map[string]*ast.FuncDecl
	cons typeParamCons
}

// genQueued: the body of an instance, to be checked after the functions of all modules (see checkInstances).
type genQueued struct {
	fn     *ast.FuncDecl
	site   diag.Pos      // where the instance was first needed
	probe  *probe        // the instance checks a constraint (see constraints.go)
	caller *ast.FuncDecl // a method checked when it was used: a function that calls it (for messages)
}

const maxInstances = 100

// collectGenerics takes the generic structs and functions (and the methods of the generic structs) out of the file, into
// the scope of the module. Called at the start of declareNames.
func (c *checker) collectGenerics(f *ast.File) {
	sc := scopeOf(c.mod)
	if sc.genStructs == nil {
		sc.genStructs, sc.genFuncs = map[string]*genStruct{}, map[string]*genFunc{}
	}
	structs := f.Structs[:0:0]
	for _, s := range f.Structs {
		if s.TypeParams == nil {
			structs = append(structs, s)
			continue
		}
		c.checkTypeParams(s.Pos, s.TypeParams)
		if reserved[s.Name] {
			c.fail(s.Pos, "'%s' is a reserved name", s.Name)
		}
		if sc.genStructs[s.Name] != nil {
			c.fail(s.Pos, "type '%s' is already declared", s.Name)
		}
		c.checkFreeName(s.Pos, s.Name)
		sc.genStructs[s.Name] = &genStruct{decl: s, mod: c.mod, inst: map[string]*types.StructInfo{}}
	}
	f.Structs = structs
	funcs := f.Funcs[:0:0]
	for _, fn := range f.Funcs {
		if fn.Method {
			recv := fn.Params[0].Type
			if g := sc.genStructs[recv.Name]; g != nil && recv.Module == "" {
				if len(recv.Args) != len(g.decl.TypeParams) {
					c.fail(fn.Params[0].Pos, "the receiver of a method of %s names its type parameters: func (s %s<%s>) %s(...)",
						g.decl.Name, g.decl.Name, strings.Join(g.decl.TypeParams, ", "), fn.Name)
				}
				var names []string
				for _, a := range recv.Args {
					if a.Module != "" || len(a.Args) > 0 || a.Name == "[]" {
						c.fail(a.Pos, "the receiver of a method of %s names its type parameters: func (s %s<%s>) %s(...)",
							g.decl.Name, g.decl.Name, strings.Join(g.decl.TypeParams, ", "), fn.Name)
					}
					names = append(names, a.Name)
				}
				c.checkTypeParams(fn.Pos, names)
				fn.TypeParams = names
				g.methods = append(g.methods, fn)
				continue
			}
			funcs = append(funcs, fn)
			continue
		}
		if fn.TypeParams == nil {
			funcs = append(funcs, fn)
			continue
		}
		c.checkTypeParams(fn.Pos, fn.TypeParams)
		if fn.Extern {
			c.fail(fn.Pos, "function %s has no body: write { ... } after the parameters and the result type", fn.Name)
		}
		if reserved[fn.Name] {
			c.fail(fn.Pos, "'%s' is a reserved name", fn.Name)
		}
		if sc.genFuncs[fn.Name] != nil {
			c.fail(fn.Pos, "function '%s' is already declared", fn.Name)
		}
		c.checkFreeName(fn.Pos, fn.Name)
		sc.genFuncs[fn.Name] = &genFunc{decl: fn, mod: c.mod, inst: map[string]*ast.FuncDecl{}}
		sc.genOrder = append(sc.genOrder, fn.Name)
	}
	f.Funcs = funcs
}

func (c *checker) checkTypeParams(pos diag.Pos, names []string) {
	seen := map[string]bool{}
	for _, n := range names {
		if seen[n] {
			c.fail(pos, "type parameter %s occurs twice", n)
		}
		seen[n] = true
		switch n {
		case "int", "byte", "float", "bool", "char", "string", "Option", "Result", "map", "set", "chan", "link", "func":
			c.fail(pos, "'%s' cannot be the name of a type parameter: it is a type", n)
		}
	}
}

// generic name checks for the second round: a generic name must not also be an ordinary type or function.
func (c *checker) checkGenericNames() {
	sc := scopeOf(c.mod)
	for name, g := range sc.genStructs {
		if c.structs[name] != nil || c.ifaces[name] != nil || sc.genFuncs[name] != nil || c.funcs[name] != nil {
			c.fail(g.decl.Pos, "'%s' is already declared", name)
		}
	}
	for name, g := range sc.genFuncs {
		if c.structs[name] != nil || c.ifaces[name] != nil || c.funcs[name] != nil || c.consts[name] != nil {
			c.fail(g.decl.Pos, "'%s' is already declared", name)
		}
	}
}

func typesKey(args []*types.Type) string {
	var b strings.Builder
	for _, t := range args {
		fmt.Fprintf(&b, "%p,", t)
	}
	return b.String()
}

// typesTag is a short stable name for the type arguments of an instance (a hash of their C names: the same in every
// program, unlike a sequence number).
func typesTag(args []*types.Type) string {
	h := sha256.New()
	for _, t := range args {
		h.Write([]byte(t.Mangle() + ","))
	}
	return hex.EncodeToString(h.Sum(nil))[:10]
}

func shownName(name string, args []*types.Type) string {
	var s []string
	for _, t := range args {
		s = append(s, t.String())
	}
	return name + "<" + strings.Join(s, ", ") + ">"
}

// inModule runs f with the names of module m (and the type parameters in aliases), as for the declaration of a generic in
// that module, and restores the current scope afterwards.
func (c *checker) inModule(m *ast.Module, aliases map[string]*types.Type, f func()) {
	mod, structs, funcs, imports, consts, al, ifaces := c.mod, c.structs, c.funcs, c.imports, c.consts, c.aliases, c.ifaces
	c.enter(m)
	c.aliases = aliases
	defer func() {
		c.mod, c.structs, c.funcs, c.imports, c.consts, c.aliases, c.ifaces = mod, structs, funcs, imports, consts, al, ifaces
	}()
	f()
}

func bindings(params []string, args []*types.Type) map[string]*types.Type {
	m := map[string]*types.Type{}
	for i, p := range params {
		m[p] = args[i]
	}
	return m
}

// genericStruct returns the generic struct with this name (in module mod, or in the current module), or nil.
func (c *checker) genericStruct(pos diag.Pos, mod, name string) *genStruct {
	if mod == "" {
		return scopeOf(c.mod).genStructs[name]
	}
	dep := c.moduleNamed(mod)
	if dep == nil {
		return nil
	}
	g := scopeOf(dep).genStructs[name]
	if g != nil && g.decl.Private && dep != c.mod {
		c.fail(pos, "type %s.%s is private: it can only be used in module %s", mod, name, dep.Name)
	}
	return g
}

// instStruct returns the instance of generic struct g for the type arguments args (made the first time, with its
// methods).
func (c *checker) instStruct(pos diag.Pos, g *genStruct, args []*types.Type) *types.Type {
	if len(args) != len(g.decl.TypeParams) {
		c.failInst(pos, "%s has %d type parameter(s): %s<%s>", g.decl.Name, len(g.decl.TypeParams), g.decl.Name, strings.Join(g.decl.TypeParams, ", "))
	}
	key := typesKey(args)
	if si := g.inst[key]; si != nil {
		return si.Type
	}
	c.satisfies(pos, g.decl.Name, g.decl.TypeParams, c.constraints(&g.cons, g.decl.TypeParams, g.decl.Constraints, g.mod), args)
	if len(g.inst) >= maxInstances && !g.mod.Map { // (map and set: one instance per type, as many as there are)
		c.failInst(pos, "more than %d instances of %s: does it use itself with an ever larger type?", maxInstances, g.decl.Name)
	}
	sd := ast.Clone(g.decl)
	sd.TypeParams = nil
	si := types.NewStruct(g.decl.Name + "_g" + typesTag(args))
	si.Shown, si.Generic, si.Args, si.Private = shownName(g.decl.Name, args), g, args, g.decl.Private
	if g.mod.ID != 0 {
		si.Module, si.Prefix = g.mod.Name, g.mod.CPrefix()
	}
	sd.Info, sd.Name = si, si.Name
	si.Pos = g.decl.NamePos
	g.inst[key] = si // before the fields: a field may use the same instance (Tree<T> with []Tree<T>)
	aliases := bindings(g.decl.TypeParams, args)
	c.inModule(g.mod, aliases, func() {
		c.instDecl(pos, g, si, func() { c.declareFields(sd) })
		g.mod.File.Structs = append(g.mod.File.Structs, sd)
		c.checkDefaultCycles(&ast.File{Name: g.mod.File.Name, Structs: []*ast.StructDecl{sd}})
		for _, m := range g.methods {
			fn := ast.Clone(m)
			fn.TypeParams, fn.TypeArgs, fn.Module = nil, bindings(m.TypeParams, args), g.mod
			c.aliases = fn.TypeArgs // the method may name the parameters differently from the struct
			c.declareMethod(fn)
			if e := c.catch(func() { c.declareSignature(fn) }); e != nil {
				// The type arguments do not allow the signature (Option<T> with an Option for T): the instance does
				// not have this method, as a method whose body they do not allow is no error until it is called. A
				// use of the method says why (see badMethod).
				delete(c.methods[si], fn.Name)
				if c.inst.badMethods == nil {
					c.inst.badMethods = map[*types.StructInfo]map[string]*diag.Error{}
				}
				if c.inst.badMethods[si] == nil {
					c.inst.badMethods[si] = map[string]*diag.Error{}
				}
				c.inst.badMethods[si][fn.Name] = e
				continue
			}
			q := genQueued{fn: fn, site: pos, probe: c.inst.probing}
			if g.mod.Map { // a method of map or set: also while checking a constraint, only when it is used
				q.probe = nil
			} else if c.inst.probing != nil { // checking a constraint: every method (see constraints.go)
				g.mod.File.Funcs = append(g.mod.File.Funcs, fn)
				c.inst.genQueue = append(c.inst.genQueue, q)
				continue
			}
			// The body is checked (and the method generated) only when it is used (see useMethods): a method that the
			// type arguments do not allow (sortedKeys of a map whose keys have no order) is no error until it is called.
			if c.inst.pending == nil {
				c.inst.pending = map[*ast.FuncDecl]pendingMethod{}
			}
			c.inst.pending[fn] = pendingMethod{q, g.mod, si}
			c.inst.pendingOrder = append(c.inst.pendingOrder, fn)
		}
	})
	return si.Type
}

// instDecl runs f, which declares a part of instance si of generic struct g made at pos (its fields). An error there
// is about the type arguments, so it says for which instance; for a generic struct of the standard library it belongs
// to the program, at pos, as for the methods of such a struct (see checkInstance).
// An error that already says this (from an instance made for a field) or that is about making instances goes on as it
// is: an error says for which instance once.
func (c *checker) instDecl(pos diag.Pos, g *genStruct, si *types.StructInfo, f func()) {
	e := c.catch(f)
	if e == nil {
		return
	}
	if !c.inst.instErrs[e] {
		if g.mod.Std {
			e = &diag.Error{Pos: pos, Msg: fmt.Sprintf("%s (in %s)", e.Msg, si.Type)}
		} else {
			e = &diag.Error{Pos: e.Pos, Msg: fmt.Sprintf("%s (in %s, used at %s)", e.Msg, si.Type, pos)}
		}
		c.markInstErr(e)
	}
	panic(e)
}

// failInst fails with an error about making an instance, which instDecl passes on as it is.
func (c *checker) failInst(pos diag.Pos, format string, args ...any) {
	e := diag.Errorf(pos, format, args...)
	c.markInstErr(e)
	panic(e)
}

func (c *checker) markInstErr(e *diag.Error) {
	if c.inst.instErrs == nil {
		c.inst.instErrs = map[*diag.Error]bool{}
	}
	c.inst.instErrs[e] = true
}

// catch runs f and gives the error it fails with, or nil (other panics go on).
func (c *checker) catch(f func()) (err *diag.Error) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(*diag.Error)
			if !ok {
				panic(r)
			}
			err = e
		}
	}()
	f()
	return nil
}

// badMethod fails at pos if si is an instance of a generic struct that does not have method name because the type
// arguments do not allow its signature (see instStruct).
func (c *checker) badMethod(pos diag.Pos, si *types.StructInfo, name string) {
	if e := c.inst.badMethods[si][name]; e != nil {
		c.fail(pos, "%s has no method '%s' with these type arguments: %s", si.Type, name, e.Msg)
	}
}

// instFunc returns the instance of generic function g for the type arguments args.
func (c *checker) instFunc(pos diag.Pos, g *genFunc, args []*types.Type) *ast.FuncDecl {
	key := typesKey(args)
	if fn := g.inst[key]; fn != nil {
		return fn
	}
	c.satisfies(pos, g.decl.Name, g.decl.TypeParams, c.constraints(&g.cons, g.decl.TypeParams, g.decl.Constraints, g.mod), args)
	if len(g.inst) >= maxInstances {
		c.fail(pos, "more than %d instances of %s: does it call itself with an ever larger type?", maxInstances, g.decl.Name)
	}
	fn := ast.Clone(g.decl)
	fn.TypeParams, fn.TypeArgs, fn.Module = nil, bindings(g.decl.TypeParams, args), g.mod
	fn.Shown = shownName(g.decl.Name, args)
	fn.CName = "cgr_g_" + g.mod.CPrefix() + g.decl.Name + "_" + typesTag(args)
	g.inst[key] = fn // before the signature: the body may call the same instance (recursion)
	c.inModule(g.mod, fn.TypeArgs, func() {
		c.declareSignature(fn)
	})
	g.mod.File.Funcs = append(g.mod.File.Funcs, fn)
	c.inst.genQueue = append(c.inst.genQueue, genQueued{fn: fn, site: pos, probe: c.inst.probing})
	return fn
}

// checkInstances checks the bodies of the instances that were made (which can make more instances).
func (c *checker) checkInstances() {
	for len(c.inst.genQueue) > 0 {
		q := c.inst.genQueue[0]
		c.inst.genQueue = c.inst.genQueue[1:]
		if q.probe != nil && c.inst.probeBad[q.probe.of] {
			continue
		}
		n := len(c.errs.Errs)
		c.try(func() { c.checkInstance(q) })
		if q.probe != nil && len(c.errs.Errs) > n {
			c.inst.probeBad[q.probe.of] = true
		}
	}
}

func (c *checker) checkInstance(q genQueued) {
	// errors say for which instance, and where it is used
	in := q.fn.Display()
	if len(in) > 60 {
		in = in[:57] + "..."
	}
	errCtx := fmt.Sprintf(" (in %s, used at %s)", in, q.site)
	var errAt diag.Pos
	errIn := in
	if u, ok := c.inst.usedAt[q.fn]; ok {
		errCtx = fmt.Sprintf(" (in %s, called at %s)", in, u.pos)
		if q.fn.Module.Std { // a method of the standard library (also map and set): the error belongs to the call
			if u.in != "" { // (called by another method of a map that the program calls)
				errIn = u.in
			}
			errCtx, errAt = fmt.Sprintf(" (in %s)", errIn), u.pos
		}
	} else if q.caller != nil && q.caller.Display() != "" {
		errCtx = fmt.Sprintf(" (in %s, called in %s)", in, q.caller.Display())
	}
	if q.probe != nil {
		errCtx = fmt.Sprintf(" (in %s: %s)", in, q.probe.why)
	}
	saved := *c
	defer func() {
		nvar := c.nvar
		*c = saved
		c.nvar = nvar
		if r := recover(); r != nil {
			if e, ok := r.(*diag.Error); ok && errCtx != "" { // not caught by a statement: say for which instance
				pos := e.Pos
				if errAt.Line > 0 {
					pos = errAt
				}
				panic(&diag.Error{Pos: pos, Msg: e.Msg + errCtx})
			}
			panic(r)
		}
	}()
	c.errCtx, c.errAt, c.errIn = errCtx, errAt, errIn
	c.enter(q.fn.Module)
	c.aliases = q.fn.TypeArgs
	c.scopes, c.fn, c.loops, c.hint, c.inConst = nil, nil, 0, nil, false
	c.funcBody(q.fn)
}

// genericCall checks a call of generic function g (name for messages): the type arguments are given (f<int>(x)) or
// inferred from the arguments, every argument is checked once.
func (c *checker) genericCall(e *ast.Call, g *genFunc, name string) *types.Type {
	params := g.decl.Params
	tps := g.decl.TypeParams
	if len(e.Args) != len(params) {
		c.fail(e.Pos, "%s expects %d argument(s), got %d", name, len(params), len(e.Args))
	}
	bound := map[string]*types.Type{}
	if len(e.TypeArgs) > len(tps) {
		c.fail(e.Pos, "%s has %d type parameter(s), not %d", name, len(tps), len(e.TypeArgs))
	}
	for i, tr := range e.TypeArgs {
		bound[tps[i]] = c.resolve(tr)
	}
	isParam := map[string]bool{}
	for _, p := range tps {
		isParam[p] = true
	}
	// first the arguments whose parameter type still has unknown type parameters: their types bind them
	argTypes := make([]*types.Type, len(e.Args))
	for i, a := range e.Args {
		if c.unbound(params[i].Type, isParam, bound) {
			t := c.value(a)
			argTypes[i] = t
			c.unify(a.Position(), params[i].Type, t, isParam, bound, g.mod, name)
		}
	}
	for _, p := range tps {
		if bound[p] == nil {
			c.fail(e.Pos, "cannot infer type parameter %s of %s from the arguments: write %s<...>(...)", p, name, name)
		}
	}
	var args []*types.Type
	for _, p := range tps {
		args = append(args, bound[p])
	}
	fn := c.instFunc(e.Pos, g, args)
	// then the others, with the type of their parameter as a hint (for None, Ok, Err and {...})
	for i, a := range e.Args {
		if argTypes[i] == nil {
			argTypes[i] = c.valueTo(a, fn.Params[i].T)
		}
		c.assignable(fn.Params[i].T, argTypes[i], a)
	}
	e.Func = fn
	c.fn.Calls = append(c.fn.Calls, fn)
	return fn.Ret
}

// genericValue: generic function g (name for messages) as a value, where a function type is expected (hint): the
// parameter and result types of the hint bind its type parameters (ops["max"] = math.max with ops a map of
// func(int, int) int). Without such a hint it is an error, as the type parameters are unknown.
func (c *checker) genericValue(pos diag.Pos, g *genFunc, name string, hint *types.Type) *ast.FuncDecl {
	if hint == nil || hint.Kind != types.Func || len(hint.Params) != len(g.decl.Params) {
		c.fail(pos, "%s is generic: as a value it needs a known function type (as in var f func(int, int) int = %s), "+
			"or write a function that calls it with fixed types", name, name)
	}
	isParam := map[string]bool{}
	for _, p := range g.decl.TypeParams {
		isParam[p] = true
	}
	bound := map[string]*types.Type{}
	for i, p := range g.decl.Params {
		c.unify(pos, p.Type, hint.Params[i], isParam, bound, g.mod, name)
	}
	if hint.Ret != nil && hint.Ret != types.TVoid {
		c.unify(pos, g.decl.Result, hint.Ret, isParam, bound, g.mod, name)
	}
	var args []*types.Type
	for _, p := range g.decl.TypeParams {
		if bound[p] == nil {
			c.fail(pos, "cannot infer type parameter %s of %s from the type %s", p, name, hint)
		}
		args = append(args, bound[p])
	}
	return c.instFunc(pos, g, args)
}

// unbound: does type reference tr contain a type parameter that is not bound yet (or only by a constant: int)?
func (c *checker) unbound(tr *ast.TypeRef, isParam map[string]bool, bound map[string]*types.Type) bool {
	if tr == nil {
		return false
	}
	if tr.Module == "" && len(tr.Args) == 0 && isParam[tr.Name] && (bound[tr.Name] == nil || bound["#weak "+tr.Name] != nil) {
		return true
	}
	for _, a := range tr.Args {
		if c.unbound(a, isParam, bound) {
			return true
		}
	}
	return c.unbound(tr.Ret, isParam, bound)
}

// unify binds the type parameters in tr by comparing it with t, the type of an argument.
func (c *checker) unify(pos diag.Pos, tr *ast.TypeRef, t *types.Type, isParam map[string]bool, bound map[string]*types.Type,
	mod *ast.Module, name string) {
	if tr == nil || t == nil {
		return
	}
	if tr.Module == "" && len(tr.Args) == 0 && isParam[tr.Name] {
		b, weak := bound[tr.Name], "#weak "+tr.Name
		switch {
		case t.Kind == types.UntypedInt: // a constant like 3: int, unless another argument says float or byte
			if b != nil {
				return
			}
			bound[tr.Name], bound[weak] = types.TInt, types.TInt
			return
		case b != nil && bound[weak] != nil && t.IsNumeric(): // max(1, 2.5): float
			b = nil
		}
		delete(bound, weak)
		if b != nil && b != t {
			c.fail(pos, "%s: type parameter %s is %s and also %s", name, tr.Name, b, t)
		}
		bound[tr.Name] = t
		return
	}
	switch tr.Name {
	case "[]", "chan", "link", "Option":
		if (tr.Name == "[]" && t.Kind == types.Array) || (tr.Name == "chan" && t.Kind == types.Chan) ||
			(tr.Name == "link" && t.Kind == types.Link) || (tr.Name == "Option" && t.Kind == types.Option) {
			c.unify(pos, tr.Args[0], t.Elem, isParam, bound, mod, name)
		}
		return
	case "Result":
		if t.Kind == types.Result && len(tr.Args) == 2 {
			c.unify(pos, tr.Args[0], t.Elem, isParam, bound, mod, name)
			c.unify(pos, tr.Args[1], t.Err, isParam, bound, mod, name)
		}
		return
	case "()": // a tuple: (A, B) against (int, string)
		if t.IsTuple() && len(t.Struct.Tuple) == len(tr.Args) {
			for i, a := range tr.Args {
				c.unify(pos, a, t.Struct.Tuple[i], isParam, bound, mod, name)
			}
		}
		return
	case "map":
		if t.IsMap() && len(tr.Args) == 2 {
			c.unify(pos, tr.Args[0], t.Struct.MapKey, isParam, bound, mod, name)
			c.unify(pos, tr.Args[1], t.Struct.MapVal, isParam, bound, mod, name)
		}
		return
	case "set":
		if t.IsSet() && len(tr.Args) == 1 {
			c.unify(pos, tr.Args[0], t.Struct.SetElem, isParam, bound, mod, name)
		}
		return
	case "func":
		if t.Kind == types.Func && len(t.Params) == len(tr.Args) {
			for i, a := range tr.Args {
				c.unify(pos, a, t.Params[i], isParam, bound, mod, name)
			}
			if tr.Ret != nil {
				c.unify(pos, tr.Ret, t.Ret, isParam, bound, mod, name)
			}
		}
		return
	}
	// a generic struct: Stack<T> against Stack<int>
	if len(tr.Args) > 0 && t.Kind == types.Struct && t.Struct.Generic != nil {
		var g *genStruct
		if tr.Module == "" {
			g = scopeOf(mod).genStructs[tr.Name]
		} else if dep := scopeOf(mod).imports[tr.Module]; dep != nil {
			g = scopeOf(dep).genStructs[tr.Name]
		} else if dep := c.std[tr.Module]; dep != nil {
			g = scopeOf(dep).genStructs[tr.Name]
		}
		if g != nil && t.Struct.Generic == g && len(tr.Args) == len(t.Struct.Args) {
			for i, a := range tr.Args {
				c.unify(pos, a, t.Struct.Args[i], isParam, bound, mod, name)
			}
		}
	}
}

// pendingMethod: a method of an instance of a generic struct whose body has not been checked yet.
type pendingMethod struct {
	q   genQueued
	mod *ast.Module
	si  *types.StructInfo
}

// useMethods queues the bodies of the pending methods that are used: called by a function that has been checked (or by
// a constant), or needed for an interface that the instance implements (a call through the interface may reach it).
// It reports whether it queued any; their bodies can use more methods, so the caller repeats until none is left.
func (c *checker) useMethods(mods []*ast.Module) bool {
	if len(c.inst.pending) == 0 {
		return false
	}
	used := map[*ast.FuncDecl]*ast.FuncDecl{} // a used method and a function that calls it
	var mark func(fns []*ast.FuncDecl)
	mark = func(fns []*ast.FuncDecl) {
		for _, fn := range fns {
			for _, callee := range fn.Calls {
				if used[callee] == nil {
					used[callee] = fn
				}
			}
			for _, d := range fn.Consts {
				if d.InitFn != nil {
					mark([]*ast.FuncDecl{d.InitFn})
				}
			}
		}
	}
	var ifaces []*types.IfaceInfo
	for _, m := range append(append([]*ast.Module{}, mods...), c.inst.mods...) {
		mark(m.File.Funcs)
		for _, d := range m.File.Consts {
			if d.InitFn != nil {
				mark([]*ast.FuncDecl{d.InitFn})
			}
		}
		if sc, ok := m.Scope.(*modScope); ok {
			for _, i := range sc.ifaces {
				ifaces = append(ifaces, i)
			}
		}
	}
	queued := false
	left := c.inst.pendingOrder[:0]
	for _, fn := range c.inst.pendingOrder { // (in the order they were made: the same program every time)
		p := c.inst.pending[fn]
		p.q.caller = used[fn]
		need := used[fn] != nil
		for _, i := range ifaces {
			if !need && i.Method(fn.Name) != nil && c.implements(p.si, i) == "" {
				need = true
			}
		}
		if need {
			delete(c.inst.pending, fn)
			p.mod.File.Funcs = append(p.mod.File.Funcs, fn)
			c.inst.genQueue = append(c.inst.genQueue, p.q)
			queued = true
		} else {
			left = append(left, fn)
		}
	}
	c.inst.pendingOrder = left
	return queued
}

// methodUsedAt records where a method of an instance of a generic struct that is not checked yet is first called.
func (c *checker) methodUsedAt(fn *ast.FuncDecl, pos diag.Pos) {
	if fn == nil || c.inst.pending[fn].q.fn == nil {
		return
	}
	if c.inst.usedAt == nil {
		c.inst.usedAt = map[*ast.FuncDecl]methodUse{}
	}
	if _, ok := c.inst.usedAt[fn]; !ok {
		u := methodUse{pos: pos}
		if c.errAt.Line > 0 { // in the body of a method of a map: the call in the program counts
			u = methodUse{c.errAt, c.errIn}
		}
		c.inst.usedAt[fn] = u
	}
}

// methodUse: where a method is first called (in: the method of a map that the program calls there, if another)
type methodUse struct {
	pos diag.Pos
	in  string
}
