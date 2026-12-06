package codegen

// ---------- C libraries (extern blocks) ----------
//
// A function of an extern block gets a wrapper with the C name of a cgr function (cgr_c_<module>name), so it is
// called like any other function. The wrapper converts the arguments (see check/foreign.go), calls the C function and
// converts the result. A handle type is a struct with one field, the C pointer (f_p); its type description has a
// finalizer (cgr_cfree_<struct>) that releases the pointer with the free function of the type when the object is
// freed.
//
// What the C compiler and the linker need is written at the top of the C file as comments (/*@FFI ...*/): the
// libraries, options and C files (ForeignBuild reads them back), and a hash of the C files and headers next to the
// module, so that the build caches notice a change in them.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"cgr/internal/ast"
	"cgr/internal/types"
)

const ffiMark = "/*@FFI "

// writeForeignMarks writes the build settings of the extern blocks of the program.
func writeForeignMarks(out *strings.Builder, mods []*ast.Module) {
	for _, m := range mods {
		for _, ext := range m.File.Externs {
			if ext.Lib != "" {
				fmt.Fprintf(out, "%slib %s*/\n", ffiMark, strconv.Quote(ext.Lib))
			}
			for _, f := range ext.CFlags {
				fmt.Fprintf(out, "%scflag %s*/\n", ffiMark, strconv.Quote(f))
			}
			for _, f := range ext.Links {
				fmt.Fprintf(out, "%slink %s*/\n", ffiMark, strconv.Quote(f))
			}
			for _, s := range ext.Sources {
				fmt.Fprintf(out, "%ssource %s*/\n", ffiMark, strconv.Quote(filepath.ToSlash(filepath.Join(ext.Dir, s))))
			}
			if h := localHash(ext); h != "" {
				fmt.Fprintf(out, "%shash %s*/\n", ffiMark, strconv.Quote(h))
			}
		}
	}
}

// localHash: a hash of the C files of the block and of the headers in the folder of the module ("" if none).
func localHash(ext *ast.Extern) string {
	files := append([]string{}, ext.Sources...)
	if hs, _ := filepath.Glob(filepath.Join(ext.Dir, "*.h")); len(hs) > 0 {
		for _, h := range hs {
			files = append(files, filepath.Base(h))
		}
	}
	if len(files) == 0 {
		return ""
	}
	sort.Strings(files)
	h := sha256.New()
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(ext.Dir, f))
		fmt.Fprintf(h, "%s %d\n", f, len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Foreign is what a program with extern blocks needs to be compiled: libraries (pkg-config names, or names for
// -l), options for the compiler and the linker, and C files.
type Foreign struct {
	Libs, CFlags, Links, Sources []string
	Hashes                       []string // of the C files and headers next to the modules (for the build caches)
}

// ForeignBuild reads the build settings from the C code of a program (see writeForeignMarks).
func ForeignBuild(csrc string) Foreign {
	var f Foreign
	seen := map[string]bool{}
	for rest := csrc; ; {
		i := strings.Index(rest, "\n"+ffiMark)
		if i < 0 {
			break
		}
		rest = rest[i+1+len(ffiMark):]
		line, _, _ := strings.Cut(rest, "*/")
		kind, arg, _ := strings.Cut(line, " ")
		v, err := strconv.Unquote(arg)
		if err != nil || seen[kind+" "+v] {
			continue
		}
		seen[kind+" "+v] = true
		switch kind {
		case "lib":
			f.Libs = append(f.Libs, v)
		case "cflag":
			f.CFlags = append(f.CFlags, v)
		case "link":
			f.Links = append(f.Links, v)
		case "source":
			f.Sources = append(f.Sources, filepath.FromSlash(v))
		case "hash":
			f.Hashes = append(f.Hashes, v)
		}
	}
	return f
}

var pkgConfig sync.Map // name -> [2][]string{cflags, libs}

// Flags gives the options for the compiler and for the linker: those of pkg-config for a library it knows,
// otherwise -l<name>, then the options of cflags and link.
func (f Foreign) Flags() (cflags, ldflags []string) {
	for _, lib := range f.Libs {
		var r [2][]string
		if v, ok := pkgConfig.Load(lib); ok {
			r = v.([2][]string)
		} else {
			r[1] = []string{"-l" + lib}
			if out, err := exec.Command("pkg-config", "--cflags", lib).Output(); err == nil {
				if libs, err := exec.Command("pkg-config", "--libs", lib).Output(); err == nil {
					r = [2][]string{strings.Fields(string(out)), strings.Fields(string(libs))}
				}
			}
			pkgConfig.Store(lib, r)
		}
		cflags = append(cflags, r[0]...)
		ldflags = append(ldflags, r[1]...)
	}
	return append(cflags, f.CFlags...), append(ldflags, f.Links...)
}

// includes: the #include lines of an extern block: a header next to the module by its full path, another one as
// a system header.
func includes(ext *ast.Extern) string {
	var b strings.Builder
	for _, h := range ext.Headers {
		if _, err := os.Stat(filepath.Join(ext.Dir, h)); err == nil && !filepath.IsAbs(h) {
			fmt.Fprintf(&b, "#include %s\n", strconv.Quote(filepath.ToSlash(filepath.Join(ext.Dir, h))))
		} else {
			fmt.Fprintf(&b, "#include <%s>\n", h)
		}
	}
	return b.String()
}

// handleFree writes the finalizer of a handle type (called when the object is freed).
func (g *gen) handleFree(s *types.StructInfo, ext *ast.Extern) {
	c := structC(s)
	g.cur.WriteString(includes(ext))
	g.line("static void cgr_cfree_%s(cgr_header *h) {", c)
	g.line("    %s *o = (%s *)h;", c, c)
	g.line("    if (o->f_p) { %s((%s)(intptr_t)o->f_p); o->f_p = 0; }", s.Handle.Free, s.Handle.CType)
	g.line("}")
	g.line("")
}

// foreignFunc writes the wrapper of a C function.
func (g *gen) foreignFunc(fn *ast.FuncDecl) {
	ff := fn.Foreign
	cname := ff.CName
	if cname == "" {
		cname = fn.Name
	}
	g.cur.WriteString(includes(ff.Ext))
	g.cur.WriteString(strictOn)
	defer g.cur.WriteString(strictOff)
	g.line("%s {", signature(fn))
	g.mark(fn.Pos) // (a C compiler error in the wrapper is reported at the declaration)
	var args, pre, post []string
	closes := false // the C function is the free function of a handle argument: that handle is closed afterwards
	for _, p := range fn.Params {
		v := paramName(p)
		switch t := p.T; {
		case t.Kind == types.String:
			pre = append(pre, fmt.Sprintf("char *%s_c = cgr_cstr(%s);", v, v),
				fmt.Sprintf("if (!%s_c) cgr_panic_lib(%s);", v, cstringOf(fmt.Sprintf("%s: argument %s contains a 0 byte", fn.Name, p.Name))))
			args = append(args, v+"_c")
			post = append(post, fmt.Sprintf("free(%s_c);", v))
		case t.Kind == types.Array: // []byte: the bytes and their number
			args = append(args, fmt.Sprintf("(void *)%s->data", v), fmt.Sprintf("%s->len", v))
		case t.IsHandle():
			pre = append(pre, fmt.Sprintf("if (!%s->f_p) cgr_panic_lib(%s);", v,
				cstringOf(fmt.Sprintf("%s: the %s is closed or empty", fn.Name, t.Struct.Display()))))
			args = append(args, fmt.Sprintf("(%s)(intptr_t)%s->f_p", t.Struct.Handle.CType, v))
			if !closes && t.Struct.Handle.Free != "" && t.Struct.Handle.Free == cname {
				closes = true
				post = append(post, fmt.Sprintf("%s->f_p = 0;", v))
			}
		default:
			args = append(args, v)
		}
	}
	for _, l := range pre {
		g.line("    %s", l)
	}
	call := fmt.Sprintf("%s(%s)", cname, strings.Join(args, ", "))
	r := fn.Ret
	if r.Kind == types.Void {
		g.line("    %s;", call)
		for _, l := range post {
			g.line("    %s", l)
		}
		g.line("}")
		g.line("")
		return
	}
	opt := r.Kind == types.Option
	if opt {
		r = r.Elem
	}
	switch {
	case r.Kind == types.Bool:
		g.line("    bool r = (%s) != 0;", call)
	case r.Kind == types.String:
		g.line("    const char *r = (const char *)(%s);", call)
	case r.IsHandle():
		g.line("    %s r = (%s)(%s);", r.Struct.Handle.CType, r.Struct.Handle.CType, call)
	default:
		g.line("    %sr = (%s)(%s);", ctype(r), strings.TrimSpace(ctype(r)), call)
	}
	for _, l := range post {
		g.line("    %s", l)
	}
	switch {
	case r.Kind == types.String:
		if opt {
			g.line("    if (!r) return NULL;")
		} else {
			g.line("    if (!r) return cgr_os_cstr(\"\");")
		}
		g.line("    cgr_str *s = cgr_os_cstr(r);")
		if ff.Free != "" {
			g.line("    %s((void *)r);", ff.Free)
		}
		g.line("    return s;")
	case r.IsHandle():
		if opt {
			g.line("    if (!r) return NULL;")
		} else {
			g.line("    if (!r) cgr_panic_lib(%s);", cstringOf(fmt.Sprintf("%s returned no %s (NULL)", fn.Name, r.Struct.Display())))
		}
		c := structC(r.Struct)
		g.line("    %s *o = %s_new();", c, c)
		g.line("    o->f_p = (int64_t)(intptr_t)r;")
		g.line("    return o;")
	default:
		g.line("    return r;")
	}
	g.line("}")
	g.line("")
}

// strictOn and strictOff surround a wrapper: a C function without a prototype (no header declares it), or arguments
// that do not fit its parameters, are errors, not warnings (C would guess the types and pass garbage).
const strictOn = `#pragma GCC diagnostic push
#pragma GCC diagnostic error "-Wimplicit-function-declaration"
#pragma GCC diagnostic error "-Wint-conversion"
#pragma GCC diagnostic error "-Wincompatible-pointer-types"
`
const strictOff = "#pragma GCC diagnostic pop\n"

// cstringOf: s as a C string literal.
func cstringOf(s string) string { return cstring([]byte(s)) }
