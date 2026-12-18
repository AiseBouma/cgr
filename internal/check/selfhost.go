package check

import (
	"fmt"
	"sort"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/types"
)

// DeclDump runs the two declaring phases of the checker on a program (the names, then the fields, functions and
// methods) and gives what they declared as text, followed by the errors. It is a test aid for the port of the checker
// to cgr (selfhost/godecl and selfhost/decldump.cgr print the same text); the compiler does not use it.
func DeclDump(mods []*ast.Module) string {
	types.Reset()
	c := &checker{methods: map[*types.StructInfo]map[string]*ast.FuncDecl{}, std: map[string]*ast.Module{},
		inst: &instances{byTypes: map[[2]*types.Type]*types.StructInfo{}, nextID: len(mods), all: mods}, errs: &diag.List{}}
	c.inst.mainMod = mods[len(mods)-1]
	var b strings.Builder
	func() {
		var err error
		defer func() {
			if r := recover(); r != nil {
				switch r.(type) {
				case cascade, silent:
				default:
					panic(r)
				}
			}
		}()
		defer diag.RecoverList(c.errs, &err)
		for _, m := range mods {
			if m.Std {
				c.std[m.Name] = m
			}
		}
		for _, m := range mods {
			c.enter(m)
			c.try(func() { c.declareNames(m.File) })
		}
		if len(c.errs.Errs) > 0 {
			return
		}
		for _, m := range mods {
			c.enter(m)
			c.try(func() { c.declare(m.File) })
		}
	}()
	all := append(append([]*ast.Module{}, mods...), c.inst.mods...)
	for _, m := range all {
		c.dumpModule(&b, m)
	}
	for _, e := range c.errs.Errs {
		fmt.Fprintf(&b, "error: %s\n", e)
	}
	if c.errs.TooMany {
		b.WriteString("error: too many errors\n")
	}
	return b.String()
}

// BodyDump checks a program as Check does, up to and including the bodies of the functions of its modules, of the
// instances of generics and of the modules the checker makes, and gives a trace of that: per function and constant (begin
// ... end, nested where a constant is evaluated while another is checked) the position, kind and type of every
// expression in the order the checker checks them, and the errors where they are found. It is a test aid for the port
// of the checker to cgr (selfhost/gobody and selfhost/bodydump.cgr print the same trace); the compiler does not use it.
func BodyDump(mods []*ast.Module) string {
	types.Reset()
	var b strings.Builder
	c := &checker{methods: map[*types.StructInfo]map[string]*ast.FuncDecl{}, std: map[string]*ast.Module{},
		inst: &instances{byTypes: map[[2]*types.Type]*types.StructInfo{}, nextID: len(mods), all: mods}, errs: &diag.List{}}
	c.inst.mainMod = mods[len(mods)-1]
	func() {
		var err error
		defer func() {
			if r := recover(); r != nil {
				switch r.(type) {
				case cascade, silent:
				default:
					panic(r)
				}
			}
		}()
		defer diag.RecoverList(c.errs, &err)
		for _, m := range mods {
			if m.Std {
				c.std[m.Name] = m
			}
		}
		ncell := 0
		for _, m := range mods {
			for _, fn := range m.File.Funcs {
				boxCaptured(fn, &ncell)
			}
		}
		for _, m := range mods {
			c.enter(m)
			c.try(func() { c.declareNames(m.File) })
		}
		if len(c.errs.Errs) > 0 {
			return
		}
		for _, m := range mods {
			c.enter(m)
			c.try(func() { c.declare(m.File) })
		}
		if len(c.errs.Errs) > 0 {
			return
		}
		c.trace = &b
		c.initText(mods[len(mods)-1])
		for _, m := range mods {
			for _, d := range m.File.Consts {
				c.try(func() { c.topConst(m, d) })
			}
		}
		for _, m := range mods {
			c.enter(m)
			for _, fn := range m.File.Funcs[:len(m.File.Funcs):len(m.File.Funcs)] {
				if !fn.Extern && fn.TypeArgs == nil && fn.Const == nil {
					c.enter(m)
					c.try(func() { c.funcBody(fn) })
				}
			}
		}
		c.instancePhases(mods)
		if len(c.errs.Errs) == 0 {
			c.try(func() { c.dumpProgram(&b, c.finishProgram(mods), mods) })
		}
	}()
	if b.Len() == 0 { // an error in a declaring phase
		for _, e := range c.errs.Errs {
			fmt.Fprintf(&b, "error: %s\n", e)
		}
	}
	if c.errs.TooMany {
		b.WriteString("error: too many errors\n")
	}
	return b.String()
}

// dumpProgram writes what finishProgram decided, as one block of the trace: per module its functions with their C
// name, impurity, reachability and callees (and the methods behind a dispatcher), the borrowing in the pattern switches
// of their bodies, the order of the constants computed at start-up, and the string literals that are translated when a
// table has them.
func (c *checker) dumpProgram(b *strings.Builder, all, mods []*ast.Module) {
	b.WriteString("begin program\n")
	for _, m := range all {
		fmt.Fprintf(b, "module %s id=%d tag=%s\n", m.Name, m.ID, m.Tag)
		for _, fn := range m.File.Funcs {
			var calls []string
			for _, callee := range fn.Calls {
				calls = append(calls, callee.CName)
			}
			fmt.Fprintf(b, "func %s %s impure=%v reached=%v calls=[%s]\n", fn.Display(), fn.CName, fn.Impure, fn.Reached,
				strings.Join(calls, " "))
			for k, d := range fn.Dispatch {
				fmt.Fprintf(b, "  dispatch %s %s\n", fn.DispatchFor[k].Type, d.CName)
			}
			if fn.Body == nil {
				continue
			}
			for _, st := range fn.Body.Stmts {
				walkStmts(st, func(x ast.Stmt) {
					if sw, ok := x.(*ast.Switch); ok && sw.Pattern {
						var bs []string
						for _, cc := range sw.Clauses {
							bs = append(bs, fmt.Sprint(cc.Borrowed))
						}
						fmt.Fprintf(b, "  switch %s noRoot=%v borrowed=[%s]\n", sw.Pos, sw.NoRoot, strings.Join(bs, " "))
					}
				})
			}
		}
	}
	for _, d := range mods[len(mods)-1].RuntimeConsts {
		fmt.Fprintf(b, "runtime const %s %s\n", d.Name, d.Pos)
	}
	for _, x := range mods[len(mods)-1].TextLits {
		fmt.Fprintf(b, "text %s %s\n", cgrString(x.Source), x.Pos)
	}
	b.WriteString("end\n")
}

func (c *checker) traceBegin(what, name string, pos diag.Pos) {
	fmt.Fprintf(c.trace, "begin %s %s %s\n", what, name, pos)
}

func (c *checker) traceEnd() { c.trace.WriteString("end\n") }

func (c *checker) traceExpr(e ast.Expr, t *types.Type) {
	fmt.Fprintf(c.trace, "%s %s %s\n", e.Position(), strings.TrimPrefix(fmt.Sprintf("%T", e), "*ast."), t)
}

// traceError: the error e, if try has just recorded it (not when it was a duplicate).
func (c *checker) traceError(e *diag.Error) {
	if n := len(c.errs.Errs); n > 0 && c.errs.Errs[n-1] == e {
		fmt.Fprintf(c.trace, "error: %s\n", e)
	}
}

func (c *checker) dumpModule(b *strings.Builder, m *ast.Module) {
	fmt.Fprintf(b, "module %q name=%s id=%d tag=%s", m.Path, m.Name, m.ID, m.Tag)
	if m.Std {
		b.WriteString(" std")
	}
	if m.Map {
		b.WriteString(" map")
	}
	b.WriteString("\n")
	sc, _ := m.Scope.(*modScope)
	if sc == nil {
		return
	}
	for _, s := range m.File.Structs {
		if s.Info != nil {
			c.dumpStruct(b, s.Info)
		}
	}
	for _, d := range m.File.Ifaces {
		if d.Info == nil {
			continue
		}
		fmt.Fprintf(b, "iface %s %s", d.Info.Type, d.Info.Pos)
		if d.Info.Private {
			b.WriteString(" priv")
		}
		if d.Info.Union {
			fmt.Fprintf(b, " union=%s", d.Info.UnionText)
		}
		b.WriteString("\n")
		for _, md := range d.Info.Methods {
			fmt.Fprintf(b, "  method %s %s\n", md.Signature(), md.Pos)
		}
	}
	for _, fn := range m.File.Funcs {
		if !fn.Method {
			dumpFunc(b, "func", fn)
		}
	}
	var names []string
	for name := range sc.genStructs {
		names = append(names, name)
	}
	for name := range sc.genFuncs {
		names = append(names, name+"()")
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(b, "generic %s\n", n)
	}
	names = nil
	for name := range sc.consts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(b, "const %s\n", n)
	}
}

func (c *checker) dumpStruct(b *strings.Builder, si *types.StructInfo) {
	fmt.Fprintf(b, "struct %s %s name=%s mangle=%s", si.Type, si.Pos, si.Name, si.Type.Mangle())
	if si.Private {
		b.WriteString(" priv")
	}
	if si.Primitive {
		b.WriteString(" primitive")
	}
	if si.Handle != nil {
		fmt.Fprintf(b, " handle=%s/%s", si.Handle.CType, si.Handle.Free)
	}
	if si.Variants != nil {
		b.WriteString(" enum")
	}
	if si.Tuple != nil {
		b.WriteString(" tuple")
	}
	if si.Generic != nil {
		fmt.Fprintf(b, " args=%s", typeList(si.Args))
	}
	b.WriteString("\n")
	for _, f := range si.Fields {
		fmt.Fprintf(b, "  field %s %s %s %d %s\n", f.Name, f.Type, f.CName, f.HeapIdx, f.Pos)
	}
	for _, v := range si.Variants {
		fmt.Fprintf(b, "  variant %d %s %s", v.Tag, v.Name, v.Pos)
		for i, p := range v.Params {
			fmt.Fprintf(b, " %s:%s:%s:%v", p, v.Types[i], v.Fields[i].Name, v.Wrapped[i])
		}
		b.WriteString("\n")
	}
	var names []string
	for name := range c.methods[si] {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, n := range names {
		dumpFunc(b, "  method", c.methods[si][n])
	}
}

func dumpFunc(b *strings.Builder, what string, fn *ast.FuncDecl) {
	fmt.Fprintf(b, "%s %s %s %s(", what, fn.Name, fn.CName, fn.Pos)
	for i, p := range fn.Params {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(b, "%s %s", p.Name, p.T)
	}
	fmt.Fprintf(b, ") %s", fn.Ret)
	if fn.Private {
		b.WriteString(" priv")
	}
	if fn.Extern {
		b.WriteString(" extern")
	}
	if fn.Impure {
		b.WriteString(" impure")
	}
	if fn.TypeArgs != nil {
		var ks []string
		for k, t := range fn.TypeArgs {
			ks = append(ks, k+"="+t.String())
		}
		sort.Strings(ks)
		fmt.Fprintf(b, " typeargs=%s", strings.Join(ks, ","))
	}
	b.WriteString("\n")
}

func typeList(ts []*types.Type) string {
	var s []string
	for _, t := range ts {
		s = append(s, t.String())
	}
	return "[" + strings.Join(s, ",") + "]"
}
