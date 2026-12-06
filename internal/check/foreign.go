package check

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/types"
)

// ---------- C libraries (extern blocks) ----------
//
// A function in an extern block is a C function; cgr calls it through a wrapper (made by codegen) that converts the
// values. Only types with a safe conversion are allowed:
//
//	int, uint, byte, float, bool   as the C number types (the C compiler converts, as for any C call)
//	string                         a copy with a 0 after it, valid during the call (a string with a 0 in it panics)
//	[]byte                         two C arguments: a pointer to the bytes and their number
//	a handle type                  the C pointer it holds (a closed or empty handle panics)
//
// Results: the number types and bool, string (copied; with free "f" the C string is released afterwards), a handle
// (the new object owns the pointer and releases it with the free function of its type; NULL panics), and
// Option<string> or Option<handle> (NULL is None).

// checkForeign checks the signature of a C function.
func (c *checker) checkForeign(fn *ast.FuncDecl) {
	if fn.Method {
		c.fail(fn.Pos, "a C function cannot be a method")
	}
	for i, p := range fn.Params {
		p.Var = &ast.Var{Pos: p.Pos, Name: p.Name, Type: p.T, CName: fmt.Sprintf("a%d_%s", i, p.Name)}
		switch t := p.T; {
		case foreignNumber(t), t.Kind == types.String, t.Kind == types.Array && t.Elem.Kind == types.Byte, t.IsHandle():
		default:
			c.fail(p.Pos, "parameter %s of C function %s: %s cannot be passed to C (allowed: int, uint, byte, float, bool, string, []byte and handle types)",
				p.Name, fn.Name, t)
		}
	}
	r := fn.Ret
	switch {
	case r.Kind == types.Void, foreignNumber(r), r.Kind == types.String, r.IsHandle():
	case r.Kind == types.Option && (r.Elem.Kind == types.String || r.Elem.IsHandle()):
	default:
		c.fail(fn.Result.Pos, "the result of C function %s: %s cannot come from C (allowed: int, uint, byte, float, bool, string, a handle type, and Option of a string or handle)",
			fn.Name, r)
	}
	if fn.Foreign.Free != "" && !(r.Kind == types.String || r.Kind == types.Option && r.Elem.Kind == types.String) {
		c.fail(fn.Pos, "free \"%s\" releases a string result; %s does not return a string (a handle type has its own free)", fn.Foreign.Free, fn.Name)
	}
}

func foreignNumber(t *types.Type) bool {
	switch t.Kind {
	case types.Int, types.Uint, types.Byte, types.Float, types.Bool:
		return true
	}
	return false
}

// checkExtern checks the build settings of an extern block: the C files must exist next to the module.
func (c *checker) checkExtern(ext *ast.Extern) {
	for _, r := range ext.Lib {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_-.+", r)) {
			c.fail(ext.Pos, "extern \"%s\": the name of a library has only letters, digits and _ - . +", ext.Lib)
		}
	}
	for _, src := range ext.Sources {
		if filepath.IsAbs(src) || strings.Contains(filepath.ToSlash(src), "../") {
			c.fail(ext.Pos, "source \"%s\": a C file is given relative to the folder of the module, inside it", src)
		}
		if !strings.HasSuffix(src, ".c") {
			c.fail(ext.Pos, "source \"%s\": a C file ends in .c", src)
		}
		if _, err := os.Stat(filepath.Join(ext.Dir, src)); err != nil {
			c.fail(ext.Pos, "source \"%s\": there is no such file in the folder of the module", src)
		}
	}
}
