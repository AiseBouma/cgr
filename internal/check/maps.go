package check

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/lexer"
	"cgr/internal/parser"
	"cgr/internal/std"
	"cgr/internal/types"
)

// ---------- map<K, V> ----------
//
// A map type is made from the template std/templates/map.cgr: one module per combination of K and V (Map is
// true there), with K and V as names (aliases) for the types. map<K, V> is then the struct Map of that module: an
// ordinary heap object, so memory management, the analysis of impure functions and copying to workers need nothing
// special for it. m[k] and m[k] = v become calls of the (private) methods at and set (Index.MapAt/MapSet);
// for k, v := range m is lowered by rangeMap into a loop over m.keys().

// instances keeps track of the map modules; shared by all copies of the checker (see topConst).
type instances struct {
	byTypes  map[[2]*types.Type]*types.StructInfo
	equals   map[*types.Type]*ast.FuncDecl       // == on a struct, array, map, set or interface: its function eq (see equal.go)
	sets     map[*types.Type]*types.StructInfo   // the set types, by their element type
	tuples   map[string]*types.StructInfo        // the tuple types, by their element types (see tuples.go)
	tupleEq  map[*types.StructInfo]*ast.FuncDecl // == on a tuple: its function same
	mods     []*ast.Module
	nextID   int
	dispatch *dispatchState                    // interfaces (see interfaces.go)
	funcVals *funcValState                     // function values (see funcvalues.go)
	sorts    map[sortKey]*ast.FuncDecl         // the function sort per element type and kind of comparison (see sort.go)
	ops      map[any]*ast.Module               // the modules of Result methods and Option/Result equality, per type (see results.go)
	codecs   map[*types.Type]*ast.Module       // the JSON conversion per type (see jsoncodec.go)
	sqlite   map[string]*ast.Module            // the parameters of db.exec and friends per types (see sqlite.go)
	binders  map[binderKey]*ast.Module         // w.bindAll per struct type and name (see webview.go)
	mainMod  *ast.Module                       // the main program (it keeps what bindAll binds)
	shows    map[*types.Type]*ast.Module       // the text form per type, for println and %v (see show.go)
	hashes   map[*types.Type]*ast.FuncDecl     // hashOf per type (see hash.go)
	copies   map[*types.Type]*ast.FuncDecl     // keyCopy per type (see hash.go)
	colls    *ast.Module                       // the module with Map<K, V> and Set<K> (see collections)
	all      []*ast.Module                     // the modules of the program
	genQueue []genQueued                       // instances of generics whose body still has to be checked (see generics.go)
	unions   map[*types.IfaceInfo]*unionDecl   // constraints `type Number interface { int | float }` (see constraints.go)
	probing  *probe                            // set while the checker makes the instances that check a constraint
	probeBad map[any]bool                      // generics whose check against their constraints failed (one error is enough)
	captured map[*ast.Var]diag.Pos             // variables captured by function literals (see closures.go)
	cells    map[*types.Type]*types.StructInfo // the cells for captured variables, per type
	inner    map[string]int                    // the functions made inside a function, per function (see innerName)
}

// mapType returns map<k, v>, and creates its module the first time.
func (c *checker) mapType(pos diag.Pos, k, v *types.Type) *types.Type {
	switch why, isStruct := c.keyWhy(k); {
	case why == "":
	case isStruct:
		c.fail(pos, "%s cannot be a map key: %s%s", k, why, c.keyHint(k, "a key"))
	default:
		c.fail(pos, "a map key is an int, uint, byte, char, bool, string, or an array, Option, struct or enum of those, not %s", k)
	}
	if v.Kind == types.Option {
		c.fail(pos, "map<%s, %s> is not possible: m.get(k) returns an Option<V>, and an Option inside an Option does not exist", k, v)
	}
	if si := c.inst.byTypes[[2]*types.Type{k, v}]; si != nil {
		return si.Type
	}
	if os.Getenv("CGR_OLDMAPS") == "" { // the generic struct Map<K, V>
		si := c.instStruct(pos, scopeOf(c.collections()).genStructs["Map"], []*types.Type{k, v}).Struct
		si.MapKey, si.MapVal = k, v
		si.Shown = si.Type.String()
		c.inst.byTypes[[2]*types.Type{k, v}] = si
		return si.Type
	}
	src := c.keyCode(std.MapTemplate(), k)
	var si *types.StructInfo
	c.instantiate("map", src, map[string]*types.Type{"K": k, "V": v}, true, func() {
		si = c.structs["Map"]
		si.MapKey, si.MapVal = k, v
		c.inst.byTypes[[2]*types.Type{k, v}] = si
	})
	return si.Type
}

// setType returns set<t>, and creates its module (from std/templates/set.cgr) the first time. The elements are
// what a map key can be.
func (c *checker) setType(pos diag.Pos, t *types.Type) *types.Type {
	switch why, isStruct := c.keyWhy(t); {
	case why == "":
	case isStruct:
		c.fail(pos, "%s cannot be in a set: %s%s", t, why, c.keyHint(t, "an element"))
	default:
		c.fail(pos, "the elements of a set are int, uint, byte, char, bool, string, or an array, Option, struct or enum of those, not %s", t)
	}
	if c.inst.sets == nil {
		c.inst.sets = map[*types.Type]*types.StructInfo{}
	}
	if si := c.inst.sets[t]; si != nil {
		return si.Type
	}
	if os.Getenv("CGR_OLDMAPS") == "" { // the generic struct Set<K>
		si := c.instStruct(pos, scopeOf(c.collections()).genStructs["Set"], []*types.Type{t}).Struct
		si.SetElem = t
		si.Shown = si.Type.String()
		c.inst.sets[t] = si
		return si.Type
	}
	src := c.keyCode(std.SetTemplate(), t)
	var si *types.StructInfo
	c.instantiate("set", src, map[string]*types.Type{"K": t}, true, func() {
		si = c.structs["Set"]
		si.SetElem = t
		c.inst.sets[t] = si
	})
	return si.Type
}

// rangeSet lowers `for x := range s { body }` into a loop over s.values() (a copy, in insertion order), so the body
// may change the set.
func (c *checker) rangeSet(s *ast.RangeFor, rx *ast.VarDecl) {
	if s.Key != "_" {
		c.fail(s.KeyPos, "a set has no positions: for x := range s gives its elements")
	}
	pos := s.Pos
	vals := &ast.Call{Base: ast.Base{Pos: pos}, Fun: &ast.Selector{Base: ast.Base{Pos: pos}, X: &ast.Ident{Base: ast.Base{Pos: pos}, Name: "#rx"}, Name: "values"}}
	inner := &ast.RangeFor{StmtBase: s.StmtBase, Key: "_", KeyPos: s.KeyPos, Val: s.Val, ValPos: s.ValPos, X: vals, Body: s.Body}
	c.stmt(inner)
	c.pop()
	s.Lowered = &ast.Block{StmtBase: ast.StmtBase{Pos: pos}, Stmts: []ast.Stmt{rx, inner}}
}

// instantiate makes a module from a template (src, with aliases for the types) and declares it; between runs
// after the type names are registered (before fields and functions). The bodies are checked later (see Check).
func (c *checker) instantiate(name, src string, aliases map[string]*types.Type, isMap bool, between func()) *ast.Module {
	file := "std/" + name + ".cgr"
	if d := os.Getenv("CGR_DUMP_INST"); d != "" { // (a file: the source of every module made here is appended, to compare the generated code before and after a change of the checker)
		var ks []string
		for k, t := range aliases {
			ks = append(ks, k+"="+t.String())
		}
		sort.Strings(ks)
		if fh, err := os.OpenFile(d, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			fmt.Fprintf(fh, "=== %s %v\n%s\n", name, ks, src)
			fh.Close()
		}
	}
	toks, err := lexer.LexFile(file, []byte(src))
	if err != nil {
		panic(err)
	}
	f, err := parser.Parse(toks)
	if err != nil {
		panic(err)
	}
	f.Name = file
	m := &ast.Module{Path: name, Name: name, Std: true, Map: isMap, ID: c.inst.nextID, Tag: instanceTag(name, src, aliases), File: f, Deps: map[*ast.Import]*ast.Module{},
		Scope: &modScope{structs: map[string]*types.StructInfo{}, funcs: map[string]*ast.FuncDecl{}, imports: map[string]*ast.Module{},
			consts: map[string]*ast.ConstDecl{}, aliases: aliases}}
	c.inst.nextID++
	saved := *c
	c.enter(m)
	c.scopes, c.fn, c.loops, c.hint, c.inConst = nil, nil, 0, nil, false
	c.declareNames(f)
	if between != nil {
		between()
	}
	c.declare(f)
	nvar := c.nvar
	*c = saved
	c.nvar = nvar
	c.inst.mods = append(c.inst.mods, m)
	return m
}

// instanceTag is the Tag of an instance of a template: its name and a hash of its source and types, the same in every
// program that has this instance.
func instanceTag(name, src string, aliases map[string]*types.Type) string {
	var names []string
	for k := range aliases {
		names = append(names, k)
	}
	sort.Strings(names)
	h := sha256.New()
	io.WriteString(h, src)
	for _, k := range names {
		fmt.Fprintf(h, "\n%s=%s", k, aliases[k].Mangle())
	}
	return "i_" + ast.CTag(name) + "_" + hex.EncodeToString(h.Sum(nil))[:10]
}

// hashBody is the body of hashKey(k K) int in the template, for key type k.
func hashBody(k *types.Type) string {
	if k.Kind == types.Struct { // a combination of the hashes of all fields
		var b strings.Builder
		b.WriteString("\th := 17\n")
		for _, l := range keyLeaves(k, "k") {
			switch l.t.Kind {
			case types.String:
				fmt.Fprintf(&b, "\tfor _, c := range %s {\n\t\th = (h ^ int(c)) * 1099511628211\n\t}\n\th = h * 31 + 7\n", l.path)
			case types.Bool:
				fmt.Fprintf(&b, "\th = h * 31\n\tif %s {\n\t\th += 1\n\t}\n", l.path)
			default:
				fmt.Fprintf(&b, "\th = (h ^ mix(int(%s))) * 1099511628211\n", l.path)
			}
		}
		b.WriteString("\treturn mix(h)\n")
		return b.String()
	}
	switch k.Kind {
	case types.String: // FNV-1a over the characters
		return "\th := -3750763034362895579\n\tfor _, c := range k {\n\t\th = (h ^ int(c)) * 1099511628211\n\t}\n\treturn mix(h)\n"
	case types.Bool:
		return "\tif k {\n\t\treturn 1\n\t}\n\treturn 2\n"
	}
	return "\treturn mix(int(k))\n"
}

// rangeMap lowers `for k, v := range m { body }` into a loop over a copy of the keys (in insertion order):
//
//	{
//		#rx := m                          // already declared by rangeFor
//		#rk := #rx.keys()
//		#rn := #rk.len()
//		for #ri := 0; #ri < #rn; #ri += 1 {
//			k := #rk[#ri]
//			switch #rx.get(k) {           // without v: if #rx.has(k) { body }
//			case Some(v):
//				{ body }
//			default:
//			}
//		}
//	}
//
// That way the body may change the map: a deleted key is skipped, a new one is not visited, and a changed
// value is seen.
func (c *checker) rangeMap(s *ast.RangeFor, rx *ast.VarDecl) {
	pos := s.Pos
	b := func() ast.Base { return ast.Base{Pos: pos} }
	sb := func() ast.StmtBase { return ast.StmtBase{Pos: pos} }
	id := func(n string) *ast.Ident { return &ast.Ident{Base: b(), Name: n} }
	call := func(x ast.Expr, m string, args ...ast.Expr) *ast.Call {
		return &ast.Call{Base: b(), Fun: &ast.Selector{Base: b(), X: x, Name: m}, Args: args}
	}
	if s.Key != "_" && s.Key == s.Val {
		c.fail(s.ValPos, "'%s' is already declared in this block", s.Val)
	}
	key := s.Key
	if key == "_" {
		key = "#rkey"
	}
	rk := &ast.VarDecl{StmtBase: sb(), Name: "#rk", Init: call(id("#rx"), "keys")}
	rn := &ast.VarDecl{StmtBase: sb(), Name: "#rn", Init: call(id("#rk"), "len")}
	var inner ast.Stmt
	if s.Val != "" && s.Val != "_" {
		inner = &ast.Switch{StmtBase: sb(), Tag: call(id("#rx"), "get", id(key)), Clauses: []*ast.CaseClause{
			{Pos: pos, Exprs: []ast.Expr{&ast.Call{Base: b(), Fun: id("Some"), Args: []ast.Expr{&ast.Ident{Base: ast.Base{Pos: s.ValPos}, Name: s.Val}}}},
				Body: []ast.Stmt{s.Body}},
			{Pos: pos, Default: true},
		}}
	} else {
		inner = &ast.If{StmtBase: sb(), Cond: call(id("#rx"), "has", id(key)), Then: s.Body}
	}
	body := &ast.Block{StmtBase: sb(), Stmts: []ast.Stmt{
		&ast.VarDecl{StmtBase: ast.StmtBase{Pos: s.KeyPos}, Name: key, Init: &ast.Index{Base: b(), X: id("#rk"), Index: id("#ri")}},
		inner,
	}}
	loop := &ast.For{StmtBase: sb(),
		Init: &ast.VarDecl{StmtBase: sb(), Name: "#ri", Init: &ast.IntLit{Base: b(), Value: 0}},
		Cond: &ast.Binary{Base: b(), Op: lexer.LSS, X: id("#ri"), Y: id("#rn")},
		Post: &ast.Assign{StmtBase: sb(), LHS: id("#ri"), RHS: &ast.IntLit{Base: b(), Value: 1}, Op: lexer.ADD},
		Body: body}
	c.stmt(rk)
	c.stmt(rn)
	c.stmt(loop)
	c.pop()
	s.Lowered = &ast.Block{StmtBase: sb(), Stmts: []ast.Stmt{rx, rk, rn, loop}}
}

type keyLeaf struct {
	path string
	t    *types.Type
}

// keyLeaves: the simple fields of a struct key, as paths (k.pos.x).
func keyLeaves(t *types.Type, path string) []keyLeaf {
	if t.Kind != types.Struct {
		return []keyLeaf{{path, t}}
	}
	var out []keyLeaf
	for _, f := range t.Struct.Fields {
		out = append(out, keyLeaves(f.Type, path+"."+f.Name)...)
	}
	return out
}

// structKeyCode: the bodies of sameKey (all fields equal) and copyKey (a new struct with the same fields) for a
// struct key.
func structKeyCode(k *types.Type) (same, cp string) {
	var conds []string
	for _, l := range keyLeaves(k, "") {
		conds = append(conds, "a"+l.path+" == b"+l.path)
	}
	if len(conds) == 0 {
		conds = []string{"true"}
	}
	var lit func(t *types.Type, path string) string
	lit = func(t *types.Type, path string) string {
		var fs []string
		for _, f := range t.Struct.Fields {
			v := path + "." + f.Name
			if f.Type.Kind == types.Struct {
				v = lit(f.Type, v)
			}
			fs = append(fs, f.Name+": "+v)
		}
		return "{" + strings.Join(fs, ", ") + "}"
	}
	return "\treturn " + strings.Join(conds, " && ") + "\n", "\treturn K" + lit(k, "k") + "\n"
}
