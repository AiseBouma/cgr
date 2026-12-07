package check

// ---------- derived functions: ==, println and JSON written per type ----------
//
// cgr has no reflection, so for x == y on structs, println(x) and json.encode(x) the compiler writes the functions:
// a module (in cgr) with one function per type that the value contains (eq3, show3, enc3/dec3 for type T3). The
// three operations share how such a module is made (this file): deriveTypes walks from the type through what it
// contains (the fields of a struct, the elements of an array, the keys and values of a map, the variants of an enum,
// the structs that implement an interface) and numbers every type it meets, T0 being the type itself; each operation
// only says which parts it visits (a struct with a method of its own for the operation is not looked into: its method
// is called) and what code it writes for a type of each shape (equal.go, show.go, jsoncodec.go).
//
// A method of the type itself takes the place of the derived function: toString() string for println and %v,
// equals(o T) bool for ==.

import (
	"fmt"

	"cgr/internal/ast"
	"cgr/internal/types"
)

// part is a type inside another one, with where it is (for a message: "field x of Point").
type part struct {
	t     *types.Type
	where string
	key   bool // the key of a map
}

// derivation: the types of one derived module, in the order they were met (list[i] is T<i>).
type derivation struct {
	list  []*types.Type
	index map[*types.Type]int
	kids  map[*types.Type][]*types.Type
	impls map[*types.Type][]*types.StructInfo
}

// deriveTypes lists t and every type reached from it through parts (depth first, in the order of the parts); check
// (if not nil) is called for every type first, with where it is ("" for t itself).
func (c *checker) deriveTypes(t *types.Type, parts func(d *derivation, t *types.Type) []part, check func(t *types.Type, where string)) *derivation {
	d := &derivation{index: map[*types.Type]int{}, kids: map[*types.Type][]*types.Type{}, impls: map[*types.Type][]*types.StructInfo{}}
	var visit func(t *types.Type, where string)
	visit = func(t *types.Type, where string) {
		if _, ok := d.index[t]; ok {
			return
		}
		d.index[t] = len(d.list)
		d.list = append(d.list, t)
		if check != nil {
			check(t, where)
		}
		ps := parts(d, t)
		for _, p := range ps {
			d.kids[t] = append(d.kids[t], p.t)
		}
		for _, p := range ps {
			visit(p.t, p.where)
		}
	}
	visit(t, "")
	return d
}

// aliases: T0, T1, ... for the module.
func (d *derivation) aliases() map[string]*types.Type {
	m := map[string]*types.Type{}
	for i, t := range d.list {
		m[fmt.Sprintf("T%d", i)] = t
	}
	return m
}

// cyclic: can a value of type s contain itself (through the parts visited)? Then a function that walks it must guard
// against walking a pair or an object twice.
func (d *derivation) cyclic(s *types.Type) bool {
	seen := map[*types.Type]bool{}
	stack := append([]*types.Type{}, d.kids[s]...)
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if x == s {
			return true
		}
		if seen[x] {
			continue
		}
		seen[x] = true
		stack = append(stack, d.kids[x]...)
	}
	return false
}

// contents gives the types a value of type t contains, as the derived functions visit them. enumFields: for an enum
// the fields of its struct (for the variants after the first one an Option of the value), otherwise the values of
// the variants themselves. The structs that implement an interface are recorded in d.impls.
func (c *checker) contents(d *derivation, t *types.Type, enumFields bool) []part {
	var ps []part
	switch t.Shape() {
	case types.ShMap:
		ps = append(ps, part{t.Struct.MapKey, "a key of " + t.String(), true}, part{t.Struct.MapVal, "a value of " + t.String(), false})
	case types.ShSet:
		ps = append(ps, part{t: t.Struct.SetElem, where: "an element of " + t.String()})
	case types.ShTuple:
		for k, e := range t.Struct.Tuple {
			ps = append(ps, part{t: e, where: fmt.Sprintf("element %d of %s", k, t)})
		}
	case types.ShEnum:
		for _, v := range t.Struct.Variants {
			if enumFields {
				for _, f := range v.Fields { // (a field that holds a value of the variant as an Option: that Option)
					ps = append(ps, part{t: f.Type, where: "field " + f.Name + " of " + t.String()})
				}
			} else {
				for i, vt := range v.Types {
					ps = append(ps, part{t: vt, where: "field " + v.Params[i] + " of " + t.String() + "." + v.Name})
				}
			}
		}
	case types.ShStruct, types.ShPrimitive:
		for _, f := range t.Struct.Fields {
			ps = append(ps, part{t: f.Type, where: "field " + f.Name + " of " + t.String()})
		}
	case types.ShArray:
		ps = append(ps, part{t: t.Elem, where: "an element of " + t.String()})
	case types.ShOption:
		ps = append(ps, part{t: t.Elem, where: "the value of " + t.String()})
	case types.ShResult:
		ps = append(ps, part{t: t.Elem, where: "the Ok value of " + t.String()}, part{t: t.Err, where: "the Err value of " + t.String()})
	case types.ShInterface:
		d.impls[t] = c.implementers(t.Iface)
		for _, s := range d.impls[t] {
			ps = append(ps, part{t: s.Type, where: "a " + s.Display() + " in " + t.String()})
		}
	}
	return ps
}

// ownMethod: the method name of struct type t with the signature of a derived function, func (x T) name(o T) ret
// with withArg, func (x T) name() ret without; nil if t has no such method (a private method does not count: the
// derived module could not call it).
func (c *checker) ownMethod(t *types.Type, name string, withArg bool, ret *types.Type) *ast.FuncDecl {
	if sh := t.Shape(); sh != types.ShStruct && sh != types.ShEnum && sh != types.ShPrimitive { // (maps and sets have methods of the template)
		return nil
	}
	fn := c.methods[t.Struct][name]
	if fn == nil || fn.Ret != ret || fn.Private {
		return nil
	}
	if withArg {
		if len(fn.Params) != 2 || fn.Params[1].T != t {
			return nil
		}
	} else if len(fn.Params) != 1 {
		return nil
	}
	return fn
}
