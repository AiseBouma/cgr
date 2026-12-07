package codegen

// ---------- primitives (type P primitive { x, y int }) ----------
//
// A primitive is a C struct used as a value: in variables, fields and array elements, passed and returned by value.
// It has no header and no type number; the memory management never sees it (its fields are no references).

import (
	"fmt"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/types"
)

// primDefs defines the primitives (each after the primitives in its fields) with their function _eq (==).
func (g *gen) primDefs(prims []*types.StructInfo) {
	done := map[*types.StructInfo]bool{}
	var def func(s *types.StructInfo)
	def = func(s *types.StructInfo) {
		if done[s] {
			return
		}
		done[s] = true
		for _, f := range s.Fields {
			if f.Type.IsPrimitive() {
				def(f.Type.Struct)
			}
		}
		c := structC(s)
		g.line("typedef struct %s {", c)
		for _, f := range s.Fields {
			g.line("    %s%s;", ctype(f.Type), f.CName)
		}
		if len(s.Fields) == 0 {
			g.line("    char f__empty;")
		}
		g.line("} %s;", c)
		var conds []string
		for _, f := range s.Fields {
			if f.Type.IsPrimitive() {
				conds = append(conds, fmt.Sprintf("%s_eq(a.%s, b.%s)", structC(f.Type.Struct), f.CName, f.CName))
			} else {
				conds = append(conds, fmt.Sprintf("a.%s == b.%s", f.CName, f.CName))
			}
		}
		if len(conds) == 0 {
			conds = []string{"true"}
		}
		g.line("static inline bool %s_eq(%s a, %s b) { return %s; }", c, c, c, strings.Join(conds, " && "))
	}
	for _, s := range prims {
		def(s)
	}
}

// plvalue is a C lvalue for the primitive e, so that a field of it can be changed in place: a variable, a field of an
// object (not of a constant: cgr_w), an element of an array (extended when the index is past the end, as a[i] = v), or
// a field of such a primitive (see check.addressable).
func (g *gen) plvalue(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Var.CName
	case *ast.Selector:
		if x.X.Type().IsPrimitive() {
			return "(" + g.plvalue(x.X) + ")." + x.Field.CName
		}
		owner, _ := g.lowner(x)
		return owner + "->" + x.Field.CName
	case *ast.Index:
		base, _ := g.lpath(x.X)
		base = g.w(base, x.Pos)
		i := g.expr(x.Index)
		g.nlabel++
		n := g.nlabel
		return fmt.Sprintf("(*({ cgr_arr *pa%d_ = (cgr_arr *)%s; int64_t pi%d_ = cgr_ext(pa%d_, %s, %d); &((%s *)pa%d_->data)[pi%d_]; }))",
			n, base, n, n, i, g.ln(x.Pos), elemC(x.X.Type()), n, n)
	}
	panic("plvalue: not addressable")
}
