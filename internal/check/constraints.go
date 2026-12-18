package check

import (
	"fmt"
	"sort"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/types"
)

// ---------- constraints of type parameters ----------
//
// `func max<T: Ordered>(a, b T) T`, `type Set<T: Key> struct {...}`, `func area<S: Shape>(s S)`, and unions such as
// `T: int | float` or a named one: `type Number interface { int | float }`. A constraint says which type arguments a
// generic accepts; it is checked in two places:
//
//   - at every use: max(p, q) with structs is an error at the call ("Point does not satisfy T: Ordered of max"), not
//     somewhere in the body of max;
//   - at the declaration: when every type parameter has a constraint with a known set of types (the built-in ones and
//     unions of types, not interfaces), the body is checked with every type of the set (one parameter at a time, the
//     others at their first type). So `func half<T: Number>(x T) T { return x % 2 }` is an error at %, because
//     T: Number allows float, even when half is only used with int. These instances are ordinary instances; one error
//     per generic is enough, the others are skipped.

// builtinCons are the built-in constraints, with what they allow (for messages) and the types the body is checked
// with. They are not reserved: a type with the same name in the module takes precedence.
var builtinCons = map[string]struct {
	allows string
	probe  []*types.Type
}{
	"Number":     {"int, byte, uint, float, and types with the methods add, sub, mul, div and cmp (bigint.Int)", []*types.Type{types.TInt, types.TByte, types.TUint, types.TFloat}},
	"Integer":    {"int, byte, uint, and types with the methods add, sub, mul, div, rem and cmp (bigint.Int)", []*types.Type{types.TInt, types.TByte, types.TUint}},
	"Ordered":    {"the types with < and >: the numbers (int, byte, uint, float), char, string, and types with a method cmp (bigint.Int)", []*types.Type{types.TInt, types.TByte, types.TUint, types.TFloat, types.TChar, types.TString}},
	"Comparable": {"the types with ==: every type except functions and links (Option and Result of such types)", []*types.Type{types.TInt, types.TByte, types.TUint, types.TFloat, types.TBool, types.TChar, types.TString}},
	"Key":        {"the types of map keys: int, uint, byte, char, bool, string, and arrays, Options, structs and enums of those (or with hash and equals)", []*types.Type{types.TInt, types.TByte, types.TUint, types.TChar, types.TBool, types.TString}},
}

// constraint is a resolved constraint: a type argument must be one of types, belong to one of builtins, or implement
// one of ifaces.
type constraint struct {
	text     string
	types    []*types.Type
	builtins []string
	ifaces   []*types.IfaceInfo
}

// typeParamCons: the resolved constraints of a generic (nil entries: none), made once.
type typeParamCons struct {
	done bool
	list []*constraint
}

// unionDecl: a constraint interface and its module (its terms are resolved when it is first used).
type unionDecl struct {
	decl     *ast.InterfaceDecl
	mod      *ast.Module
	resolved *constraint
	busy     bool
}

// probe: the instances made to check the body of a generic against its constraints.
type probe struct {
	of  any    // the genFunc or genStruct
	why string // for messages: "T: Number allows float"
}

// constraints returns the constraints of a generic (resolved in its module the first time).
func (c *checker) constraints(tc *typeParamCons, names []string, decl []*ast.Constraint, mod *ast.Module) []*constraint {
	if tc.done {
		return tc.list
	}
	tc.done = true
	if decl == nil {
		return nil
	}
	var list []*constraint
	c.inModule(mod, nil, func() {
		for _, d := range decl {
			if d == nil {
				list = append(list, nil)
				continue
			}
			list = append(list, c.resolveConstraint(d.Text(), d.Terms, names))
		}
	})
	tc.list = list
	return list
}

func (c *checker) resolveConstraint(text string, terms []*ast.TypeRef, params []string) *constraint {
	con := &constraint{text: text}
	for _, tr := range terms {
		if p := usesParam(tr, params); p != nil {
			c.fail(p.Pos, "a constraint cannot use a type parameter (%s)", p.Name)
		}
		if tr.Module == "" && len(tr.Args) == 0 {
			if _, ok := builtinCons[tr.Name]; ok && c.structs[tr.Name] == nil && c.ifaces[tr.Name] == nil && scopeOf(c.mod).genStructs[tr.Name] == nil {
				con.builtins = append(con.builtins, tr.Name)
				continue
			}
		}
		t := func() *types.Type {
			c.allowUnion = true
			defer func() { c.allowUnion = false }()
			return c.resolve(tr)
		}()
		switch {
		case t.Kind == types.Interface && t.Iface.Union:
			u := c.union(tr.Pos, t.Iface)
			con.types = append(con.types, u.types...)
			con.builtins = append(con.builtins, u.builtins...)
			con.ifaces = append(con.ifaces, u.ifaces...)
		case t.Kind == types.Interface:
			con.ifaces = append(con.ifaces, t.Iface)
		default:
			con.types = append(con.types, t)
		}
	}
	return con
}

// usesParam returns the place in tr that names one of the type parameters, or nil.
func usesParam(tr *ast.TypeRef, params []string) *ast.TypeRef {
	if tr == nil {
		return nil
	}
	if tr.Module == "" && len(tr.Args) == 0 {
		for _, p := range params {
			if tr.Name == p {
				return tr
			}
		}
	}
	for _, a := range tr.Args {
		if u := usesParam(a, params); u != nil {
			return u
		}
	}
	return usesParam(tr.Ret, params)
}

// union resolves the terms of a constraint interface.
func (c *checker) union(pos diag.Pos, i *types.IfaceInfo) *constraint {
	u := c.inst.unions[i]
	if u.resolved != nil {
		return u.resolved
	}
	if u.busy {
		c.fail(pos, "constraint %s contains itself", i.Name)
	}
	u.busy = true
	defer func() { u.busy = false }()
	var con *constraint
	c.inModule(u.mod, nil, func() {
		var s []string
		for _, t := range u.decl.Terms {
			s = append(s, t.Text())
		}
		con = c.resolveConstraint(strings.Join(s, " | "), u.decl.Terms, nil)
	})
	u.resolved = con
	return con
}

// declareUnion records a constraint interface (declareNames).
func (c *checker) declareUnion(d *ast.InterfaceDecl) {
	if len(d.Methods) > 0 {
		c.fail(d.Pos, "interface %s lists types and methods: a constraint lists only types (int | float), an interface only methods", d.Name)
	}
	d.Info.Union = true
	var s []string
	for _, t := range d.Terms {
		s = append(s, t.Text())
	}
	d.Info.UnionText = strings.Join(s, " | ")
	if c.inst.unions == nil {
		c.inst.unions = map[*types.IfaceInfo]*unionDecl{}
	}
	c.inst.unions[d.Info] = &unionDecl{decl: d, mod: c.mod}
}

// allowed: does t satisfy con? If not, why not.
func (c *checker) allowed(t *types.Type, con *constraint) string {
	for _, u := range con.types {
		if u == t {
			return ""
		}
	}
	for _, b := range con.builtins {
		if c.builtinAllows(b, t) {
			return ""
		}
	}
	var why []string
	for _, i := range con.ifaces {
		switch t.Kind {
		case types.Struct:
			w := c.implements(t.Struct, i)
			if w == "" {
				return ""
			}
			why = append(why, w)
		case types.Interface:
			if ifaceHas(t.Iface, i) {
				return ""
			}
			why = append(why, fmt.Sprintf("interface %s does not have all methods of %s", t, i.Type))
		default:
			why = append(why, fmt.Sprintf("%s has no methods, so it does not implement %s", t, i.Type))
		}
	}
	for _, b := range con.builtins {
		why = append(why, b+" allows "+builtinCons[b].allows)
	}
	if len(con.types) > 0 && len(con.builtins) == 0 && len(con.ifaces) == 0 {
		var s []string
		for _, u := range con.types {
			s = append(s, u.String())
		}
		why = append(why, "the allowed types are "+strings.Join(s, ", "))
	}
	return strings.Join(why, "; ")
}

func (c *checker) builtinAllows(name string, t *types.Type) bool {
	k := t.Kind
	num := (t.IsNumeric() && k != types.UntypedInt) || c.arithType(t, false)
	switch name {
	case "Number":
		return num
	case "Integer":
		return (t.IsInteger() && k != types.UntypedInt) || c.arithType(t, true)
	case "Ordered":
		return num || k == types.Char || k == types.String || c.opMethod(t, "cmp", 2) != nil
	case "Comparable":
		return num || types.Comparable(t)
	case "Key":
		why, _ := c.keyWhy(t)
		return why == ""
	}
	return false
}

// satisfies checks the type arguments of generic name against its constraints, at pos (where it is used).
func (c *checker) satisfies(pos diag.Pos, name string, params []string, cons []*constraint, args []*types.Type) {
	for i, con := range cons {
		if con == nil || i >= len(args) {
			continue
		}
		if why := c.allowed(args[i], con); why != "" {
			c.fail(pos, "%s: %s does not satisfy the constraint %s: %s", name, args[i], params[i]+": "+con.text, why)
		}
	}
}

// probeSet: the types the body is checked with for constraint con, or nil when they are not known (an interface).
func probeSet(con *constraint) []*types.Type {
	if con == nil || len(con.ifaces) > 0 {
		return nil
	}
	var set []*types.Type
	seen := map[*types.Type]bool{}
	add := func(t *types.Type) {
		if !seen[t] {
			seen[t] = true
			set = append(set, t)
		}
	}
	for _, b := range con.builtins {
		for _, t := range builtinCons[b].probe {
			add(t)
		}
	}
	for _, t := range con.types {
		add(t)
	}
	return set
}

// probeGenerics checks the constraints of the generics of module m, and the bodies of those whose every type parameter
// has a constraint with a known set of types (see the top of this file). Not for the standard library.
func (c *checker) probeGenerics(m *ast.Module) {
	if m.Std {
		return
	}
	sc := scopeOf(m)
	type gen struct {
		pos     diag.Pos
		name    string
		params  []string
		cons    func() []*constraint
		inst    func(args []*types.Type)
		of      any
		hasCons bool
	}
	var gens []gen
	for _, g := range sc.genFuncs {
		g := g // (the closures below keep this generic, not the last one of the loop)
		gens = append(gens, gen{g.decl.Pos, g.decl.Name, g.decl.TypeParams,
			func() []*constraint { return c.constraints(&g.cons, g.decl.TypeParams, g.decl.Constraints, g.mod) },
			func(args []*types.Type) { c.instFunc(g.decl.Pos, g, args) }, g, g.decl.Constraints != nil})
	}
	for _, g := range sc.genStructs {
		g := g
		gens = append(gens, gen{g.decl.Pos, g.decl.Name, g.decl.TypeParams,
			func() []*constraint { return c.constraints(&g.cons, g.decl.TypeParams, g.decl.Constraints, g.mod) },
			func(args []*types.Type) { c.instStruct(g.decl.Pos, g, args) }, g, g.decl.Constraints != nil})
	}
	sort.Slice(gens, func(i, j int) bool {
		a, b := gens[i].pos, gens[j].pos
		return a.Line < b.Line || (a.Line == b.Line && a.Col < b.Col)
	})
	if c.inst.probeBad == nil {
		c.inst.probeBad = map[any]bool{}
	}
	for _, g := range gens {
		if !g.hasCons {
			continue
		}
		var cons []*constraint
		if !c.try(func() { cons = g.cons() }) {
			continue
		}
		sets := make([][]*types.Type, len(g.params))
		ok := len(cons) == len(g.params)
		for i := 0; ok && i < len(cons); i++ {
			sets[i] = probeSet(cons[i])
			ok = len(sets[i]) > 0
		}
		if !ok {
			continue
		}
		base := make([]*types.Type, len(sets))
		for i, s := range sets {
			base[i] = s[0]
		}
		for i, s := range sets {
			for k, t := range s {
				if (i > 0 && k == 0) || c.inst.probeBad[g.of] {
					continue // the instance with only first types is made once
				}
				args := append([]*types.Type(nil), base...)
				args[i] = t
				p := &probe{of: g.of, why: fmt.Sprintf("%s: %s allows %s", g.params[i], cons[i].text, t)}
				saved := c.inst.probing
				c.inst.probing = p
				n := len(c.errs.Errs)
				c.try(func() {
					defer func() {
						if r := recover(); r != nil {
							if e, ok := r.(*diag.Error); ok {
								panic(&diag.Error{Pos: e.Pos, Msg: e.Msg + " (in " + shownName(g.name, args) + ": " + p.why + ")"})
							}
							panic(r)
						}
					}()
					g.inst(args)
				})
				c.inst.probing = saved
				if len(c.errs.Errs) > n {
					c.inst.probeBad[g.of] = true
				}
			}
		}
	}
}
