package check

// ---------- map keys and set elements: hashing ----------
//
// A map key (or a set element) needs a hash, a test for the same key and a copy that the map keeps (so that changing
// the original afterwards does not change the key in the map). Map<K, V> and Set<K> (std/templates/collections.cgr)
// use hashOf(k), k == k2 and keyCopy(k); for the simple keys (numbers, bool, char, string, and structs of those)
// these are short functions that the C compiler inlines:
//
//   - arrays, Options, tuples, enums and structs whose contents can be keys: hashOf and == are derived from the
//     contents (as == itself, see derive.go);
//   - a struct or enum with the methods hash() int and equals(o T) bool: those decide, whatever its fields are
//     (equal values must have the same hash). One of the two without the other cannot be a key.
//
// hashOf(x) is also a builtin for the program: the hash of any value that can be a key, for writing hash() methods.

import (
	"fmt"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/std"
	"cgr/internal/types"
)

// ownKeyMethods: the methods hash() int and equals(o T) bool of t (nil if it has not got them).
func (c *checker) ownKeyMethods(t *types.Type) (hash, equals *ast.FuncDecl) {
	return c.ownMethod(t, "hash", false, types.TInt), c.ownMethod(t, "equals", true, types.TBool)
}

// keyWhy: why t cannot be a map key or a set element ("" if it can). structOnly: the reason is about a struct, enum or
// tuple (the messages then explain what such a key needs).
func (c *checker) keyWhy(t *types.Type) (why string, structOnly bool) {
	why = c.keyWhyIn(t, nil)
	return why, t.Kind == types.Struct
}

func (c *checker) keyWhyIn(t *types.Type, seen []*types.Type) string {
	if h, e := c.ownKeyMethods(t); h != nil || e != nil {
		switch {
		case h == nil:
			return fmt.Sprintf("%s has a method equals but no hash() int (equal keys must have the same hash; hashOf(x) helps to write it)", t)
		case e == nil:
			return fmt.Sprintf("%s has a method hash but no equals(o %s) bool", t, t)
		}
		if why := c.notSendable(t); why != "" {
			return "the map keeps a copy of a key, and " + why
		}
		return ""
	}
	for _, s := range seen {
		if s == t {
			return "it contains itself"
		}
	}
	in := t.Info()
	switch t.Shape() {
	case types.ShStruct, types.ShTuple, types.ShEnum, types.ShArray, types.ShOption, types.ShPrimitive:
		for _, p := range c.contents(nil, t, false) {
			if p.t.Info().Key == types.KeyValue {
				continue
			}
			if why := c.keyWhyIn(p.t, append(seen, t)); why != "" {
				if p.t.Kind == types.Struct || p.t.Kind == types.Array || p.t.Kind == types.Option {
					return why
				}
				if t.Shape() == types.ShStruct || t.Shape() == types.ShPrimitive {
					return "field '" + strings.TrimPrefix(strings.TrimSuffix(p.where, " of "+t.String()), "field ") + "' is a " + p.t.String()
				}
				return p.where + " is a " + p.t.String()
			}
		}
		return ""
	}
	if in.Key == types.KeyValue {
		return ""
	}
	if in.NoKey != "" {
		return in.NoKey
	}
	return "no"
}

// simpleFields: is t a number, bool, char or string, or a struct (or enum) of those? Then a copy of its fields is a
// complete copy.
func simpleFields(t *types.Type) bool {
	if t.Kind != types.Struct {
		return t.Info().Key == types.KeyValue
	}
	if sh := t.Shape(); sh != types.ShStruct && sh != types.ShEnum && sh != types.ShPrimitive { // (an enum: the tag and the fields of its struct)
		return false
	}
	for _, f := range t.Struct.Fields {
		if !simpleFields(f.Type) {
			return false
		}
	}
	return true
}

// hashOfCall checks the builtin hashOf(x).
func (c *checker) hashOfCall(e *ast.Call) *types.Type {
	if len(e.Args) != 1 {
		c.fail(e.Pos, "hashOf expects 1 argument, got %d", len(e.Args))
	}
	t := c.value(e.Args[0])
	if t.Kind == types.UntypedInt {
		t = types.TInt
	}
	if why, _ := c.keyWhy(t); why != "" {
		if why == "no" {
			why = "it cannot be a map key"
		}
		c.fail(e.Args[0].Position(), "hashOf(%s): %s", t, why)
	}
	fn := c.hashFunc(e.Pos, t)
	e.Func = fn
	if c.fn != nil {
		c.fn.Calls = append(c.fn.Calls, fn)
	}
	return types.TInt
}

// hashFunc gives the function hash(x T) int for type t (a type that can be a key), made the first time.
func (c *checker) hashFunc(pos diag.Pos, t *types.Type) *ast.FuncDecl {
	if c.inst.hashes == nil {
		c.inst.hashes = map[*types.Type]*ast.FuncDecl{}
	}
	if fn := c.inst.hashes[t]; fn != nil {
		return fn
	}
	d := c.deriveTypes(t, func(d *derivation, t *types.Type) []part {
		if h, _ := c.ownKeyMethods(t); h != nil { // its own hash: not looked into
			return nil
		}
		return c.contents(d, t, true)
	}, nil)
	var b strings.Builder
	b.WriteString(`func hashValue(x T0) int {
	return h0(x)
}

private func mix(x int) int {
	x ^= x >> 33
	x *= -49064778989728563
	x ^= x >> 33
	x *= -4265267296055464877
	x ^= x >> 33
	return x
}
`)
	hasString := false
	for i, t := range d.list {
		fmt.Fprintf(&b, "\nprivate func h%d(x T%d) int {\n", i, i)
		w := func(format string, args ...any) { fmt.Fprintf(&b, "\t"+format+"\n", args...) }
		sub := func(e *types.Type, expr string) string { return fmt.Sprintf("h%d(%s)", d.index[e], expr) }
		combine := func(expr string) { w("h = (h ^ %s) * 1099511628211", expr) }
		if hm, _ := c.ownKeyMethods(t); hm != nil {
			w("return x.hash()")
			b.WriteString("}\n")
			continue
		}
		switch t.Shape() {
		case types.ShNumber, types.ShChar:
			w("return mix(int(x))")
		case types.ShBool:
			w("if x {\n\t\treturn 1\n\t}\n\treturn 2")
		case types.ShString: // FNV-1a over the characters (in C, see strHash below)
			w("return mix(strHash(x))")
			hasString = true
		case types.ShStruct, types.ShTuple, types.ShPrimitive:
			w("h := 17")
			for _, f := range t.Struct.Fields {
				combine(sub(f.Type, "x."+f.Name))
			}
			w("return mix(h)")
		case types.ShEnum: // the variant and its values
			w("h := 17 + x._tag")
			if !t.Struct.HasData() {
				w("return mix(h)")
				break
			}
			w("switch x._tag {")
			for _, v := range t.Struct.Variants {
				if len(v.Fields) == 0 {
					continue
				}
				w("case %d:", v.Tag)
				for _, f := range v.Fields {
					w("\th = (h ^ %s) * 1099511628211", sub(f.Type, "x."+f.Name))
				}
			}
			w("}")
			w("return mix(h)")
		case types.ShArray:
			w("h := x.len()")
			w("for _, e := range x {")
			w("\th = (h ^ %s) * 1099511628211", sub(t.Elem, "e"))
			w("}")
			w("return mix(h)")
		case types.ShOption:
			w("switch x {\n\tcase Some(v):\n\t\treturn mix(%s + 1)\n\tcase None:\n\t}\n\treturn 0", sub(t.Elem, "v"))
		default:
			w("return 0")
		}
		b.WriteString("}\n")
	}
	if hasString {
		b.WriteString(`
// Written in C (cgr_ext_hashof_strHash): FNV-1a over the characters of s, as h := -3750763034362895579 and then
// h = (h ^ int(c)) * 1099511628211 for every character c, but byte by byte for the ASCII ones.
private func strHash(s string) int
`)
	}
	m := c.instantiate("hashof", b.String(), d.aliases(), false, nil)
	fn := scopeOf(m).funcs["hashValue"]
	c.inst.hashes[t] = fn
	return fn
}

// keyHint explains in a message what a struct key (what: "a key", "an element") needs; nothing for a type with
// methods hash or equals (the message is about those).
func (c *checker) keyHint(t *types.Type, what string) string {
	if h, e := c.ownKeyMethods(t); h != nil || e != nil {
		return ""
	}
	return " (" + what + " that is a struct, enum or tuple must consist of values that can be keys, or have the methods hash() int and equals(o T) bool)"
}

// collections gives the module with the generic structs Map<K, V> and Set<K> (made the first time): map<K, V> and
// set<T> are their instances.
func (c *checker) collections() *ast.Module {
	if c.inst.colls == nil {
		c.inst.colls = c.instantiate("map", std.CollectionsTemplate(), map[string]*types.Type{}, true, nil)
	}
	return c.inst.colls
}

// keyCopyCall checks keyCopy(k) (in Map and Set): the copy of a key that the map keeps.
func (c *checker) keyCopyCall(e *ast.Call) *types.Type {
	if len(e.Args) != 1 {
		c.fail(e.Pos, "keyCopy expects 1 argument")
	}
	t := c.value(e.Args[0])
	fn := c.keyCopyFunc(t)
	e.Func = fn
	if c.fn != nil {
		c.fn.Calls = append(c.fn.Calls, fn)
	}
	return t
}

// keyCopyFunc gives the function copyKey(x T) T for key type t: the value itself for a number, bool, char or string
// (a string never changes), a new struct with the same fields for a struct of those, otherwise a clone.
func (c *checker) keyCopyFunc(t *types.Type) *ast.FuncDecl {
	if c.inst.copies == nil {
		c.inst.copies = map[*types.Type]*ast.FuncDecl{}
	}
	if fn := c.inst.copies[t]; fn != nil {
		return fn
	}
	body := "\treturn x.clone()\n"
	switch {
	case !t.IsHeap() || t.Kind == types.String:
		body = "\treturn x\n"
	case simpleFields(t):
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
		body = "\treturn T0" + lit(t, "x") + "\n"
	}
	m := c.instantiate("keycopy", "func copyKey(x T0) T0 {\n"+body+"}\n", map[string]*types.Type{"T0": t}, false, nil)
	fn := scopeOf(m).funcs["copyKey"]
	c.inst.copies[t] = fn
	return fn
}
