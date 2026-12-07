package check

// ---------- primitives: type P primitive { x, y int } ----------
//
// A primitive is a struct that is a value, like an int: it is stored where it is used (in a variable, a field, an
// array element) instead of being an object on the heap, so making one costs nothing and b := a copies it. Its fields
// are numbers, bool, char and other primitives. p.x = 1 changes the copy in p (a variable, a field or an array
// element); a primitive in a map, or one returned by a function, is a copy that cannot be changed in place.
// A primitive has methods, can be a map key and is compared by its fields (==); it cannot be an interface value,
// and has no identity (sameObject).

import (
	"cgr/internal/ast"
	"cgr/internal/types"
)

// declarePrimitive resolves the fields of primitive s.
func (c *checker) declarePrimitive(s *ast.StructDecl) {
	s.Info.Primitive = true
	for _, fd := range s.Fields {
		if s.Info.Field(fd.Name) != nil {
			c.fail(fd.Pos, "field '%s' occurs twice in %s", fd.Name, s.Info.Display())
		}
		ft := c.resolve(fd.Type)
		switch {
		case ft.Kind == types.Int, ft.Kind == types.Uint, ft.Kind == types.Byte, ft.Kind == types.Float, ft.Kind == types.Bool, ft.Kind == types.Char:
		case ft.IsPrimitive() || ft.Kind == types.Struct && ft.Struct.Primitive:
		default:
			c.fail(fd.Pos, "field '%s' of primitive %s is a %s: a primitive has fields of type int, uint, byte, float, bool, char or another primitive", fd.Name, s.Name, ft)
		}
		fl := &types.Field{Pos: fd.Pos, Name: fd.Name, Type: ft, CName: "f_" + fd.Name, HeapIdx: -1}
		s.Info.Fields = append(s.Info.Fields, fl)
		c.refField(fd.Pos, fl, s.Info.Type)
	}
}

// checkPrimitiveCycles: a primitive cannot contain itself (it would be infinitely large).
func (c *checker) checkPrimitiveCycles(s *ast.StructDecl) {
	var walk func(t *types.Type, path []string)
	walk = func(t *types.Type, path []string) {
		for _, f := range t.Struct.Fields {
			if !f.Type.IsPrimitive() {
				continue
			}
			if f.Type.Struct == s.Info {
				c.fail(s.NamePos, "primitive %s contains itself (field %s): a primitive is stored inline, so it cannot", s.Name, f.Name)
			}
			if len(path) < 50 {
				walk(f.Type, append(path, f.Name))
			}
		}
	}
	walk(s.Info.Type, nil)
}

// addressable: can a field of the primitive e be changed in place? A variable, a field of an object, an element of
// an array, or a field of such a primitive again.
func (c *checker) addressable(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Var != nil && x.Lit == nil
	case *ast.Selector:
		if x.Field == nil || x.Lit != nil {
			return false
		}
		return !x.X.Type().IsPrimitive() || c.addressable(x.X)
	case *ast.Index:
		return x.MapAt == nil && x.X.Type().Kind == types.Array
	}
	return false
}
