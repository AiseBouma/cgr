// Package check does name resolution and type checking. Afterwards every expression has a type
// and every name is bound to a Var/FuncDecl.
package check

import (
	"fmt"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/lexer"
	"cgr/internal/types"
)

var reserved = map[string]bool{
	"int": true, "byte": true, "uint": true, "float": true, "bool": true, "char": true, "string": true, "chan": true, "link": true, "yield": true, "panic": true, "make": true, "print": true, "println": true,
	"Option": true, "Result": true, "map": true, "set": true, "sameObject": true, "hashOf": true, "Some": true, "None": true, "Ok": true, "Err": true,
}

// blockingExterns: functions of the standard library written in C that make the coroutine wait.
var blockingExterns = map[string]bool{"time.sleep": true,
	"net.sysDial": true, "net.sysListen": true, "net.sysAccept": true, "net.sysRead": true, "net.sysReadFull": true,
	"net.sysReadLine": true, "net.sysReadAll": true, "net.sysWrite": true, "net.sysSendTo": true, "net.sysReceive": true,
	"net.sysLookup": true}

// modScope: the names of one module (types, functions and the modules it imports).
type modScope struct {
	structs map[string]*types.StructInfo
	funcs   map[string]*ast.FuncDecl
	imports map[string]*ast.Module
	consts  map[string]*ast.ConstDecl
	aliases map[string]*types.Type // only in a map module: K and V
	ifaces  map[string]*types.IfaceInfo
	// the generic structs and functions of the module (see generics.go)
	genStructs map[string]*genStruct
	genFuncs   map[string]*genFunc
	genOrder   []string // the names of the generic functions, in the order of the source
}

type checker struct {
	allowUnion bool               // a constraint interface may be used (in a constraint)
	scanBool   map[*ast.Call]bool // calls of fmt.sscanf/scanf used as a bool (see boolScan)
	mod        *ast.Module        // the module being checked; structs, funcs and imports belong to this module
	structs    map[string]*types.StructInfo
	funcs      map[string]*ast.FuncDecl
	imports    map[string]*ast.Module
	consts     map[string]*ast.ConstDecl
	aliases    map[string]*types.Type
	ifaces     map[string]*types.IfaceInfo
	inst       *instances             // the map modules created during checking
	std        map[string]*ast.Module // the modules of the standard library: usable in every module without an import
	methods    map[*types.StructInfo]map[string]*ast.FuncDecl
	scopes     []map[string]*ast.Var
	frames     []*closureFrame // the function literals being checked (see closures.go)
	nvar       int
	fn         *ast.FuncDecl
	loops      int // number of enclosing for loops
	// hint is the expected type of the expression being checked (or nil). It is needed for
	// None, Ok and Err, whose full type comes from the context; expr() consumes it immediately.
	hint *types.Type
	// inConst: we are checking the value of a constant; iota is then its number in the const block.
	inConst bool
	iota    int64
	text    *textState // the strings of the program and their translations (see translate.go)
	errs    *diag.List // the errors found so far (shared by all copies of the checker)
	errCtx  string     // added to an error: for which instance of a generic, and where it is used
	errAt   diag.Pos   // if set: the place of such an error (a method of a map or set: where the program calls it)
	errIn   string     // ... and the method the program calls there
	library bool       // CheckLibrary: the last module needs no main
	info    *Info      // CheckInfo: what the names are, for an editor (see info.go); nil otherwise
	// trace: BodyDump writes the type of every expression here, as it is checked (see selfhost.go); nil otherwise.
	trace *strings.Builder
}

// charMethods: the methods of a char and their result types.
var charMethods = map[string]*types.Type{"digit": types.TInt, "isDigit": types.TBool, "isLetter": types.TBool,
	"isSpace": types.TBool, "isUpper": types.TBool, "isLower": types.TBool, "isPunct": types.TBool,
	"upper": types.TChar, "lower": types.TChar}

// silent is panicked for an error that follows from one that has been reported already (the use of a variable whose
// declaration failed, or of a constant with an error): the statement stops without a message of its own.
type silent struct{}

// cascade stops checking: an internal failure after an earlier error, most likely caused by it.
type cascade struct{}

// try runs f and records an error in it; the checker then goes on with the next declaration, function or statement,
// so that one run reports several errors (at most diag.MaxErrors). It reports whether f went well.
func (c *checker) try(f func()) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ok = false
			switch e := r.(type) {
			case *diag.Error:
				if c.errCtx != "" {
					pos := e.Pos
					if c.errAt.Line > 0 {
						pos = c.errAt
					}
					e = &diag.Error{Pos: pos, Msg: e.Msg + c.errCtx}
				}
				c.errs.Add(e)
				if c.trace != nil {
					c.traceError(e)
				}
			case silent:
			default:
				if len(c.errs.Errs) > 0 {
					panic(cascade{})
				}
				panic(r)
			}
		}
	}()
	f()
	return true
}

// stmtSafe checks a statement in its own try: after an error the scopes are as before it, and the names it declares
// exist (without a type), so their uses do not give errors of their own.
func (c *checker) stmtSafe(s ast.Stmt) {
	nscopes, loops, fn := len(c.scopes), c.loops, c.fn
	if c.try(func() { c.stmt(s) }) {
		return
	}
	c.scopes, c.loops, c.fn, c.hint, c.inConst = c.scopes[:nscopes], loops, fn, nil, false
	poison := func(name string) {
		if top := c.scopes[len(c.scopes)-1]; top[name] == nil {
			top[name] = &ast.Var{Name: name} // Type nil: see lookup
		}
	}
	switch d := s.(type) {
	case *ast.VarDecl:
		poison(d.Name)
	case *ast.ConstStmt:
		for _, x := range d.Decls {
			poison(x.Name)
		}
	}
}

// Check checks a program: the modules in dependency order (as load returns them), the main program
// last. Afterwards it is known which functions are reachable from main (FuncDecl.Reached): only those are generated.
//
// The result is mods, preceded by the modules for the map types the program uses (map<K, V>).
func Check(mods []*ast.Module) (all []*ast.Module, err error) { return checkWith(mods, false, nil) }

// CheckLibrary checks like Check, but the last module does not need a function main: for an editor that checks a
// module on its own (one that no main program imports yet). The result is only meant for its errors.
func CheckLibrary(mods []*ast.Module) (all []*ast.Module, err error) {
	return checkWith(mods, true, nil)
}

func checkWith(mods []*ast.Module, library bool, info *Info) (all []*ast.Module, err error) {
	types.Reset()
	c := &checker{methods: map[*types.StructInfo]map[string]*ast.FuncDecl{}, std: map[string]*ast.Module{},
		inst: &instances{byTypes: map[[2]*types.Type]*types.StructInfo{}, nextID: len(mods), all: mods}, errs: &diag.List{}, library: library, info: info}
	if len(mods) > 0 {
		c.inst.mainMod = mods[len(mods)-1]
		c.inst.mainMod.Bound, c.inst.mainMod.JSTypes, c.inst.mainMod.Embeds = nil, nil, nil
	}
	defer func() {
		if r := recover(); r != nil {
			switch r.(type) {
			case cascade, silent: // stop with the errors found
			default:
				panic(r)
			}
		}
		if err == nil {
			err = c.errs.Err()
		}
		if err != nil {
			all = nil
		}
	}()
	defer diag.RecoverList(c.errs, &err)
	// After an error in a phase of declaring, the next phase is not started: it would mostly report follow-up errors.
	failed := func() bool { return len(c.errs.Errs) > 0 }
	for _, m := range mods {
		if m.Std {
			c.std[m.Name] = m
		}
	}
	// Captured variables that are also assigned go into cells (see closures.go), before anything is checked.
	ncell := 0
	for _, m := range mods {
		for _, fn := range m.File.Funcs {
			boxCaptured(fn, &ncell)
		}
	}
	// Declaring happens in two rounds: first the names of all modules (imports and types), then fields, functions and
	// methods. That way the order of the modules does not matter.
	for _, m := range mods {
		c.enter(m)
		c.try(func() { c.declareNames(m.File) })
	}
	if failed() {
		return nil, nil
	}
	for _, m := range mods {
		c.enter(m)
		c.try(func() { c.declare(m.File) })
	}
	if failed() {
		return nil, nil
	}
	c.initText(mods[len(mods)-1])
	// Evaluate all constants (also unused ones, so their errors are reported).
	for _, m := range mods {
		for _, d := range m.File.Consts {
			c.try(func() { c.topConst(m, d) })
		}
	}
	for _, m := range mods {
		c.enter(m)
		for _, fn := range m.File.Funcs[:len(m.File.Funcs):len(m.File.Funcs)] {
			if !fn.Extern && fn.TypeArgs == nil && fn.Const == nil { // a constant's function was checked with it
				c.enter(m)
				c.try(func() { c.funcBody(fn) })
			}
		}
	}
	c.instancePhases(mods)
	if failed() {
		return nil, nil
	}
	c.textWarnings()
	return c.finishProgram(mods), nil
}

// enter makes m the current module: names without a module in front are the names of m.
func (c *checker) enter(m *ast.Module) {
	if m.Scope == nil {
		m.Scope = &modScope{structs: map[string]*types.StructInfo{}, funcs: map[string]*ast.FuncDecl{}, imports: map[string]*ast.Module{},
			consts: map[string]*ast.ConstDecl{}}
	}
	sc := m.Scope.(*modScope)
	if sc.ifaces == nil {
		sc.ifaces = map[string]*types.IfaceInfo{}
	}
	c.mod, c.structs, c.funcs, c.imports, c.consts, c.aliases, c.ifaces = m, sc.structs, sc.funcs, sc.imports, sc.consts, sc.aliases, sc.ifaces
}

// isMain: the current module is the main program.
func (c *checker) isMain() bool { return c.mod.ID == 0 }

// importedModule: is name (with no variable of that name) an imported module or a module of the
// standard library?
func (c *checker) importedModule(e ast.Expr) *ast.Module {
	id, ok := e.(*ast.Ident)
	if !ok || c.lookup(id.Name) != nil {
		return nil
	}
	return c.moduleNamed(id.Name)
}

// moduleNamed: the module known by this name in the current module: an import, otherwise a module of the standard library.
func (c *checker) moduleNamed(name string) *ast.Module {
	if m := c.imports[name]; m != nil {
		return m
	}
	return c.std[name]
}

// checkFreeName: a type or function must not have the name of a module (an import or one of the standard library).
func (c *checker) checkFreeName(pos diag.Pos, name string) {
	if c.imports[name] != nil {
		c.fail(pos, "'%s' is already the name of an imported module", name)
	}
	if c.std[name] != nil {
		c.fail(pos, "'%s' is the name of a module of the standard library; choose another name", name)
	}
}

func scopeOf(m *ast.Module) *modScope { return m.Scope.(*modScope) }

func (c *checker) fail(pos diag.Pos, format string, args ...any) {
	panic(diag.Errorf(pos, format, args...))
}

// ---------- Declarations ----------

// declareNames registers the imports and the type names of a module (the first round).
func (c *checker) declareNames(f *ast.File) {
	c.collectGenerics(f)
	for _, imp := range f.Imports {
		c.try(func() {
			dep := c.mod.Deps[imp]
			name := imp.Alias
			if name == "" {
				name = dep.Name
			}
			if reserved[name] {
				c.fail(imp.Pos, "'%s' is a reserved name; give the module another name: import x \"%s\"", name, imp.Path)
			}
			if c.imports[name] != nil {
				c.fail(imp.Pos, "there is already a module named '%s'; give this one another name: import x \"%s\"", name, imp.Path)
			}
			if s := c.std[name]; s != nil && s != dep {
				c.fail(imp.Pos, "'%s' is the name of a module of the standard library; choose another name", name)
			}
			c.imports[name] = dep
		})
	}
	for _, s := range f.Structs {
		c.try(func() {
			if reserved[s.Name] {
				c.fail(s.Pos, "'%s' is a reserved name", s.Name)
			}
			if c.structs[s.Name] != nil {
				c.fail(s.Pos, "type '%s' is already declared", s.Name)
			}
			c.checkFreeName(s.Pos, s.Name)
			s.Info = types.NewStruct(s.Name)
			s.Info.Private, s.Info.Pos = s.Private, s.NamePos
			// Known before any field is resolved: a struct, Option or primitive declared earlier in the file can
			// have a field of this primitive (Option<P> is then a value with a C type of its own, not a reference).
			s.Info.Primitive = s.Primitive
			if !c.isMain() {
				s.Info.Module, s.Info.Prefix = c.mod.Name, c.mod.CPrefix()
			}
			c.structs[s.Name] = s.Info
		})
	}
	for _, d := range f.Ifaces {
		c.try(func() {
			if reserved[d.Name] {
				c.fail(d.Pos, "'%s' is a reserved name", d.Name)
			}
			if c.structs[d.Name] != nil || c.ifaces[d.Name] != nil {
				c.fail(d.Pos, "type '%s' is already declared", d.Name)
			}
			c.checkFreeName(d.Pos, d.Name)
			d.Info = types.NewIface(d.Name)
			d.Info.Private, d.Info.Pos = d.Private, d.NamePos
			if !c.isMain() {
				d.Info.Module, d.Info.Prefix = c.mod.Name, c.mod.CPrefix()
			}
			c.ifaces[d.Name] = d.Info
			if d.Terms != nil {
				c.declareUnion(d)
			}
		})
	}
	for _, d := range f.Consts {
		c.try(func() {
			if reserved[d.Name] {
				c.fail(d.Pos, "'%s' is a reserved name", d.Name)
			}
			if c.consts[d.Name] != nil {
				c.fail(d.Pos, "constant '%s' is already declared", d.Name)
			}
			if c.structs[d.Name] != nil || c.ifaces[d.Name] != nil {
				c.fail(d.Pos, "'%s' is already a type", d.Name)
			}
			c.checkFreeName(d.Pos, d.Name)
			d.Module = c.mod
			c.consts[d.Name] = d
		})
	}
}

// declare does the second round: fields, functions and methods (all type names of all modules are known now).
func (c *checker) declare(f *ast.File) {
	for _, ext := range f.Externs {
		c.try(func() { c.checkExtern(ext) })
	}
	// Field types only after all structs are registered, so they may refer to each other (and to themselves).
	for _, s := range f.Structs {
		c.try(func() {
			c.declareFields(s)
			c.refStruct(s.NamePos, s.Name, s.Info)
		})
	}
	c.checkDefaultCycles(f)

	for _, d := range f.Ifaces {
		c.try(func() {
			c.declareIface(d)
		})
	}
	for _, fn := range f.Funcs {
		c.try(func() {
			fn.Module = c.mod
			if fn.Extern && fn.Foreign == nil && (!c.mod.Std || fn.Method) { // without a body: only for functions of the standard library written in C
				c.fail(fn.Pos, "function %s has no body: write { ... } after the parameters and the result type", fn.Name)
			}
			if fn.Method {
				c.declareMethod(fn)
			} else {
				if reserved[fn.Name] {
					c.fail(fn.Pos, "'%s' is a reserved name", fn.Name)
				}
				if c.funcs[fn.Name] != nil {
					c.fail(fn.Pos, "function '%s' is already declared", fn.Name)
				}
				if c.structs[fn.Name] != nil || c.ifaces[fn.Name] != nil {
					c.fail(fn.Pos, "'%s' is already a type", fn.Name)
				}
				if c.consts[fn.Name] != nil {
					c.fail(fn.Pos, "'%s' is already a constant", fn.Name)
				}
				c.checkFreeName(fn.Pos, fn.Name)
				if fn.Name == "main" && !c.isMain() {
					c.fail(fn.Pos, "main belongs in the main program, not in module %s", c.mod.Name)
				}
				c.funcs[fn.Name] = fn
				switch {
				case fn.Foreign != nil: // a C function: called through a wrapper that converts the values (see codegen)
					fn.CName = "cgr_c_" + c.mod.CPrefix() + fn.Name
				case fn.Extern: // implemented in the runtime
					fn.CName = "cgr_ext_" + strings.ReplaceAll(c.mod.Path, "/", "_") + "_" + fn.Name
					// A function that can wait (other coroutines run meanwhile) counts as impure, like a channel operation.
					fn.Impure = blockingExterns[c.mod.Path+"."+fn.Name]
				case c.isMain():
					fn.CName = "cgr_fn_" + fn.Name
				default:
					fn.CName = "cgr_fn_" + c.mod.CPrefix() + fn.Name
				}
			}
			c.declareSignature(fn)
			if fn.Foreign != nil {
				c.checkForeign(fn)
			}
			c.refFunc(fn.NamePos, fn.Name, fn)
		})
	}
	c.checkGenericNames()
	if !c.isMain() || c.library {
		return
	}
	m := c.funcs["main"]
	if m == nil {
		c.fail(diag.Pos{File: c.mod.File.Name, Line: 1, Col: 1}, "function 'main' is missing")
	}
	if len(m.Params) > 0 || m.Ret.Kind != types.Void {
		c.fail(m.Pos, "main must not have parameters or a result")
	}
}

// declareSignature resolves the types of the parameters and the result of fn.
func (c *checker) declareSignature(fn *ast.FuncDecl) {
	for _, p := range fn.Params {
		p.T = c.resolve(p.Type)
	}
	fn.Ret = types.TVoid
	if fn.Result != nil {
		fn.Ret = c.resolve(fn.Result)
	}
}

// declareFields resolves the field types of struct s.
func (c *checker) declareFields(s *ast.StructDecl) {
	if s.Primitive {
		c.declarePrimitive(s)
		return
	}
	if s.Handle != nil { // one hidden field: the C pointer (0 = closed or empty)
		s.Info.Handle = &types.HandleInfo{CType: s.Handle.CType, Free: s.Handle.Free}
		s.Info.Fields = []*types.Field{{Pos: s.NamePos, Name: "#p", Type: types.TInt, CName: "f_p", HeapIdx: -1}}
		return
	}
	{
		nheap := 0
		for _, fd := range s.Fields {
			if s.Info.Field(fd.Name) != nil {
				c.fail(fd.Pos, "field '%s' occurs twice in %s", fd.Name, s.Info.Display())
			}
			ft := c.resolve(fd.Type)
			idx := -1
			if ft.IsHeap() {
				idx = nheap
				nheap++
				if nheap > 255 {
					c.fail(fd.Pos, "%s has too many reference fields (at most 255)", s.Info.Display())
				}
			}
			fl := &types.Field{Pos: fd.Pos, Name: fd.Name, Type: ft, CName: "f_" + fd.Name, HeapIdx: idx}
			s.Info.Fields = append(s.Info.Fields, fl)
			if s.Enum == nil {
				c.refField(fd.Pos, fl, s.Info.Type)
			}
		}
	}
	if s.Enum != nil {
		s.Info.Variants = []*types.Variant{}
		for tag, v := range s.Enum {
			tv := &types.Variant{Pos: v.Pos, Name: v.Name, Tag: tag, Wrapped: v.Wrapped}
			for i, p := range v.Params {
				fl := s.Info.Field(v.Fields[i])
				t := fl.Type
				if v.Wrapped[i] {
					t = t.Elem
				}
				tv.Params = append(tv.Params, p.Name)
				tv.Types = append(tv.Types, t)
				tv.Fields = append(tv.Fields, fl)
			}
			s.Info.Variants = append(s.Info.Variants, tv)
			c.ref(v.Pos, v.Name, v.Pos, "variant", s.Info.Display()+"."+variantSig(tv))
		}
	}
}

// variantSig: Circle(r float).
func variantSig(v *types.Variant) string {
	if len(v.Params) == 0 {
		return v.Name
	}
	var ps []string
	for i, p := range v.Params {
		ps = append(ps, p+" "+v.Types[i].String())
	}
	return v.Name + "(" + strings.Join(ps, ", ") + ")"
}

// declareMethod registers a method with its struct. A method must not have the name of a field of that struct;
// the same name on another type, or as an ordinary function, is fine. The C name contains the length of the struct
// name, so P_a.b and P.a_b do not clash.
func (c *checker) declareMethod(fn *ast.FuncDecl) {
	recv := fn.Params[0]
	rt := c.resolve(recv.Type)
	if rt.Kind != types.Struct {
		c.fail(recv.Pos, "a method belongs to a struct; %s is not a struct", rt)
	}
	si := rt.Struct
	if si.MapKey != nil && !c.mod.Map {
		c.fail(recv.Pos, "you cannot define methods on a map")
	}
	if si.SetElem != nil && !c.mod.Map {
		c.fail(recv.Pos, "you cannot define methods on a set")
	}
	if recv.Type.Module != "" || si.Prefix != c.structPrefix() {
		c.fail(recv.Pos, "a method can only be defined on a struct of the same module (%s comes from another module)", rt)
	}
	if si.Field(fn.Name) != nil {
		c.fail(fn.Pos, "%s already has a field '%s': a method cannot have that name", si.Display(), fn.Name)
	}
	if c.methods[si] == nil {
		c.methods[si] = map[string]*ast.FuncDecl{}
	}
	if c.methods[si][fn.Name] != nil {
		c.fail(fn.Pos, "method %s.%s is already declared", si.Display(), fn.Name)
	}
	c.methods[si][fn.Name] = fn
	fn.Recv = si
	fn.CName = fmt.Sprintf("cgr_m%d_%s_%s", len(si.Prefix+si.Name), si.Prefix+si.Name, fn.Name)
}

// defaultDeps returns the structs that must be created to build the default value of a type.
// A struct contains its fields with their defaults; Option<T> is None (nothing to create); Result<T, E> is Ok(default of T).
func defaultDeps(t *types.Type) []*types.StructInfo {
	switch t.Kind {
	case types.Struct:
		return []*types.StructInfo{t.Struct}
	case types.Result:
		return defaultDeps(t.Elem)
	}
	return nil
}

// checkDefaultCycles rejects structs that contain themselves (directly or indirectly) without an Option in between:
// there would be no finite default value, while every variable gets a default right away.
func (c *checker) checkDefaultCycles(f *ast.File) {
	state := map[*types.StructInfo]int{} // 0 = not visited, 1 = busy, 2 = done
	var visit func(s *types.StructInfo, via string)
	visit = func(s *types.StructInfo, via string) {
		state[s] = 1
		for _, fld := range s.Fields {
			for _, d := range defaultDeps(fld.Type) {
				if state[d] == 1 && s.Variants != nil && strings.HasPrefix(fld.Name, "_") {
					v := s.Variants[0]
					fix := "put a placeholder variant without fields first, such as Dummy, or make the field an Option<" + d.Display() + ">"
					for _, w := range s.Variants[1:] { // a variant whose fields do not need the enum can go first instead
						self := false
						for _, ft := range w.Types {
							for _, dd := range defaultDeps(ft) {
								self = self || dd == s
							}
						}
						if !self {
							fix = "put a variant that does not contain it first (here " + w.Name + "), or a placeholder without fields such as Dummy"
							break
						}
					}
					c.fail(c.structPos(f, s), "the first variant of an enum is its default value, so its fields get default values; "+
						"%s.%s cannot contain %s (that default would be infinitely large): %s", s.Display(), v.Name, d.Display(), fix)
				}
				if state[d] == 1 && d.Primitive {
					c.fail(c.structPos(f, s), "primitive %s contains itself (through field '%s'): a primitive is stored inline, so it cannot; make it a struct", d.Display(), fld.Name)
				}
				if state[d] == 1 {
					c.fail(c.structPos(f, s), "type %s contains itself through field '%s' without an Option: its default value would be infinitely large; "+
						"make the field an Option<%s>", d.Display(), fld.Name, d.Display())
				}
				if state[d] == 0 {
					visit(d, fld.Name)
				}
			}
		}
		state[s] = 2
	}
	for _, sd := range f.Structs {
		if state[sd.Info] == 0 {
			visit(sd.Info, "")
		}
	}
}

func (c *checker) structPos(f *ast.File, s *types.StructInfo) diag.Pos {
	for _, sd := range f.Structs {
		if sd.Info == s {
			return sd.Pos
		}
	}
	return diag.Pos{Line: 1, Col: 1}
}

// structPrefix is the Prefix of the structs of the current module.
func (c *checker) structPrefix() string {
	if c.isMain() {
		return ""
	}
	return c.mod.CPrefix()
}

func (c *checker) resolve(tr *ast.TypeRef) *types.Type {
	if tr.Name == Placeholder {
		if tr.Module != "" {
			if dep := c.moduleNamed(tr.Module); dep != nil {
				c.complete(c.moduleMembers(dep))
			}
		}
		c.complete(c.typeMembers())
	}
	t := c.resolve0(tr)
	if c.info != nil && (len(tr.Args) == 0 || (t.Kind == types.Struct && t.Struct.Generic != nil)) {
		c.refTypeRef(tr, t)
	}
	return t
}

func (c *checker) resolve0(tr *ast.TypeRef) *types.Type {
	if tr.Resolved != nil {
		return tr.Resolved
	}
	if tr.Name == "()" { // (int, string): a tuple
		var elems []*types.Type
		for _, a := range tr.Args {
			elems = append(elems, c.resolve(a))
		}
		return c.tupleType(tr.Pos, elems)
	}
	if g := c.genericStruct(tr.Pos, tr.Module, tr.Name); g != nil && !(tr.Module == "" && c.aliases[tr.Name] != nil) {
		if len(tr.Args) == 0 {
			c.fail(tr.Pos, "%s is generic: give the type arguments, like %s<%s>", tr.Name, tr.Name, strings.Join(g.decl.TypeParams, ", "))
		}
		var args []*types.Type
		for _, a := range tr.Args {
			args = append(args, c.resolve(a))
		}
		return c.instStruct(tr.Pos, g, args)
	}
	if tr.Module != "" { // module.Name
		if len(tr.Args) > 0 {
			c.fail(tr.Pos, "type '%s.%s' has no type arguments", tr.Module, tr.Name)
		}
		if dep := c.moduleNamed(tr.Module); dep != nil {
			if i := scopeOf(dep).ifaces[tr.Name]; i != nil {
				if i.Private {
					c.fail(tr.Pos, "type %s.%s is private: it can only be used in module %s", tr.Module, tr.Name, dep.Name)
				}
				c.noUnion(tr, i)
				return i.Type
			}
		}
		return c.qualifiedStruct(tr.Pos, tr.Module, tr.Name).Type
	}
	switch tr.Name {
	case "Option":
		if len(tr.Args) != 1 {
			c.fail(tr.Pos, "Option has exactly one type argument: Option<T>")
		}
		elem := c.resolve(tr.Args[0])
		if elem.Kind == types.Option {
			c.fail(tr.Pos, "Option<%s> is not supported (an Option cannot hold an Option)", elem)
		}
		return types.NewOption(elem)
	case "Result":
		if len(tr.Args) != 2 {
			c.fail(tr.Pos, "Result has exactly two type arguments: Result<T, E>")
		}
		return types.NewResult(c.resolve(tr.Args[0]), c.resolve(tr.Args[1]))
	case "[]":
		return types.NewArray(c.resolve(tr.Args[0]))
	case "chan":
		elem := c.resolve(tr.Args[0])
		if !types.HasDefault(elem) {
			c.fail(tr.Pos, "chan %s is not possible: <-c on a closed channel gives the default value, and %s has none; use chan Option<%s>", elem, elem, elem)
		}
		return types.NewChan(elem)
	case "func":
		var ps []*types.Type
		for _, a := range tr.Args {
			ps = append(ps, c.resolve(a))
		}
		ret := types.TVoid
		if tr.Ret != nil {
			ret = c.resolve(tr.Ret)
		}
		return types.NewFunc(ps, ret)
	case "map":
		if len(tr.Args) != 2 {
			c.fail(tr.Pos, "map has exactly two type arguments: map<K, V>")
		}
		return c.mapType(tr.Pos, c.resolve(tr.Args[0]), c.resolve(tr.Args[1]))
	case "set":
		if len(tr.Args) != 1 {
			c.fail(tr.Pos, "set has exactly one type argument: set<T>")
		}
		return c.setType(tr.Pos, c.resolve(tr.Args[0]))
	case "link":
		elem := c.resolve(tr.Args[0])
		if !types.HasDefault(elem) {
			c.fail(tr.Pos, "link %s is not possible: <-l on a closed link gives the default value, and %s has none; use link Option<%s>", elem, elem, elem)
		}
		if why := c.notSendable(elem); why != "" {
			c.fail(tr.Pos, "link %s is not possible: a value sent over a link is copied to another worker, and %s", elem, why)
		}
		return types.NewLink(elem)
	}
	if len(tr.Args) > 0 {
		c.fail(tr.Pos, "type '%s' has no type arguments", tr.Name)
	}
	if t := c.aliases[tr.Name]; t != nil { // K and V in the map template
		return t
	}
	switch tr.Name {
	case "bool":
		return types.TBool
	case "int":
		return types.TInt
	case "byte":
		return types.TByte
	case "uint":
		return types.TUint
	case "float":
		return types.TFloat
	case "char":
		return types.TChar
	case "string":
		return types.TString
	}
	if s := c.structs[tr.Name]; s != nil {
		return s.Type
	}
	if i := c.ifaces[tr.Name]; i != nil {
		c.noUnion(tr, i)
		return i.Type
	}
	if _, ok := builtinCons[tr.Name]; ok {
		c.fail(tr.Pos, "%s is a constraint: it can only be used for a type parameter, as in func f<T: %s>(x T)", tr.Name, tr.Name)
	}
	c.fail(tr.Pos, "unknown type '%s'", tr.Name)
	return nil
}

// assignTarget checks the left side of an assignment and returns its type.
func (c *checker) assignTarget(lhs ast.Expr) *types.Type {
	switch lhs.(type) {
	case *ast.Ident, *ast.Selector, *ast.Index:
	default:
		c.fail(lhs.Position(), "this cannot be assigned to")
	}
	lt := c.value(lhs)
	c.tupleFrozen(lhs)
	if ix, ok := lhs.(*ast.Index); ok && ix.MapAt != nil { // m[k] = v and m[k] op= v
		ix.MapSet = c.methods[ix.X.Type().Struct]["set"]
		c.fn.Calls = append(c.fn.Calls, ix.MapSet)
	}
	if ix, ok := lhs.(*ast.Index); ok && ix.X.Type().Kind == types.String {
		c.fail(lhs.Position(), "a string is immutable: s[i] = c is not possible; make a new string (for example with +)")
	}
	switch l := lhs.(type) {
	case *ast.Ident:
		if l.Lit != nil {
			c.fail(l.Pos, "'%s' is a constant and cannot change", l.Name)
		}
		if l.Var == nil { // a function (f = g): its name is not a variable
			c.fail(l.Pos, "'%s' is a function, not a variable: it cannot be assigned to", l.Name)
		}
		l.Var.Assigned = true
	case *ast.Selector:
		if l.Lit != nil {
			c.fail(l.Pos, "%s.%s is a constant and cannot change", l.X.(*ast.Ident).Name, l.Name)
		}
	}
	c.noChange(lhs)
	if sel, ok := lhs.(*ast.Selector); ok && sel.X.Type().IsPrimitive() && !c.addressable(sel.X) {
		c.fail(lhs.Position(), "%s is a primitive, a value: this changes a copy that is thrown away; assign a new %s instead", sel.X.Type(), sel.X.Type())
	}
	if sel, ok := lhs.(*ast.Selector); ok && sel.Field.Type.IsHeap() {
		c.fn.Impure = true // overwrites a reference field
	}
	if ix, ok := lhs.(*ast.Index); ok && ix.Type().IsHeap() {
		c.fn.Impure = true // overwrites a reference in an array
	}
	return lt
}

// noUnion refuses a constraint interface as a type.
func (c *checker) noUnion(tr *ast.TypeRef, i *types.IfaceInfo) {
	if i.Union && !c.allowUnion {
		c.fail(tr.Pos, "%s is a constraint (it lists types): it can only be used for a type parameter, as in func f<T: %s>(x T)", tr.Text(), tr.Text())
	}
}

// qualifiedStruct looks up the struct name in the imported module mod (for mod.Name as a type or struct literal).
func (c *checker) qualifiedStruct(pos diag.Pos, mod, name string) *types.StructInfo {
	dep := c.moduleNamed(mod)
	if dep == nil {
		c.fail(pos, "unknown module '%s' (forgot to import it?)", mod)
	}
	si := scopeOf(dep).structs[name]
	if si == nil {
		c.fail(pos, "module %s has no type '%s'", mod, name)
	}
	if si.Private {
		c.fail(pos, "type %s.%s is private: it can only be used in module %s", mod, name, dep.Name)
	}
	return si
}

// ---------- Scopes ----------

func (c *checker) push() { c.scopes = append(c.scopes, map[string]*ast.Var{}) }
func (c *checker) pop()  { c.scopes = c.scopes[:len(c.scopes)-1] }

func (c *checker) declareVar(pos diag.Pos, name string, t *types.Type) *ast.Var {
	top := c.scopes[len(c.scopes)-1]
	if top[name] != nil && name != "_" { // (_ may come back: x, _ := a and then y, _ := b, or _, _, z := t)
		c.fail(pos, "'%s' is already declared in this block", name)
	}
	c.noShadow(pos, name)
	// hidden variables (of a range loop) start with #; that cannot be part of a C name
	v := &ast.Var{Pos: pos, Name: name, Type: t, CName: fmt.Sprintf("v_%s_%d", strings.ReplaceAll(name, "#", "_h"), c.nvar)}
	c.nvar++
	top[name] = v
	c.refVar(pos, name, v)
	return v
}

// noShadow: a name may not hide a variable or constant of an outer block of the same function (closures included),
// as total := total + x in a loop, which makes a new total instead of changing the outer one. Names at the top of a
// module may be hidden; so may _ and the hidden names (#...) of the compiler.
func (c *checker) noShadow(pos diag.Pos, name string) {
	if name == "_" || strings.HasPrefix(name, "#") {
		return
	}
	for i := len(c.scopes) - 2; i >= 0; i-- {
		if v := c.scopes[i][name]; v != nil {
			where := ""
			if v.Pos.Line > 0 {
				where = fmt.Sprintf(" at line %d", v.Pos.Line)
				if v.Pos.File != pos.File && v.Pos.File != "" {
					where = fmt.Sprintf(" at %s:%d", v.Pos.File, v.Pos.Line)
				}
			}
			c.fail(pos, "'%s' is already declared%s; use = to change it, or choose another name", name, where)
		}
	}
}

func (c *checker) lookup(name string) *ast.Var {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if v := c.scopes[i][name]; v != nil {
			if v.Type == nil && v.Const == nil { // its declaration had an error (see stmtSafe)
				panic(silent{})
			}
			return c.capture(v, i)
		}
	}
	return nil
}

// ---------- Functions and statements ----------

func (c *checker) funcBody(fn *ast.FuncDecl) {
	// the C names of the variables count within the function, so they do not depend on the rest of the program
	nvar := c.nvar
	c.nvar = 0
	defer func() { c.nvar = nvar }()
	if c.trace != nil {
		c.traceBegin("func", fn.Display(), fn.Pos)
		defer c.traceEnd()
	}
	c.fn = fn
	c.scopes = nil
	c.push()
	for _, p := range fn.Params {
		p.Var = c.declareVar(p.Pos, p.Name, p.T)
	}
	c.block(fn.Body)
	if fn.Ret.Kind != types.Void && !terminates(fn.Body) {
		c.fail(fn.Body.Pos, "function '%s' is missing a return at the end", fn.Display())
	}
	c.pop()
}

// terminates follows the Go rule for a "terminating statement".
func terminates(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.Return:
		return true
	case *ast.ExprStmt: // panic(...)
		call, ok := s.X.(*ast.Call)
		return ok && call.Builtin == "panic"
	case *ast.Block:
		return len(s.Stmts) > 0 && terminates(s.Stmts[len(s.Stmts)-1])
	case *ast.If:
		return s.Else != nil && terminates(s.Then) && terminates(s.Else)
	case *ast.For:
		return s.Cond == nil && !hasBreak(s.Body)
	case *ast.SelectStmt:
		// terminating if every branch terminates (an empty select waits forever); break belongs to the enclosing loop
		for _, cl := range s.Clauses {
			if len(cl.Body) == 0 || !terminates(cl.Body[len(cl.Body)-1]) {
				return false
			}
		}
		return true
	case *ast.Switch:
		// terminating if the switch is complete (pattern matching, default, or a bool with both values) and every branch terminates
		hasDefault := false
		for _, cc := range s.Clauses {
			if cc.Default {
				hasDefault = true
			}
		}
		if s.Let == ast.LetElseForm || s.Let == ast.LetReturn {
			// x := e else { ... }: the else block must leave anyway (checked in switchStmt), so only what follows counts
			body := s.Clauses[0].Body
			return len(body) > 0 && terminates(body[len(body)-1])
		}
		exhaustive := s.Pattern || hasDefault
		if !exhaustive && s.Tag.Type() != nil && s.Tag.Type().Kind == types.Bool {
			seen := map[bool]bool{}
			for _, cc := range s.Clauses {
				for _, e := range cc.Exprs {
					if b, ok := e.(*ast.BoolLit); ok {
						seen[b.Value] = true
					}
				}
			}
			exhaustive = seen[true] && seen[false]
		}
		if !exhaustive {
			return false
		}
		for _, cc := range s.Clauses {
			if len(cc.Body) == 0 || !terminates(cc.Body[len(cc.Body)-1]) {
				return false
			}
		}
		return true
	}
	return false
}

// hasBreak: does s contain a break that leaves the enclosing loop (breaks in nested loops do not count)?
func hasBreak(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.Break:
		return true
	case *ast.Block:
		for _, x := range s.Stmts {
			if hasBreak(x) {
				return true
			}
		}
	case *ast.If:
		return hasBreak(s.Then) || (s.Else != nil && hasBreak(s.Else))
	case *ast.SelectStmt:
		// as with switch, a break in a select leaves the enclosing loop
		for _, cl := range s.Clauses {
			for _, x := range cl.Body {
				if hasBreak(x) {
					return true
				}
			}
		}
	case *ast.Switch:
		// a break in a switch leaves the enclosing loop (as in Rust), not the switch
		for _, cc := range s.Clauses {
			for _, x := range cc.Body {
				if hasBreak(x) {
					return true
				}
			}
		}
	}
	return false
}

func (c *checker) block(b *ast.Block) {
	c.push()
	for _, s := range b.Stmts {
		c.stmtSafe(s)
	}
	c.pop()
}

func (c *checker) stmt(s ast.Stmt) {
	switch s := s.(type) {
	case *ast.Block:
		c.block(s)

	case *ast.VarDecl:
		var t *types.Type
		if s.Type != nil {
			t = c.resolve(s.Type)
		}
		if s.Init != nil {
			var it *types.Type
			if t != nil {
				it = c.valueTo(s.Init, t)
			} else {
				it = c.value(s.Init)
			}
			if t == nil {
				if it.Kind == types.UntypedInt {
					t = types.TInt
				} else {
					t = it
				}
			} else {
				c.assignable(t, it, s.Init)
			}
		}
		if s.Init == nil && !types.HasDefault(t) {
			c.fail(s.Pos, "%s has no default value (%s); give it a value: var %s %s = ..., or use Option<%s>", s.Name, noDefaultWhy(t), s.Name, t, t)
		}
		if s.Cap != nil {
			if s.Init != nil {
				c.fail(s.Cap.Position(), "an expected size cannot be combined with an initial value: write `var %s %s(n)` without `= ...`", s.Name, t)
			}
			c.index(s.Cap)
		}
		// Declare only after the initializer: `x := x + 1` refers to the outer x.
		s.Var = c.declareVar(s.Pos, s.Name, t)

	case *ast.ConstStmt:
		for _, d := range s.Decls {
			c.localConst(d)
		}

	case *ast.Seq:
		for _, x := range s.Stmts {
			c.stmt(x)
		}

	case *ast.MultiAssign:
		// first all targets and values (each value with the type of its target as a hint), then one Assign per target
		var lts []*types.Type
		for _, l := range s.LHS {
			lts = append(lts, c.assignTarget(l))
		}
		s.Assigns = nil
		for i, r := range s.RHS {
			c.assignable(lts[i], c.valueTo(r, lts[i]), r)
			s.Assigns = append(s.Assigns, &ast.Assign{StmtBase: ast.StmtBase{Pos: s.LHS[i].Position()}, LHS: s.LHS[i], RHS: r})
		}

	case *ast.Assign:
		lt := c.assignTarget(s.LHS)
		rt := c.valueTo(s.RHS, lt)
		if s.Op != lexer.EOF && c.hasOperators(lt) { // a += b: a = a.add(b) (see bigops.go)
			b := &ast.Binary{Base: ast.Base{Pos: s.Pos}, Op: s.Op, X: s.LHS, Y: s.RHS}
			if _, ok := opMethods[s.Op]; !ok {
				c.fail(s.Pos, "operator %s= is not defined on %s", s.Op, lt)
			}
			t, _ := c.opBinary(b, lt, rt)
			b.SetType(t)
			if t != lt {
				c.fail(s.Pos, "cannot assign %s %s= %s: %s.%s gives %s, not %s", lt, s.Op, rt, lt, opMethods[s.Op], t, lt)
			}
			s.RHS, s.Op = b, lexer.EOF
			return
		}
		if s.Op != lexer.EOF {
			// x op= e : x must be an integer and x op e must produce the type of x again
			if t := c.binop(s.Pos, s.Op, s.LHS, s.RHS, lt, rt); t != lt {
				c.fail(s.Pos, "cannot assign %s %s= %s", lt, s.Op, rt)
			}
			return
		}
		c.assignable(lt, rt, s.RHS)

	case *ast.If:
		c.push()
		if s.Init != nil {
			c.stmt(s.Init)
		}
		c.condition(s.Cond, "if")
		c.block(s.Then)
		if s.Else != nil {
			c.stmt(s.Else)
		}
		c.pop()

	case *ast.For:
		c.push()
		if s.Init != nil {
			c.stmt(s.Init)
		}
		if s.Cond != nil {
			c.condition(s.Cond, "for")
		}
		if s.Post != nil {
			if _, ok := s.Post.(*ast.Seq); ok {
				c.fail(s.Post.Position(), "the post statement of a for loop cannot be a declaration")
			}
			if _, ok := s.Post.(*ast.VarDecl); ok {
				c.fail(s.Post.Position(), "the post statement of a for loop cannot be a declaration")
			}
			c.stmt(s.Post)
		}
		c.loops++
		c.block(s.Body)
		c.loops--
		c.pop()

	case *ast.Break:
		if c.loops == 0 {
			c.fail(s.Pos, "'break' outside a for loop")
		}

	case *ast.Continue:
		if c.loops == 0 {
			c.fail(s.Pos, "'continue' outside a for loop")
		}

	case *ast.ExprStmt:
		if u, ok := s.X.(*ast.Unary); ok && u.Op == lexer.ARROW {
			c.value(u) // <-c as a statement: receive and discard the value
			return
		}
		if q, ok := s.X.(*ast.Question); ok {
			if _, ok := q.X.(*ast.Call); ok {
				c.value(q) // f()? as a statement: return on an error, discard the value
				return
			}
		}
		call, ok := s.X.(*ast.Call)
		if !ok {
			c.fail(s.Pos, "expression is not used")
		}
		c.expr(call)

	case *ast.Send:
		ct := c.value(s.Chan)
		if !ct.IsChanLike() {
			c.fail(s.Pos, "sending with <- only works on a channel or link, not on %s", ct)
		}
		c.assignable(ct.Elem, c.valueTo(s.Value, ct.Elem), s.Value)
		c.fn.Impure = true // can wait: other coroutines run meanwhile

	case *ast.SelectStmt:
		c.selectStmt(s)

	case *ast.DeferStmt:
		c.expr(s.Call)
		if s.Call.Value { // defer f(x) with a function value (or a literal): through a helper function
			c.valueStarter(s.Call, false)
		}
		switch b := s.Call.Builtin; {
		case b == "" && s.Call.Func != nil: // a function or method of the program
		case b == "print" || b == "println" || b == "close":
		default:
			c.fail(s.Pos, "defer works with a function or method of the program, print/println or x.close(), not with %s", s.Call.Builtin)
		}
		c.fn.HasDefer = true

	case *ast.RunStmt:
		c.runStmt(s, false)

	case *ast.Return:
		s.Func = c.fn
		if c.fn.Ret.Kind == types.Void {
			if s.X != nil {
				c.fail(s.Pos, "too many return values: '%s' has no result", c.fn.Display())
			}
			return
		}
		if s.X == nil {
			c.fail(s.Pos, "return value of type %s is missing", c.fn.Ret)
		}
		c.assignable(c.fn.Ret, c.valueTo(s.X, c.fn.Ret), s.X)

	case *ast.Switch:
		c.switchStmt(s)

	case *ast.RangeFor:
		c.rangeFor(s)
	}
}

// rangeChan: `for v := range c { body }` receives until the channel is closed and empty:
//
//	{
//		#rx := c
//		for {
//			#ok := false
//			v := #rx.#recv(#ok)      // waits; #ok = false if the channel is closed
//			if !#ok { break }
//			{ body }
//		}
//	}
//
// (c.push() and the declaration of #rx have been done by rangeFor.)
func (c *checker) rangeChan(s *ast.RangeFor, rx *ast.VarDecl) {
	pos := s.Pos
	b := func() ast.Base { return ast.Base{Pos: pos} }
	sb := func() ast.StmtBase { return ast.StmtBase{Pos: pos} }
	id := func(n string) *ast.Ident { return &ast.Ident{Base: b(), Name: n} }
	if s.Val != "" {
		c.fail(s.ValPos, "range over a channel gives one value: for v := range c")
	}
	name := s.Key
	if name == "_" {
		name = "#rv"
	}
	body := &ast.Block{StmtBase: sb(), Stmts: []ast.Stmt{
		&ast.VarDecl{StmtBase: sb(), Name: "#ok", Init: &ast.BoolLit{Base: b(), Value: false}},
		&ast.VarDecl{StmtBase: ast.StmtBase{Pos: s.KeyPos}, Name: name,
			Init: &ast.Call{Base: b(), Fun: &ast.Selector{Base: b(), X: id("#rx"), Name: "#recv"}, Args: []ast.Expr{id("#ok")}}},
		&ast.If{StmtBase: sb(), Cond: &ast.Unary{Base: b(), Op: lexer.NOT, X: id("#ok")},
			Then: &ast.Block{StmtBase: sb(), Stmts: []ast.Stmt{&ast.Break{StmtBase: sb()}}}},
		s.Body,
	}}
	loop := &ast.For{StmtBase: sb(), Body: body}
	c.stmt(loop)
	c.pop()
	s.Lowered = &ast.Block{StmtBase: sb(), Stmts: []ast.Stmt{rx, loop}}
}

// rangeFor checks `for i, c := range x { body }` and lowers it into (s.Lowered). With one name (`for c := range x`)
// that is the value, like `for _, c := range x`:
//
//	{
//		#rx := x                         // evaluate x once and keep it rooted, even if the body assigns x again
//		#rn := len(#rx)                  // the length at the start (as in Go)
//		for #ri := 0; #ri < #rn; #ri += 1 {
//			i := #ri                     // new variables in every iteration
//			c := #rx[#ri]                // a char for a string, an element for an array
//			{ body }
//		}
//	}
//
// For a string, #rx[#ri] is fast for consecutive indexes: the runtime remembers where the previous index was.
func (c *checker) rangeFor(s *ast.RangeFor) {
	pos := s.Pos
	b := func() ast.Base { return ast.Base{Pos: pos} }
	sb := func() ast.StmtBase { return ast.StmtBase{Pos: pos} }
	id := func(n string) *ast.Ident { return &ast.Ident{Base: b(), Name: n} }
	c.push()
	rx := &ast.VarDecl{StmtBase: sb(), Name: "#rx", Init: s.X}
	c.stmt(rx)
	xt := rx.Var.Type
	if xt.IsChanLike() {
		c.rangeChan(s, rx)
		return
	}
	if s.Val == "" { // one name: the values (characters, elements, values of a map)
		s.Key, s.Val, s.ValPos = "_", s.Key, s.KeyPos
	}
	if xt.IsMap() {
		c.rangeMap(s, rx)
		return
	}
	if xt.IsSet() {
		c.rangeSet(s, rx)
		return
	}
	if xt.Kind != types.String && xt.Kind != types.Array {
		if next, it := c.iterator(xt); next != nil || it != nil {
			c.rangeIter(s, rx, xt)
			return
		}
		c.fail(s.X.Position(), "range works on a string, array, map, channel or link, or on a value with a method next() Option<T> "+
			"or iter() (an iterator), or a func() Option<T>; not on %s", xt)
	}
	if s.Key != "_" && s.Key == s.Val {
		c.fail(s.ValPos, "'%s' is already declared in this block", s.Val)
	}
	rn := &ast.VarDecl{StmtBase: sb(), Name: "#rn", Init: &ast.Call{Base: b(), Fun: &ast.Selector{Base: b(), X: id("#rx"), Name: "len"}}}
	body := &ast.Block{StmtBase: sb()}
	if s.Key != "_" {
		body.Stmts = append(body.Stmts, &ast.VarDecl{StmtBase: ast.StmtBase{Pos: s.KeyPos}, Name: s.Key, Init: id("#ri")})
	}
	if s.Val != "" && s.Val != "_" {
		body.Stmts = append(body.Stmts, &ast.VarDecl{StmtBase: ast.StmtBase{Pos: s.ValPos}, Name: s.Val,
			Init: &ast.Index{Base: b(), X: id("#rx"), Index: id("#ri")}})
	}
	body.Stmts = append(body.Stmts, s.Body)
	loop := &ast.For{StmtBase: sb(),
		Init: &ast.VarDecl{StmtBase: sb(), Name: "#ri", Init: &ast.IntLit{Base: b(), Value: 0}},
		Cond: &ast.Binary{Base: b(), Op: lexer.LSS, X: id("#ri"), Y: id("#rn")},
		Post: &ast.Assign{StmtBase: sb(), LHS: id("#ri"), RHS: &ast.IntLit{Base: b(), Value: 1}, Op: lexer.ADD},
		Body: body}
	c.stmt(rn)
	c.stmt(loop)
	c.pop()
	s.Lowered = &ast.Block{StmtBase: sb(), Stmts: []ast.Stmt{rx, rn, loop}}
}

// runStmt checks run f(x) and worker f(x) (with keep: used as a value, so the result of f matters).
func (c *checker) runStmt(s *ast.RunStmt, keep bool) {
	kw := "run"
	if s.Worker {
		kw = "worker"
	}
	c.expr(s.Call)
	if s.Call.Value { // run f(x) with a function value (or a literal): through a helper function
		c.valueStarter(s.Call, keep)
	}
	if s.Call.Func == nil || s.Call.Builtin != "" {
		c.fail(s.Pos, "%s works with a function or method of the program, not with a builtin", kw)
	}
	if s.Worker { // the arguments (also the receiver) are copied to the heap of the new worker
		for i, p := range s.Call.Func.Params {
			if why := c.notSendable(p.T); why != "" {
				c.fail(s.Call.Args[i].Position(), "this argument cannot go to a worker: it is copied, and %s; use a link", why)
			}
		}
	}
}

// runExpr: done := run f(x) (a chan Result<R, string>) or worker f(x) (a link): it receives Ok(the result of f), Ok(true)
// when f has none, or Err(the message of its panic).
func (c *checker) runExpr(e *ast.RunExpr) *types.Type {
	c.runStmt(&ast.RunStmt{StmtBase: ast.StmtBase{Pos: e.Pos}, Call: e.Call, Worker: e.Worker}, true)
	r := e.Call.Func.Ret
	if r.Kind == types.Void {
		r = types.TBool
	}
	rt := types.NewResult(r, types.TString)
	if e.Worker {
		if why := c.notSendable(r); why != "" {
			c.fail(e.Pos, "the result of this worker cannot come back: it is copied, and %s", why)
		}
		return types.NewLink(rt)
	}
	return types.NewChan(rt)
}

// iterator: for a type that range can go over as an iterator, the type of the elements (next is the Option<T> that
// next() or the function gives); otherwise, if it has a method iter() whose result is an iterator, that type (it).
func (c *checker) iterator(t *types.Type) (next *types.Type, it *types.Type) {
	method := func(name string) (*types.Type, bool) { // the result of a method without parameters
		switch t.Kind {
		case types.Struct:
			if m := c.methods[t.Struct][name]; m != nil && len(m.Params) == 1 && (!m.Private || m.Module == c.mod) {
				return m.Ret, true
			}
		case types.Interface:
			if m := t.Iface.Method(name); m != nil && len(m.Params) == 0 {
				return m.Ret, true
			}
		}
		return nil, false
	}
	if t.Kind == types.Func && len(t.Params) == 0 && t.Ret.Kind == types.Option {
		return t.Ret, nil
	}
	if r, ok := method("next"); ok && r.Kind == types.Option {
		return r, nil
	}
	if r, ok := method("iter"); ok {
		if n, _ := c.iterator(r); n != nil {
			return nil, r
		}
	}
	return nil, nil
}

// rangeIter: `for i, x := range v` over an iterator: a value with next() Option<T> (or a func() Option<T>), or with
// iter() that gives one.
//
//	{
//		#rx := v
//		#it := #rx.iter()            // (or #rx itself)
//		#ri := 0
//		for {
//			#nx := #it.next()        // (or #it())
//			if #nx.isNone() { break }
//			x := #unwrap(#nx)
//			i := #ri                 // (with two names)
//			#ri += 1
//			{ body }
//		}
//	}
func (c *checker) rangeIter(s *ast.RangeFor, rx *ast.VarDecl, xt *types.Type) {
	pos := s.Pos
	b := func() ast.Base { return ast.Base{Pos: pos} }
	sb := func() ast.StmtBase { return ast.StmtBase{Pos: pos} }
	id := func(n string) *ast.Ident { return &ast.Ident{Base: b(), Name: n} }
	var itInit ast.Expr = id("#rx")
	itType := xt
	if _, it := c.iterator(xt); it != nil {
		itInit = &ast.Call{Base: b(), Fun: &ast.Selector{Base: b(), X: id("#rx"), Name: "iter"}}
		itType = it
	}
	var next ast.Expr = &ast.Call{Base: b(), Fun: &ast.Selector{Base: b(), X: id("#it"), Name: "next"}}
	if itType.Kind == types.Func {
		next = &ast.Call{Base: b(), Fun: id("#it")}
	}
	if s.Key != "_" && s.Key == s.Val {
		c.fail(s.ValPos, "'%s' is already declared in this block", s.Val)
	}
	body := &ast.Block{StmtBase: sb(), Stmts: []ast.Stmt{
		&ast.VarDecl{StmtBase: sb(), Name: "#nx", Init: next},
		&ast.If{StmtBase: sb(), Cond: &ast.Call{Base: b(), Fun: &ast.Selector{Base: b(), X: id("#nx"), Name: "isNone"}},
			Then: &ast.Block{StmtBase: sb(), Stmts: []ast.Stmt{&ast.Break{StmtBase: sb()}}}},
	}}
	if s.Val != "" && s.Val != "_" {
		body.Stmts = append(body.Stmts, &ast.VarDecl{StmtBase: ast.StmtBase{Pos: s.ValPos}, Name: s.Val,
			Init: &ast.Call{Base: b(), Fun: id("#unwrap"), Args: []ast.Expr{id("#nx")}}})
	}
	var stmts []ast.Stmt
	stmts = append(stmts, rx, &ast.VarDecl{StmtBase: sb(), Name: "#it", Init: itInit})
	if s.Key != "_" {
		stmts = append(stmts, &ast.VarDecl{StmtBase: sb(), Name: "#ri", Init: &ast.IntLit{Base: b(), Value: 0}})
		body.Stmts = append(body.Stmts, &ast.VarDecl{StmtBase: ast.StmtBase{Pos: s.KeyPos}, Name: s.Key, Init: id("#ri")},
			&ast.Assign{StmtBase: sb(), LHS: id("#ri"), RHS: &ast.IntLit{Base: b(), Value: 1}, Op: lexer.ADD})
	}
	body.Stmts = append(body.Stmts, s.Body)
	loop := &ast.For{StmtBase: sb(), Body: body}
	for _, st := range stmts[1:] {
		c.stmt(st)
	}
	c.stmt(loop)
	c.pop()
	stmts = append(stmts, loop)
	s.Lowered = &ast.Block{StmtBase: sb(), Stmts: stmts}
}

// ---------- Type rules ----------

func (c *checker) assignable(dst, src *types.Type, e ast.Expr) {
	switch {
	case dst == src:
		return
	case dst.Kind == types.Interface:
		c.toIface(dst.Iface, src, e)
		return
	case src.Kind == types.UntypedInt && dst.Kind == types.Int:
		return
	case src.Kind == types.UntypedInt && dst.Kind == types.Byte:
		c.checkByteConst(e)
		return
	case src.Kind == types.UntypedInt && dst.Kind == types.Uint:
		if v, ok := c.constVal(e); ok && v < 0 {
			c.fail(e.Position(), "constant %d does not fit in a uint (it is not negative)", v)
		}
		return
	case src.Kind == types.UntypedInt && dst.Kind == types.Float:
		return // an integer constant may be used as a float: `var f float = 1`, `f * 2`
	}
	if src.Kind == types.UntypedInt {
		c.fail(e.Position(), "cannot use an integer constant as %s", dst)
	}
	c.fail(e.Position(), "cannot use a value of type %s as %s", src, dst)
}

func (c *checker) checkByteConst(e ast.Expr) {
	if v, ok := c.constVal(e); ok && (v < 0 || v > 255) {
		c.fail(e.Position(), "constant %d does not fit in a byte (0..255)", v)
	}
}

func (c *checker) condition(e ast.Expr, what string) {
	c.boolScan(e)
	if t := c.value(e); t != types.TBool {
		c.fail(e.Position(), "the condition of %s must be a bool, not %s", what, t)
	}
}

// arith checks an arithmetic or ordering operation on two numbers (integers or floats) and returns the operand type.
func (c *checker) arith(pos diag.Pos, op lexer.Kind, x, y ast.Expr, lt, rt *types.Type) *types.Type {
	if op == lexer.ADD && (lt.Kind == types.String || rt.Kind == types.String) {
		// s + t, s + c and c + s make a new string
		textual := func(t *types.Type) bool { return t.Kind == types.String || t.Kind == types.Char }
		if !textual(lt) || !textual(rt) {
			c.fail(pos, "+ on a string works with a string or char, not with %s and %s", lt, rt)
		}
		return types.TString
	}
	if !lt.IsNumeric() || !rt.IsNumeric() {
		c.fail(pos, "operator %s cannot be applied to %s and %s", op, lt, rt)
	}
	if op == lexer.REM && (lt.IsFloat() || rt.IsFloat()) {
		c.fail(pos, "operator %% cannot be applied to float")
	}
	var t *types.Type
	switch {
	case lt == rt:
		t = lt
	case lt.Kind == types.UntypedInt:
		t = rt
		c.assignable(rt, lt, x)
	case rt.Kind == types.UntypedInt:
		t = lt
		c.assignable(lt, rt, y)
	default:
		c.fail(pos, "mismatched types: %s %s %s", lt, op, rt)
	}
	if op == lexer.QUO || op == lexer.REM {
		if v, ok := c.constVal(y); ok && v == 0 {
			c.fail(y.Position(), "division by constant zero")
		}
	}
	return t
}

// comparable checks == and !=.
func (c *checker) comparable(pos diag.Pos, op lexer.Kind, x, y ast.Expr, lt, rt *types.Type, bin *ast.Binary) {
	switch {
	case lt.IsNumeric() && rt.IsNumeric():
		c.arith(pos, op, x, y, lt, rt)
	case lt.Kind == types.String && rt.Kind == types.String: // the contents, not the identity
	case lt.Kind == types.Char && rt.Kind == types.Char:
	case lt == types.TBool && rt == types.TBool:
	case lt.Kind == types.Link && rt == lt:
		c.fail(pos, "links cannot be compared with %s (a link has its own handle in every worker)", op)
	case lt == rt && !lt.Info().NoEq && lt.Kind != types.Option && lt.Kind != types.Result:
		switch types.EqOf(lt) {
		case types.EqParts: // a tuple: the elements
			c.tupleEqual(bin, lt, pos)
		case types.EqContent: // structs, arrays, maps, sets, interfaces: the content (see equal.go)
			if own := c.ownMethod(lt, "equals", true, types.TBool); own != nil && own == c.fn {
				c.fail(pos, "%s inside %s.equals would call equals itself (== on %s uses it); compare the fields", op, lt, lt)
			}
			c.contentEqual(bin, lt, pos)
		case types.EqIdentity: // a channel, a handle: the same object
		case types.EqValue: // a primitive: its fields (in C), or its own equals
			if c.ownMethod(lt, "equals", true, types.TBool) != nil {
				if own := c.ownMethod(lt, "equals", true, types.TBool); own == c.fn {
					c.fail(pos, "%s inside %s.equals would call equals itself (== on %s uses it); compare the fields", op, lt, lt)
				}
				c.contentEqual(bin, lt, pos)
			}
		}
	case lt.Kind == types.Interface || rt.Kind == types.Interface: // the same type with the same content
		if !c.sameObjectKind(lt, rt) {
			c.fail(pos, "cannot compare %s and %s with %s", lt, rt, op)
		}
		it := lt
		if it.Kind != types.Interface {
			it = rt
		}
		c.contentEqual(bin, it, pos)
	case (lt.Kind == types.Option || lt.Kind == types.Result) && lt == rt:
		c.optionEqual(bin, lt, pos)
	case lt.Kind == types.Option || lt.Kind == types.Result || rt.Kind == types.Option || rt.Kind == types.Result:
		c.fail(pos, "cannot compare %s and %s with %s", lt, rt, op)
	default:
		c.fail(pos, "cannot compare %s and %s with %s", lt, rt, op)
	}
}

// finishProgram completes the checked program: the modules of the dispatchers of interfaces and of the helpers of
// function values, the impurity of every function (through the call graph), the borrowing of the bound variables of
// pattern switches, which functions are reachable from main, and the order of the constants computed at start-up. It
// gives all modules: those the checker made, then those of the program.
func (c *checker) finishProgram(mods []*ast.Module) []*ast.Module {
	var all []*ast.Module
	if d := c.finishDispatch(); d != nil {
		all = append(all, d)
	}
	if d := c.finishFuncValues(); d != nil {
		all = append(all, d)
	}
	all = append(append(all, c.inst.mods...), mods...)
	var funcs []*ast.FuncDecl
	for _, m := range all {
		funcs = append(funcs, m.File.Funcs...)
	}
	// Impurity propagates through the call graph (also with recursion).
	for changed := true; changed; {
		changed = false
		for _, fn := range funcs {
			if fn.Impure {
				continue
			}
			for _, callee := range fn.Calls {
				if callee.Impure {
					fn.Impure, changed = true, true
					break
				}
			}
		}
	}
	// Now that the purity of all functions is known, we can decide which bound variables in a switch may borrow.
	for _, fn := range funcs {
		if fn.Body != nil {
			markBorrows(fn.Body.Stmts)
		}
	}
	// Only functions reachable from main end up in the program (also from the standard library).
	var reach func(fn *ast.FuncDecl)
	reach = func(fn *ast.FuncDecl) {
		if fn.Reached {
			return
		}
		fn.Reached = true
		for _, callee := range fn.Calls {
			reach(callee)
		}
		for _, d := range fn.Consts { // read, not called: computed at start-up
			reach(d.InitFn)
		}
	}
	if m := mods[len(mods)-1].Scope.(*modScope).funcs["main"]; m != nil {
		reach(m)
	}
	mods[len(mods)-1].RuntimeConsts = c.orderConsts(all)
	return all
}

// instancePhases checks the constraints of generics (and their bodies with the types the constraints allow, see
// constraints.go), then the instances of generics and the modules the checker makes; both can create more of either.
func (c *checker) instancePhases(mods []*ast.Module) {
	// The constraints of generics, and their bodies with the types the constraints allow (see constraints.go).
	for _, m := range mods {
		c.enter(m)
		c.probeGenerics(m)
	}
	// The instances of generics and the map modules (both can create more of either).
	for i := 0; ; {
		c.checkInstances()
		if i == len(c.inst.mods) {
			if c.useMethods(mods) { // methods of generic structs that the code checked so far uses
				continue
			}
			break
		}
		for ; i < len(c.inst.mods); i++ {
			m := c.inst.mods[i]
			c.enter(m)
			for _, fn := range m.File.Funcs {
				if !fn.Extern && fn.TypeArgs == nil { // (the instances of generics are checked from the queue)
					c.try(func() { c.funcBody(fn) })
				}
			}
		}
	}
}

// ---------- Expressions ----------

// value is expr, but rejects expressions without a value.
func (c *checker) value(e ast.Expr) *types.Type {
	t := c.expr(e)
	if t.Kind == types.Void {
		c.fail(e.Position(), "expression has no value")
	}
	return t
}

// valueTo is value, with the expected type of the expression as a hint (for None, Ok and Err).
func (c *checker) valueTo(e ast.Expr, want *types.Type) *types.Type {
	c.hint = want
	return c.value(e)
}

func (c *checker) expr(e ast.Expr) *types.Type {
	hint := c.hint
	c.hint = nil // only the outermost expression gets the hint
	t := c.expr0(e, hint)
	e.SetType(t)
	if c.trace != nil {
		c.traceExpr(e, t)
	}
	return t
}

func (c *checker) expr0(e ast.Expr, hint *types.Type) *types.Type {
	switch e := e.(type) {
	case *ast.IntLit:
		if e.Unsigned {
			return types.TUint
		}
		return types.TUntypedInt
	case *ast.FloatLit:
		return types.TFloat
	case *ast.CharLit:
		return types.TChar
	case *ast.StringLit:
		c.textLit(e)
		return types.TString
	case *ast.Conv:
		markData(e.X)
		at := c.resolve(e.Target)
		xt := c.value(e.X)
		if (at != types.TBytes && at != types.NewArray(types.TChar)) || xt.Kind != types.String {
			c.fail(e.Pos, "cannot convert %s to %s (possible: []byte(s) and []char(s) of a string)", xt, at)
		}
		return at
	case *ast.BoolLit:
		return types.TBool

	case *ast.Ident:
		if e.Name == "None" {
			if hint == nil || hint.Kind != types.Option {
				c.fail(e.Pos, "cannot infer the type of None: use it where the Option type is known "+
					"(for example `var x Option<int> = None` or `return None`)")
			}
			e.Builtin = "None"
			return hint
		}
		if e.Name == Placeholder {
			c.complete(c.scopeMembers())
		}
		v := c.lookup(e.Name)
		if v == nil && e.Name == "iota" && c.inConst {
			e.Lit = &ast.IntLit{Base: ast.Base{Pos: e.Pos, T: types.TUntypedInt}, Value: c.iota}
			return types.TUntypedInt
		}
		if v == nil && c.consts[e.Name] != nil {
			v = c.topConst(c.mod, c.consts[e.Name])
		}
		if v != nil && v.Const != nil {
			e.Lit = v.Const
			c.useConst(v)
			c.refVar(e.Pos, e.Name, v)
			return v.Type
		}
		if v == nil {
			if e.Name == "iota" {
				c.fail(e.Pos, "iota only exists in a const declaration: const ( A = iota; B; C )")
			}
			if e.Name == "nil" {
				c.fail(e.Pos, "cgr has no nil: use Option<T> and None for a value that may be absent")
			}
			if fn := c.funcs[e.Name]; fn != nil { // a function as a value
				e.FuncRef = fn
				c.refFunc(e.Pos, e.Name, fn)
				return c.funcValue(fn)
			}
			if g := scopeOf(c.mod).genFuncs[e.Name]; g != nil { // a generic function as a value: the expected type binds T
				fn := c.genericValue(e.Pos, g, e.Name, hint)
				e.FuncRef = fn
				if c.fn != nil {
					c.fn.Calls = append(c.fn.Calls, fn)
				}
				return c.funcValue(fn)
			}
			if c.moduleNamed(e.Name) != nil {
				c.fail(e.Pos, "'%s' is a module, not a value: use %s.name(...) or %s.Type", e.Name, e.Name, e.Name)
			}
			if e.Name == "conv" { // (a module of the standard library before)
				c.fail(e.Pos, "%s", convGone)
			}
			c.fail(e.Pos, "unknown name '%s'", e.Name)
		}
		e.Var = v
		c.refVar(e.Pos, e.Name, v)
		return v.Type

	case *ast.Unary:
		if e.Op == lexer.NOT {
			c.boolScan(e.X)
		}
		t := c.value(e.X)
		if rt, ok := c.opUnary(e, t); ok { // -a: a.neg() (see bigops.go)
			return rt
		}
		if e.Op == lexer.ARROW {
			if !t.IsChanLike() {
				c.fail(e.Pos, "receiving with <- only works on a channel or link, not on %s", t)
			}
			c.fn.Impure = true // can wait
			return t.Elem
		}
		if e.Op == lexer.NOT {
			if t != types.TBool {
				c.fail(e.Pos, "operator ! cannot be applied to %s", t)
			}
			return types.TBool
		}
		if e.Op == lexer.XOR { // ^x: all bits inverted
			if !t.IsInteger() {
				c.fail(e.Pos, "operator ^ works on int, uint and byte, not on %s", t)
			}
			return t
		}
		if !t.IsNumeric() {
			c.fail(e.Pos, "operator - cannot be applied to %s", t)
		}
		return t

	case *ast.Binary:
		switch e.Op {
		case lexer.EQL, lexer.NEQ, lexer.LSS, lexer.LEQ, lexer.GTR, lexer.GEQ:
			markData(e.X, e.Y) // compared strings are data: translating them would change the outcome
		}
		if e.Op == lexer.LAND || e.Op == lexer.LOR {
			c.boolScan(e.X)
			c.boolScan(e.Y)
		}
		lt := c.value(e.X)
		var rt *types.Type
		if (e.Op == lexer.EQL || e.Op == lexer.NEQ) && (lt.Kind == types.Option || lt.Kind == types.Result) {
			rt = c.valueTo(e.Y, lt) // (o == None, r == Ok(1): the type of the left side)
		} else {
			rt = c.value(e.Y)
		}
		if (c.hasOperators(lt) || c.hasOperators(rt)) && e.Op != lexer.LAND && e.Op != lexer.LOR &&
			!((e.Op == lexer.EQL || e.Op == lexer.NEQ) && lt == rt) { // operators through methods (see bigops.go)
			if t, ok := c.opBinary(e, lt, rt); ok {
				return t
			}
		}
		switch e.Op {
		case lexer.LAND, lexer.LOR:
			if lt != types.TBool || rt != types.TBool {
				c.fail(e.Pos, "operator %s expects two bool values, not %s and %s", e.Op, lt, rt)
			}
			return types.TBool
		case lexer.EQL, lexer.NEQ:
			if lt.IsEnum() && lt == rt && !lt.Struct.HasData() {
				c.enumCompare(e, lt)
				return types.TBool
			}
			if lt.IsEnum() && lt == rt && c.variantCompare(e, lt) {
				return types.TBool
			}
			c.comparable(e.Pos, e.Op, e.X, e.Y, lt, rt, e)
			return types.TBool
		case lexer.LSS, lexer.LEQ, lexer.GTR, lexer.GEQ:
			switch {
			case lt.Kind == types.String && rt.Kind == types.String, lt.Kind == types.Char && rt.Kind == types.Char:
				// strings by the order of their characters (code points), chars by code point
			default:
				c.arith(e.Pos, e.Op, e.X, e.Y, lt, rt)
			}
			return types.TBool
		}
		return c.binop(e.Pos, e.Op, e.X, e.Y, lt, rt)

	case *ast.Selector:
		if si, mod := c.enumNamed(e.X, hint); si != nil { // Shape.Empty: a variant without fields
			e.Lit = c.enumValue(e.Pos, si, mod, e.Name, e.NamePos, nil, false)
			return si.Type
		}
		if dep := c.importedModule(e.X); dep != nil {
			c.refModule(e.X.(*ast.Ident), dep)
			if e.Name == Placeholder {
				c.complete(c.moduleMembers(dep))
			}
			if d := scopeOf(dep).consts[e.Name]; d != nil {
				if d.Private {
					c.fail(e.Pos, "constant %s.%s is private: it can only be used in module %s", e.X.(*ast.Ident).Name, e.Name, dep.Name)
				}
				v := c.topConst(dep, d)
				e.Lit = v.Const
				c.useConst(v)
				c.refVar(e.NamePos, e.Name, v)
				return v.Type
			}
			if fn := scopeOf(dep).funcs[e.Name]; fn != nil { // module.function as a value
				c.refFunc(e.NamePos, e.Name, fn)
				if fn.Private {
					c.fail(e.Pos, "function %s.%s is private: it can only be used in module %s", dep.Name, e.Name, dep.Name)
				}
				e.FuncRef = fn
				return c.funcValue(fn)
			}
			if g := scopeOf(dep).genFuncs[e.Name]; g != nil { // module.generic as a value: the expected type binds T
				if g.decl.Private {
					c.fail(e.Pos, "function %s.%s is private: it can only be used in module %s", dep.Name, e.Name, dep.Name)
				}
				fn := c.genericValue(e.Pos, g, dep.Name+"."+e.Name, hint)
				e.FuncRef = fn
				if c.fn != nil {
					c.fn.Calls = append(c.fn.Calls, fn)
				}
				return c.funcValue(fn)
			}
			c.fail(e.Pos, "module %s has no '%s'", dep.Name, e.Name)
		}
		xt := c.value(e.X)
		if e.Name == Placeholder {
			c.complete(c.members(xt))
		}
		if t := c.tupleElem(e, xt); t != nil {
			return t
		}
		if xt.Kind == types.Option || xt.Kind == types.Result {
			c.fail(e.Pos, "type %s has no fields: unpack the value with a switch or the ? operator", xt)
		}
		if xt.Kind == types.Interface {
			if im := xt.Iface.Method(e.Name); im != nil {
				return c.boundMethod(e, xt, im.Params, im.Ret)
			}
			c.fail(e.Pos, "an interface has no fields: %s only has methods (get the concrete type with a type switch or x.(T))", xt)
		}
		if xt.Kind != types.Struct {
			for _, m := range c.methodNames(xt.Kind) {
				if m == e.Name {
					c.fail(e.Pos, "'%s' is a method of %s: call it with %s()", e.Name, xt, e.Name)
				}
			}
			c.fail(e.Pos, "type %s has no fields", xt)
		}
		if xt.IsMap() && !c.mod.Map {
			c.fail(e.Pos, "a map has no fields: use m[k], m.get(k), m.len(), ...")
		}
		if xt.IsSet() && !c.mod.Map {
			c.fail(e.Pos, "a set has no fields: use s.has(x), s.add(x), s.len(), ...")
		}
		if xt.IsEnum() && !c.mod.Std { // the map template and the generated conversions use the fields
			if id, ok := e.X.(*ast.Ident); !ok || !strings.HasPrefix(id.Name, "#") {
				c.fail(e.Pos, "enum %s has no fields: unpack the variants with a switch (case %s)", xt, variantSig(xt.Struct.Variants[0]))
			}
		}
		f := xt.Struct.Field(e.Name)
		if f == nil {
			if m := c.methods[xt.Struct][e.Name]; m != nil {
				if m.Private && m.Module != c.mod {
					c.fail(e.Pos, "method %s.%s is private: it can only be used in module %s", xt, e.Name, m.Module.Name)
				}
				var ps []*types.Type
				for _, p := range m.Params[1:] {
					ps = append(ps, p.T)
				}
				return c.boundMethod(e, xt, ps, m.Ret)
			}
			c.badMethod(e.Pos, xt.Struct, e.Name)
			c.fail(e.Pos, "%s has no field '%s'", xt, e.Name)
		}
		e.Field = f
		c.refField(e.NamePos, f, xt)
		return f.Type

	case *ast.Index:
		xt := c.value(e.X)
		if xt.IsMap() { // m[k]: the value for k (a panic if k is missing)
			markData(e.Index)
			kt := xt.Struct.MapKey
			c.assignable(kt, c.valueTo(e.Index, kt), e.Index)
			e.MapAt = c.methods[xt.Struct]["at"]
			c.fn.Calls = append(c.fn.Calls, e.MapAt)
			return xt.Struct.MapVal
		}
		if xt.IsSet() {
			c.fail(e.Pos, "a set has no index: s.has(x) tells whether x is in it, s.values() gives the elements as an array")
		}
		if xt.Kind == types.String {
			c.index(e.Index)
			return types.TChar // the i-th character (not the i-th byte)
		}
		if xt.Kind != types.Array {
			c.fail(e.Pos, "indexing only works on an array or string, not on %s", xt)
		}
		c.index(e.Index)
		return xt.Elem

	case *ast.Slice: // a[i..j]: a copy of a part of an array or string
		xt := c.value(e.X)
		if xt.Kind != types.Array && xt.Kind != types.String {
			c.fail(e.Pos, "a slice a[i..j] works on an array or a string, not on %s", xt)
		}
		if e.Lo != nil {
			c.index(e.Lo)
		}
		if e.Hi != nil {
			c.index(e.Hi)
		}
		if e.Lo != nil && e.Hi != nil {
			lo, ok1 := c.constVal(e.Lo)
			hi, ok2 := c.constVal(e.Hi)
			if ok1 && ok2 && lo > hi {
				c.fail(e.Pos, "slice [%d..%d]: the start comes after the end", lo, hi)
			}
		}
		return xt

	case *ast.Make:
		at := c.resolve(e.Elem)
		switch {
		case at.IsChanLike():
			if e.Len != nil {
				c.index(e.Len) // buffer size
			}
		case at.IsMap():
			c.fail(e.Pos, "create a map with var m %s: it starts empty", at)
		case at.IsSet():
			c.fail(e.Pos, "create a set with var s %s (it starts empty) or %s{a, b, c}", at, at)
		case at.Kind == types.Array && !types.HasDefault(at.Elem):
			c.fail(e.Pos, "make(%s, n) is not possible: %s has no default value; start with %s{} and use append", at, at.Elem, at)
		case at.Kind != types.Array:
			c.fail(e.Pos, "make works with an array ([]T), a channel (chan T) or a link (link T), not with %s", at)
		case e.Len == nil:
			c.fail(e.Pos, "make(%s, n) needs a length", at)
		default:
			c.index(e.Len)
		}
		return at

	case *ast.ArrayLit, *ast.MapLit, *ast.SetLit, *ast.ElidedLit:
		return c.literal(e)

	case *ast.TypeAssert:
		return c.typeAssert(e)

	case *ast.FuncLit:
		return c.funcLit(e)

	case *ast.RunExpr:
		return c.runExpr(e)

	case *ast.CExpr:
		return e.T

	case *ast.TupleLit:
		return c.tupleLit(e, hint)

	case *ast.Composite:
		if e.TypeName == "#cell" && e.Struct == nil { // a cell for a captured variable (see closures.go)
			kv := e.Elems[0]
			t := c.value(kv.Value)
			if t.Kind == types.UntypedInt {
				t = types.TInt
			}
			si := c.cellStruct(e.Pos, t)
			kv.Field, e.Struct = si.Fields[0], si
			return si.Type
		}
		si := e.Struct     // already known for {x: 1} without a type (see fromElided)
		named := si == nil // Name{...} or mod.Name{...}: the name is in the source
		switch {
		case si != nil:
		case len(e.TypeArgs) > 0:
			si = c.resolve(&ast.TypeRef{Pos: e.Pos, Name: e.TypeName, Module: e.Module, Args: e.TypeArgs}).Struct
		case c.genericStruct(e.Pos, e.Module, e.TypeName) != nil:
			g := c.genericStruct(e.Pos, e.Module, e.TypeName)
			if hint == nil || hint.Kind != types.Struct || hint.Struct.Generic != g {
				c.fail(e.Pos, "%s is generic: give the type arguments, like %s<%s>{...}", e.TypeName, e.TypeName, strings.Join(g.decl.TypeParams, ", "))
			}
			si = hint.Struct
		case e.Module != "":
			si = c.qualifiedStruct(e.Pos, e.Module, e.TypeName)
		case c.aliases[e.TypeName] != nil && c.aliases[e.TypeName].Kind == types.Struct: // T{...} with T a struct type
			si = c.aliases[e.TypeName].Struct
		default:
			si = c.structs[e.TypeName]
		}
		e.Struct = si
		if si == nil {
			c.fail(e.Pos, "unknown type '%s'", e.TypeName)
		}
		if why := si.Type.Info().NoLiteral; why != "" {
			c.fail(e.Pos, "%s", shapeMsg(why, si.Type))
		}
		if si.Variants != nil && !e.Enum && !c.mod.Std {
			c.fail(e.Pos, "%s is an enum: make a value with %s.%s", si.Display(), si.Display(), variantSig(si.Variants[0]))
		}
		if named && !e.Enum {
			pos := e.Pos
			if e.Module != "" {
				pos.Col += len(e.Module) + 1
			}
			c.refStruct(pos, e.TypeName, si)
		}
		seen := map[string]bool{}
		for _, kv := range e.Elems {
			f := si.Field(kv.Key)
			if f == nil {
				c.fail(kv.Pos, "%s has no field '%s'", si.Display(), kv.Key)
			}
			c.refField(kv.Pos, f, si.Type)
			if seen[kv.Key] {
				c.fail(kv.Pos, "field '%s' is given twice", kv.Key)
			}
			seen[kv.Key] = true
			kv.Field = f
			kv.Value = c.element(kv.Value, f.Type)
		}
		for _, f := range si.Fields {
			if !seen[f.Name] && !types.HasDefault(f.Type) {
				c.fail(e.Pos, "field '%s' of %s must be given a value: %s has no default value", f.Name, si.Display(), f.Type)
			}
		}
		e.Struct = si
		return si.Type

	case *ast.Call:
		return c.call(e, hint)

	case *ast.Question:
		xt := c.value(e.X)
		switch xt.Kind {
		case types.Option:
			if c.fn.Ret.Kind != types.Option {
				c.fail(e.Pos, "the ? operator on an Option can only be used in a function that returns an Option itself (this one returns %s)", c.fn.Ret)
			}
			return xt.Elem
		case types.Result:
			if c.fn.Ret.Kind != types.Result || c.fn.Ret.Err != xt.Err {
				c.fail(e.Pos, "the ? operator on %s can only be used in a function that returns a Result with the same error type %s (this one returns %s)", xt, xt.Err, c.fn.Ret)
			}
			return xt.Elem
		}
		c.fail(e.Pos, "the ? operator only works on Option and Result, not on %s", xt)
	}
	panic(fmt.Sprintf("unknown expression type %T", e))
}

func (c *checker) index(e ast.Expr) {
	t := c.value(e)
	if !t.IsInteger() {
		c.fail(e.Position(), "index/length must be an integer, not %s", t)
	}
	if v, ok := c.constVal(e); ok && v < 0 {
		c.fail(e.Position(), "index/length must not be negative")
	}
}

func (c *checker) call(e *ast.Call, hint *types.Type) *types.Type {
	if sel, ok := e.Fun.(*ast.Selector); ok {
		if si, mod := c.enumNamed(sel.X, hint); si != nil { // Shape.Circle(2.0): a value of an enum
			lit := c.enumValue(e.Pos, si, mod, sel.Name, sel.NamePos, e.Args, true)
			e.Builtin, e.Args = "#str", []ast.Expr{lit}
			return si.Type
		}
	}
	if id, ok := e.Fun.(*ast.Ident); ok && id.Name == "#unwrap" { // the field of a variant (see enum.go)
		t := c.value(e.Args[0])
		e.Builtin = "#unwrap"
		return t.Elem
	}
	if sel, ok := e.Fun.(*ast.Selector); ok {
		if dep := c.importedModule(sel.X); dep != nil { // module.function(...)
			c.refModule(sel.X.(*ast.Ident), dep)
			if sel.Name == Placeholder {
				c.complete(c.moduleMembers(dep))
			}
			if dep.Std && dep.Name == "json" && jsonMagic[sel.Name] {
				return c.jsonCall(e, sel.Name)
			}
			if dep.Std && dep.Name == "embed" && embedMagic[sel.Name] {
				return c.embedCall(e, sel.Name)
			}
			if dep.Std && dep.Name == "fmt" && fmtMagic[sel.Name] {
				return c.fmtCall(e, sel)
			}
			if g := scopeOf(dep).genFuncs[sel.Name]; g != nil {
				c.refFunc(sel.NamePos, sel.Name, g.decl)
				if g.decl.Private {
					c.fail(sel.Pos, "function %s.%s is private: it can only be used in module %s", dep.Name, sel.Name, dep.Name)
				}
				return c.genericCall(e, g, sel.X.(*ast.Ident).Name+"."+sel.Name)
			}
			if len(e.TypeArgs) > 0 {
				c.fail(e.Pos, "%s.%s takes no type arguments", dep.Name, sel.Name)
			}
			fn := scopeOf(dep).funcs[sel.Name]
			if fn == nil {
				if scopeOf(dep).structs[sel.Name] != nil {
					c.fail(sel.Pos, "%s.%s is a type: create a struct with %s.%s{...}", dep.Name, sel.Name, sel.X.(*ast.Ident).Name, sel.Name)
				}
				if scopeOf(dep).consts[sel.Name] != nil {
					c.fail(sel.Pos, "%s.%s is a constant, not a function: write %s.%s without ()", dep.Name, sel.Name, sel.X.(*ast.Ident).Name, sel.Name)
				}
				c.fail(sel.Pos, "module %s has no function '%s'", dep.Name, sel.Name)
			}
			if fn.Private {
				c.fail(sel.Pos, "function %s.%s is private: it can only be used in module %s", dep.Name, sel.Name, dep.Name)
			}
			c.refFunc(sel.NamePos, sel.Name, fn)
			return c.callFunc(e, fn, sel.X.(*ast.Ident).Name+"."+sel.Name)
		}
		if len(e.TypeArgs) > 0 {
			c.fail(e.Pos, "a method takes no type arguments (the type arguments of a generic struct go with the struct: Stack<int>)")
		}
		return c.methodCall(e, sel)
	}
	id, ok := e.Fun.(*ast.Ident)
	if !ok { // ops[i](x), make()(x): calling a function value
		return c.valueCall(e, c.value(e.Fun))
	}
	name := id.Name
	if name == Placeholder {
		c.complete(c.scopeMembers())
	}
	if v := c.lookup(name); v != nil {
		c.refVar(id.Pos, name, v)
		if v.Type.Kind == types.Func && v.Const == nil { // f(x) with f a variable
			id.Var = v
			id.SetType(v.Type)
			return c.valueCall(e, v.Type)
		}
		c.fail(id.Pos, "'%s' is a variable, not a function", name)
	}
	nargs := func(n int) {
		if len(e.Args) != n {
			c.fail(e.Pos, "%s expects %d argument(s), got %d", name, n, len(e.Args))
		}
	}
	switch name {
	case "Some":
		nargs(1)
		e.Builtin = "Some"
		if hint != nil && hint.Kind == types.Option {
			c.assignable(hint.Elem, c.valueTo(e.Args[0], hint.Elem), e.Args[0])
			return hint
		}
		at := c.value(e.Args[0])
		if at.Kind == types.UntypedInt {
			at = types.TInt
		}
		if at.Kind == types.Option {
			c.fail(e.Pos, "Option<%s> is not supported (an Option cannot hold an Option)", at)
		}
		return types.NewOption(at)
	case "Ok", "Err":
		nargs(1)
		if hint == nil || hint.Kind != types.Result {
			c.fail(e.Pos, "cannot infer the Result type of %s: use it where the type is known "+
				"(for example in a return or in `var r Result<int, []byte> = ...`)", name)
		}
		target := hint.Elem
		if name == "Err" {
			target = hint.Err
		}
		c.assignable(target, c.valueTo(e.Args[0], target), e.Args[0])
		e.Builtin = name
		return hint
	case "panic":
		nargs(1)
		if t := c.value(e.Args[0]); t.Kind != types.String {
			c.fail(e.Args[0].Position(), "panic expects a string (the message), not %s", t)
		}
		markData(e.Args[0])
		e.Builtin = "panic"
		return types.TVoid
	case "sameObject": // the same object (identity), where == compares the content
		nargs(2)
		lt, rt := c.value(e.Args[0]), c.value(e.Args[1])
		ok := lt == rt && (lt.Kind == types.Struct || lt.Kind == types.Array || lt.Kind == types.Chan || lt.Kind == types.Func) ||
			(lt.Kind == types.Interface || rt.Kind == types.Interface) && c.sameObjectKind(lt, rt)
		if !ok || lt.IsTuple() || lt.IsPrimitive() {
			c.fail(e.Pos, "sameObject compares two structs, arrays, maps, sets, channels, functions or interface values of the same type, not %s and %s", lt, rt)
		}
		e.Builtin = "sameObject"
		return types.TBool
	case "hashOf": // the hash of a value that can be a map key (see hash.go)
		return c.hashOfCall(e)
	case "keyCopy": // (only in Map and Set: the copy of a key that the map keeps, see hash.go)
		if !c.mod.Std {
			break
		}
		return c.keyCopyCall(e)
	case "eqEnter", "eqLeave": // (only in the generated == functions, see equal.go: a pair of objects being compared)
		if !c.mod.Std {
			break
		}
		nargs(2)
		c.value(e.Args[0])
		c.value(e.Args[1])
		e.Builtin = name
		if name == "eqEnter" {
			return types.TBool
		}
		return types.TVoid
	case "yield":
		nargs(0)
		e.Builtin = "yield"
		c.fn.Impure = true // other coroutines run meanwhile
		return types.TVoid
	case "string":
		nargs(1)
		switch t := c.value(e.Args[0]); {
		case t.Kind == types.String, t.Kind == types.Char, t == types.TBytes, t == types.NewArray(types.TChar):
		default:
			c.fail(e.Pos, "cannot convert %s to string (possible: a char, []byte or []char)", t)
		}
		e.Builtin = "string"
		return types.TString
	case "char":
		nargs(1)
		if t := c.value(e.Args[0]); !t.IsInteger() && t.Kind != types.Char {
			c.fail(e.Pos, "cannot convert %s to char (possible: an int or byte)", t)
		}
		e.Builtin = "char"
		return types.TChar
	case "print", "println":
		for i, a := range e.Args {
			if t := c.value(a); !printable(t) { // structs, Options, maps, ...: the text form the compiler writes
				e.Args[i] = c.showCall(a, t, false)
			}
		}
		e.Builtin = name
		return types.TVoid
	case "int", "byte", "uint", "float":
		nargs(1)
		if t := c.value(e.Args[0]); !t.IsNumeric() && !(t.Kind == types.Char && name != "float") {
			c.fail(e.Pos, "cannot convert %s to %s", t, name)
		}
		e.Builtin = name
		switch name {
		case "byte":
			c.checkByteConst(e.Args[0])
			return types.TByte
		case "uint":
			return types.TUint
		case "float":
			return types.TFloat
		}
		return types.TInt
	}

	if g := scopeOf(c.mod).genFuncs[name]; g != nil {
		c.refFunc(id.Pos, name, g.decl)
		return c.genericCall(e, g, name)
	}
	if len(e.TypeArgs) > 0 {
		c.fail(e.Pos, "%s takes no type arguments: it is not generic", name)
	}
	fn := c.funcs[name]
	if fn == nil {
		switch name {
		case "len", "size", "append":
			c.fail(id.Pos, "%s is a method of strings and arrays: write x.%s(...)", name, name)
		}
		if v := c.lookup(name); (v != nil && v.Const != nil) || (v == nil && c.consts[name] != nil) {
			c.fail(id.Pos, "'%s' is a constant, not a function", name)
		}
		c.fail(id.Pos, "unknown function '%s'", name)
	}
	c.refFunc(id.Pos, name, fn)
	return c.callFunc(e, fn, name)
}

// callFunc checks the arguments of a call of function fn (name for messages).
func (c *checker) callFunc(e *ast.Call, fn *ast.FuncDecl, name string) *types.Type {
	if len(e.Args) != len(fn.Params) {
		c.fail(e.Pos, "%s expects %d argument(s), got %d", name, len(fn.Params), len(e.Args))
	}
	if fn.Module != nil && fn.Module.Std { // arguments of the standard library are data, except the text of text.fill
		for i, a := range e.Args {
			if !(i == 0 && fn.Module.Name == "text" && fn.Name == "fill") {
				markData(a)
			}
		}
	}
	for i, a := range e.Args {
		c.assignable(fn.Params[i].T, c.valueTo(a, fn.Params[i].T), a)
	}
	e.Func = fn
	c.fn.Calls = append(c.fn.Calls, fn)
	return fn.Ret
}

// methodCall checks x.m(args). Afterwards it is an ordinary call: the receiver x becomes the first argument
// (e.Args), just as it is the first parameter of the method.
func (c *checker) methodCall(e *ast.Call, sel *ast.Selector) *types.Type {
	markData(sel.X) // "abc".len(): the receiver is data
	xt := c.value(sel.X)
	if sel.Name == Placeholder {
		c.complete(c.members(xt))
	}
	if (sel.Name == "bindAll" || sel.Name == "bindAllAs") && isNamed(xt, "webview.Window") { // w.bindAll(x): see webview.go
		return c.bindAllCall(e, sel)
	}
	if _, ok := sqliteMagic[sel.Name]; ok && sqlModule(xt) != "" { // db.exec(sql, values...): see sqlite.go
		return c.sqliteCall(e, sel, sqlModule(xt))
	}
	if d, ok := builtinDocs[sel.Name]; ok && (xt.Kind != types.Struct && xt.Kind != types.Interface) {
		c.ref(sel.NamePos, sel.Name, diag.Pos{}, "method", xt.String()+"."+d)
	}
	if (sel.Name == "copy" || sel.Name == "clone") && c.builtinCopy(xt, sel.Name) {
		return c.copyCall(e, sel, xt)
	}
	if xt.Kind == types.Array && (sel.Name == "append" || sel.Name == "sort" || sel.Name == "shuffle" || sel.Name == "pop" || sel.Name == "truncate" || sel.Name == "reverse") {
		c.noChange(sel.X)
	}
	if xt.IsMap() && (sel.Name == "set" || sel.Name == "delete" || sel.Name == "clear" || sel.Name == "sort" || sel.Name == "sortByValue") {
		c.noChange(sel.X)
	}
	if xt.IsSet() && setChanges[sel.Name] {
		c.noChange(sel.X)
	}
	if xt.Kind == types.Array && c.arrayMethod(sel.Name) != nil { // a function of slices.cgr on arrays
		return c.sliceMethod(e, sel, xt)
	}
	if xt.IsMapOrSet() && (sel.Name == "sort" && len(e.Args) > 0 || xt.IsMap() && sel.Name == "sortByValue") {
		return c.sortWith(e, sel, xt) // (one name for two methods: with and without a function)
	}
	if xt.Kind == types.String || xt.Kind == types.Array || xt.IsChanLike() {
		return c.builtinMethod(e, sel, xt)
	}
	if xt.Kind == types.Char {
		ret, ok := charMethods[sel.Name]
		if !ok {
			c.fail(sel.Pos, "a char has no method '%s' (available: digit, isDigit, isLetter, isSpace, isUpper, isLower, isPunct, upper, lower)", sel.Name)
		}
		if len(e.Args) != 0 {
			c.fail(e.Pos, "%s takes no arguments", sel.Name)
		}
		e.Builtin = "char." + sel.Name // see cgr_char_* in the runtime
		e.Args = []ast.Expr{sel.X}
		return ret
	}
	if xt.Kind == types.Option && (sel.Name == "isSome" || sel.Name == "isNone") { // o.isSome(), o.isNone(): a bool
		if len(e.Args) != 0 {
			c.fail(e.Pos, "%s takes no arguments", sel.Name)
		}
		e.Builtin = sel.Name
		e.Args = []ast.Expr{sel.X}
		return types.TBool
	}
	if xt.Kind == types.Option && sel.Name == "or" { // o.or(d): the value, or d for None
		if len(e.Args) != 1 {
			c.fail(e.Pos, "or expects one argument, the value for None: o.or(0)")
		}
		c.assignable(xt.Elem, c.valueTo(e.Args[0], xt.Elem), e.Args[0])
		e.Builtin = "or"
		e.Args = []ast.Expr{sel.X, e.Args[0]}
		return xt.Elem
	}
	if xt.Kind == types.Option {
		c.fail(sel.Pos, "type %s has no method '%s' (available: isSome, isNone, or); unpack the value with a switch or the ? operator", xt, sel.Name)
	}
	if xt.Kind == types.Result {
		return c.resultMethod(e, sel, xt)
	}
	if xt.Kind == types.Interface {
		return c.ifaceCall(e, sel, xt.Iface)
	}
	if xt.Kind != types.Struct {
		c.fail(sel.Pos, "type %s has no methods", xt)
	}
	fn := c.methods[xt.Struct][sel.Name]
	c.methodUsedAt(fn, sel.Pos)
	if xt.IsMap() && (fn == nil || (fn.Private && !c.mod.Map)) {
		c.fail(sel.Pos, "%s has no method '%s' (available: len, has, get, set, delete, keys, values, clear)", xt, sel.Name)
	}
	if xt.IsSet() && (fn == nil || (fn.Private && !c.mod.Map)) {
		c.fail(sel.Pos, "%s has no method '%s' (available: len, has, add, addAll, delete, values, clear, sorted, sort, "+
			"union, intersect, difference, isSubset, equals)", xt, sel.Name)
	}
	if fn != nil && fn.Private && fn.Module != c.mod {
		c.fail(sel.Pos, "method %s.%s is private: it can only be used in module %s", xt, sel.Name, fn.Module.Name)
	}
	if fn == nil {
		if f := xt.Struct.Field(sel.Name); f != nil {
			if f.Type.Kind == types.Func && !xt.IsMapOrSet() { // p.f(x): call the function in field f
				sel.Field = f
				sel.SetType(f.Type)
				return c.valueCall(e, f.Type)
			}
			c.fail(sel.Pos, "'%s' is a field of %s, not a method", sel.Name, xt)
		}
		c.badMethod(sel.Pos, xt.Struct, sel.Name)
		c.fail(sel.Pos, "%s has no method '%s'", xt, sel.Name)
	}
	if fn.Module != nil && fn.Module.Std && fn.Module.Name == "testing" && testingMsg[sel.Name] {
		if c.testingCall(e, sel) { // t.errorf(...): the message is formatted and checked already
			e.Args = append([]ast.Expr{sel.X}, e.Args...)
			e.Func = fn
			c.refFunc(sel.NamePos, sel.Name, fn)
			c.fn.Calls = append(c.fn.Calls, fn)
			return fn.Ret
		}
	}
	if len(e.Args) != len(fn.Params)-1 {
		c.fail(e.Pos, "%s expects %d argument(s), got %d", fn.Display(), len(fn.Params)-1, len(e.Args))
	}
	switch {
	case xt.IsMapOrSet() && len(e.Args) > 0: // m.get(k), m.has(k), m.set(k, v), m.delete(k), s.add(x): the key is data
		markData(e.Args[0])
	case fn.Module != nil && fn.Module.Std: // a method of the standard library: t.format("dd-MM-yyyy")
		markData(e.Args...)
	}
	for i, a := range e.Args {
		c.assignable(fn.Params[i+1].T, c.valueTo(a, fn.Params[i+1].T), a)
	}
	e.Args = append([]ast.Expr{sel.X}, e.Args...)
	e.Func = fn
	c.refFunc(sel.NamePos, sel.Name, fn)
	e.Changes = xt.IsMap() && (sel.Name == "set" || sel.Name == "delete" || sel.Name == "clear") || xt.IsSet() && setChanges[sel.Name]
	c.fn.Calls = append(c.fn.Calls, fn)
	return fn.Ret
}

// builtinCopy: is x.copy() / x.clone() the built-in one? Not when the struct has a method or field of that name
// (grid.Grid has its own copy), and not on an interface, channel or link.
func (c *checker) builtinCopy(xt *types.Type, name string) bool {
	switch xt.Kind {
	case types.Interface, types.Chan, types.Link, types.Func:
		return false
	case types.Struct:
		return c.methods[xt.Struct][name] == nil && c.inst.badMethods[xt.Struct][name] == nil &&
			(xt.IsMapOrSet() || xt.Struct.Field(name) == nil)
	}
	return true
}

// copyCall checks x.copy() (shallow: a new struct, array or map with the same fields, elements or entries; the
// references in it are shared) and x.clone() (deep: a copy of everything x refers to, with shared objects and cycles
// kept, as over a link). Afterwards it is a builtin call with the receiver as its argument.
func (c *checker) copyCall(e *ast.Call, sel *ast.Selector, xt *types.Type) *types.Type {
	if len(e.Args) != 0 {
		c.fail(e.Pos, "%s takes no arguments", sel.Name)
	}
	if sel.Name == "copy" {
		c.ref(sel.NamePos, sel.Name, diag.Pos{}, "method", xt.String()+".copy() "+xt.String()+": a shallow copy (the references in it are shared; clone() copies everything)")
		if why := xt.Info().NoCopy; why != "" {
			c.fail(sel.Pos, "%s", shapeMsg(why, xt))
		}
	} else {
		c.ref(sel.NamePos, sel.Name, diag.Pos{}, "method", xt.String()+".clone() "+xt.String()+": a deep copy (everything it refers to; shared objects and cycles are kept)")
		if xt.IsPrimitive() {
			c.fail(sel.Pos, "%s is a primitive, a value: b := a already is a copy", xt)
		}
		if why := c.notSendable(xt); why != "" {
			c.fail(sel.Pos, "%s cannot be cloned: %s", xt, why)
		}
	}
	e.Builtin = sel.Name
	e.Args = []ast.Expr{sel.X}
	return xt
}

// builtinMethods are the methods of strings and arrays (you cannot define methods on those yourself).
// For arrays there are also the functions of slices (see arrayMethods).
var builtinMethods = map[types.Kind][]string{types.String: {"len", "size"}, types.Array: {"len", "size", "append", "pop", "truncate", "sort", "shuffle", "join"},
	types.Chan: {"len", "close"}, types.Link: {"len", "close"}}

// methodNames: the methods of a value of kind k (for messages).
func (c *checker) methodNames(k types.Kind) []string {
	ns := builtinMethods[k]
	if k == types.Array {
		ns = append(append([]string{}, ns...), c.arrayMethods()...)
	}
	return ns
}

// builtinMethod checks s.len(), s.size(), a.len(), a.size() and a.append(x, ...). Afterwards it is a builtin
// call with the receiver as the first argument (e.Builtin, e.Args), as codegen expects.
func (c *checker) builtinMethod(e *ast.Call, sel *ast.Selector, xt *types.Type) *types.Type {
	what := "an array"
	if xt.Kind == types.String {
		what = "a string"
	}
	if xt.IsChanLike() {
		return c.chanMethod(e, sel, xt)
	}
	noArgs := func() {
		if len(e.Args) != 0 {
			c.fail(e.Pos, "%s takes no arguments", sel.Name)
		}
	}
	ret := types.TInt
	switch {
	case sel.Name == "len":
		noArgs() // number of characters (string) or elements (array)
	case sel.Name == "size" && xt.Kind == types.String:
		noArgs() // number of bytes in UTF-8
	case sel.Name == "size":
		noArgs()
		if xt.Elem.IsHeap() {
			c.fail(sel.Pos, "size is not available on %s: the elements are references, and the size of what they point to is not "+
				"well defined (objects can be shared); use len()", xt)
		}
	case sel.Name == "append" && xt.Kind == types.Array:
		if len(e.Args) == 0 {
			c.fail(e.Pos, "append expects at least one value: a.append(x)")
		}
		// every argument is an element (type T), or a whole array of the same type ([]T): then all its elements
		for _, a := range e.Args {
			t := c.valueTo(a, xt.Elem)
			if t == xt {
				continue
			}
			if t.Kind == types.Array && t != xt.Elem {
				c.fail(a.Position(), "append on %s expects a %s or a %s, not %s", xt, xt.Elem, xt, t)
			}
			c.assignable(xt.Elem, t, a)
		}
		ret = xt // the array itself, extended: a.append(x).append(y), b := a.append(x) (the same array)
	case sel.Name == "append":
		c.fail(sel.Pos, "a string is immutable: use s = s + t (or s += c) instead of append")
	case sel.Name == "join" && xt.Kind == types.Array: // the strings one after another, with an optional separator
		if xt.Elem != types.TString {
			c.fail(sel.Pos, "join works on []string, not on %s", xt)
		}
		if len(e.Args) > 1 {
			c.fail(e.Pos, "join expects at most one argument, the separator: a.join() or a.join(\", \")")
		}
		if len(e.Args) == 1 {
			c.assignable(types.TString, c.valueTo(e.Args[0], types.TString), e.Args[0])
		}
		ret = types.TString
	case sel.Name == "pop" && xt.Kind == types.Array: // removes the last element and returns it; None for an empty array
		noArgs()
		if xt.Elem.Kind == types.Option {
			c.fail(sel.Pos, "pop is not available on %s: it would return an Option<%s>, and an Option of an Option does not exist; "+
				"use a[a.len() - 1] and a.truncate(a.len() - 1)", xt, xt.Elem)
		}
		ret = types.NewOption(xt.Elem)
	case sel.Name == "truncate" && xt.Kind == types.Array: // keeps the first n elements
		if len(e.Args) != 1 {
			c.fail(e.Pos, "truncate expects one argument, the new length: a.truncate(n)")
		}
		c.index(e.Args[0])
		ret = types.TVoid
	case sel.Name == "shuffle" && xt.Kind == types.Array: // a random order (the generator of the worker, see random)
		noArgs()
		ret = types.TVoid
	case sel.Name == "sort" && xt.Kind == types.Array:
		return c.sortCall(e, sel, xt)
	default:
		c.fail(sel.Pos, "%s has no method '%s' (available: %s)", what, sel.Name, strings.Join(c.methodNames(xt.Kind), ", "))
	}
	e.Builtin = sel.Name
	e.Args = append([]ast.Expr{sel.X}, e.Args...)
	return ret
}

// selectStmt: the channels and the values to send are evaluated before the select (in the enclosing scope); a
// receive can bind a value (case v := <-c) and ok (case v, ok := <-c: false if the channel is closed and empty).
func (c *checker) selectStmt(s *ast.SelectStmt) {
	c.fn.Impure = true // can wait
	hasDefault := false
	links, chans := false, false
	for _, cl := range s.Clauses {
		var ct *types.Type
		if cl.Default {
			if hasDefault {
				c.fail(cl.Pos, "a select can have only one default")
			}
			hasDefault = true
		} else {
			ct = c.value(cl.Chan)
			if !ct.IsChanLike() {
				c.fail(cl.Chan.Position(), "a case in select works with a channel or link, not with %s", ct)
			}
			links = links || ct.Kind == types.Link
			chans = chans || ct.Kind == types.Chan
			s.Link, s.Mixed = links && !chans, links && chans
			if cl.Send {
				c.assignable(ct.Elem, c.valueTo(cl.Value, ct.Elem), cl.Value)
			}
		}
		c.push()
		if ct != nil && !cl.Send {
			if cl.Bind != "" && cl.Bind != "_" {
				cl.BindVar = c.declareVar(cl.BindPos, cl.Bind, ct.Elem)
			}
			if cl.Ok != "" && cl.Ok != "_" {
				cl.OkVar = c.declareVar(cl.OkPos, cl.Ok, types.TBool)
			}
		}
		for _, st := range cl.Body {
			c.stmtSafe(st)
		}
		c.pop()
	}
}

// notSendable: can a value of type t go to another worker (over a link or as an argument of worker f(...))?
// It is copied, so everything is allowed except a channel (chan): that belongs to one heap. Returns the reason, or "".
func (c *checker) notSendable(t *types.Type) string {
	seen := map[*types.StructInfo]bool{}
	var walk func(t *types.Type) string
	walk = func(t *types.Type) string {
		if why := t.Info().NoSend; why != "" {
			return shapeMsg(why, t)
		}
		switch t.Kind {
		case types.Array, types.Option:
			return walk(t.Elem)
		case types.Result:
			if w := walk(t.Elem); w != "" {
				return w
			}
			return walk(t.Err)
		case types.Struct:
			if seen[t.Struct] {
				return ""
			}
			seen[t.Struct] = true
			for _, f := range t.Struct.Fields {
				if w := walk(f.Type); w != "" {
					return fmt.Sprintf("field '%s' of %s: %s", f.Name, t.Struct.Display(), w)
				}
			}
		}
		return ""
	}
	return walk(t)
}

// chanMethod: c.len() (number of values in the buffer), c.close(), and internally #recv(ok) for a range loop.
func (c *checker) chanMethod(e *ast.Call, sel *ast.Selector, xt *types.Type) *types.Type {
	ret := types.TVoid
	switch sel.Name {
	case "len":
		ret = types.TInt
	case "close":
	case "#recv": // v := #rc.#recv(#ok): receive, #ok = false if the channel is closed and empty
		c.value(e.Args[0])
		c.fn.Impure = true
		ret = xt.Elem
	default:
		c.fail(sel.Pos, "a %s has no method '%s' (available: len, close)", map[bool]string{true: "link", false: "channel"}[xt.Kind == types.Link], sel.Name)
	}
	if sel.Name != "#recv" && len(e.Args) != 0 {
		c.fail(e.Pos, "%s takes no arguments", sel.Name)
	}
	e.Builtin = sel.Name
	e.Args = append([]ast.Expr{sel.X}, e.Args...)
	return ret
}

// printable: print/println can print numbers, bool, []byte (as text) and arrays of numbers or bool (as [1 2 3]).
func printable(t *types.Type) bool {
	switch {
	case t.IsNumeric(), t.Kind == types.Bool, t.Kind == types.Char, t.Kind == types.String:
		return true
	case t.Kind == types.Array:
		e := t.Elem
		return e.IsNumeric() || e.Kind == types.Bool || e.Kind == types.Char || e.Kind == types.String
	}
	return false
}

// ---------- switch ----------

func (c *checker) switchStmt(s *ast.Switch) {
	c.push()
	if s.Init != nil {
		c.stmt(s.Init)
	}
	if ta, ok := s.Tag.(*ast.TypeAssert); ok && ta.IsType {
		c.typeSwitch(s, ta)
		c.pop()
		return
	}
	if s.TypeBind != "" {
		c.fail(s.TypeBindPos, "switch name := ... is only possible in a type switch: switch c := v.(type)")
	}
	tt := c.value(s.Tag)
	if tt.IsEnum() && s.Let == ast.LetNone {
		c.enumSwitch(s, tt)
		c.pop()
		return
	}
	if s.Let != ast.LetNone && tt.Kind != types.Option && tt.Kind != types.Result {
		tt := tt
		if tt.Kind == types.UntypedInt {
			tt = types.TInt
		}
		switch s.Let {
		case ast.LetIf:
			c.fail(s.Tag.Position(), "if x := ... { needs an Option or a Result, not %s; for a condition write if x := ...; condition {", tt)
		case ast.LetElseForm:
			c.fail(s.Tag.Position(), "x := ... else { needs an Option or a Result, not %s", tt)
		case ast.LetCheck:
			c.fail(s.Tag.Position(), "f() else { needs a call that gives an Option or a Result, not %s", tt)
		case ast.LetAssign:
			c.fail(s.Tag.Position(), "x = ... else { needs an Option or a Result, not %s", tt)
		case ast.LetReturn:
			c.fail(s.Tag.Position(), "return ... else { needs an Option or a Result, not %s", tt)
		default:
			c.fail(s.Tag.Position(), "for x := ... { needs an Option or a Result, not %s; for a counting loop write for x := ...; condition; step {", tt)
		}
	}
	switch tt.Kind {
	case types.Option, types.Result:
		s.Pattern = true
		c.patternSwitch(s, tt)
	case types.Int, types.Byte, types.Uint, types.Bool, types.Char, types.String, types.UntypedInt:
		if tt.Kind == types.UntypedInt {
			tt = types.TInt
		}
		c.valueSwitch(s, tt)
	default:
		c.fail(s.Tag.Position(), "switch works on Option, Result, int, uint, byte, char, bool and string, not on %s", tt)
	}
	if s.Let == ast.LetElseForm || s.Let == ast.LetReturn {
		if other := s.Clauses[1].Body; len(other) == 0 || !leaves(other[len(other)-1]) {
			form := map[bool]string{true: "x := ... else {", false: "return ... else {"}[s.Let == ast.LetElseForm]
			c.fail(s.Clauses[1].Pos, "the else block of %s must leave: end it with return, break or continue", form)
		}
	}
	c.pop()
}

// leaves: does s always leave the code that follows it (return, or break/continue out of a loop around it)?
func leaves(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.Break, *ast.Continue:
		return true
	case *ast.Block:
		return len(s.Stmts) > 0 && leaves(s.Stmts[len(s.Stmts)-1])
	case *ast.If:
		return s.Else != nil && leaves(s.Then) && leaves(s.Else)
	case *ast.Switch:
		if !s.Pattern && !terminates(s) {
			hasDefault := false
			for _, cc := range s.Clauses {
				hasDefault = hasDefault || cc.Default
			}
			if !hasDefault {
				return false
			}
		}
		for _, cc := range s.Clauses {
			if len(cc.Body) == 0 || !leaves(cc.Body[len(cc.Body)-1]) {
				return false
			}
		}
		return true
	}
	return terminates(s)
}

// pattern reads a pattern (Some(x), None, Ok(x), Err(e)) and returns the variant and the name of the bound variable.
func (c *checker) pattern(e ast.Expr, tt *types.Type) (variant, bind string, bindPos diag.Pos) {
	bad := func() {
		c.fail(e.Position(), "invalid pattern for %s: use %s", tt, patternsFor(tt))
	}
	switch p := e.(type) {
	case *ast.Ident:
		if p.Name == "None" && tt.Kind == types.Option {
			return "None", "", p.Pos
		}
		if p.Name == ast.NoValuePattern { // a short form without a name for the error
			if tt.Kind == types.Option {
				return "None", "", p.Pos
			}
			return "Err", "", p.Pos
		}
		bad()
	case *ast.Call:
		id, ok := p.Fun.(*ast.Ident)
		if !ok || len(p.Args) != 1 {
			bad()
		}
		arg, ok := p.Args[0].(*ast.Ident)
		if !ok {
			c.fail(p.Args[0].Position(), "a pattern needs a name or _ between the parentheses")
		}
		switch {
		case id.Name == "Some" && tt.Kind == types.Option, (id.Name == "Ok" || id.Name == "Err") && tt.Kind == types.Result:
			return id.Name, arg.Name, arg.Pos
		case id.Name == ast.ValuePattern:
			if tt.Kind == types.Option {
				return "Some", arg.Name, arg.Pos
			}
			return "Ok", arg.Name, arg.Pos
		case id.Name == ast.ErrorPattern:
			if tt.Kind == types.Option {
				c.fail(arg.Pos, "'else %s' names the error of a Result, but this is an %s, which has no error: write else { ... }", arg.Name, tt)
			}
			return "Err", arg.Name, arg.Pos
		}
		bad()
	}
	bad()
	return
}

func patternsFor(tt *types.Type) string {
	if tt.Kind == types.Option {
		return "Some(name) and None"
	}
	return "Ok(name) and Err(name)"
}

func (c *checker) patternSwitch(s *ast.Switch, tt *types.Type) {
	seen := map[string]bool{}
	hasDefault := false
	for _, cc := range s.Clauses {
		c.push()
		if cc.Default {
			if hasDefault {
				c.fail(cc.Pos, "a switch can have only one default")
			}
			hasDefault = true
		} else {
			if len(cc.Exprs) != 1 {
				c.fail(cc.Pos, "with an Option or Result every case has exactly one pattern")
			}
			variant, bind, bindPos := c.pattern(cc.Exprs[0], tt)
			if seen[variant] {
				c.fail(cc.Pos, "pattern %s occurs twice", variant)
			}
			seen[variant] = true
			cc.Variant = variant
			if bind != "" && bind != "_" {
				bt := tt.Elem
				if variant == "Err" {
					bt = tt.Err
				}
				cc.Bind = c.declareVar(bindPos, bind, bt)
			}
		}
		for _, st := range cc.Body {
			c.stmtSafe(st)
		}
		c.pop()
	}
	if hasDefault {
		return
	}
	want := []string{"Some", "None"}
	if tt.Kind == types.Result {
		want = []string{"Ok", "Err"}
	}
	for _, w := range want {
		if !seen[w] {
			c.fail(s.Pos, "the switch is not complete: pattern %s is missing (or add a default)", w)
		}
	}
}

func (c *checker) valueSwitch(s *ast.Switch, tt *types.Type) {
	hasDefault := false
	seen := map[any]bool{} // the case values: int64, rune, bool or string
	for _, cc := range s.Clauses {
		if cc.Default {
			if hasDefault {
				c.fail(cc.Pos, "a switch can have only one default")
			}
			hasDefault = true
		}
		for _, e := range cc.Exprs {
			markData(e)
			t := c.value(e)
			c.assignable(tt, t, e)
			v, ok := c.eval(e) // a literal or a constant
			if lit, isLit := e.(*ast.IntLit); isLit && lit.Unsigned {
				v, ok = lit.Value, true // a uint above MAX_INT (its bits)
			}
			if !ok {
				c.fail(e.Position(), "a case value must be a constant (a literal or const)")
			}
			if seen[v] {
				switch v := v.(type) {
				case rune:
					c.fail(e.Position(), "character %q occurs twice in this switch", v)
				case string:
					c.fail(e.Position(), "string %q occurs twice in this switch", v)
				}
				c.fail(e.Position(), "value %v occurs twice in this switch", v)
			}
			seen[v] = true
		}
		c.push()
		for _, st := range cc.Body {
			c.stmtSafe(st)
		}
		c.pop()
	}
}

// convGone is the error for the module conv, whose functions moved to strings.
const convGone = "the module conv is no more: itoa, atoi, utoa, atou, ftoa and atof are in strings now (strings.itoa(n), strings.atoi(s))"
