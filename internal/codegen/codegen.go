// Package codegen translates the checked syntax tree to C.
//
// Memory model (see runtime.h): structs and []byte live on the heap. Roots live on a global shadow stack:
//   - every heap variable, non-borrowed parameter and temporary registers the address of its C variable
//     (CGR_PUSH) with a static description (name, kind, scope depth);
//   - an assignment to a variable is a plain store (CGR_SET); the old value becomes a candidate;
//   - the end of a scope, a return, break or continue cuts the shadow stack back (CGR_POPTO);
//   - an assignment to a field registers owner+field as a parent of the new child (CGR_FSTORE);
//   - a return value stays rooted through cgr_ret_set until the caller has put it in a temporary.
//
// The actual cleanup (finding support, freeing unreachable objects) is deferred to cgr_flush(),
// which cgr_gc() calls once there are enough candidates, and at the end of the program.
package codegen

import (
	"cgr/internal/diag"
	"cgr/internal/sqlite3"
	"cgr/internal/std"
	_ "embed"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"cgr/internal/ast"
	"cgr/internal/lexer"
	"cgr/internal/types"
)

//go:embed runtime.h
var runtimeC string

const openSSLMark = "#define CGR_OPENSSL 1 /* the program uses TLS */\n"
const zlibMark = "#define CGR_ZLIB 1 /* the program uses gzip or zip */\n"
const webviewMark = "#define CGR_WEBVIEW 1 /* the program opens windows */\n"
const sqliteMark = "#define CGR_SQLITE 1 /* the program uses SQLite (linked with the bundled sqlite3.o) */\n"

// UsesSQLite reports whether the C source csrc uses the module sqlite (it is then linked with SQLite).
func UsesSQLite(csrc string) bool { return strings.Contains(csrc[:min(len(csrc), 600)], sqliteMark) }

// writeEmbeds writes the embedded files as string literals (printable ASCII as it is, the rest as three-digit octal
// escapes, so no escape can swallow the next character), and the tables cgr_embed_data and cgr_embed_len.
func writeEmbeds(out *strings.Builder, blobs [][]byte) {
	out.WriteString("#define CGR_EMBED 1 /* the program embeds files */\n#ifndef _GNU_SOURCE\n#define _GNU_SOURCE\n#endif\n#include <stdint.h>\n")
	for k, b := range blobs {
		fmt.Fprintf(out, "static const uint8_t cgr_embed_%d[%d] =\n\"", k, len(b)+1)
		col := 0
		for _, c := range b {
			if col >= 100 {
				out.WriteString("\"\n\"")
				col = 0
			}
			if c >= 32 && c < 127 && c != '"' && c != '\\' && c != '?' {
				out.WriteByte(c)
				col++
			} else {
				fmt.Fprintf(out, "\\%03o", c)
				col += 4
			}
		}
		out.WriteString("\";\n")
	}
	out.WriteString("static const uint8_t *const cgr_embed_data[] = {")
	for k := range blobs {
		fmt.Fprintf(out, " cgr_embed_%d,", k)
	}
	out.WriteString(" };\nstatic const int64_t cgr_embed_len[] = {")
	for _, b := range blobs {
		fmt.Fprintf(out, " %d,", len(b))
	}
	out.WriteString(" };\n")
}

// UsesWebview reports whether a generated C file uses the module webview (it then needs GTK and WebKitGTK on Linux).
// UsesZlib reports whether the C source csrc uses zlib (the modules gzip and zip).
func UsesZlib(csrc string) bool { return strings.Contains(csrc[:min(len(csrc), 600)], zlibMark) }

// UsesOpenSSL reports whether the C source csrc uses OpenSSL (TLS: net.dialTLS, https).
func UsesOpenSSL(csrc string) bool { return strings.Contains(csrc[:min(len(csrc), 600)], openSSLMark) }

func UsesWebview(csrc string) bool { return strings.Contains(csrc[:min(len(csrc), 600)], webviewMark) }

// Libs returns the libraries a generated C file must be linked with on this system: -lm, for TLS also OpenSSL, for
// gzip zlib (see LibsFor).
// Libs is LibsFor the system cgrc runs on, with SQLite compiled by cc when the program uses it (for the tests; cgrc
// itself adds SQLite for the compiler it uses).
func Libs(csrc string) []string {
	ffi := ForeignBuild(csrc)
	ffiC, ffiL := ffi.Flags()
	libs := append(append(append(ffiC, ffi.Sources...), ffiL...), LibsFor(csrc, runtime.GOOS == "windows")...)
	if UsesSQLite(csrc) {
		if obj, err := sqlite3.Object("cc"); err == nil {
			libs = append([]string{obj}, libs...)
		}
	}
	return libs
}

// LibsFor returns the libraries (and linker options) for a program for Linux and other Unix systems, or for Windows
// (MinGW-w64): there also Winsock, the shell (command line), BCrypt (random numbers), the certificate store (TLS),
// a static build (the program runs without MinGW's DLLs) and a main stack of 8 MB as on Linux.
func LibsFor(csrc string, windows bool) []string {
	head := csrc[:min(len(csrc), 600)]
	var libs []string
	if strings.Contains(head, openSSLMark) {
		libs = append(libs, "-lssl", "-lcrypto")
		if windows {
			libs = append(libs, "-lcrypt32")
		}
	}
	if strings.Contains(head, zlibMark) {
		libs = append(libs, "-lz")
	}
	if windows && strings.Contains(head, webviewMark) {
		libs = append(libs, "-lole32", "-lgdi32", "-lcomdlg32", "-lshlwapi", "-luuid")
	}
	if windows {
		libs = append(libs, "-lws2_32", "-lshell32", "-lbcrypt", "-lwinmm", "-luser32", "-ladvapi32", "-static", "-Wl,--stack,8388608")
	}
	return append(libs, "-lm")
}

func ctype(t *types.Type) string {
	switch t.Kind {
	case types.Bool:
		return "bool "
	case types.Int, types.UntypedInt:
		return "int64_t "
	case types.Byte:
		return "uint8_t "
	case types.Uint:
		return "uint64_t "
	case types.Float:
		return "double "
	case types.Char:
		return "int32_t "
	case types.String:
		return "cgr_str *"
	case types.Chan:
		return "cgr_chan *"
	case types.Link:
		return "cgr_link *"
	case types.Array:
		return "cgr_arr *"
	case types.Struct:
		if t.Struct.Primitive {
			return structC(t.Struct) + " " // a value
		}
		return structC(t.Struct) + " *"
	case types.Interface:
		return "void *" // a struct object of one of the types that implement the interface
	case types.Func:
		return "cgr_fnobj *" // a function object: #call (the C function, see typedef) and the captured values
	case types.Option:
		if t.Elem.IsHeap() {
			return ctype(t.Elem) // Option<struct>: the same reference, NULL means None
		}
		return "cgr_" + t.Mangle() + " " // Option<int>: a value {has, v}
	case types.Result:
		return "cgr_" + t.Mangle() + " *"
	case types.Void:
		return "void "
	}
	panic("no C type for " + t.String())
}

// resC is the C name of the struct of a Result instance.
func resC(t *types.Type) string { return "cgr_" + t.Mangle() }

// retC is the C type of the result of a function. A Result is returned as a value (resC_v: tag and both values, no
// heap object): it has no identity that a program can observe (it cannot change and cannot be compared with ==), so
// a copy is the same as sharing. The caller unpacks it directly (?, switch, return) and only makes an object of it
// (resC_box) when it is stored. Its one active heap value (if any) is kept rooted by the return register.
func retC(t *types.Type) string {
	if t.Kind == types.Result {
		return resC(t) + "_v "
	}
	return ctype(t)
}

// resultRefs: can a Result of type t hold a heap value (then its active value must be rooted)?
func resultRefs(t *types.Type) bool { return t.Elem.IsHeap() || t.Err.IsHeap() }

// directResult: e is a call of a function that returns a Result (as a value, see retC).
func directResult(e ast.Expr) (*ast.Call, bool) {
	c, ok := directCall(e)
	if !ok || e.Type().Kind != types.Result {
		return nil, false
	}
	return c, true
}

// discardResult: the C code for a call whose result is not used.
func discardResult(rt *types.Type, call string) string {
	switch {
	case rt.Kind == types.Result:
		return fmt.Sprintf("    { %s_v r = %s; void *rr = %s_ref(r); cgr_ret_clear(); if (rr) cgr_drop((cgr_header *)rr); }\n", resC(rt), call, resC(rt))
	case rt.IsHeap():
		return fmt.Sprintf("    void *r = (void *)%s;\n    cgr_ret_clear();\n    if (r) cgr_drop((cgr_header *)r);\n", call)
	}
	return fmt.Sprintf("    %s;\n", call)
}

// needsObject: the default value of this type is a new heap object (instead of 0 or NULL).
func needsObject(t *types.Type) bool {
	return t.Kind == types.Array || t.Kind == types.Struct && !t.Struct.Primitive || t.Kind == types.Result || t.Kind == types.String || t.Kind == types.Chan || t.Kind == types.Link
}

// elemC is the C type of the elements of an array (without a trailing space, for casts).
func elemC(t *types.Type) string { return strings.TrimSpace(ctype(t.Elem)) }

// extFn is the function that extends an array when a write goes past the end. If zeros are fine for the new
// elements (numbers, bool, Option), that is cgr_ext; otherwise a generated function that gives them a new object.
func extFn(t *types.Type) string {
	if !types.HasDefault(t.Elem) { // no default value: writes only up to and including the end (then the array grows by 1)
		return "cgr_ext_strict"
	}
	if needsObject(t.Elem) {
		return "cgr_" + t.Mangle() + "_ext"
	}
	return "cgr_ext"
}

// resultHeapIdx returns the field index (among the heap fields) of the Ok and the Err field of a Result, or -1.
func resultHeapIdx(t *types.Type) (ok, err int) {
	ok, err = -1, -1
	n := 0
	if t.Elem.IsHeap() {
		ok = n
		n++
	}
	if t.Err.IsHeap() {
		err = n
	}
	return
}

func structC(s *types.StructInfo) string { return "cgr_S_" + s.Prefix + s.Name }

// tidName is the name of the type number of a struct, array, channel or link type (a #define, see Generate).
func tidName(t *types.Type) string { return "CGR_TID_" + t.Mangle() }

type gen struct {
	markFiles map[string]int // the files of the #line markers (see mark)
	markNames []string
	out       strings.Builder
	cur       *strings.Builder  // where line() writes to: g.out, or the buffer of the function being generated
	pushed    bool              // has the current function put anything on the shadow stack?
	lits      map[string]string // the slots of the string literals of the current function (see strLit)
	litSlots  []string          // their names, in order
	trusted   bool              // the current function is part of a map or sort module: no frozen checks (see w)
	userFn    bool              // the current function belongs to the program, not to the standard library
	ucalls    bool              // ... and calls the standard library (see cgr_ucall in the runtime)
	ind       int
	scopes    []scopeInfo
	ntmp      int
	hoist     []string // lines that must come before the current statement
	temps     []string // temporary slots that are taken off the shadow stack after the statement
	gc        bool     // this statement can detach objects: call cgr_gc()
	loops     []loopInfo
	nlabel    int
	fnRet     *types.Type // result type of the function being generated
	rawResult bool        // callEx: return a Result call as a value, not boxed (see resultValue)
	arrTid    map[*types.Type]int
	structTid map[*types.StructInfo]int // type number of every array and channel instance ([]byte is 0)
	files     map[string]int            // source files for panic messages (0 = the main program)
	fileNames []string
	mainDir   string          // the folder of the main program
	nrun      int             // number of run statements in the function (for the names of their starters)
	fnBase    string          // the C name of the function without cgr_ (for the names of its starters)
	fnDefer   bool            // the function being generated contains a defer
	runDecl   strings.Builder // prototypes of the starters of run statements
	runDefs   strings.Builder // the starters themselves
	fwDefs    strings.Builder // wrappers of named functions used as values (see funcValue)
	fwDone    map[*ast.FuncDecl]bool
	fnvalTid  int
	fmtArgs   [][]string // the temporaries of the arguments of the enclosing #fmtargs (fmt.printf with * or [n])
}

// scopeInfo describes a block: the C variable with the stack height at its start, and how many
// heap variables in this block have been pushed on the shadow stack.
type scopeInfo struct {
	sp    string
	slots int
}

// loopInfo describes an enclosing for loop for break/continue.
type loopInfo struct {
	sp        string // C variable with the stack height inside the loop (after the init variables)
	label     string // C label right before the post statement
	usedLabel bool
}

// Generate returns a complete, self-contained C file for a program with all its modules (in the order of load and
// check). Only functions reachable from main are generated.
func Generate(mods []*ast.Module) string {
	g := &gen{files: map[string]int{}, markFiles: map[string]int{}}
	g.cur = &g.out
	g.out.WriteString(secFlags + "\n") // (the sections are for Split)
	writeForeignMarks(&g.out, mods)
	for _, m := range mods { // TLS and gzip: parts of the runtime with a library of their own (see Libs)
		for _, fn := range m.File.Funcs {
			if !m.Std || !fn.Reached {
				continue
			}
			if (m.Name == "net" && (fn.Name == "sysTLSClient" || fn.Name == "sysTLSServer")) ||
				(m.Name == "crypto" && strings.HasPrefix(fn.Name, "sys")) {
				g.out.WriteString(openSSLMark)
				break
			}
			if (m.Name == "gzip" && (fn.Name == "sysCompress" || fn.Name == "sysDecompress")) ||
				(m.Name == "zip" && (fn.Name == "sysDeflate" || fn.Name == "sysInflate")) {
				g.out.WriteString(zlibMark)
				break
			}
			if m.Name == "webview" && strings.HasPrefix(fn.Name, "sys") { // (the C side of webview: windows, screens, notify, ...)
				g.out.WriteString(webviewMark)
				break
			}
			if m.Name == "sqlite" && strings.HasPrefix(fn.Name, "sys") {
				g.out.WriteString(sqliteMark)
				break
			}
		}
	}
	for _, m := range mods { // files of embed.file / embed.dir: static arrays before the runtime (cgr_ext_embed_sysBlob)
		if m.Path == "" && len(m.Embeds) > 0 {
			g.out.WriteString(secEmbeds + "\n")
			writeEmbeds(&g.out, m.Embeds)
		}
	}
	g.out.WriteString(secRuntime + "\n")
	g.out.WriteString(runtimeC)
	g.out.WriteString("\n" + secDecls + "\n")
	f := &ast.File{}
	var prims []*types.StructInfo // primitives: C structs as values, without a type number (see primDefs)
	for _, m := range mods {
		for _, s := range m.File.Structs {
			if s.Primitive {
				prims = append(prims, s.Info)
			} else {
				f.Structs = append(f.Structs, s)
			}
		}
		for _, fn := range m.File.Funcs {
			if fn.Reached && (!fn.Extern || fn.Foreign != nil) { // external functions are in the runtime (C functions get a wrapper)
				f.Funcs = append(f.Funcs, fn)
			}
		}
	}
	g.files[mods[len(mods)-1].File.Name] = 0 // the main program: panics only report the line
	g.mainDir = filepath.Dir(mods[len(mods)-1].File.Name)
	g.fileNames = []string{""}
	// The files of the standard library have fixed numbers (1, 2, ...), the same in every program, so the locations
	// in the code of a module do not depend on the rest of the program; the program's own files come after them.
	for _, name := range stdFiles() {
		g.files[name] = len(g.fileNames)
		g.fileNames = append(g.fileNames, name)
	}
	if len(g.fileNames) > 100 {
		panic("more than 99 files in the standard library: the program's own files start at number 100 (see ln)")
	}

	// First the names of structs and Results (references), then Option<int> etc. (plain values without a heap object)
	// and the function types; the last two can occur in each other, so in the order of what they need.
	for _, s := range f.Structs {
		g.line("typedef struct %s %s;", structC(s.Info), structC(s.Info))
	}
	g.primDefs(prims)
	for _, r := range types.Results {
		g.line("typedef struct %s %s;", resC(r), resC(r))
		g.line("typedef struct %s_v %s_v;", resC(r), resC(r)) // the value form (see retC): defined with the struct
	}
	done := map[*types.Type]bool{}
	for _, o := range types.Options {
		g.typedef(o, done)
	}
	for _, ft := range types.Funcs {
		g.typedef(ft, done)
	}
	// the type numbers, and their names: the code uses the names, so it does not depend on the numbering of the
	// types of the whole program (see Split)
	g.structTid = map[*types.StructInfo]int{}
	for i, s := range f.Structs {
		g.structTid[s.Info] = i + 2 // type number 0 is []byte, 1 is string
		g.line("#define %s %d", tidName(s.Info.Type), i+2)
	}
	for i, r := range types.Results {
		g.line("#define %s %d", tidName(r), len(f.Structs)+2+i)
	}
	g.arrTid = map[*types.Type]int{types.TBytes: 0}
	for i, a := range types.Arrays {
		g.arrTid[a] = len(f.Structs) + len(types.Results) + 2 + i
	}
	for i, ch := range types.Chans {
		g.arrTid[ch] = len(f.Structs) + len(types.Results) + len(types.Arrays) + 2 + i
	}
	for i, l := range types.Links {
		g.arrTid[l] = len(f.Structs) + len(types.Results) + len(types.Arrays) + len(types.Chans) + 2 + i
	}
	seenTid := map[*types.Type]bool{}
	for _, t := range append(append(append([]*types.Type{types.TBytes}, types.Arrays...), types.Chans...), types.Links...) {
		if !seenTid[t] {
			seenTid[t] = true
			g.line("#define %s %d", tidName(t), g.arrTid[t])
		}
	}
	g.fnvalTid = len(f.Structs) + len(types.Results) + len(types.Arrays) + len(types.Chans) + len(types.Links) + 2
	g.line("#define CGR_TID_FNVAL %d", g.fnvalTid)
	for _, s := range f.Structs {
		g.structDef(s)
	}
	for _, r := range types.Results {
		g.resultDef(r)
	}
	for _, a := range types.Arrays {
		kind := "CGR_ARR_VALS"
		if a.Elem.IsHeap() {
			kind = "CGR_ARR_REFS"
		}
		g.line("static const cgr_type cgr_%s_type = { %q, 0, NULL, sizeof(%s), %s, 0 };", a.Mangle(), a.String(), elemC(a), kind)
	}
	for _, ch := range types.Chans {
		kind := "CGR_CHAN_VALS"
		if ch.Elem.IsHeap() {
			kind = "CGR_CHAN_REFS"
		}
		g.line("static const cgr_type cgr_%s_type = { %q, 0, NULL, sizeof(%s), %s, 0 };", ch.Mangle(), ch.String(), elemC(ch), kind)
	}
	for _, l := range types.Links {
		kind := "CGR_LINK_VALS"
		if l.Elem.IsHeap() {
			kind = "CGR_LINK_REFS"
		}
		g.line("static const cgr_type cgr_%s_type = { %q, 0, NULL, sizeof(%s), %s, sizeof(cgr_link) };", l.Mangle(), l.String(), elemC(l), kind)
	}
	// Table of types: the runtime finds the type of an object through its type number.
	// The C names of the types, in the same order, are for the debugger (editors/vscode/debug/cgr_gdb.py).
	cnames := []string{"cgr_bytes", "cgr_string"}
	for _, s := range f.Structs {
		cnames = append(cnames, structC(s.Info))
	}
	for _, r := range types.Results {
		cnames = append(cnames, resC(r))
	}
	for _, a := range types.Arrays {
		cnames = append(cnames, "cgr_"+a.Mangle())
	}
	for _, ch := range types.Chans {
		cnames = append(cnames, "cgr_"+ch.Mangle())
	}
	for _, l := range types.Links {
		cnames = append(cnames, "cgr_"+l.Mangle())
	}
	cnames = append(cnames, "cgr_fnval")
	table := "&" + strings.Join(cnames[:len(cnames)-1], "_type, &") + "_type"
	table += ", &cgr_fnval_type" // a named function as a value (see funcValue)
	if len(f.Structs)+len(types.Results)+len(types.Arrays)+len(types.Chans)+len(types.Links) >= 1<<16 {
		panic("too many types (at most 65535)")
	}
	g.line("static const cgr_type *const cgr_type_table[] = { %s };", table)
	g.line("static const char *const cgr_type_cnames[] __attribute__((used)) = { \"%s\" };", strings.Join(cnames, "\", \""))
	g.line("")
	// Default values: forward declarations, because they refer to each other.
	// (A type without a default value, like a struct with an interface field, gets no _default.)
	for _, s := range f.Structs {
		if types.HasDefault(s.Info.Type) {
			g.line("static %s *%s_default(void);", structC(s.Info), structC(s.Info))
		}
	}
	for _, r := range types.Results {
		if types.HasDefault(r) {
			g.line("static %s *%s_default(void);", resC(r), resC(r))
		}
	}
	// The default value of an enum whose first variant holds nothing that can change is one object per thread
	// (see sharedDefault), kept like a string literal. (The slot is in the function, like that of a literal: built in
	// parts, every C file has one of its own.)
	for _, s := range f.Structs {
		if types.HasDefault(s.Info.Type) && sharedDefault(s.Info) {
			c := structC(s.Info)
			g.line("static inline %s *%s_kdefault(void) {", c, c)
			g.line("    static CGR_TLS %s *kd;", c)
			g.line("    %s *o = kd;", c)
			g.line("    if (__builtin_expect(o != NULL, 1)) return o;")
			g.line("    o = %s_default();", c)
			g.line("    cgr_kkeep((cgr_header **)&kd, (cgr_header *)o);")
			g.line("    return o;")
			g.line("}")
		}
	}
	for _, s := range f.Structs {
		if types.HasDefault(s.Info.Type) {
			g.structDefault(s)
		}
	}
	for _, r := range types.Results {
		if types.HasDefault(r) {
			g.resultDefault(r)
		}
	}
	// Writing past the end of an array whose elements default to objects: the new elements get a new
	// object. _fill(a, i, line, self) fills them up to i, and with self also a[i] itself.
	//   _ext: for a[i] = x; a[i] is overwritten right after and stays NULL until then
	//   _at:  for a[i].x = v, a[i][j] = v and append(a[i], v): there a[i] itself must be an object
	for _, a := range types.Arrays {
		if !needsObject(a.Elem) {
			continue
		}
		ec, m := elemC(a), "cgr_"+a.Mangle()
		if !types.HasDefault(a.Elem) { // a[i].x = v: a[i] must exist already
			g.line("static %s %s_at(cgr_arr *a, int64_t i, int line) { return ((%s *)a->data)[cgr_idx_strict(a, i, line)]; }", ec, m, ec)
			continue
		}
		g.line("static int64_t %s_fill(cgr_arr *a, int64_t i, int line, int self) {", m)
		g.line("    if ((uint64_t)i < (uint64_t)a->len) return i;")
		g.line("    int64_t old = a->len;")
		g.line("    cgr_ext_slow(a, i, line);")
		g.line("    for (int64_t k = old; k < i + self; k++) { %s d = %s; ((%s *)a->data)[k] = d; cgr_pbind(d, a, CGR_AIDX); cgr_drop((cgr_header *)d); }",
			ec, g.defaultExpr(a.Elem), ec)
		g.line("    return i;")
		g.line("}")
		g.line("static int64_t %s(cgr_arr *a, int64_t i, int line) { return %s_fill(a, i, line, 0); }", extFn(a), m)
		g.line("static %s %s_at(cgr_arr *a, int64_t i, int line) { int64_t k = %s_fill(a, i, line, 1); return ((%s *)a->data)[k]; }",
			ec, m, m, ec)
	}
	g.line("")
	for _, fn := range f.Funcs {
		g.line("%s;", signature(fn))
	}
	consts := mods[len(mods)-1].RuntimeConsts
	for _, d := range consts { // constants computed at start-up: one copy per worker (thread)
		g.line("static CGR_TLS %s%s;", ctype(d.InitFn.Ret), d.CName)
	}
	g.line("/*CGR_RUN_DECLS*/")
	g.line("")
	g.out.WriteString(secFuncs + "\n")
	for _, fn := range f.Funcs {
		g.out.WriteString(fnMark + unitOf(fn.Module) + "*/\n")
		if fn.Foreign != nil {
			g.cur = &g.out
			g.foreignFunc(fn)
			continue
		}
		g.function(fn)
	}
	for _, m := range mods { // the finalizers of the handle types
		for _, s := range m.File.Structs {
			if s.Handle != nil && s.Handle.Free != "" {
				g.out.WriteString(fnMark + unitOf(m) + "*/\n")
				g.cur = &g.out
				g.handleFree(s.Info, s.Handle.Ext)
			}
		}
	}
	g.out.WriteString(secTail + "\n")
	g.out.WriteString(g.runDefs.String())
	g.out.WriteString(secFw + "\n")
	g.out.WriteString(g.fwDefs.String())
	g.out.WriteString(secMain + "\n")
	g.constFuncs(consts)
	var names []string
	for _, n := range g.fileNames {
		names = append(names, cstring([]byte(n)))
	}
	g.line("static const char *const cgr_file_table[] = { %s };", strings.Join(names, ", "))
	g.line("int main(int argc, char **argv) {")
	g.line("    cgr_argc = argc;")
	g.line("    cgr_argv = argv;")
	g.line("    cgr_types = cgr_type_table;")
	g.line("    cgr_files = cgr_file_table;")
	g.line("    cgr_init();")
	g.line("    cgr_main_init();")
	g.line("    cgr_co_init();")
	g.line("    cgr_kexport = cgr_consts_export;")
	g.line("    cgr_kimport = cgr_consts_import;")
	g.line("    cgr_krelease = cgr_consts_release;")
	g.line("    cgr_consts_init();")
	g.line("    cgr_fn_main();")
	g.line("    cgr_co_shutdown(); /* main is done: the other coroutines no longer hold anything */")
	g.line("    cgr_consts_release();")
	g.line("    cgr_klits_release();")
	g.line("    cgr_flush(); /* clean up whatever is still in the candidate buffer */")
	g.line("    cgr_report();")
	g.line("    return 0;")
	g.line("}")
	// the first line names the files of the markers (see LineDirectives)
	var abs []string
	for _, f := range g.markNames {
		if _, err := os.Stat(f); err == nil && !strings.HasPrefix(f, "std/") {
			if a, err := filepath.Abs(f); err == nil {
				f = a
			}
		}
		abs = append(abs, strings.ReplaceAll(f, "*/", "*\\/"))
	}
	return "/*@FILES " + strings.Join(abs, "\x1f") + " */\n" + strings.Replace(g.out.String(), "/*CGR_RUN_DECLS*/\n", g.runDecl.String(), 1)
}

// ---------- #line ----------
//
// Before every statement (and every function) codegen writes a marker comment with the place in the cgr source;
// LineDirectives turns those into #line directives, so that a debugger, the C compiler and AddressSanitizer point at
// the .cgr line. After a function a marker sets the line numbers back to those of the C file itself.

const markC = "/*@C*/"

// mark writes the marker for the place p (if it is known).
func (g *gen) mark(p diag.Pos) {
	if p.Line <= 0 {
		return
	}
	i, ok := g.markFiles[p.File]
	if !ok {
		i = len(g.markNames)
		g.markFiles[p.File] = i
		g.markNames = append(g.markNames, p.File)
	}
	g.line("/*@L%d:%d*/", i, p.Line)
}

// LineDirectives replaces the markers in C source made by Generate with #line directives; cfile is the name of the
// C file itself. All C lines of one statement belong to the line of that statement, so after a marker every C line
// gets a directive of its own (the C after a function returns to the numbering of the C file).
func LineDirectives(csrc, cfile string) string {
	names, rest, ok := strings.Cut(csrc, "\n")
	if !ok || !strings.HasPrefix(names, "/*@FILES ") {
		return csrc
	}
	files := strings.Split(strings.TrimSuffix(strings.TrimPrefix(names, "/*@FILES "), " */"), "\x1f")
	var b strings.Builder
	b.Grow(len(rest) + len(rest)/4)
	n := 0 // lines written so far
	write := func(l string) {
		b.WriteString(l)
		b.WriteByte('\n')
		n++
	}
	write("/* generated by cgrc */")
	cur := "" // the directive for the lines of the current statement, or "" in C of its own
	lines := strings.Split(rest, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "/*@SEC ") || strings.HasPrefix(t, fnMark): // (for Split only)
			continue
		case t == markC:
			cur = ""
			write(fmt.Sprintf("#line %d %s", n+2, cstring([]byte(filepath.ToSlash(cfile)))))
		case strings.HasPrefix(t, "/*@L") && strings.HasSuffix(t, "*/"):
			var f, ln int
			if _, err := fmt.Sscanf(t, "/*@L%d:%d*/", &f, &ln); err == nil && f < len(files) {
				cur = fmt.Sprintf("#line %d %s", ln, cstring([]byte(filepath.ToSlash(files[f]))))
			}
		default:
			if cur != "" && t != "" {
				write(cur)
			}
			if i < len(lines)-1 || l != "" {
				write(l)
			}
		}
	}
	return b.String()
}

// fileUsed: does file number i belong to a file already?
func (g *gen) fileUsed(i int) bool { return i < len(g.fileNames) && g.fileNames[i] != "" }

// unitOf: the unit (see Split) of the functions of module m.
func unitOf(m *ast.Module) string {
	switch {
	case m == nil || m.ID == 0:
		return "main"
	case m.Tag == "x_interfaces":
		return "dispatch"
	case strings.HasPrefix(m.Tag, "s_") || strings.HasPrefix(m.Tag, "u_"):
		return m.Tag
	}
	return "inst"
}

// templateNames are the templates the checker makes modules from (std/<name>.cgr in messages; see check.instantiate).
var templateNames = []string{"bindall", "embedded", "equal", "hashof", "jsoncodec", "keycopy", "map", "natural", "resultops", "show",
	"sort", "sqliteparams", "tuple"}

// stdFiles: the file names of the standard library and its templates, sorted.
func stdFiles() []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range append(std.Paths(), templateNames...) {
		if n := "std/" + p + ".cgr"; !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// ln returns the location for a runtime message: the line number, plus 1000000 x the number of the file if it is not
// the main program (cgr_panic turns that back into "file line n").
func (g *gen) ln(p diag.Pos) int {
	i, ok := g.files[p.File]
	if !ok {
		// another file of the program: a number from a hash of its name (100 .. 2099, the next free one when two
		// files meet), so that it does not depend on the other files either
		key := p.File // (relative to the folder of the main program: the same when the project moves)
		if rel, err := filepath.Rel(g.mainDir, p.File); err == nil {
			key = filepath.ToSlash(rel)
		}
		i = 100 + int(crc32.ChecksumIEEE([]byte(key))%2000)
		for g.fileUsed(i) {
			i = 100 + (i-100+1)%2000
		}
		g.files[p.File] = i
		for len(g.fileNames) <= i {
			g.fileNames = append(g.fileNames, "")
		}
		g.fileNames[i] = p.File
	}
	return i*1000000 + p.Line
}

func (g *gen) line(format string, args ...any) {
	if format != "" {
		g.cur.WriteString(strings.Repeat("    ", g.ind))
	}
	fmt.Fprintf(g.cur, format, args...)
	g.cur.WriteByte('\n')
}

// ---------- structs ----------

func (g *gen) structDef(s *ast.StructDecl) {
	c := structC(s.Info)
	g.line("struct %s {", c)
	g.line("    cgr_header h;")
	if vs := variantLayout(s.Info); vs != nil { // an enum: the fields of the variants share their memory
		g.line("    %s%s;", ctype(s.Info.Fields[0].Type), s.Info.Fields[0].CName)
		g.line("    union {")
		for _, v := range vs {
			g.line("        struct {")
			for _, f := range v.Fields {
				g.line("            %s%s;", ctype(f.Type), f.CName)
			}
			g.line("        };")
		}
		g.line("    };")
	} else {
		for _, f := range s.Info.Fields {
			g.line("    %s%s;", ctype(f.Type), f.CName)
		}
	}
	g.line("};")
	var offs []string
	for _, f := range s.Info.Fields {
		if f.Type.IsHeap() {
			offs = append(offs, fmt.Sprintf("offsetof(%s, %s)", c, f.CName))
		}
	}
	if len(offs) == 0 {
		g.line("static const uint32_t %s_offs[1] = { 0 };", c)
	} else {
		g.line("static const uint32_t %s_offs[] = { %s };", c, strings.Join(offs, ", "))
	}
	vheap := "NULL"
	if v := variantHeap(s.Info, len(offs)); v != nil { // an enum: the heap fields of each variant
		g.line("static const uint32_t %s_vheap[] = { %s };", c, strings.Join(v, ", "))
		vheap = c + "_vheap"
	}
	if h := s.Info.Handle; h != nil && h.Free != "" { // a handle: releases its C pointer when it is freed
		g.line("static void cgr_cfree_%s(cgr_header *h);", c)
		g.line("static const cgr_type %s_type = { %q, %d, %s_offs, 0, 0, sizeof(%s), cgr_cfree_%s, %s };", c, s.Info.Type.String(), len(offs), c, c, c, vheap)
	} else if vheap != "NULL" {
		g.line("static const cgr_type %s_type = { %q, %d, %s_offs, 0, 0, sizeof(%s), NULL, %s };", c, s.Info.Type.String(), len(offs), c, c, vheap)
	} else {
		g.line("static const cgr_type %s_type = { %q, %d, %s_offs, 0, 0, sizeof(%s) };", c, s.Info.Type.String(), len(offs), c, c)
	}
	if vs := s.Info.Variants; vs != nil { // the names of the variants, by tag, for the debugger (editors/vscode)
		names := make([]string, len(vs))
		for _, v := range vs {
			names[v.Tag] = strconv.Quote(v.Name)
		}
		g.line("static const char *const %s_variants[] __attribute__((used)) = { %s };", c, strings.Join(names, ", "))
	}
	g.line("static %s *%s_new(void) { return (%s *)cgr_alloc(sizeof(%s), %s); }", c, c, c, c, tidName(s.Info.Type))
	g.line("")
}

// resultDef: a Result<T, E> is a heap object with a tag (f_ok) and a place for each of the two values.
func (g *gen) resultDef(t *types.Type) {
	c := resC(t)
	g.line("struct %s {", c)
	g.line("    cgr_header h;")
	g.line("    bool f_ok;")
	g.line("    %sf_okv;", ctype(t.Elem))
	g.line("    %sf_errv;", ctype(t.Err))
	g.line("};")
	var offs []string
	if t.Elem.IsHeap() {
		offs = append(offs, fmt.Sprintf("offsetof(%s, f_okv)", c))
	}
	if t.Err.IsHeap() {
		offs = append(offs, fmt.Sprintf("offsetof(%s, f_errv)", c))
	}
	if len(offs) == 0 {
		g.line("static const uint32_t %s_offs[1] = { 0 };", c)
	} else {
		g.line("static const uint32_t %s_offs[] = { %s };", c, strings.Join(offs, ", "))
	}
	g.line("static const cgr_type %s_type = { %q, %d, %s_offs, 0, 0, sizeof(%s) };", c, t.String(), len(offs), c, c)
	g.line("static %s *%s_new(void) { return (%s *)cgr_alloc(sizeof(%s), %s); }", c, c, c, c, tidName(t))
	// the value form (see retC), with the same field names, so that x->f_ok etc. work on (&v) as well
	g.line("struct %s_v { bool f_ok; %sf_okv; %sf_errv; };", c, ctype(t.Elem), ctype(t.Err))
	ref := "NULL"
	switch {
	case t.Elem.IsHeap() && t.Err.IsHeap():
		ref = "v.f_ok ? (void *)v.f_okv : (void *)v.f_errv"
	case t.Elem.IsHeap():
		ref = "v.f_ok ? (void *)v.f_okv : NULL"
	case t.Err.IsHeap():
		ref = "v.f_ok ? NULL : (void *)v.f_errv"
	}
	g.line("static inline void *%s_ref(%s_v v) { (void)v; return %s; }", c, c, ref)
	okIdx, errIdx := resultHeapIdx(t)
	g.line("static %s *%s_box(%s_v v) {", c, c, c)
	g.line("    %s *r = %s_new();", c, c)
	g.line("    r->f_ok = v.f_ok;")
	g.line("    if (v.f_ok) { %s } else { %s }", g.resultStore("r", "f_okv", okIdx, t.Elem, "v.f_okv"), g.resultStore("r", "f_errv", errIdx, t.Err, "v.f_errv"))
	if resultRefs(t) {
		// The value was only rooted by the return register (the caller clears it): now that it hangs in r, let the
		// memory management know (it gets r as support), otherwise it would be neither rooted nor a candidate.
		g.line("    void *x = %s_ref(v);", c)
		g.line("    if (x) cgr_drop((cgr_header *)x);")
	}
	g.line("    return r;")
	g.line("}")
	g.line("static inline %s_v %s_unbox(%s *r) { return (%s_v){ r->f_ok, r->f_okv, r->f_errv }; }", c, c, c, c)
	g.line("")
}

// defaultExpr returns the C expression for the default value of a type. For structs, []byte and Result that is a new
// object; for Option<T> it is None; for numbers and bool it is 0 / false.
func (g *gen) defaultExpr(t *types.Type) string {
	switch t.Kind {
	case types.Bool:
		return "false"
	case types.Int, types.Byte, types.Uint, types.UntypedInt:
		return "0"
	case types.Float:
		return "0.0"
	case types.Char:
		return "0"
	case types.String:
		return "CGR_STR_EMPTY()"
	case types.Chan:
		return fmt.Sprintf("cgr_chan_new(%s, 0, 0)", tidName(t)) // an unbuffered channel
	case types.Link:
		return fmt.Sprintf("cgr_link_new(%s, 0, 0)", tidName(t)) // an unbuffered link
	case types.Array:
		return fmt.Sprintf("cgr_arr_new(%s, 0, 0, 0)", tidName(t))
	case types.Struct:
		if t.Struct.Primitive {
			return "((" + structC(t.Struct) + "){0})"
		}
		if sharedDefault(t.Struct) {
			return structC(t.Struct) + "_kdefault()"
		}
		return structC(t.Struct) + "_default()"
	case types.Result:
		return resC(t) + "_default()"
	case types.Option:
		return g.noneValue(t)
	}
	panic("no default value for " + t.String())
}

// typedef defines Option<T> with a scalar T (a value {has, v}) or a function type (a function pointer), after the
// types that occur in it.
func (g *gen) typedef(t *types.Type, done map[*types.Type]bool) {
	if done[t] {
		return
	}
	done[t] = true
	switch t.Kind {
	case types.Option:
		if t.Elem.IsHeap() {
			return // a reference (NULL is None): no type of its own
		}
		g.typedef(t.Elem, done)
		g.line("typedef struct { bool has; %sv; } cgr_%s;", ctype(t.Elem), t.Mangle())
	case types.Func:
		var ps []string
		for _, p := range t.Params {
			g.typedef(p, done)
			ps = append(ps, strings.TrimSpace(ctype(p)))
		}
		g.typedef(t.Ret, done)
		ps = append([]string{"void *"}, ps...) // the function object itself (a closure finds its values there)
		g.line("typedef %s(*cgr_%s)(%s);", retC(t.Ret), t.Mangle(), strings.Join(ps, ", "))
	}
}

func (g *gen) noneValue(t *types.Type) string {
	if t.IsNullable() {
		return "NULL"
	}
	if t.Elem.IsPrimitive() { // (v is a struct: no 0 for it)
		return fmt.Sprintf("((cgr_%s){ .has = false })", t.Mangle())
	}
	return fmt.Sprintf("((cgr_%s){ false, 0 })", t.Mangle())
}

// attachDefault returns the C line that puts a new default object in field f of object `owner`.
func (g *gen) attachDefault(owner string, fieldC string, fidx int, ft *types.Type, tmp string) string {
	return fmt.Sprintf("{ %s%s = %s; CGR_FSTORE(%s, %s, %d, %s); cgr_drop((cgr_header *)%s); }",
		ctype(ft), tmp, g.defaultExpr(ft), owner, fieldC, fidx, tmp, tmp)
}

// sharedDefault: is the default value of this struct an enum value that every default can share? The value of an enum
// never changes, so that is so when its first variant holds nothing that can: its fields (if any) are numbers, bool,
// char, strings or Options. (With an array in it, a switch would hand out the array, and appending to it would
// change every default.) sameObject on two such defaults is true.
func sharedDefault(s *types.StructInfo) bool {
	if s.Variants == nil || s.Primitive {
		return false
	}
	for _, t := range s.Variants[0].Types {
		if needsObject(t) && t.Kind != types.String {
			return false
		}
	}
	return true
}

// variantLayout gives the variants with fields of an enum whose fields can share their memory in a C union (an
// anonymous struct per variant), or nil: then every field has its own place. They can when the fields are the tag and
// then the fields of each variant in turn (as variantHeap needs, so that the memory manager visits only those of the
// variant a value has), and at least two variants have fields. The fields of the other variants are never read: a
// switch reads only those of the variant it matched, and the derived functions (==, hash, show, JSON) do the same.
func variantLayout(s *types.StructInfo) []*types.Variant {
	nheap := 0
	for _, f := range s.Fields {
		if f.Type.IsHeap() {
			nheap++
		}
	}
	if variantHeap(s, nheap) == nil {
		return nil
	}
	var vs []*types.Variant
	i := 1
	for _, v := range s.Variants {
		for _, f := range v.Fields {
			if i >= len(s.Fields) || s.Fields[i] != f {
				return nil
			}
			i++
		}
		if len(v.Fields) > 0 {
			vs = append(vs, v)
		}
	}
	if i != len(s.Fields) || len(vs) < 2 {
		return nil
	}
	return vs
}

// variantHeap gives, for an enum, the table vheap of its type (see cgr_type in runtime.h): for every tag the index of the
// first heap field of that variant in offs, and at the end the number of heap fields, so that the fields of variant t
// are vheap[t] up to vheap[t+1]. The memory manager then visits only the fields of the variant a value has. nil if s is
// not an enum, or if its fields are not laid out that way (the tag first, then the fields of each variant in turn),
// and then every field is visited.
func variantHeap(s *types.StructInfo, nheap int) []string {
	if len(s.Variants) == 0 || len(s.Fields) == 0 || s.Fields[0].Name != "_tag" || s.Fields[0].Type.IsHeap() {
		return nil
	}
	v := make([]string, len(s.Variants)+1)
	next := 0
	for t, vr := range s.Variants {
		if vr.Tag != t {
			return nil
		}
		v[t] = strconv.Itoa(next)
		for _, f := range vr.Fields {
			if f.Type.IsHeap() {
				if f.HeapIdx != next {
					return nil
				}
				next++
			}
		}
	}
	if next != nheap {
		return nil
	}
	v[len(s.Variants)] = strconv.Itoa(next)
	return v
}

// otherVariants gives the fields of the variants other than the one of the enum literal e (nil if e is not an enum).
func otherVariants(e *ast.Composite) map[*types.Field]bool {
	if !e.Enum || e.Struct.Variants == nil {
		return nil
	}
	tag := -1
	for _, kv := range e.Elems {
		if n, ok := kv.Value.(*ast.IntLit); ok && kv.Key == "_tag" {
			tag = int(n.Value)
		}
	}
	if tag < 0 {
		return nil
	}
	other := map[*types.Field]bool{}
	for _, v := range e.Struct.Variants {
		if v.Tag != tag {
			for _, f := range v.Fields {
				other[f] = true
			}
		}
	}
	return other
}

// sharedVariant: is this literal the first variant of an enum with a shared default, without fields (E.V, as the
// checker makes it: only the tag, 0)? Its value is that default.
func sharedVariant(e *ast.Composite) bool {
	if !e.Enum || len(e.Elems) != 1 || e.Elems[0].Key != "_tag" || !types.HasDefault(e.Struct.Type) || !sharedDefault(e.Struct) {
		return false
	}
	n, ok := e.Elems[0].Value.(*ast.IntLit)
	return ok && n.Value == 0
}

func (g *gen) structDefault(s *ast.StructDecl) {
	c := structC(s.Info)
	g.line("static %s *%s_default(void) {", c, c)
	g.line("    %s *o = %s_new();", c, c)
	for i, f := range s.Info.Fields {
		if needsObject(f.Type) {
			g.line("    %s", g.attachDefault("o", f.CName, f.HeapIdx, f.Type, fmt.Sprintf("d%d", i)))
		}
	}
	g.line("    return o;")
	g.line("}")
}

// resultDefault: the default value of Result<T, E> is Ok(default value of T).
func (g *gen) resultDefault(t *types.Type) {
	c := resC(t)
	g.line("static %s *%s_default(void) {", c, c)
	g.line("    %s *o = %s_new();", c, c)
	g.line("    o->f_ok = true;")
	if needsObject(t.Elem) {
		okIdx, _ := resultHeapIdx(t)
		g.line("    %s", g.attachDefault("o", "f_okv", okIdx, t.Elem, "d"))
	} else if t.Elem.Kind == types.Option && !t.Elem.IsNullable() {
		g.line("    o->f_okv = %s;", g.noneValue(t.Elem))
	}
	g.line("    return o;")
	g.line("}")
}

// ---------- functions ----------

func signature(fn *ast.FuncDecl) string {
	var params []string
	if fn.Closure != nil {
		params = append(params, "void *self_")
	}
	for _, p := range fn.Params {
		params = append(params, ctype(p.T)+paramName(p))
	}
	ps := "void"
	if len(params) > 0 {
		ps = strings.Join(params, ", ")
	}
	return fmt.Sprintf("static %s%s(%s)", retC(fn.Ret), fn.CName, ps)
}

// The checker only assigns Var to parameters in funcBody; it is always set by the time of codegen.
func paramName(p *ast.Param) string { return p.Var.CName }

func endsWithReturn(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.Return:
		return true
	case *ast.Block:
		return len(s.Stmts) > 0 && endsWithReturn(s.Stmts[len(s.Stmts)-1])
	}
	return false
}

// dispatch generates the call of an interface method: pick the method of the concrete type by the type number of the
// receiver. The arguments have been rooted by the caller, as for an ordinary call.
func (g *gen) dispatch(fn *ast.FuncDecl) {
	g.line("%s {", signature(fn))
	var args []string
	for _, p := range fn.Params {
		args = append(args, p.Var.CName)
	}
	g.line("    switch (((cgr_header *)self)->tid) {")
	for k, m := range fn.Dispatch {
		ret := "return "
		if fn.Ret.Kind == types.Void {
			ret = ""
		}
		g.line("    case %s: %s%s((%s *)%s); %s", tidName(fn.DispatchFor[k].Type), ret, m.CName,
			structC(fn.DispatchFor[k]), strings.Join(append([]string{"self"}, args[1:]...), ", "), map[bool]string{true: "return;", false: ""}[ret == ""])
	}
	g.line("    }")
	g.line("    __builtin_unreachable(); /* only structs that are used as this interface can be in it */")
	g.line("}")
}

func (g *gen) function(fn *ast.FuncDecl) {
	if fn.IsDispatch {
		g.dispatch(fn)
		return
	}
	g.trusted = fn.Module != nil && fn.Module.Std && (fn.Module.Map || fn.Module.Path == "sort")
	// The function is first generated into a buffer: if it puts nothing on the shadow stack, _spF,
	// CGR_POPTO(_spF) and the gc check at a return are superfluous and we leave them out (for recursive
	// numeric functions like fib that makes a measurable difference).
	var fb strings.Builder
	g.cur = &fb
	g.pushed = false
	g.userFn, g.ucalls = fn.Module == nil || !fn.Module.Std, false
	// the numbers of temporaries, labels and starters count within the function: its C code does not depend on the
	// rest of the program (see ast.Module.Tag)
	g.ntmp, g.nlabel, g.nrun = 0, 0, 0
	g.gc = false // (a gc check that the code before the function left pending)
	g.fnBase = strings.TrimPrefix(fn.CName, "cgr_")
	g.lits, g.litSlots = map[string]string{}, nil
	defer func() {
		g.cur = &g.out
		code := fb.String()
		if g.userFn && !g.ucalls { // no call of the standard library: nothing to give back (see cgr_ucall)
			code = stripUcall(code)
		}
		g.userFn = false
		code = stripUnusedFrame(code, g.pushed)
		if len(g.litSlots) > 0 { // the slots of the literals, declared at the start of the body
			open := signature(fn) + " {\n"
			if i := strings.Index(code, open); i >= 0 {
				i += len(open)
				code = code[:i] + "    static CGR_TLS cgr_str *" + strings.Join(g.litSlots, ", *") + ";\n" + code[i:]
			}
		}
		g.lits, g.litSlots = nil, nil
		g.out.WriteString(code)
		g.out.WriteString(markC + "\n") // what follows is C of its own again
	}()
	g.mark(fn.Pos)
	g.line("%s {", signature(fn))
	g.ind++
	g.fnRet = fn.Ret
	g.scopes = nil
	g.line("size_t _spF = cgr_sp; /* stack height on entry: a return cleans up everything above it */")
	if g.userFn {
		g.line("int64_t _ucF = cgr_ucall; /* given back at a return: the calls of a callback do not stay behind */")
	}
	g.fnDefer = fn.HasDefer
	if fn.HasDefer {
		g.pushed = true
		g.line("cgr_defer *_dbase = cgr_defers; /* defers above this top belong to this function */")
	}
	// A heap parameter that the function assigns again is a stack slot of its own and is registered.
	// Otherwise it is "borrowed": the caller keeps the object rooted during the call (see call).
	slots := 0
	for _, p := range fn.Params {
		if p.T.IsHeap() && p.Var.Assigned {
			g.pushVar(p.Var, "CGR_V_PARAM", 0)
			slots++
		}
	}
	if fn.Closure != nil { // a function literal: its captured values come out of the closure object
		for i, v := range fn.Captures {
			f := fn.Closure.Fields[i+1]
			g.line("%s%s = ((%s *)self_)->%s;", ctype(v.Type), v.CName, structC(fn.Closure), f.CName)
			if v.Type.IsHeap() {
				g.pushVar(v, "CGR_V_LOCAL", 0)
				slots++
			}
		}
	}
	g.block(fn.Body)
	if !endsWithReturn(fn.Body) {
		if fn.Ret.Kind == types.Void {
			if g.userFn {
				g.line("cgr_ucall = _ucF;")
			}
			if fn.HasDefer {
				g.line("cgr_run_defers(_dbase);")
			}
			if slots > 0 {
				g.line("CGR_POPTO(_spF);")
				g.line("cgr_gc();")
			}
		} else {
			g.line("__builtin_unreachable(); /* the checker guarantees that every path returns */")
		}
	}
	g.scopes = nil
	g.ind--
	g.line("}")
	g.line("")
}

// ---------- shadow stack and scopes ----------

// pushVar registers a freshly declared heap variable on the shadow stack.
func (g *gen) pushVar(v *ast.Var, kind string, depth int) {
	g.nlabel++
	d := fmt.Sprintf("_vd%d", g.nlabel)
	g.pushed = true
	g.line("static const cgr_vardesc %s = { %q, %s, %d };", d, v.Name, kind, depth)
	g.line("CGR_PUSH(%s, &%s);", v.CName, d)
}

func (g *gen) openScope() {
	g.line("{")
	g.ind++
	g.nlabel++
	sp := fmt.Sprintf("_sp%d", g.nlabel)
	g.line("size_t %s = cgr_sp;", sp)
	g.scopes = append(g.scopes, scopeInfo{sp: sp})
}

// closeScope closes a scope. With unreachable=true (the block ends with a return) cleaning up is unnecessary.
func (g *gen) closeScope(unreachable bool) {
	top := g.scopes[len(g.scopes)-1]
	if top.slots > 0 && !unreachable {
		g.line("CGR_POPTO(%s);", top.sp)
		g.line("cgr_gc();")
	}
	g.scopes = g.scopes[:len(g.scopes)-1]
	g.ind--
	g.line("}")
}

// flush writes the collected hoist lines and the final lines. If the statement put temporaries on the
// shadow stack, it gets a block of its own that cuts them off again.
func (g *gen) flush(forceBlock bool, finals ...string) {
	spName := ""
	if len(g.temps) > 0 {
		g.nlabel++
		spName = fmt.Sprintf("_sp%d", g.nlabel)
		finals = append(finals, fmt.Sprintf("CGR_POPTO(%s);", spName))
	}
	g.temps = nil
	if g.gc {
		finals = append(finals, "cgr_gc();")
	}
	if len(g.hoist) == 0 && !forceBlock && spName == "" {
		for _, f := range finals {
			g.line("%s", f)
		}
	} else {
		g.line("{")
		g.ind++
		if spName != "" {
			g.line("size_t %s = cgr_sp;", spName)
		}
		depth := 0
		for _, h := range g.hoist {
			if strings.HasPrefix(h, "}") {
				depth--
			}
			g.ind += depth
			g.line("%s", h)
			g.ind -= depth
			if strings.HasSuffix(h, "{") {
				depth++
			}
		}
		for _, f := range finals {
			g.line("%s", f)
		}
		g.ind--
		g.line("}")
	}
	g.hoist = nil
	g.gc = false
}

// newTemp makes a temporary stack slot. Heap temporaries go on the shadow stack (as a root);
// for a function result the slot takes over the root of the return register.
// strLit returns the C code for a string literal: the string is made once per thread, in a static slot, and kept for
// the whole program (see cgr_str_k), so it needs no temporary on the shadow stack either. In a function the slots are
// declared at the start of its body, one per different literal (a block of its own in the expression would give the
// line a second place for a breakpoint in gdb, so that a step stopped there first).
func (g *gen) strLit(s []byte) string {
	if len(s) == 0 {
		return "CGR_STR_EMPTY()"
	}
	args := fmt.Sprintf("%s, %d, %d", cstring(s), len(s), utf8.RuneCount(s))
	if g.lits == nil {
		return "({ static CGR_TLS cgr_str *_k; cgr_str_k(&_k, " + args + "); })"
	}
	k, ok := g.lits[string(s)]
	if !ok {
		k = fmt.Sprintf("_k%d", len(g.litSlots)+1)
		g.lits[string(s)] = k
		g.litSlots = append(g.litSlots, k)
	}
	return "cgr_str_k(&" + k + ", " + args + ")"
}

func (g *gen) newTemp(t *types.Type, init string, fromCall bool) string {
	g.ntmp++
	name := fmt.Sprintf("_t%d", g.ntmp)
	g.hoist = append(g.hoist, ctype(t)+name+" = "+init+";")
	if t.IsHeap() {
		g.pushed = true
		g.hoist = append(g.hoist, fmt.Sprintf("CGR_PUSH(%s, &cgr_vd_temp);", name))
		if fromCall {
			g.hoist = append(g.hoist, "cgr_ret_clear();")
		}
		g.temps = append(g.temps, name)
		g.gc = true
	}
	return name
}

// unrootLast is used when the value v goes straight into a stack variable (the statement stores it and does nothing
// else with it). If v is the temporary made last, it need not be on the shadow stack: from its creation to the store
// nothing can free it (the return register or the object it was read from holds it, and only cgr_ret_clear comes in
// between), and after the store the variable is a root. Without the push there is no pop and no cgr_drop at the end
// of the statement either.
func (g *gen) unrootLast(v string) {
	n := len(g.temps)
	if n == 0 || g.temps[n-1] != v {
		return
	}
	i := len(g.hoist) - 1
	if i >= 0 && g.hoist[i] == "cgr_ret_clear();" {
		i--
	}
	if i < 0 || g.hoist[i] != "CGR_PUSH("+v+", &cgr_vd_temp);" {
		return
	}
	g.hoist = append(g.hoist[:i], g.hoist[i+1:]...)
	g.temps = g.temps[:n-1]
}

// store returns the C code for `v = x` on a stack variable: a plain store; the old value of a
// heap variable becomes a candidate (CGR_SET).
func (g *gen) store(lval string, t *types.Type, v string) string {
	if t.IsHeap() {
		g.gc = true
		return fmt.Sprintf("CGR_SET(%s, %s);", lval, v)
	}
	return fmt.Sprintf("%s = %s;", lval, v)
}

// fstore returns the C code for `owner.field = v`. A heap field is not a root; the owner is
// registered as a parent with the new child and removed from the old child (CGR_FSTORE).
func (g *gen) fstore(owner string, f *types.Field, v string) string {
	if f.Type.IsHeap() {
		g.gc = true
		return fmt.Sprintf("CGR_FSTORE(%s, %s, %d, %s);", owner, f.CName, f.HeapIdx, v)
	}
	return fmt.Sprintf("(%s)->%s = %s;", owner, f.CName, v)
}

// ---------- statements ----------

func (g *gen) block(b *ast.Block) {
	g.openScope()
	for _, s := range b.Stmts {
		g.stmt(s)
	}
	g.closeScope(len(b.Stmts) > 0 && endsWithReturn(b.Stmts[len(b.Stmts)-1]))
}

func (g *gen) stmt(s ast.Stmt) {
	if _, ok := s.(*ast.Block); !ok {
		g.mark(s.Position())
	}
	switch s := s.(type) {
	case *ast.Block:
		g.block(s)

	case *ast.VarDecl:
		v := s.Var
		init := ""
		viaCall := false // the result of a call goes straight into the variable
		if s.Init != nil {
			if c, ok := directCall(s.Init); ok && v.Type.IsHeap() {
				init, viaCall = g.callEx(c, true), true
			} else {
				init = g.expr(s.Init)
			}
		} else if s.Cap != nil {
			// var a []T(n): an empty array with room for n elements
			init = fmt.Sprintf("cgr_arr_new(%s, 0, %s, %d)", tidName(v.Type), g.expr(s.Cap), g.ln(s.Pos))
		} else {
			init = g.defaultExpr(v.Type) // every variable gets a default value right away
			g.gc = needsObject(v.Type)
		}
		switch {
		case v.Type.IsHeap():
			direct := len(g.hoist) == 0 && len(g.temps) == 0
			if direct {
				g.line("%s%s = %s;", ctype(v.Type), v.CName, init)
			} else {
				g.line("%s%s = NULL;", ctype(v.Type), v.CName)
			}
			g.pushVar(v, "CGR_V_LOCAL", len(g.scopes))
			g.scopes[len(g.scopes)-1].slots++
			switch {
			case direct && viaCall:
				g.line("cgr_ret_clear();")
				g.gc = false // no flush call needed: nothing was released
			case !direct && viaCall:
				g.flush(false, v.CName+" = "+init+";", "cgr_ret_clear();")
			case !direct:
				g.unrootLast(init)
				g.flush(false, v.CName+" = "+init+";") // the variable is still nil: a plain store
			}
		case len(g.hoist) == 0:
			g.line("%s%s = %s;", ctype(v.Type), v.CName, init)
		default:
			g.line("%s%s = %s;", ctype(v.Type), v.CName, g.defaultExpr(v.Type))
			g.flush(false, g.store(v.CName, v.Type, init))
		}

	case *ast.Assign:
		g.assign(s)

	case *ast.Seq:
		for _, x := range s.Stmts {
			g.stmt(x)
		}

	case *ast.MultiAssign:
		g.multiAssign(s)

	case *ast.If:
		g.ifStmt(s)

	case *ast.For:
		g.forStmt(s)

	case *ast.Switch:
		g.switchStmt(s)

	case *ast.RangeFor:
		g.block(s.Lowered) // the checker has lowered the loop into an ordinary for loop

	case *ast.Send:
		ct := s.Chan.Type()
		c := g.chanOperand(s.Chan)
		v := g.expr(s.Value)
		src := v
		if id, ok := s.Value.(*ast.Ident); !ok || id.Var == nil {
			// the value must have a fixed, rooted place while the sender waits
			if ct.Elem.IsHeap() {
				src = g.newTemp(ct.Elem, v, false)
			} else {
				g.ntmp++
				src = fmt.Sprintf("_sv%d", g.ntmp)
				g.hoist = append(g.hoist, fmt.Sprintf("%s%s = %s;", ctype(ct.Elem), src, v))
			}
		}
		g.gc = true
		g.flush(false, fmt.Sprintf("%s_send(%s, &%s, %d);", chanFn(ct), c, src, g.ln(s.Pos)))

	case *ast.DeferStmt:
		g.flush(false, g.deferStmt(s)+";")

	case *ast.RunStmt:
		if s.Worker {
			g.flush(false, g.workerStmt(s)+";")
		} else {
			g.flush(false, g.runStmt(s)+";")
		}

	case *ast.SelectStmt:
		g.selectStmt(s)

	case *ast.Break:
		l := g.loops[len(g.loops)-1]
		g.jump(l, "break;")

	case *ast.Continue:
		li := len(g.loops) - 1
		g.loops[li].usedLabel = true
		g.jump(g.loops[li], "goto "+g.loops[li].label+";")

	case *ast.ExprStmt:
		switch s.X.(type) {
		case *ast.Unary, *ast.Question: // <-c and f()? as a statement
			g.expr(s.X)
			g.flush(false)
			return
		}
		call := s.X.(*ast.Call)
		if call.Builtin == "append" { // a.append(x) as a statement: extends a in place, without a temporary
			x, _ := g.lpath(call.Args[0]) // a[i].append(v) extends a if needed; CGR_APPEND computes v first
			g.flush(false, g.appendTo(call, g.w(x, call.Pos))+";")
			return
		}
		code := g.expr(call)
		if call.Type().Kind == types.Void {
			g.flush(false, code+";")
		} else {
			g.flush(false)
		}

	case *ast.Return:
		var finals []string
		rt := s.Func.Ret
		if s.X != nil && rt.Kind == types.Result {
			// a Result is returned as a value (see retC): no object for Ok(x), Err(e) or the result of a call
			var v string
			if c, ok := directResult(s.X); ok {
				g.rawResult = true
				v = g.callEx(c, true) // the return register already holds its value
				g.rawResult = false
			} else if c, ok := s.X.(*ast.Call); ok && (c.Builtin == "Ok" || c.Builtin == "Err") {
				x := g.expr(c.Args[0]) // a variable or a rooted temporary: rooted until cgr_ret_set below
				if c.Builtin == "Ok" {
					v = fmt.Sprintf("(%s_v){ .f_ok = true, .f_okv = %s }", resC(rt), x)
				} else {
					v = fmt.Sprintf("(%s_v){ .f_ok = false, .f_errv = %s }", resC(rt), x)
				}
			} else {
				v = fmt.Sprintf("%s_unbox(%s)", resC(rt), g.expr(s.X))
			}
			finals = append(finals, fmt.Sprintf("%s_ret = %s;", retC(rt), v))
			if g.fnDefer {
				if resultRefs(rt) { // while the defers run, the value of _ret is rooted
					finals = append(finals, fmt.Sprintf("void *_retr = %s_ref(_ret);", resC(rt)), "CGR_PUSH(_retr, &cgr_vd_temp);")
				}
				finals = append(finals, "cgr_run_defers(_dbase);")
			}
			if resultRefs(rt) {
				finals = append(finals, fmt.Sprintf("cgr_ret_set(%s_ref(_ret));", resC(rt)))
			}
		} else if s.X != nil {
			var v string
			if c, ok := directCall(s.X); ok {
				v = g.callEx(c, true) // the return register already holds the result
			} else {
				v = g.expr(s.X)
			}
			finals = append(finals, fmt.Sprintf("%s_ret = %s;", ctype(rt), v))
			if g.fnDefer {
				// first the return value (as in Go), then the defers; while they run, _ret is rooted
				if rt.IsHeap() {
					finals = append(finals, "CGR_PUSH(_ret, &cgr_vd_temp);")
				}
				finals = append(finals, "cgr_run_defers(_dbase);")
			}
			if rt.IsHeap() {
				// The return register keeps the result rooted until the caller takes it over.
				finals = append(finals, "cgr_ret_set(_ret);")
			}
		} else if g.fnDefer {
			finals = append(finals, "cgr_run_defers(_dbase);")
		}
		g.temps = nil // CGR_POPTO(_spF) also takes the temporaries of this statement off the stack
		if g.userFn {
			finals = append(finals, "cgr_ucall = _ucF;")
		}
		finals = append(finals, "CGR_POPTO(_spF);", "cgr_gc();")
		if s.X != nil {
			finals = append(finals, "return _ret;")
		} else {
			finals = append(finals, "return;")
		}
		g.gc = false // the gc check is already before the return
		g.flush(true, finals...)
	}
}

// hasCall: does e contain a call (which, after the function value but before the call, could change something)?
func hasCall(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Call:
		return true
	case *ast.Index:
		return x.MapAt != nil || hasCall(x.X) || hasCall(x.Index)
	case *ast.Slice: // makes a new array or string, like a call
		return true
	case *ast.Selector:
		return x.Bound != nil || hasCall(x.X)
	case *ast.RunExpr:
		return true
	case *ast.Binary:
		return x.Lowered != nil || hasCall(x.X) || hasCall(x.Y)
	case *ast.Unary:
		return x.Lowered != nil || hasCall(x.X)
	}
	return false
}

// mapAt is m[k] as a call of the method at of the map (with the line for the panic if k is missing).
func (g *gen) mapAt(e *ast.Index) *ast.Call {
	line := &ast.IntLit{Base: ast.Base{Pos: e.Pos, T: types.TInt}, Value: int64(g.ln(e.Pos))}
	return &ast.Call{Base: ast.Base{Pos: e.Pos, T: e.Type()}, Func: e.MapAt, Args: []ast.Expr{e.X, e.Index, line}}
}

// mapAssign: m[k] = v becomes m.set(k, v); m[k] op= v becomes (with m and k evaluated once, in rooted temporaries)
// m.set(k, m.at(k) op v).
func (g *gen) mapAssign(s *ast.Assign, ix *ast.Index) {
	set := func(m, k, v ast.Expr) *ast.Call {
		return &ast.Call{Base: ast.Base{Pos: s.Pos, T: types.TVoid}, Func: ix.MapSet, Args: []ast.Expr{m, k, v}, Changes: true}
	}
	if s.Op == lexer.EOF {
		g.flush(false, g.call(set(ix.X, ix.Index, s.RHS))+";")
		return
	}
	// a "variable" that refers to a C expression (a temporary, or the new value)
	raw := func(code string, t *types.Type) *ast.Ident {
		return &ast.Ident{Base: ast.Base{Pos: s.Pos, T: t}, Var: &ast.Var{CName: code, Type: t}}
	}
	mt, kt := ix.X.Type(), ix.Index.Type()
	m := g.newTemp(mt, g.expr(ix.X), false)
	k := g.expr(ix.Index)
	if kt.IsHeap() {
		k = g.newTemp(kt, k, false)
	} else {
		g.ntmp++
		name := fmt.Sprintf("_mk%d", g.ntmp)
		g.hoist = append(g.hoist, fmt.Sprintf("%s%s = %s;", ctype(kt), name, k))
		k = name
	}
	at := g.mapAt(ix)
	at.Args[0], at.Args[1] = raw(m, mt), raw(k, kt)
	old := g.call(at)
	rhs := g.expr(s.RHS)
	vt := ix.Type()
	var v string
	if vt.Kind == types.String {
		v = g.strCat(old, vt, rhs, s.RHS.Type())
	} else {
		v = g.arith(s.Op, old, rhs, vt, g.ln(s.Pos))
	}
	g.flush(false, g.call(set(raw(m, mt), raw(k, kt), raw(v, vt)))+";")
}

func (g *gen) assign(s *ast.Assign) {
	if ix, ok := s.LHS.(*ast.Index); ok && ix.MapSet != nil {
		g.mapAssign(s, ix)
		return
	}
	if l, ok := s.LHS.(*ast.Ident); ok && s.Op == lexer.EOF && l.Var.Type.IsHeap() {
		if c, ok := directCall(s.RHS); ok {
			rhs := g.callEx(c, true)
			g.flush(false, g.store(l.Var.CName, l.Var.Type, rhs), "cgr_ret_clear();")
			return
		}
	}
	if l, ok := s.LHS.(*ast.Selector); ok && s.Op == lexer.EOF && l.Field.Type.IsHeap() {
		if c, ok := directCall(s.RHS); ok {
			// The result of the call does not need a rooted temporary: the return register holds it until
			// the store; after that the object becomes a candidate, as when a temporary is cut off.
			owner, _ := g.lowner(l) // the call comes below, before the store, so it runs first
			rhs := g.callEx(c, true)
			g.nlabel++
			r := fmt.Sprintf("_r%d", g.nlabel)
			g.flush(true, fmt.Sprintf("%s%s = %s;", ctype(l.Field.Type), r, rhs), g.fstore(owner, l.Field, r),
				"cgr_ret_clear();", fmt.Sprintf("if (%s) cgr_drop((cgr_header *)%s);", r, r))
			return
		}
	}
	if l, ok := s.LHS.(*ast.Ident); ok && s.Op != lexer.EOF && l.Type().Kind == types.String {
		if args, ok := g.sliceArgs(s.RHS); ok { // s += t[i..j]: appended from t itself
			v := g.newTemp(types.TString, fmt.Sprintf("cgr_str_cats(%s, %s)", l.Var.CName, args), false)
			g.unrootLast(v)
			g.flush(false, g.store(l.Var.CName, l.Var.Type, v))
			return
		}
	}
	rhs := g.expr(s.RHS)
	if s.Op != lexer.EOF && s.LHS.Type().Kind == types.String {
		// s += t / s += c: a new string (in a rooted temporary) that is then assigned
		switch l := s.LHS.(type) {
		case *ast.Ident:
			v := g.strCat(l.Var.CName, l.Type(), rhs, s.RHS.Type())
			g.unrootLast(v)
			g.flush(false, g.store(l.Var.CName, l.Var.Type, v))
		case *ast.Selector:
			owner, ext := g.lowner(l)
			rhs = g.rhsFirst(rhs, s.RHS.Type(), ext)
			g.flush(false, g.fstore(owner, l.Field, g.strCat(owner+"->"+l.Field.CName, l.Type(), rhs, s.RHS.Type())))
		case *ast.Index:
			// a[i] += t on a []string: a[i] is read (a panic if out of range) and replaced
			x, i, line := g.expr(l.X), g.expr(l.Index), g.ln(s.Pos)
			old := fmt.Sprintf("CGR_EL(cgr_str *, %s, %s, %d)", x, i, line)
			g.gc = true
			g.flush(false, fmt.Sprintf("CGR_ESTORE(cgr_str *, %s, %s, %d, %s, cgr_ext);", g.w(x, s.Pos), i, line, g.strCat(old, l.Type(), rhs, s.RHS.Type())))
		}
		return
	}
	if s.Op != lexer.EOF {
		// compound assignment: operands are evaluated only once
		line := g.ln(s.Pos)
		switch l := s.LHS.(type) {
		case *ast.Ident:
			v := g.arith(s.Op, l.Var.CName, rhs, l.Type(), line)
			g.flush(false, g.store(l.Var.CName, l.Var.Type, v))
		case *ast.Selector:
			if l.X.Type().IsPrimitive() { // p.x += v: in the primitive itself
				rv := g.rhsFirst(rhs, s.RHS.Type(), true)
				target := g.plvalue(l.X) + "." + l.Field.CName
				g.flush(false, fmt.Sprintf("{ %s*pt_ = &%s; *pt_ = %s; }", ctype(l.Type()), target, g.arith(s.Op, "*pt_", rv, l.Type(), line)))
				break
			}
			owner, ext := g.lowner(l)
			rhs = g.rhsFirst(rhs, s.RHS.Type(), ext)
			v := g.arith(s.Op, owner+"->"+l.Field.CName, rhs, l.Type(), line)
			g.flush(false, g.fstore(owner, l.Field, v))
		case *ast.Index:
			// a[i] op= v writes, so it extends a if needed (the new element starts as 0). First v, then extend.
			x, _ := g.lpath(l.X)
			i, ec := g.expr(l.Index), elemC(l.X.Type())
			el := fmt.Sprintf("((%s *)ca_->data)[ci_]", ec)
			v := g.arith(s.Op, el, "cv_", l.Type(), line)
			g.flush(false, fmt.Sprintf("{ %s cv_ = %s; cgr_arr *ca_ = (cgr_arr *)%s; int64_t ci_ = cgr_ext(ca_, %s, %d); %s = %s; }",
				ec, rhs, g.w(x, s.Pos), i, line, el, v))
		}
		return
	}
	switch l := s.LHS.(type) {
	case *ast.Ident:
		g.unrootLast(rhs)
		g.flush(false, g.store(l.Var.CName, l.Var.Type, rhs))
	case *ast.Selector:
		if l.X.Type().IsPrimitive() { // p.x = v: in the primitive itself (the right side first)
			rv := g.rhsFirst(rhs, s.RHS.Type(), true)
			g.flush(false, fmt.Sprintf("%s.%s = %s;", g.plvalue(l.X), l.Field.CName, rv))
			break
		}
		owner, ext := g.lowner(l)
		rhs = g.rhsFirst(rhs, s.RHS.Type(), ext)
		g.flush(false, g.fstore(owner, l.Field, rhs))
	case *ast.Index:
		x, _ := g.lpath(l.X) // CGR_ESET/CGR_ESTORE compute the right side first themselves
		x = g.w(x, l.Pos)    // not the array of a constant
		i := g.expr(l.Index)
		// writing past the end extends the array (see CGR_ESET/CGR_ESTORE)
		if l.Type().IsHeap() {
			// a reference in an array: the array is a parent of the element (as for a field)
			g.gc = true
			g.flush(false, fmt.Sprintf("CGR_ESTORE(%s, %s, %s, %d, %s, %s);", elemC(l.X.Type()), x, i, g.ln(l.Pos), rhs, extFn(l.X.Type())))
		} else {
			if at := l.X.Type(); !types.HasDefault(at.Elem) { // a []func: not past the end (no default value)
				g.flush(false, fmt.Sprintf("CGR_ESET_EXT(%s, %s, %s, %d, %s, %s);", elemC(at), x, i, g.ln(l.Pos), rhs, extFn(at)))
			} else {
				g.flush(false, fmt.Sprintf("CGR_ESET(%s, %s, %s, %d, %s);", elemC(l.X.Type()), x, i, g.ln(l.Pos), rhs))
			}
		}
	}
}

// condVar evaluates a condition into a C bool. The temporaries of the condition are
// released right away; only the bool result remains.
func (g *gen) condVar(e ast.Expr) string {
	v := g.expr(e)
	g.nlabel++
	name := fmt.Sprintf("_c%d", g.nlabel)
	if len(g.hoist) == 0 && len(g.temps) == 0 {
		g.line("bool %s = %s;", name, v)
		return name
	}
	g.line("bool %s;", name)
	g.flush(false, name+" = "+v+";")
	return name
}

func (g *gen) ifStmt(s *ast.If) {
	g.openScope() // scope for variables of the init clause
	if s.Init != nil {
		g.stmt(s.Init)
	}
	c := g.condVar(s.Cond)
	g.line("if (%s)", c)
	g.block(s.Then)
	switch e := s.Else.(type) {
	case *ast.Block:
		g.line("else")
		g.block(e)
	case *ast.If:
		g.line("else {")
		g.ind++
		g.ifStmt(e)
		g.ind--
		g.line("}")
	}
	g.closeScope(false)
}

func (g *gen) forStmt(s *ast.For) {
	g.openScope() // scope for the init variables
	if s.Init != nil {
		g.stmt(s.Init)
	}
	g.nlabel++
	li := loopInfo{label: fmt.Sprintf("_cont%d", g.nlabel), sp: fmt.Sprintf("_spL%d", g.nlabel)}
	g.line("size_t %s = cgr_sp;", li.sp)
	g.line("for (;;) {")
	g.ind++
	if s.Cond != nil {
		c := g.condVar(s.Cond)
		g.line("if (!%s) break;", c)
	}
	g.loops = append(g.loops, li)
	g.block(s.Body)
	li = g.loops[len(g.loops)-1]
	g.loops = g.loops[:len(g.loops)-1]
	if li.usedLabel {
		g.line("%s: ;", li.label)
	}
	if s.Post != nil {
		g.stmt(s.Post)
	}
	g.ind--
	g.line("}")
	g.closeScope(false)
}

// jump cuts the shadow stack back to the level of the loop (variables inside the loop disappear) and then jumps.
func (g *gen) jump(l loopInfo, code string) {
	g.line("{")
	g.ind++
	g.line("CGR_POPTO(%s);", l.sp)
	g.line("cgr_gc();")
	g.line("%s", code)
	g.ind--
	g.line("}")
}

// arith returns the C code for `x op y` on integers (wrapping for byte) or floats (plain IEEE arithmetic:
// division by zero gives ±Inf or NaN, no panic).
func (g *gen) arith(op lexer.Kind, x, y string, t *types.Type, line int) string {
	if t.IsFloat() {
		return fmt.Sprintf("((double)(%s) %s (double)(%s))", x, op, y)
	}
	if t.Kind == types.Uint { // unsigned: wraps in C itself; division, remainder and shifts through helpers
		switch op {
		case lexer.QUO:
			return fmt.Sprintf("cgr_udiv(%s, %s, %d)", x, y, line)
		case lexer.REM:
			return fmt.Sprintf("cgr_umod(%s, %s, %d)", x, y, line)
		case lexer.SHL:
			return fmt.Sprintf("cgr_ushl(%s, %s, %d)", x, y, line)
		case lexer.SHR:
			return fmt.Sprintf("cgr_ushr(%s, %s, %d)", x, y, line)
		case lexer.AND_NOT:
			return fmt.Sprintf("((uint64_t)(%s) & ~(uint64_t)(%s))", x, y)
		}
		return fmt.Sprintf("((uint64_t)(%s) %s (uint64_t)(%s))", x, op, y)
	}
	var s string
	switch op {
	case lexer.ADD:
		s = fmt.Sprintf("cgr_add(%s, %s)", x, y)
	case lexer.SUB:
		s = fmt.Sprintf("cgr_sub(%s, %s)", x, y)
	case lexer.MUL:
		s = fmt.Sprintf("cgr_mul(%s, %s)", x, y)
	case lexer.QUO:
		s = fmt.Sprintf("cgr_div(%s, %s, %d)", x, y, line)
	case lexer.REM:
		s = fmt.Sprintf("cgr_mod(%s, %s, %d)", x, y, line)
	case lexer.AND:
		s = fmt.Sprintf("((int64_t)(%s) & (int64_t)(%s))", x, y)
	case lexer.OR:
		s = fmt.Sprintf("((int64_t)(%s) | (int64_t)(%s))", x, y)
	case lexer.XOR:
		s = fmt.Sprintf("((int64_t)(%s) ^ (int64_t)(%s))", x, y)
	case lexer.AND_NOT:
		s = fmt.Sprintf("((int64_t)(%s) & ~(int64_t)(%s))", x, y)
	case lexer.SHL:
		s = fmt.Sprintf("cgr_shl(%s, %s, %d)", x, y, line)
	case lexer.SHR:
		s = fmt.Sprintf("cgr_shr(%s, %s, %d)", x, y, line)
	}
	return wrapByte(t, s)
}

// shortCircuit generates && and || keeping "evaluate the right side only when needed".
// If the right side has side effects (calls/temporaries), it goes into an if block of its own.
func (g *gen) shortCircuit(e *ast.Binary) string {
	x := g.expr(e.X)
	cop := "&&"
	if e.Op == lexer.LOR {
		cop = "||"
	}
	saveHoist, saveTemps := g.hoist, g.temps
	g.hoist, g.temps = nil, nil
	y := g.expr(e.Y)
	inner, hasTemps := g.hoist, len(g.temps) > 0
	g.hoist, g.temps = saveHoist, saveTemps
	if len(inner) == 0 && !hasTemps {
		return fmt.Sprintf("(%s %s %s)", x, cop, y)
	}
	g.nlabel++
	b := fmt.Sprintf("_b%d", g.nlabel)
	g.hoist = append(g.hoist, fmt.Sprintf("bool %s = %s;", b, x))
	cond := b
	if e.Op == lexer.LOR {
		cond = "!" + b
	}
	g.hoist = append(g.hoist, fmt.Sprintf("if (%s) {", cond))
	sp := ""
	if hasTemps {
		g.nlabel++
		sp = fmt.Sprintf("_sp%d", g.nlabel)
		g.hoist = append(g.hoist, fmt.Sprintf("size_t %s = cgr_sp;", sp))
	}
	g.hoist = append(g.hoist, inner...)
	g.hoist = append(g.hoist, fmt.Sprintf("%s = %s;", b, y))
	if hasTemps {
		g.hoist = append(g.hoist, fmt.Sprintf("CGR_POPTO(%s);", sp))
	}
	g.hoist = append(g.hoist, "}")
	g.gc = true
	return b
}

// ---------- expressions ----------

func wrapByte(t *types.Type, s string) string {
	if t.Kind == types.Byte {
		return "((uint8_t)" + s + ")"
	}
	return s
}

// fieldOwner returns the object whose field is read or written. A reference that is not an Option is never
// empty, so no nil check is needed.
func (g *gen) fieldOwner(e *ast.Selector) string {
	x := g.expr(e.X)
	if e.X.Type().IsPrimitive() { // (a value: x.f is written as (x).f, see expr)
		return "(" + x + ")"
	}
	return fmt.Sprintf("((%s *)%s)", structC(e.X.Type().Struct), x)
}

// lpath generates the path to an assignment target: everything before the last field or index, like `a[i]` in
// `a[i].x = v` and `a[i][j] = v`, or the array in `append(a[i], v)`. An a[i] on that path is written, not only read:
// if i is past the end, a is extended and a[i] gets its default value too. That is possible, because on such a path
// the element is always a struct or an array. ext reports whether the path can extend an array.
func (g *gen) lpath(e ast.Expr) (code string, ext bool) {
	switch x := e.(type) {
	case *ast.Index:
		if x.MapAt != nil { // m[k].x = v, m[k][i] = v: the value in the map is changed
			return g.expr(x), false
		}
		base, _ := g.lpath(x.X)
		return fmt.Sprintf("cgr_%s_at(%s, %s, %d)", x.X.Type().Mangle(), base, g.expr(x.Index), g.ln(x.Pos)), true
	case *ast.Selector:
		base, ext := g.lpath(x.X)
		return fmt.Sprintf("((%s *)%s)->%s", structC(x.X.Type().Struct), base, x.Field.CName), ext
	}
	return g.expr(e), false
}

// selectStmt generates a select. The destinations of receives are slots in the scope of the whole select (rooted
// if they are references), so a received value stays protected until the branch binds it to its variable.
// Channels and values to send are temporaries of the statement that calls cgr_select.
func (g *gen) selectStmt(s *ast.SelectStmt) {
	g.openScope()
	g.nlabel++
	id := g.nlabel
	arr, idx := fmt.Sprintf("_sc%d", id), fmt.Sprintf("_si%d", id)
	var cases []*ast.SelectClause
	var def *ast.SelectClause
	for _, cl := range s.Clauses {
		if cl.Default {
			def = cl
		} else {
			cases = append(cases, cl)
		}
	}
	slots := make([]string, len(cases))
	for k, cl := range cases { // the destinations, before the channels are evaluated
		if cl.Send {
			continue
		}
		et := cl.Chan.Type().Elem
		slots[k] = fmt.Sprintf("_sl%d_%d", id, k)
		if et.IsHeap() {
			g.line("%s%s = NULL;", ctype(et), slots[k])
			g.pushed = true
			g.line("CGR_PUSH(%s, &cgr_vd_temp);", slots[k])
			g.scopes[len(g.scopes)-1].slots++
		} else {
			g.line("%s%s = {0};", ctype(et), slots[k])
		}
	}
	if len(cases) > 0 {
		g.line("cgr_selcase %s[%d];", arr, len(cases))
	}
	g.line("int %s;", idx)
	var fill []string
	for k, cl := range cases {
		c := g.chanOperand(cl.Chan)
		src := slots[k]
		if cl.Send {
			et := cl.Chan.Type().Elem
			v := g.expr(cl.Value)
			if et.IsHeap() {
				src = g.newTemp(et, v, false)
			} else {
				g.ntmp++
				src = fmt.Sprintf("_sv%d", g.ntmp)
				g.hoist = append(g.hoist, fmt.Sprintf("%s%s = %s;", ctype(et), src, v))
			}
		}
		fill = append(fill, fmt.Sprintf("%s[%d] = (cgr_selcase){ (cgr_chan *)%s, &%s, %t, false, %t };", arr, k, c, src, cl.Send, cl.Chan.Type().Kind == types.Link))
	}
	sel := "cgr_select"
	if s.Mixed {
		sel = "cgr_mselect" // channels and links
	} else if s.Link {
		sel = "cgr_lselect" // links: messages between workers
	}
	call := fmt.Sprintf("%s = %s(NULL, 0, %t, %d);", idx, sel, def != nil, g.ln(s.Pos))
	if len(cases) > 0 {
		call = fmt.Sprintf("%s = %s(%s, %d, %t, %d);", idx, sel, arr, len(cases), def != nil, g.ln(s.Pos))
	}
	g.gc = true
	g.flush(false, append(fill, call)...)
	first := true
	for k, cl := range cases {
		if first {
			g.line("if (%s == %d)", idx, k)
		} else {
			g.line("else if (%s == %d)", idx, k)
		}
		first = false
		g.openScope()
		if !cl.Send {
			et := cl.Chan.Type().Elem
			if needsObject(et) { // closed and empty: the default value
				g.line("if (!%s[%d].ok) %s = %s;", arr, k, slots[k], g.defaultExpr(et))
			}
			if v := cl.BindVar; v != nil {
				g.line("%s%s = %s;", ctype(v.Type), v.CName, slots[k])
				if v.Type.IsHeap() {
					g.pushVar(v, "CGR_V_LOCAL", len(g.scopes))
					g.scopes[len(g.scopes)-1].slots++
				}
			}
			if v := cl.OkVar; v != nil {
				g.line("bool %s = %s[%d].ok;", v.CName, arr, k)
			}
		}
		for _, st := range cl.Body {
			g.stmt(st)
		}
		g.closeScope(bodyEndsWithReturn(cl.Body))
	}
	if def != nil {
		if first {
			g.line("if (%s == -1)", idx)
		} else {
			g.line("else")
		}
		g.openScope()
		for _, st := range def.Body {
			g.stmt(st)
		}
		g.closeScope(bodyEndsWithReturn(def.Body))
	}
	g.closeScope(false)
}

// chanFn is the prefix of the runtime functions for a channel or link: cgr_chan or cgr_link.
func chanFn(t *types.Type) string {
	if t.Kind == types.Link {
		return "cgr_link"
	}
	return "cgr_chan"
}

// chanOperand evaluates the channel of an operation that can wait. A variable is rooted; a field or element is not:
// while this coroutine waits, another one can overwrite it. Then first into a rooted temporary.
func (g *gen) chanOperand(e ast.Expr) string {
	c := g.expr(e)
	switch e.(type) {
	case *ast.Selector, *ast.Index:
		return g.newTemp(e.Type(), c, false)
	}
	return c
}

// recv generates <-c: the destination is a rooted temporary (on the shadow stack before waiting), so the
// received value is never unprotected. If the channel is closed and empty, it gets the default value of the
// type. With ok (the C name of a bool) it also records whether something was received (for range over a channel).
func (g *gen) recv(ch ast.Expr, ok string, line int) string {
	t := ch.Type().Elem
	c := g.chanOperand(ch)
	var slot string
	if t.IsHeap() {
		slot = g.newTemp(t, "NULL", false)
	} else {
		g.ntmp++
		slot = fmt.Sprintf("_rv%d", g.ntmp)
		g.hoist = append(g.hoist, fmt.Sprintf("%s%s = {0};", ctype(t), slot))
	}
	call := fmt.Sprintf("%s_recv(%s, &%s, %d)", chanFn(ch.Type()), c, slot, line)
	if ok != "" {
		g.hoist = append(g.hoist, fmt.Sprintf("%s = %s;", ok, call))
		call = ok
	}
	if needsObject(t) {
		g.hoist = append(g.hoist, fmt.Sprintf("if (!%s) %s = %s;", call, slot, g.defaultExpr(t)))
	} else if ok == "" {
		g.hoist = append(g.hoist, fmt.Sprintf("(void)%s;", call))
	}
	g.gc = true
	return slot
}

// runStmt generates run f(a, b): a starter cgr_run_N(a, b) that makes an argument block, a new coroutine with
// cgr_run_N_start as its start, and puts the heap arguments (in the block) as roots on that coroutine's shadow stack.
// That way the arguments live from now on, even if the caller continues and releases its variables.
func (g *gen) runStmt(s *ast.RunStmt) string { return g.runStart(s, nil, "") }

// runStart starts run f(...); with done (the type of the channel of done := run f(...), doneArg its value) the coroutine
// reports how f ended on it (see doneCall).
func (g *gen) runStart(s *ast.RunStmt, done *types.Type, doneArg string) string {
	call := s.Call
	fn := call.Func
	args := make([]string, len(call.Args))
	for i, a := range call.Args {
		args[i] = g.expr(a)
	}
	g.nrun++
	name := fmt.Sprintf("cgr_run_%s_%d", g.fnBase, g.nrun)
	var params, fields, stores, pushes, pass []string
	if done != nil {
		params = append(params, ctype(done)+"dn")
		fields = append(fields, ctype(done)+"dn;")
		stores = append(stores, "b->dn = dn;")
		pushes = append(pushes, "cgr_g_push(gr, (void **)&b->dn);")
		args = append([]string{doneArg}, args...)
	}
	for i, p := range fn.Params {
		ct := ctype(p.T)
		params = append(params, fmt.Sprintf("%sa%d", ct, i))
		fields = append(fields, fmt.Sprintf("%sa%d;", ct, i))
		stores = append(stores, fmt.Sprintf("b->a%d = a%d;", i, i))
		pass = append(pass, fmt.Sprintf("b->a%d", i))
		if p.T.IsHeap() {
			pushes = append(pushes, fmt.Sprintf("cgr_g_push(gr, (void **)&b->a%d);", i))
		}
	}
	ps := strings.Join(params, ", ")
	if ps == "" {
		ps = "void"
		fields = append(fields, "char unused;")
	}
	fmt.Fprintf(&g.runDecl, "static void %s(%s);\n", name, ps)
	d := &g.runDefs
	fmt.Fprintf(d, "/* run %s(...) (%s) */\n", fn.Display(), s.Pos)
	fmt.Fprintf(d, "struct %s_args { %s };\n", name, strings.Join(fields, " "))
	fmt.Fprintf(d, "static void %s_start(void *p) {\n", name)
	fmt.Fprintf(d, "    struct %s_args *b = (struct %s_args *)p;\n    (void)b;\n", name, name)
	if done != nil {
		d.WriteString(g.doneCall(name, fn, fmt.Sprintf("%s(%s)", fn.CName, strings.Join(pass, ", ")), done, "b->dn"))
	} else {
		d.WriteString(discardResult(fn.Ret, fmt.Sprintf("%s(%s)", fn.CName, strings.Join(pass, ", ")))) // the result is discarded
	}
	fmt.Fprintf(d, "}\n")
	fmt.Fprintf(d, "static void %s(%s) {\n", name, ps)
	fmt.Fprintf(d, "    struct %s_args *b = (struct %s_args *)calloc(1, sizeof(struct %s_args));\n", name, name, name)
	fmt.Fprintf(d, "    if (!b) cgr_panic(\"out of memory\", %d);\n", g.ln(s.Pos))
	for _, st := range stores {
		fmt.Fprintf(d, "    %s\n", st)
	}
	fmt.Fprintf(d, "    cgr_g *gr = cgr_g_new(%s_start, b);\n    (void)gr;\n", name)
	for _, pu := range pushes {
		fmt.Fprintf(d, "    %s\n", pu)
	}
	fmt.Fprintf(d, "}\n\n")
	return fmt.Sprintf("%s(%s)", name, strings.Join(args, ", "))
}

// doneCall is the C that calls f (call) in a coroutine or worker started by done := run/worker f(...) and reports
// how it ended on the channel or link dn (of type done): a record on the defer stack (below the defers of f) sends
// Err(the panic message) when f panics, or the Ok(result) that is stored in it when f returns. The coroutine is
// marked as reporting meanwhile: its panic is not printed (the program decides what to do with the Err).
func (g *gen) doneCall(name string, fn *ast.FuncDecl, call string, done *types.Type, dn string) string {
	rt := done.Elem // Result<R, string>
	rc := resC(rt)
	rec := name + "_done"
	var o strings.Builder
	fmt.Fprintf(&g.runDecl, "struct %s { cgr_defer d; %sc; %s *r; bool ok; };\n", rec, ctype(done), rc)
	fmt.Fprintf(&g.runDecl, "static const uint32_t %s_offs[] = { offsetof(struct %s, c), offsetof(struct %s, r) };\n", rec, rec, rec)
	fmt.Fprintf(&g.runDecl, "static void %s_run(cgr_defer *p) {\n", rec)
	fmt.Fprintf(&g.runDecl, "    struct %s *b = (struct %s *)p;\n", rec, rec)
	fmt.Fprintf(&g.runDecl, "    cgr_cur->reporting = false;\n")
	fmt.Fprintf(&g.runDecl, "    if (!b->ok) b->r = %s_box((%s_v){ .f_ok = false, .f_errv = cgr_os_cstr(cgr_report_msg ? cgr_report_msg : \"stopped\") });\n", rc, rc)
	fmt.Fprintf(&g.runDecl, "    free(cgr_report_msg);\n    cgr_report_msg = NULL;\n")
	fmt.Fprintf(&g.runDecl, "    %s_send(b->c, &b->r, 0);\n}\n", chanFn(done))
	fmt.Fprintf(&o, "    cgr_defer *mark = cgr_defers;\n")
	fmt.Fprintf(&o, "    struct %s *rec = (struct %s *)calloc(1, sizeof(struct %s));\n", rec, rec, rec)
	fmt.Fprintf(&o, "    if (!rec) cgr_panic(\"out of memory\", 0);\n")
	fmt.Fprintf(&o, "    rec->c = %s;\n    rec->d.run = %s_run;\n    rec->d.offs = %s_offs;\n    rec->d.noffs = 2;\n", dn, rec, rec)
	fmt.Fprintf(&o, "    cgr_defer_push(&rec->d);\n    cgr_cur->reporting = true;\n")
	switch r := fn.Ret; {
	case r.Kind == types.Void:
		fmt.Fprintf(&o, "    %s;\n    rec->r = %s_box((%s_v){ .f_ok = true, .f_okv = true });\n", call, rc, rc)
	case r.Kind == types.Result:
		fmt.Fprintf(&o, "    %s_v v = %s;\n    rec->r = %s_box((%s_v){ .f_ok = true, .f_okv = %s_box(v) });\n    cgr_ret_clear();\n", resC(r), call, rc, rc, resC(r))
	default:
		fmt.Fprintf(&o, "    %sv = %s;\n    rec->r = %s_box((%s_v){ .f_ok = true, .f_okv = v });\n", ctype(r), call, rc, rc)
		if r.IsHeap() {
			o.WriteString("    cgr_ret_clear();\n")
		}
	}
	fmt.Fprintf(&o, "    rec->ok = true;\n    cgr_cur->reporting = false;\n    cgr_run_defers(mark);\n")
	return o.String()
}

// deferStmt generates defer f(a, b): the arguments are evaluated now and pushed with a record cgr_defer_N on the
// defer stack of the coroutine (heap arguments are roots there). cgr_run_defers calls cgr_defer_N_run when the function
// returns. Besides functions and methods of the program, print/println and x.close() can be deferred too.
func (g *gen) deferStmt(s *ast.DeferStmt) string {
	call := s.Call
	args := make([]string, len(call.Args))
	ts := make([]*types.Type, len(call.Args))
	for i, a := range call.Args {
		args[i] = g.expr(a)
		ts[i] = a.Type()
		if call.Func != nil {
			ts[i] = call.Func.Params[i].T // the type of the parameter (a constant becomes e.g. a float)
		}
	}
	g.nrun++
	name := fmt.Sprintf("cgr_defer_%s_%d", g.fnBase, g.nrun)
	var params, fields, stores, offs, pass []string
	for i, t := range ts {
		ct := ctype(t)
		params = append(params, fmt.Sprintf("%sa%d", ct, i))
		fields = append(fields, fmt.Sprintf("%sa%d;", ct, i))
		stores = append(stores, fmt.Sprintf("b->a%d = a%d;", i, i))
		pass = append(pass, fmt.Sprintf("b->a%d", i))
		if t.IsHeap() {
			offs = append(offs, fmt.Sprintf("offsetof(struct %s, a%d)", name, i))
		}
	}
	ps := strings.Join(params, ", ")
	if ps == "" {
		ps = "void"
	}
	fmt.Fprintf(&g.runDecl, "static void %s(%s);\n", name, ps)
	d := &g.runDefs
	what := call.Builtin
	if call.Func != nil {
		what = call.Func.Display()
	}
	fmt.Fprintf(d, "/* defer %s(...) (%s) */\n", what, s.Pos)
	fmt.Fprintf(d, "struct %s { cgr_defer d; %s };\n", name, strings.Join(fields, " "))
	if len(offs) == 0 {
		fmt.Fprintf(d, "static const uint32_t %s_offs[1] = { 0 };\n", name)
	} else {
		fmt.Fprintf(d, "static const uint32_t %s_offs[] = { %s };\n", name, strings.Join(offs, ", "))
	}
	fmt.Fprintf(d, "static void %s_run(cgr_defer *p) {\n", name)
	fmt.Fprintf(d, "    struct %s *b = (struct %s *)p;\n    (void)b;\n", name, name)
	switch {
	case call.Builtin == "print" || call.Builtin == "println":
		fmt.Fprintf(d, "    %s;\n", printCode(ts, pass, call.Builtin == "println"))
	case call.Builtin == "close":
		fmt.Fprintf(d, "    %s_close(b->a0, %d);\n", chanFn(ts[0]), g.ln(s.Pos))
	default: // the result is discarded
		d.WriteString(discardResult(call.Func.Ret, fmt.Sprintf("%s(%s)", call.Func.CName, strings.Join(pass, ", "))))
	}
	fmt.Fprintf(d, "}\n")
	fmt.Fprintf(d, "static void %s(%s) {\n", name, ps)
	fmt.Fprintf(d, "    struct %s *b = (struct %s *)calloc(1, sizeof(struct %s));\n", name, name, name)
	fmt.Fprintf(d, "    if (!b) cgr_panic(\"out of memory\", %d);\n", g.ln(s.Pos))
	for _, st := range stores {
		fmt.Fprintf(d, "    %s\n", st)
	}
	fmt.Fprintf(d, "    b->d.run = %s_run;\n    b->d.offs = %s_offs;\n    b->d.noffs = %d;\n", name, name, len(offs))
	fmt.Fprintf(d, "    cgr_defer_push(&b->d);\n")
	fmt.Fprintf(d, "}\n\n")
	return fmt.Sprintf("%s(%s)", name, strings.Join(args, ", "))
}

// workerStmt generates worker f(a, b): a starter cgr_worker_N(a, b) that copies every argument into a message (a
// copy outside the heap of this worker) and starts a new thread. There cgr_worker_N_main rebuilds the arguments in the
// new worker's own heap, puts them as roots on the shadow stack and calls f.
func (g *gen) workerStmt(s *ast.RunStmt) string { return g.workerStart(s, nil, "") }

// workerStart starts worker f(...); with done (the link of done := worker f(...)) the worker reports how f ended.
// The link is passed as one more argument (copied like the others: a link stays the same link).
func (g *gen) workerStart(s *ast.RunStmt, done *types.Type, doneArg string) string {
	call := s.Call
	fn := call.Func
	args := make([]string, len(call.Args))
	for i, a := range call.Args {
		args[i] = g.expr(a)
	}
	g.nrun++
	name := fmt.Sprintf("cgr_worker_%s_%d", g.fnBase, g.nrun)
	var params, pass []string
	ptypes := []*types.Type{}
	for i, p := range fn.Params {
		params = append(params, fmt.Sprintf("%sa%d", ctype(p.T), i))
		pass = append(pass, fmt.Sprintf("a%d", i))
		ptypes = append(ptypes, p.T)
	}
	if done != nil {
		params = append(params, fmt.Sprintf("%sa%d", ctype(done), len(fn.Params)))
		ptypes = append(ptypes, done)
		args = append(args, doneArg)
	}
	ps := strings.Join(params, ", ")
	if ps == "" {
		ps = "void"
	}
	n := len(ptypes)
	fmt.Fprintf(&g.runDecl, "static void %s(%s);\n", name, ps)
	d := &g.runDefs
	fmt.Fprintf(d, "/* worker %s(...) (%s) */\n", fn.Display(), s.Pos)
	fmt.Fprintf(d, "static void %s_main(void **m) {\n", name)
	for i, t := range ptypes {
		fmt.Fprintf(d, "    %sa%d = {0};\n", ctype(t), i)
		if t.IsHeap() {
			fmt.Fprintf(d, "    CGR_PUSH(a%d, &cgr_vd_runarg);\n", i)
		}
	}
	for i, t := range ptypes {
		fmt.Fprintf(d, "    cgr_deserialize((cgr_msg *)m[%d], &a%d, sizeof(%s), %t);\n", i, i, strings.TrimSpace(ctype(t)), t.IsHeap())
	}
	fmt.Fprintf(d, "    free(m);\n")
	if done != nil {
		d.WriteString(g.doneCall(name, fn, fmt.Sprintf("%s(%s)", fn.CName, strings.Join(pass, ", ")), done, fmt.Sprintf("a%d", len(fn.Params))))
	} else {
		d.WriteString(discardResult(fn.Ret, fmt.Sprintf("%s(%s)", fn.CName, strings.Join(pass, ", "))))
	}
	// the arguments are in this frame: take their slots off the shadow stack before it disappears
	fmt.Fprintf(d, "    CGR_POPTO(0);\n")
	fmt.Fprintf(d, "}\n")
	fmt.Fprintf(d, "static void %s(%s) {\n", name, ps)
	fmt.Fprintf(d, "    void **m = (void **)malloc(%d * sizeof(void *));\n", n+1)
	fmt.Fprintf(d, "    if (!m) cgr_panic(\"out of memory\", %d);\n", g.ln(s.Pos))
	for i, t := range ptypes {
		fmt.Fprintf(d, "    m[%d] = cgr_serialize(&a%d, sizeof(%s), %t);\n", i, i, strings.TrimSpace(ctype(t)), t.IsHeap())
	}
	fmt.Fprintf(d, "    cgr_worker_new(%s_main, m);\n", name)
	fmt.Fprintf(d, "}\n\n")
	return fmt.Sprintf("%s(%s)", name, strings.Join(args, ", "))
}

// strParts gives the strings that a chain of + on strings adds, from left to right (a + b + c, also a + (b + c)); nil if
// e is not such a +, or if one of them is a char.
func strParts(e ast.Expr) []ast.Expr {
	if b, ok := e.(*ast.Binary); ok && b.Op == lexer.ADD && b.Lowered == nil && b.Type().Kind == types.String {
		l, r := strParts(b.X), strParts(b.Y)
		if l == nil || r == nil {
			return nil
		}
		return append(l, r...)
	}
	if e.Type().Kind != types.String {
		return nil
	}
	return []ast.Expr{e}
}

// sliceArgs: for a slice of a string t[i..j], the arguments of cgr_str_cats that append it from t itself, without
// the string t[i..j] (t, i, j and the line; INT64_MIN: up to the end).
func (g *gen) sliceArgs(e ast.Expr) (string, bool) {
	sl, ok := e.(*ast.Slice)
	if !ok || sl.X.Type().Kind != types.String {
		return "", false
	}
	x, lo, hi := g.expr(sl.X), "0", "INT64_MIN"
	if sl.Lo != nil {
		lo = g.expr(sl.Lo)
	}
	if sl.Hi != nil {
		hi = g.expr(sl.Hi)
	}
	return fmt.Sprintf("%s, %s, %s, %d", x, lo, hi, g.ln(sl.Pos)), true
}

// strCat returns x + y for strings (also with a char on one side) as a new string in a rooted temporary.
func (g *gen) strCat(x string, xt *types.Type, y string, yt *types.Type) string {
	var code string
	switch {
	case xt.Kind == types.Char:
		code = fmt.Sprintf("cgr_str_ccat(%s, %s)", x, y)
	case yt.Kind == types.Char:
		code = fmt.Sprintf("cgr_str_catc(%s, %s)", x, y)
	default:
		code = fmt.Sprintf("cgr_str_cat(%s, %s)", x, y)
	}
	return g.newTemp(types.TString, code, false)
}

// lowner is fieldOwner for an assignment target (via lpath).
func (g *gen) lowner(e *ast.Selector) (string, bool) {
	x, ext := g.lpath(e.X)
	// cgr_w: a panic if the struct belongs to a constant (is frozen)
	return fmt.Sprintf("((%s *)%s)", structC(e.X.Type().Struct), g.w(x, e.Pos)), ext
}

// w returns x (an object that is about to change) through cgr_w, which panics if it belongs to a constant. Not in
// the map and sort modules: their changing functions are only called through a call that checks (Call.Changes).
func (g *gen) w(x string, pos diag.Pos) string {
	if g.trusted {
		return x
	}
	return fmt.Sprintf("cgr_w(%s, %d)", x, g.ln(pos))
}

// rhsFirst puts the right side in a C variable of its own if the target can extend an array: that way the right side
// is always computed first (a[5].x = a[5].x + 1 on a short array is therefore a panic, independent of the C compiler).
// There is no flush between this variable and the assignment, so a reference in it does not need to be rooted.
func (g *gen) rhsFirst(rhs string, t *types.Type, ext bool) string {
	if !ext {
		return rhs
	}
	g.nlabel++
	v := fmt.Sprintf("_rv%d", g.nlabel)
	g.hoist = append(g.hoist, fmt.Sprintf("%s%s = %s;", ctype(t), v, rhs))
	return v
}

func (g *gen) expr(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.IntLit:
		if e.Unsigned {
			return fmt.Sprintf("UINT64_C(%d)", uint64(e.Value))
		}
		if e.Value == math.MinInt64 { // -9223372036854775808 is not a valid literal in C
			return "INT64_MIN"
		}
		return fmt.Sprintf("INT64_C(%d)", e.Value)
	case *ast.FloatLit:
		switch { // can come from a constant: const inf = 1.0 / 0.0
		case math.IsNaN(e.Value):
			return "(__builtin_nan(\"\"))"
		case math.IsInf(e.Value, 1):
			return "(__builtin_inf())"
		case math.IsInf(e.Value, -1):
			return "(-__builtin_inf())"
		}
		// always with an exponent, so C reads it as a double (also 5.0 -> 5e+00) and the value stays exact
		return "(" + strconv.FormatFloat(e.Value, 'e', -1, 64) + ")"
	case *ast.StringLit:
		if e.Translate != nil { // a string with a translation: text.literal(i, s)
			lit := *e
			lit.Translate = nil
			return g.expr(&ast.Call{Base: ast.Base{Pos: e.Pos, T: types.TString}, Func: e.Translate,
				Args: []ast.Expr{&ast.IntLit{Base: ast.Base{Pos: e.Pos, T: types.TInt}, Value: int64(e.TrIndex)}, &lit}})
		}
		return g.strLit(e.Value)
	case *ast.CharLit:
		return fmt.Sprintf("INT32_C(%d)", e.Value)
	case *ast.Conv:
		x := g.expr(e.X)
		if e.Type() == types.TBytes {
			return g.newTemp(e.Type(), fmt.Sprintf("cgr_bytes_from_str(%s)", x), false)
		}
		return g.newTemp(e.Type(), fmt.Sprintf("cgr_chars_from_str(%s, %s)", x, tidName(e.Type())), false)
	case *ast.ConstRef: // a constant computed at start-up: its variable (frozen, and alive until the end)
		return e.Decl.CName
	case *ast.Ident:
		if e.Lit != nil { // a constant
			return g.expr(e.Lit)
		}
		if e.FuncRef != nil { // a function as a value
			return g.funcValue(e.FuncRef)
		}
		if e.Builtin == "None" {
			return g.noneValue(e.Type())
		}
		return e.Var.CName

	case *ast.RunExpr: // done := run/worker f(...): a channel (link) of capacity 1 that gets how f ended
		t := e.Type()
		dn := g.newTemp(t, fmt.Sprintf("%s_new(%s, 1, %d)", chanFn(t), tidName(t), g.ln(e.Pos)), false)
		s := &ast.RunStmt{StmtBase: ast.StmtBase{Pos: e.Pos}, Call: e.Call, Worker: e.Worker}
		if e.Worker {
			g.hoist = append(g.hoist, g.workerStart(s, t, dn)+";")
		} else {
			g.hoist = append(g.hoist, g.runStart(s, t, dn)+";")
		}
		g.gc = true
		return dn

	case *ast.FuncLit:
		return g.funcLit(e)

	case *ast.BoolLit:
		if e.Value {
			return "true"
		}
		return "false"

	case *ast.Unary:
		if e.Lowered != nil { // an operator on a bigint.Int: a method call
			return g.expr(e.Lowered)
		}
		if e.Op == lexer.ARROW {
			return g.recv(e.X, "", g.ln(e.Pos))
		}
		if e.Op == lexer.NOT {
			return fmt.Sprintf("(!%s)", g.expr(e.X))
		}
		if e.Op == lexer.XOR {
			if e.Type().Kind == types.Uint {
				return fmt.Sprintf("(~(uint64_t)%s)", g.expr(e.X))
			}
			return wrapByte(e.Type(), fmt.Sprintf("(~(int64_t)%s)", g.expr(e.X)))
		}
		if e.Type().Kind == types.Uint {
			return fmt.Sprintf("((uint64_t)0 - (uint64_t)%s)", g.expr(e.X))
		}
		if e.Type().IsFloat() {
			return fmt.Sprintf("(-%s)", g.expr(e.X))
		}
		return wrapByte(e.Type(), fmt.Sprintf("cgr_neg(%s)", g.expr(e.X)))

	case *ast.Binary:
		if e.Lowered != nil {
			return g.expr(e.Lowered)
		}
		if e.Op == lexer.LAND || e.Op == lexer.LOR {
			return g.shortCircuit(e)
		}
		if parts := strParts(e); len(parts) > 2 { // a + b + c: one string, not one per +
			cs := make([]string, len(parts))
			for i, p := range parts {
				cs[i] = g.expr(p)
			}
			return g.newTemp(types.TString, fmt.Sprintf("cgr_str_catv(%s, %d, (cgr_str *[]){%s})", cs[0], len(cs)-1, strings.Join(cs[1:], ", ")), false)
		}
		if e.Op == lexer.ADD && e.X.Type().Kind == types.String {
			if _, ok := e.Y.(*ast.Slice); ok && e.Y.Type().Kind == types.String { // x + t[i..j]: appended from t itself
				x := g.expr(e.X)
				args, _ := g.sliceArgs(e.Y)
				return g.newTemp(types.TString, fmt.Sprintf("cgr_str_cats(%s, %s)", x, args), false)
			}
		}
		x, y := g.expr(e.X), g.expr(e.Y)
		switch e.Op {
		case lexer.EQL, lexer.NEQ:
			op := "=="
			if e.Op == lexer.NEQ {
				op = "!="
			}
			if e.X.Type().Kind == types.String { // strings: compare the contents
				return fmt.Sprintf("(cgr_str_eq(%s, %s) %s true)", x, y, op)
			}
			if e.X.Type().IsPrimitive() { // a primitive: its fields
				return fmt.Sprintf("(%s_eq(%s, %s) %s true)", structC(e.X.Type().Struct), x, y, op)
			}
			if e.X.Type().IsHeap() || e.Y.Type().IsHeap() {
				return fmt.Sprintf("((void *)(%s) %s (void *)(%s))", x, op, y)
			}
			return fmt.Sprintf("(%s %s %s)", x, op, y)
		case lexer.LSS, lexer.LEQ, lexer.GTR, lexer.GEQ:
			if e.X.Type().Kind == types.String {
				return fmt.Sprintf("(cgr_str_cmp(%s, %s) %s 0)", x, y, e.Op)
			}
			return fmt.Sprintf("(%s %s %s)", x, e.Op, y)
		}
		if e.Type().Kind == types.String {
			return g.strCat(x, e.X.Type(), y, e.Y.Type())
		}
		return g.arith(e.Op, x, y, e.Type(), g.ln(e.Pos))

	case *ast.Selector:
		if e.Lit != nil { // module.Constant
			return g.expr(e.Lit)
		}
		if e.FuncRef != nil { // module.function as a value
			return g.funcValue(e.FuncRef)
		}
		if e.Bound != nil { // x.method as a value: a closure
			return g.expr(e.Bound)
		}
		if e.X.Type().IsPrimitive() {
			return g.fieldOwner(e) + "." + e.Field.CName
		}
		return g.fieldOwner(e) + "->" + e.Field.CName

	case *ast.Index:
		if e.MapAt != nil { // m[k]
			return g.call(g.mapAt(e))
		}
		x, i := g.expr(e.X), g.expr(e.Index)
		if e.X.Type().Kind == types.String {
			return fmt.Sprintf("cgr_str_at(%s, %s, %d)", x, i, g.ln(e.Pos))
		}
		return fmt.Sprintf("CGR_EL(%s, %s, %s, %d)", elemC(e.X.Type()), x, i, g.ln(e.Pos))

	case *ast.Slice: // a[i..j]: a new array or string (INT64_MIN: up to the end)
		x, lo, hi := g.expr(e.X), "0", "INT64_MIN"
		if e.Lo != nil {
			lo = g.expr(e.Lo)
		}
		if e.Hi != nil {
			hi = g.expr(e.Hi)
		}
		fn := "cgr_arr_slice"
		if e.X.Type().Kind == types.String {
			fn = "cgr_str_slice"
		}
		return g.newTemp(e.Type(), fmt.Sprintf("%s(%s, %s, %s, %d)", fn, x, lo, hi, g.ln(e.Pos)), false)

	case *ast.Make:
		at := e.Type()
		if at.IsChanLike() {
			n := "0"
			if e.Len != nil {
				n = g.expr(e.Len)
			}
			return g.newTemp(at, fmt.Sprintf("%s_new(%s, %s, %d)", chanFn(at), tidName(at), n, g.ln(e.Pos)), false)
		}
		n := g.expr(e.Len)
		t := g.newTemp(at, fmt.Sprintf("cgr_arr_new(%s, %s, %s, %d)", tidName(at), n, n, g.ln(e.Pos)), false)
		if needsObject(at.Elem) {
			// every element gets its default value: a new object (numbers, bool and Option are already zeroed)
			g.ntmp++
			k, d, ec := fmt.Sprintf("_k%d", g.ntmp), fmt.Sprintf("_d%d", g.ntmp), elemC(at)
			g.hoist = append(g.hoist, fmt.Sprintf("for (int64_t %s = 0; %s < %s->len; %s++) { %s %s = %s; CGR_ESTORE(%s, %s, %s, %d, %s, cgr_ext); cgr_drop((cgr_header *)%s); }",
				k, k, t, k, ec, d, g.defaultExpr(at.Elem), ec, t, k, g.ln(e.Pos), d, d))
			g.gc = true
		}
		return t

	case *ast.TupleLit:
		return g.expr(e.Lit)

	case *ast.Composite:
		if e.Struct.Primitive { // a C compound literal (fields not given are 0)
			var fs []string
			for _, kv := range e.Elems {
				fs = append(fs, "."+kv.Field.CName+" = "+g.expr(kv.Value))
			}
			if len(fs) == 0 {
				fs = []string{"0"}
			}
			return "((" + structC(e.Struct) + "){ " + strings.Join(fs, ", ") + " })"
		}
		c := structC(e.Struct)
		if sharedVariant(e) { // E.V for the first variant, without fields: the shared default value (see sharedDefault)
			return c + "_kdefault()"
		}
		t := g.newTemp(e.Struct.Type, c+"_new()", false)
		given := map[*types.Field]bool{}
		for _, kv := range e.Elems {
			v := g.expr(kv.Value)
			g.hoist = append(g.hoist, g.fstore(t, kv.Field, v))
			given[kv.Field] = true
		}
		// fields that are not given get their default value: numbers 0 (already zeroed), Option None (NULL or
		// {false}, also already zeroed), and a new object for a struct, []byte or Result. In an enum only the fields of
		// its own variant: those of the others stay empty (only the first variant's fields are not Options).
		other := otherVariants(e)
		for _, f := range e.Struct.Fields {
			if !given[f] && needsObject(f.Type) && !other[f] {
				g.ntmp++
				g.hoist = append(g.hoist, g.attachDefault(t, f.CName, f.HeapIdx, f.Type, fmt.Sprintf("_d%d", g.ntmp)))
				g.gc = true
			}
		}
		return t

	case *ast.ArrayLit: // a new array with room for all elements, then every element appended
		at := e.Type()
		t := g.newTemp(at, fmt.Sprintf("cgr_arr_new(%s, 0, %d, %d)", tidName(at), len(e.Elems), g.ln(e.Pos)), false)
		mac := "CGR_APPEND"
		if at.Elem.IsHeap() {
			mac = "CGR_APPEND_REF"
		}
		for _, x := range e.Elems {
			v := g.expr(x)
			g.hoist = append(g.hoist, fmt.Sprintf("%s(%s, %s, %s);", mac, elemC(at), t, v))
		}
		g.gc = true
		return t

	case *ast.MapLit: // a new (empty) map, then m.set(k, v) for every pair
		mt := e.Type()
		t := g.newTemp(mt, g.defaultExpr(mt), false)
		for i := range e.Keys {
			set := &ast.Call{Base: ast.Base{Pos: e.Pos, T: types.TVoid}, Func: e.MapSet,
				Args: []ast.Expr{&ast.Ident{Base: ast.Base{Pos: e.Pos, T: mt}, Var: &ast.Var{CName: t, Type: mt}}, e.Keys[i], e.Vals[i]}}
			code := g.call(set)
			g.hoist = append(g.hoist, code+";")
		}
		return t

	case *ast.SetLit: // a new (empty) set, then s.add(x) for every element
		st := e.Type()
		t := g.newTemp(st, g.defaultExpr(st), false)
		for _, x := range e.Elems {
			add := &ast.Call{Base: ast.Base{Pos: e.Pos, T: types.TBool}, Func: e.SetAdd,
				Args: []ast.Expr{&ast.Ident{Base: ast.Base{Pos: e.Pos, T: st}, Var: &ast.Var{CName: t, Type: st}}, x}}
			g.hoist = append(g.hoist, "(void)"+g.call(add)+";")
		}
		return t

	case *ast.TypeAssert:
		x := g.expr(e.X)
		tid := tidName(e.Struct.Type)
		switch e.Mode {
		case 1: // is x a T?
			return fmt.Sprintf("(((cgr_header *)(%s))->tid == %s)", x, tid)
		case 2: // x as T (already checked)
			return fmt.Sprintf("((%s *)(%s))", structC(e.Struct), x)
		}
		return fmt.Sprintf("((%s *)cgr_as(%s, %s))", structC(e.Struct), x, tid) // Option<T>: NULL is None

	case *ast.Question:
		return g.question(e)

	case *ast.Call:
		return g.call(e)
	case *ast.CExpr:
		return e.Code
	}
	panic(fmt.Sprintf("codegen: unknown expression type %T", e))
}

func (g *gen) call(e *ast.Call) string { return g.callEx(e, false) }

// callEx generates a call. With noTemp=true (only for calls of user functions with a heap
// result) the result gets no temporary of its own: the caller stores it directly in a variable
// and then calls cgr_ret_clear(). The return register keeps the object rooted until then.
func (g *gen) callEx(e *ast.Call, noTemp bool) string {
	raw := g.rawResult // (for this call only, not for calls in its arguments: f(g()?)?)
	g.rawResult = false
	switch e.Builtin {
	case "close":
		return fmt.Sprintf("%s_close(%s, %d)", chanFn(e.Args[0].Type()), g.expr(e.Args[0]), g.ln(e.Pos))
	case "#recv":
		return g.recv(e.Args[0], e.Args[1].(*ast.Ident).Var.CName, g.ln(e.Pos))
	case "yield":
		return "cgr_yield()"
	case "sameObject": // two references (interface values: pointers too) to the same object
		if e.Args[0].Type().Kind == types.Func { // (a named function: the same function)
			return fmt.Sprintf("cgr_fnval_same(%s, %s)", g.expr(e.Args[0]), g.expr(e.Args[1]))
		}
		return fmt.Sprintf("((const void *)(%s) == (const void *)(%s))", g.expr(e.Args[0]), g.expr(e.Args[1]))
	case "eqEnter":
		return fmt.Sprintf("cgr_eq_enter((const void *)(%s), (const void *)(%s))", g.expr(e.Args[0]), g.expr(e.Args[1]))
	case "eqLeave":
		return fmt.Sprintf("cgr_eq_leave((const void *)(%s), (const void *)(%s))", g.expr(e.Args[0]), g.expr(e.Args[1]))
	case "panic":
		return fmt.Sprintf("cgr_panic_str(%s, %d)", g.expr(e.Args[0]), g.ln(e.Pos))
	// x.len() and x.size() are methods: like other calls (and <-c) they are evaluated from left to right,
	// through a temporary. So println(c.len(), <-c) gives the length from before the receive.
	case "len":
		x := g.expr(e.Args[0])
		switch e.Args[0].Type().Kind {
		case types.Chan:
			return g.newTemp(types.TInt, fmt.Sprintf("((cgr_chan *)%s)->count", x), false)
		case types.Link:
			return g.newTemp(types.TInt, fmt.Sprintf("cgr_link_len(%s)", x), false)
		case types.String:
			return g.newTemp(types.TInt, fmt.Sprintf("cgr_str_len(%s)", x), false)
		}
		return g.newTemp(types.TInt, fmt.Sprintf("cgr_len(%s)", x), false)
	case "or": // o.or(d): o is computed first (into a temporary), then d; d only counts for None
		ot := e.Args[0].Type()
		o := g.newTemp(ot, g.expr(e.Args[0]), false)
		d := g.expr(e.Args[1])
		if ot.IsNullable() {
			return fmt.Sprintf("(%s ? %s : %s)", o, o, d)
		}
		return fmt.Sprintf("(%s.has ? %s.v : %s)", o, o, d)
	case "isSome", "isNone": // Option<struct> is a pointer (NULL: None), otherwise a struct with has
		x := g.expr(e.Args[0])
		test := fmt.Sprintf("(%s).has", x)
		if e.Args[0].Type().IsNullable() {
			test = fmt.Sprintf("((%s) != NULL)", x)
		}
		if e.Builtin == "isNone" {
			return "(!" + test + ")"
		}
		return "(" + test + ")"
	case "copy": // shallow: a new object with the same bytes; a map also gets its own tables
		t := e.Args[0].Type()
		x := g.expr(e.Args[0])
		fn := "cgr_obj_copy"
		switch {
		case t.Kind == types.Array:
			return g.newTemp(t, fmt.Sprintf("cgr_arr_slice(%s, 0, INT64_MIN, %d)", x, g.ln(e.Pos)), false)
		case t.IsMapOrSet():
			fn = "cgr_map_copy"
		}
		return g.newTemp(t, fmt.Sprintf("((%s)%s(&(%s)->h, %d))", strings.TrimSpace(ctype(t)), fn, x, g.ln(e.Pos)), false)
	case "clone": // deep: through a message, as over a link (shared objects and cycles stay as they are)
		t := e.Args[0].Type()
		x := g.expr(e.Args[0])
		if !t.IsHeap() || t.Kind == types.String { // a value, or immutable
			return x
		}
		return g.newTemp(t, fmt.Sprintf("((%s)cgr_clone(%s))", strings.TrimSpace(ctype(t)), x), false)
	case "shuffle":
		return fmt.Sprintf("cgr_arr_shuffle(cgr_w(%s, %d))", g.expr(e.Args[0]), g.ln(e.Pos))
	case "truncate":
		a := g.expr(e.Args[0])
		g.gc = true
		return fmt.Sprintf("cgr_arr_truncate(cgr_w(%s, %d), %s, %d)", a, g.ln(e.Pos), g.expr(e.Args[1]), g.ln(e.Pos))
	case "pop": // the element goes into a rooted temporary before the array lets go of it
		at, ot := e.Args[0].Type(), e.Type()
		a := g.expr(e.Args[0])
		g.gc = true
		if ot.IsNullable() {
			return g.newTemp(ot, fmt.Sprintf("((%s)cgr_arr_pop_ref(cgr_w(%s, %d)))", ctype(at.Elem), a, g.ln(e.Pos)), false)
		}
		pa := g.newTemp(at, fmt.Sprintf("cgr_w(%s, %d)", a, g.ln(e.Pos)), false)
		r := g.newTemp(ot, fmt.Sprintf("((cgr_%s){ 0 })", ot.Mangle()), false)
		g.hoist = append(g.hoist, fmt.Sprintf("if (%s->len > 0) { %s.has = true; %s.v = ((%s *)%s->data)[--%s->len]; }",
			pa, r, r, elemC(at), pa, pa))
		return r
	case "char.digit", "char.isDigit", "char.isLetter", "char.isSpace", "char.isUpper", "char.isLower", "char.isPunct",
		"char.upper", "char.lower":
		return fmt.Sprintf("cgr_char_%s(%s)", strings.TrimPrefix(e.Builtin, "char."), g.expr(e.Args[0]))
	case "#str": // fmt.sprintf: the concatenation the checker made
		return g.expr(e.Args[0])
	case "#fmt":
		return g.fmtVerb(e)
	case "#fmtargs": // fmt.printf with * or [n]: the arguments first, once, left to right; then the text
		var names []string
		for _, a := range e.Args[:len(e.Args)-1] {
			x := g.expr(a)
			names = append(names, g.newTemp(a.Type(), x, false))
		}
		g.fmtArgs = append(g.fmtArgs, names)
		s := g.expr(e.Args[len(e.Args)-1])
		g.fmtArgs = g.fmtArgs[:len(g.fmtArgs)-1]
		return s
	case "#fmtarg":
		return g.fmtArgs[len(g.fmtArgs)-1][e.ArgIndex]
	case "#sscanf":
		return g.scan(e)
	case "#unwrap": // the field of a variant of an enum, an Option that is certainly Some (see check/enum.go)
		x := g.expr(e.Args[0])
		if e.Args[0].Type().IsNullable() {
			return x
		}
		return "(" + x + ").v"
	case "join":
		a := g.expr(e.Args[0])
		sep := "NULL"
		if len(e.Args) == 2 {
			sep = g.expr(e.Args[1])
		}
		return g.newTemp(types.TString, fmt.Sprintf("cgr_str_join(%s, %s)", a, sep), false)
	case "size":
		x := g.expr(e.Args[0])
		if at := e.Args[0].Type(); at.Kind == types.Array { // elements of a value type: length x element size
			return g.newTemp(types.TInt, fmt.Sprintf("((int64_t)sizeof(%s) * cgr_len(%s))", elemC(at), x), false)
		}
		return g.newTemp(types.TInt, fmt.Sprintf("(%s)->size", x), false)
	case "char":
		if e.Args[0].Type().Kind == types.Char {
			return g.expr(e.Args[0])
		}
		return fmt.Sprintf("cgr_char_from_int((int64_t)(%s))", g.expr(e.Args[0]))
	case "string":
		if s, ok := e.Args[0].(*ast.Slice); ok && s.X.Type() == types.TBytes {
			// string(b[i..j]): the string straight from the bytes, without the array that b[i..j] would make.
			x, lo, hi := g.expr(s.X), "0", "INT64_MIN"
			if s.Lo != nil {
				lo = g.expr(s.Lo)
			}
			if s.Hi != nil {
				hi = g.expr(s.Hi)
			}
			return g.newTemp(types.TString, fmt.Sprintf("cgr_str_from_slice(%s, %s, %s, %d)", x, lo, hi, g.ln(s.Pos)), false)
		}
		at, x := e.Args[0].Type(), g.expr(e.Args[0])
		switch {
		case at.Kind == types.String:
			return x
		case at.Kind == types.Char:
			return g.newTemp(types.TString, fmt.Sprintf("cgr_str_from_char(%s)", x), false)
		case at == types.TBytes:
			return g.newTemp(types.TString, fmt.Sprintf("cgr_str_from_bytes(%s)", x), false)
		default:
			return g.newTemp(types.TString, fmt.Sprintf("cgr_str_from_chars(%s)", x), false)
		}
	case "int":
		if e.Args[0].Type().IsFloat() {
			return fmt.Sprintf("cgr_f2i(%s)", g.expr(e.Args[0]))
		}
		return fmt.Sprintf("((int64_t)(%s))", g.expr(e.Args[0]))
	case "byte":
		if e.Args[0].Type().IsFloat() {
			return fmt.Sprintf("((uint8_t)cgr_f2i(%s))", g.expr(e.Args[0]))
		}
		return fmt.Sprintf("((uint8_t)(%s))", g.expr(e.Args[0]))
	case "uint":
		if e.Args[0].Type().IsFloat() {
			return fmt.Sprintf("cgr_f2u(%s)", g.expr(e.Args[0]))
		}
		return fmt.Sprintf("((uint64_t)(%s))", g.expr(e.Args[0]))
	case "float":
		return fmt.Sprintf("((double)(%s))", g.expr(e.Args[0]))
	case "print", "println":
		return g.print(e)
	case "append":
		// As a value (b := a.append(x), a.append(x).append(y)): the array, in a rooted temporary, after the
		// statements that extend it (in the order of evaluation, as every call). As a statement: see appendStmt.
		at := e.Args[0].Type()
		x, _ := g.lpath(e.Args[0]) // a[i].append(v) extends a if needed
		arr := g.newTemp(at, g.w(x, e.Pos), false)
		g.hoist = append(g.hoist, g.appendTo(e, arr)+";")
		return arr
	case "Some":
		v := g.expr(e.Args[0])
		if e.Type().IsNullable() {
			return v // Option<struct>: Some(x) is just x
		}
		return fmt.Sprintf("((cgr_%s){ true, %s })", e.Type().Mangle(), v)
	case "Ok", "Err":
		return g.resultCtor(e)
	}
	fname := e.Func.CName
	self := ""
	if e.Value { // through a function value: first the function, then the arguments (as in Go)
		self = g.expr(e.Fun)
		if id, ok := e.Fun.(*ast.Ident); !ok || id.Var == nil {
			self = g.newTemp(e.Fun.Type(), self, false) // fixed (and rooted) before the arguments are evaluated
		}
		fname = fmt.Sprintf("((cgr_%s)(intptr_t)%s->call)", e.Fun.Type().Mangle(), self)
	}
	args := make([]string, len(e.Args))
	for i, a := range e.Args {
		args[i] = g.expr(a)
		// Variables and temporaries are already rooted. A field (p.next) is not: the function could overwrite
		// it while it still uses the object. So put it in a rooted temporary first.
		// A pure function (writes no reference field anywhere) cannot do that, then the temporary is unnecessary.
		_, isField := a.(*ast.Selector)
		_, isElem := a.(*ast.Index) // an element of an array: the same story as a field
		if (isField || isElem) && a.Type().IsHeap() && (e.Func == nil || e.Func.Impure) {
			args[i] = g.newTemp(a.Type(), args[i], false)
		}
	}
	if e.Changes { // a.sort(), m.set(k, v): not on (a part of) a constant
		args[0] = fmt.Sprintf("((%s)cgr_w(%s, %d))", strings.TrimSpace(ctype(e.Args[0].Type())), args[0], g.ln(e.Pos))
	}
	if self != "" {
		args = append([]string{self}, args...)
	}
	code := fmt.Sprintf("%s(%s)", fname, strings.Join(args, ", ")) // for a method args[0] is the receiver
	if g.userFn && self == "" && e.Func != nil && e.Func.Module != nil && (e.Func.Module.Std || e.Func.Foreign != nil) {
		// a call from the program into the standard library: a panic in there says where it was called from
		code = fmt.Sprintf("(cgr_ucall = %d, %s)", g.ln(e.Pos), code)
		g.ucalls = true
	}
	if e.Type().Kind == types.Void {
		return code
	}
	if e.Type().Kind == types.Result && raw { // the caller unpacks the value itself (see resultValue)
		return code
	}
	if e.Type().Kind == types.Result { // stored or passed on: as an object (the return register roots its value meanwhile)
		code = fmt.Sprintf("%s_box(%s)", resC(e.Type()), code)
	}
	if noTemp && e.Type().IsHeap() {
		g.gc = true
		return code
	}
	// All calls are moved into a temporary: that gives a predictable order of
	// execution and an owner that releases at the end of the statement.
	return g.newTemp(e.Type(), code, true)
}

func (g *gen) print(e *ast.Call) string {
	vals := make([]string, len(e.Args))
	ts := make([]*types.Type, len(e.Args))
	for i, a := range e.Args {
		vals[i] = g.expr(a)
		ts[i] = a.Type()
		// with several values, all are computed before anything is printed: a panic in one (a[i]) prints nothing
		if len(e.Args) > 1 {
			switch x := a.(type) {
			case *ast.IntLit, *ast.FloatLit, *ast.BoolLit, *ast.CharLit, *ast.StringLit:
				continue
			case *ast.Ident:
				if x.Var != nil || x.Lit != nil {
					continue
				}
			}
			if ts[i].IsHeap() {
				vals[i] = g.newTemp(ts[i], vals[i], false)
			} else if ts[i].Kind != types.UntypedInt {
				g.ntmp++
				v := fmt.Sprintf("_pv%d", g.ntmp)
				g.hoist = append(g.hoist, fmt.Sprintf("%s%s = %s;", ctype(ts[i]), v, vals[i]))
				vals[i] = v
			}
		}
	}
	return printCode(ts, vals, e.Builtin == "println")
}

// printCode prints values (vals: C expressions, ts: their types); with ln separated by spaces and followed by a newline.
func printCode(ts []*types.Type, vals []string, ln bool) string {
	var parts []string
	for i, t := range ts {
		if i > 0 && ln {
			parts = append(parts, "putchar(' ')")
		}
		switch t.Kind {
		case types.Byte:
			parts = append(parts, fmt.Sprintf("cgr_print_byte(%s)", vals[i]))
		case types.Uint:
			parts = append(parts, fmt.Sprintf("cgr_print_uint(%s)", vals[i]))
		case types.Float:
			parts = append(parts, fmt.Sprintf("cgr_print_float(%s)", vals[i]))
		case types.Bool:
			parts = append(parts, fmt.Sprintf("cgr_print_bool(%s)", vals[i]))
		case types.Char:
			parts = append(parts, fmt.Sprintf("cgr_print_char(%s)", vals[i]))
		case types.String:
			parts = append(parts, fmt.Sprintf("cgr_print_str(%s)", vals[i]))
		case types.Array:
			switch t.Elem.Kind {
			case types.Byte:
				parts = append(parts, fmt.Sprintf("cgr_print_bytes(%s)", vals[i])) // []byte is text
			case types.Float:
				parts = append(parts, fmt.Sprintf("cgr_print_arr(%s, 'f')", vals[i]))
			case types.Uint:
				parts = append(parts, fmt.Sprintf("cgr_print_arr(%s, 'u')", vals[i]))
			case types.Bool:
				parts = append(parts, fmt.Sprintf("cgr_print_arr(%s, 'B')", vals[i]))
			case types.Char:
				parts = append(parts, fmt.Sprintf("cgr_print_arr(%s, 'c')", vals[i]))
			case types.String:
				parts = append(parts, fmt.Sprintf("cgr_print_arr(%s, 's')", vals[i]))
			default:
				parts = append(parts, fmt.Sprintf("cgr_print_arr(%s, 'i')", vals[i]))
			}
		default:
			parts = append(parts, fmt.Sprintf("cgr_print_int(%s)", vals[i]))
		}
	}
	if ln {
		parts = append(parts, "putchar('\\n')")
	}
	if len(parts) == 0 {
		return "(void)0"
	}
	// one print statement at once, even if workers print at the same time
	return "CGR_OUT_LOCK(); " + strings.Join(parts, "; ") + "; CGR_OUT_UNLOCK()"
}

// cstring makes a safe C string literal; non-printable characters are written in octal.
func cstring(b []byte) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, c := range b {
		switch {
		case c == '"' || c == '\\' || c == '?':
			fmt.Fprintf(&sb, "\\%03o", c)
		case c >= 32 && c < 127:
			sb.WriteByte(c)
		default:
			fmt.Fprintf(&sb, "\\%03o", c)
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

// stripUnusedFrame removes the bookkeeping of the stack level from a function that puts nothing on the
// shadow stack: the declaration of _spF, CGR_POPTO(_spF) and the cgr_gc() that directly follows it.
// stripUcall leaves out the lines of code that save and restore cgr_ucall (see function): the declaration of _ucF
// and cgr_ucall = _ucF. Only whole lines are matched: a string literal of the program may contain the same text.
func stripUcall(code string) string {
	lines := strings.Split(code, "\n")
	out := lines[:0]
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t != "cgr_ucall = _ucF;" && !strings.HasPrefix(t, "int64_t _ucF = cgr_ucall;") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func stripUnusedFrame(code string, pushed bool) string {
	if pushed {
		return code
	}
	lines := strings.Split(code, "\n")
	out := lines[:0]
	for i := 0; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		switch {
		case strings.HasPrefix(t, "size_t _spF = cgr_sp;"):
			continue
		case t == "CGR_POPTO(_spF);":
			if i+1 < len(lines) && strings.TrimSpace(lines[i+1]) == "cgr_gc();" {
				i++
			}
			continue
		}
		out = append(out, lines[i])
	}
	return strings.Join(out, "\n")
}

// directCall: is e a call of a user function with a heap result? Then the result can be stored
// directly in a variable without a temporary.
func directCall(e ast.Expr) (*ast.Call, bool) {
	c, ok := e.(*ast.Call)
	if !ok || c.Builtin != "" || c.Func == nil || !c.Type().IsHeap() {
		return nil, false
	}
	return c, true
}

// resultCtor builds Ok(x) or Err(e): a new Result object with the tag and the value.
func (g *gen) resultCtor(e *ast.Call) string {
	rt := e.Type()
	t := g.newTemp(rt, resC(rt)+"_new()", false)
	okIdx, errIdx := resultHeapIdx(rt)
	v := g.expr(e.Args[0])
	if e.Builtin == "Ok" {
		g.hoist = append(g.hoist, t+"->f_ok = true;")
		g.hoist = append(g.hoist, g.resultStore(t, "f_okv", okIdx, rt.Elem, v))
	} else {
		g.hoist = append(g.hoist, t+"->f_ok = false;")
		g.hoist = append(g.hoist, g.resultStore(t, "f_errv", errIdx, rt.Err, v))
	}
	return t
}

func (g *gen) resultStore(owner, field string, fidx int, ft *types.Type, v string) string {
	if ft.IsHeap() {
		g.gc = true
		return fmt.Sprintf("CGR_FSTORE(%s, %s, %d, %s);", owner, field, fidx, v)
	}
	return fmt.Sprintf("%s->%s = %s;", owner, field, v)
}

// question generates the ? operator: on None/Err the function returns right away (with None or an Err with the same
// error), otherwise the value is that of Some/Ok.
func (g *gen) question(e *ast.Question) string {
	xt := e.X.Type()
	var x string
	direct := false
	if c, ok := directResult(e.X); ok { // f()?: the Result as a value, never an object
		x, direct = g.resultValue(c), true
	} else {
		x = g.expr(e.X)
	}
	fnRet := g.fnRet
	var cond, val string
	var bad []string // the lines that determine the return value (declare _qret)
	switch xt.Kind {
	case types.Option:
		if xt.IsNullable() {
			cond, val = fmt.Sprintf("%s == NULL", x), x
		} else {
			cond, val = fmt.Sprintf("!%s.has", x), x+".v"
		}
		bad = append(bad, fmt.Sprintf("%s_qret = %s;", ctype(fnRet), g.noneValue(fnRet)))
	case types.Result:
		cond, val = fmt.Sprintf("!%s->f_ok", x), x+"->f_okv"
		bad = append(bad, fmt.Sprintf("%s_qret = (%s_v){ .f_ok = false, .f_errv = %s->f_errv };", retC(fnRet), resC(fnRet), x))
	}
	g.hoist = append(g.hoist, fmt.Sprintf("if (%s) {", cond))
	g.hoist = append(g.hoist, bad...)
	retRef := "_qret" // what the return register must root
	if fnRet.Kind == types.Result {
		retRef = fmt.Sprintf("%s_ref(_qret)", resC(fnRet))
	}
	rooted := fnRet.IsHeap() && (fnRet.Kind != types.Result || resultRefs(fnRet))
	if g.fnDefer { // an early return also runs the defers
		if rooted {
			g.hoist = append(g.hoist, fmt.Sprintf("void *_qretr = %s;", retRef), "CGR_PUSH(_qretr, &cgr_vd_temp);")
		}
		g.hoist = append(g.hoist, "cgr_run_defers(_dbase);")
	}
	if rooted {
		g.hoist = append(g.hoist, fmt.Sprintf("cgr_ret_set(%s);", retRef))
	}
	if g.userFn {
		g.hoist = append(g.hoist, "cgr_ucall = _ucF;")
	}
	g.hoist = append(g.hoist, "CGR_POPTO(_spF);", "cgr_gc();", "return _qret;", "}")
	if direct && xt.Elem.IsHeap() {
		// the value of Ok is only rooted by the return register: give it a rooted temporary
		return g.newTemp(xt.Elem, val, true)
	}
	if direct {
		g.hoist = append(g.hoist, "cgr_ret_clear();")
	}
	return val
}

// resultValue calls a function that returns a Result and keeps the value (no object): the result is (&_rvN), so
// that x->f_ok, x->f_okv and x->f_errv work as on an object. Its heap value stays rooted by the return register until
// the caller takes it over (question, subject).
func (g *gen) resultValue(c *ast.Call) string {
	g.rawResult = true
	code := g.callEx(c, false)
	g.rawResult = false
	g.ntmp++
	name := fmt.Sprintf("_rv%d", g.ntmp)
	g.hoist = append(g.hoist, fmt.Sprintf("%s%s = %s;", retC(c.Type()), name, code))
	if resultRefs(c.Type()) {
		g.gc = true
	}
	return "(&" + name + ")"
}

// ---------- switch ----------

func (g *gen) switchStmt(s *ast.Switch) {
	if s.Lowered != nil { // a type switch (lowered into an if chain)
		g.block(s.Lowered)
		return
	}
	g.openScope()
	if s.Init != nil {
		g.stmt(s.Init)
	}
	if s.Pattern {
		g.patternSwitch(s)
	} else {
		g.valueSwitch(s)
	}
	g.closeScope(false)
}

// constString returns the bytes of a constant string expression (a literal or a constant; the checker requires that).
func constString(e ast.Expr) []byte {
	switch x := e.(type) {
	case *ast.StringLit:
		return x.Value
	case *ast.Ident:
		return constString(x.Lit)
	case *ast.Selector:
		return constString(x.Lit)
	}
	panic(fmt.Sprintf("case value is not a constant string: %T", e))
}

func bodyEndsWithReturn(body []ast.Stmt) bool {
	return len(body) > 0 && endsWithReturn(body[len(body)-1])
}

// subject evaluates the subject of the switch into something that can be read several times. If the subject is a
// variable or a field of a variable (noRoot), it is already rooted; otherwise (a function result) it is put into a
// rooted temporary, so the object stays alive during the whole switch.
func (g *gen) subject(e ast.Expr, noRoot bool) string {
	tt := e.Type()
	if c, ok := directResult(e); ok { // switch f() {...} on a Result: the value; its heap value is rooted meanwhile
		v := g.resultValue(c)
		g.nlabel++
		sw := fmt.Sprintf("_sw%d", g.nlabel)
		g.line("%s_v %s;", resC(tt), sw)
		if resultRefs(tt) {
			g.line("void *%sr = NULL;", sw)
			g.pushed = true
			g.line("CGR_PUSH(%sr, &cgr_vd_temp);", sw)
			g.scopes[len(g.scopes)-1].slots++
			g.flush(false, fmt.Sprintf("%s = *%s;", sw, v), fmt.Sprintf("%sr = %s_ref(%s);", sw, resC(tt), sw), "cgr_ret_clear();")
		} else {
			g.flush(false, fmt.Sprintf("%s = *%s;", sw, v))
		}
		return "(&" + sw + ")"
	}
	tag := g.expr(e)
	if id, ok := e.(*ast.Ident); ok && id.Var != nil && len(g.hoist) == 0 && len(g.temps) == 0 {
		return id.Var.CName // a variable: already rooted, and we only read it at the start of the switch
	}
	g.nlabel++
	sw := fmt.Sprintf("_sw%d", g.nlabel)
	if tt.IsHeap() && !noRoot {
		g.line("%s%s = NULL;", ctype(tt), sw)
		g.pushed = true
		g.line("CGR_PUSH(%s, &cgr_vd_temp);", sw) // the value stays rooted while the switch runs
		g.scopes[len(g.scopes)-1].slots++
		g.flush(false, sw+" = "+tag+";")
	} else {
		g.line("%s%s;", ctype(tt), sw)
		g.flush(false, sw+" = "+tag+";")
	}
	return sw
}

func (g *gen) clauseBody(cc *ast.CaseClause, sw string, tt *types.Type) {
	g.openScope()
	if cc.Bind != nil {
		v := cc.Bind
		var val string
		switch cc.Variant {
		case "Some":
			val = sw
			if !tt.IsNullable() {
				val = sw + ".v"
			}
		case "Ok":
			val = sw + "->f_okv"
		case "Err":
			val = sw + "->f_errv"
		}
		g.line("%s%s = %s;", ctype(v.Type), v.CName, val)
		if v.Type.IsHeap() && !cc.Borrowed { // a borrowed value does not need to be rooted separately
			g.pushVar(v, "CGR_V_LOCAL", len(g.scopes))
			g.scopes[len(g.scopes)-1].slots++
		}
	}
	for _, st := range cc.Body {
		g.stmt(st)
	}
	g.closeScope(bodyEndsWithReturn(cc.Body))
}

func (g *gen) patternSwitch(s *ast.Switch) {
	tt := s.Tag.Type()
	sw := g.subject(s.Tag, s.NoRoot)
	var first, second, def *ast.CaseClause // Some/Ok, None/Err, default
	for _, cc := range s.Clauses {
		switch {
		case cc.Default:
			def = cc
		case cc.Variant == "Some" || cc.Variant == "Ok":
			first = cc
		default:
			second = cc
		}
	}
	if first == nil && second == nil {
		if def != nil {
			g.clauseBody(def, sw, tt)
		}
		return
	}
	var cond string
	switch {
	case tt.Kind == types.Result:
		cond = sw + "->f_ok"
	case tt.IsNullable():
		cond = sw + " != NULL"
	default:
		cond = sw + ".has"
	}
	pick := func(a *ast.CaseClause) *ast.CaseClause {
		if a != nil {
			return a
		}
		return def
	}
	g.line("if (%s)", cond)
	if c := pick(first); c != nil {
		g.clauseBody(c, sw, tt)
	} else {
		g.line("{ }")
	}
	g.line("else")
	if c := pick(second); c != nil {
		g.clauseBody(c, sw, tt)
	} else {
		g.line("{ }")
	}
}

func (g *gen) valueSwitch(s *ast.Switch) {
	str := s.Tag.Type().Kind == types.String
	var sw string
	if str {
		sw = g.subject(s.Tag, false) // a string: rooted while the cases are compared
	} else {
		tag := g.expr(s.Tag)
		g.nlabel++
		sw = fmt.Sprintf("_sw%d", g.nlabel)
		g.line("%s%s;", ctype(s.Tag.Type()), sw)
		g.flush(false, sw+" = "+tag+";")
	}
	first := true
	var def *ast.CaseClause
	for _, cc := range s.Clauses {
		if cc.Default {
			def = cc
			continue
		}
		var conds []string
		for _, e := range cc.Exprs {
			if str { // compare with the bytes of the constant: no string is created per case
				b := constString(e)
				conds = append(conds, fmt.Sprintf("cgr_str_eqc(%s, %s, %d)", sw, cstring(b), len(b)))
				continue
			}
			conds = append(conds, fmt.Sprintf("%s == %s", sw, g.expr(e)))
		}
		if first {
			g.line("if (%s)", strings.Join(conds, " || "))
		} else {
			g.line("else if (%s)", strings.Join(conds, " || "))
		}
		first = false
		g.clauseBody(cc, sw, s.Tag.Type())
	}
	if def != nil {
		if !first {
			g.line("else")
		}
		g.clauseBody(def, sw, s.Tag.Type())
	}
}

// constFuncs generates the functions for the constants that are computed at start-up (in this order): computing them
// (cgr_consts_init, in main), copying them for a new worker (export in the worker that starts it, import in the new
// one) and releasing them at the end.
func (g *gen) constFuncs(consts []*ast.ConstDecl) {
	g.line("static void cgr_consts_init(void) {")
	for _, d := range consts {
		t := d.InitFn.Ret
		if t.IsHeap() {
			g.line("    %s = %s();", d.CName, d.InitFn.CName)
			g.line("    cgr_kpin(%s);", d.CName)
			g.line("    cgr_ret_clear();")
		} else {
			g.line("    %s = %s();", d.CName, d.InitFn.CName)
		}
	}
	g.line("}")
	g.line("static void **cgr_consts_export(void) {")
	if len(consts) == 0 {
		g.line("    return NULL;")
	} else {
		g.line("    void **m = (void **)malloc(%d * sizeof(void *));", len(consts))
		g.line("    if (!m) cgr_panic(\"out of memory\", 0);")
		for i, d := range consts {
			t := d.InitFn.Ret
			g.line("    m[%d] = cgr_serialize(&%s, sizeof(%s), %t);", i, d.CName, strings.TrimSpace(ctype(t)), t.IsHeap())
		}
		g.line("    return m;")
	}
	g.line("}")
	g.line("static void cgr_consts_import(void **m) {")
	g.line("    size_t sp0 = cgr_sp;")
	for _, d := range consts {
		if d.InitFn.Ret.IsHeap() {
			g.line("    CGR_PUSH(%s, &cgr_vd_runarg);", d.CName)
		}
	}
	for i, d := range consts {
		t := d.InitFn.Ret
		g.line("    cgr_deserialize((cgr_msg *)m[%d], &%s, sizeof(%s), %t);", i, d.CName, strings.TrimSpace(ctype(t)), t.IsHeap())
	}
	for _, d := range consts {
		if d.InitFn.Ret.IsHeap() {
			g.line("    cgr_kpin(%s);", d.CName)
		}
	}
	g.line("    CGR_POPTO(sp0);")
	g.line("    free(m);")
	g.line("}")
	g.line("static void cgr_consts_release(void) {")
	for _, d := range consts {
		if d.InitFn.Ret.IsHeap() {
			g.line("    cgr_kunpin(%s);", d.CName)
		}
	}
	for _, d := range consts {
		if d.InitFn.Ret.IsHeap() {
			g.line("    cgr_kunpinned(%s);", d.CName)
			g.line("    %s = NULL;", d.CName)
		}
	}
	g.line("}")
	g.line("")
}

// fmtVerb formats one argument of fmt.printf/sprintf with one verb (see check/format.go and cgr_fmt_* in the runtime).
func (g *gen) fmtVerb(e *ast.Call) string {
	v, a := e.Verb, e.Args[0]
	t := a.Type()
	x := g.expr(a)
	if v.Verb == 'T' { // the argument is evaluated, its type is known at compile time
		g.hoist = append(g.hoist, fmt.Sprintf("(void)(%s);", x))
		return g.expr(&ast.StringLit{Base: ast.Base{Pos: e.Pos, T: types.TString}, Value: []byte(t.String()), Data: true})
	}
	spec := fmt.Sprintf("%d, %d, %d, %d", v.Verb, v.Flags, v.Width, v.Prec)
	if v.Width == ast.FmtStar || v.Prec == ast.FmtStar { // from the arguments: Args[1] and Args[2] (-1: from the format)
		w, p := g.expr(e.Args[1]), g.expr(e.Args[2])
		flags := fmt.Sprint(v.Flags)
		if v.Width == ast.FmtStar { // a negative width aligns left, as the - flag (Go)
			flags = fmt.Sprintf("(%d | (%s < 0 ? %d : 0))", v.Flags, w, ast.FmtMinus)
			w = fmt.Sprintf("cgr_fmt_star(%s)", w)
		} else {
			w = fmt.Sprint(v.Width)
		}
		if v.Prec == ast.FmtStar { // a negative precision is none
			p = fmt.Sprintf("(%s < 0 ? -1 : cgr_fmt_star(%s))", p, p)
		} else {
			p = fmt.Sprint(v.Prec)
		}
		spec = fmt.Sprintf("%d, %s, %s, %s", v.Verb, flags, w, p)
	}
	var call string
	switch {
	case t.Kind == types.Int, t.Kind == types.UntypedInt, t.Kind == types.Byte:
		call = fmt.Sprintf("cgr_fmt_int((int64_t)(%s), %s)", x, spec)
	case t.Kind == types.Uint:
		call = fmt.Sprintf("cgr_fmt_uint(%s, %s)", x, spec)
	case t.Kind == types.Float:
		call = fmt.Sprintf("cgr_fmt_flt(%s, %s)", x, spec)
	case t.Kind == types.Bool:
		call = fmt.Sprintf("cgr_fmt_bool(%s, %s)", x, spec)
	case t.Kind == types.Char:
		call = fmt.Sprintf("cgr_fmt_char(%s, %s)", x, spec)
	case t.Kind == types.String:
		call = fmt.Sprintf("cgr_fmt_str(%s, %s)", x, spec)
	case t == types.TBytes && v.Verb != 'v':
		call = fmt.Sprintf("cgr_fmt_bytes(%s, %s)", x, spec)
	case t.Kind == types.Array:
		k := map[types.Kind]byte{types.Int: 'i', types.Byte: 'b', types.Uint: 'u', types.Float: 'f', types.Bool: 'B', types.Char: 'c', types.String: 's'}[t.Elem.Kind]
		call = fmt.Sprintf("cgr_fmt_arr(%s, %d, %s)", x, k, spec)
	default:
		panic("codegen: fmt of " + t.String())
	}
	return g.newTemp(types.TString, call, false)
}

// scan generates fmt.sscanf/scanf (see check/format.go and cgr_scan in the runtime): first the places of the variables
// (as &x in C), then the scan into a C array, then (only if the text matched) the stores; the expression is the
// Result that fmt.scanResult makes. Scanned strings go into rooted temporaries right away, also when the text did not
// match, so that they are freed like any other temporary.
func (g *gen) scan(e *ast.Call) string {
	text := g.expr(e.Args[0])
	spec := e.Args[1].(*ast.StringLit).Value
	targets := e.Args[2:]
	// the places
	type place struct {
		store func(v string) string
		t     *types.Type
	}
	var places []place
	for _, a := range targets {
		t := a.Type()
		switch l := a.(type) {
		case *ast.Ident:
			v := l.Var
			places = append(places, place{func(x string) string { return g.store(v.CName, v.Type, x) }, t})
		case *ast.Selector:
			owner, _ := g.lowner(l)
			o := g.newTemp(l.X.Type(), owner, false)
			f := l.Field
			places = append(places, place{func(x string) string { return g.fstore(o, f, x) }, t})
		case *ast.Index:
			x, _ := g.lpath(l.X)
			arr := g.newTemp(l.X.Type(), g.w(x, l.Pos), false)
			idx := g.newTemp(types.TInt, g.expr(l.Index), false)
			at, line := l.X.Type(), g.ln(l.Pos)
			places = append(places, place{func(v string) string {
				switch {
				case t.IsHeap():
					g.gc = true
					return fmt.Sprintf("CGR_ESTORE(%s, %s, %s, %d, %s, %s);", elemC(at), arr, idx, line, v, extFn(at))
				case !types.HasDefault(at.Elem):
					return fmt.Sprintf("CGR_ESET_EXT(%s, %s, %s, %d, %s, %s);", elemC(at), arr, idx, line, v, extFn(at))
				}
				return fmt.Sprintf("CGR_ESET(%s, %s, %s, %d, %s);", elemC(at), arr, idx, line, v)
			}, t})
		}
	}
	g.nlabel++
	sv, se := fmt.Sprintf("_sv%d", g.nlabel), fmt.Sprintf("_se%d", g.nlabel)
	n := len(targets)
	if n == 0 {
		n = 1
	}
	g.hoist = append(g.hoist, fmt.Sprintf("cgr_scanv %s[%d] = {{0}};", sv, n))
	errT := g.newTemp(types.TString, fmt.Sprintf("cgr_scan(%s, %s, %s)", text, cstring(spec), sv), false)
	g.hoist = append(g.hoist, fmt.Sprintf("cgr_str *%s = %s;", se, errT))
	var stores []string
	for k, p := range places {
		var v string
		switch p.t.Kind {
		case types.String:
			v = g.newTemp(types.TString, fmt.Sprintf("%s[%d].s", sv, k), false)
		case types.Int:
			v = fmt.Sprintf("%s[%d].i", sv, k)
		case types.Byte:
			v = fmt.Sprintf("((uint8_t)%s[%d].u)", sv, k)
		case types.Uint:
			v = fmt.Sprintf("%s[%d].u", sv, k)
		case types.Float:
			v = fmt.Sprintf("%s[%d].f", sv, k)
		case types.Char:
			v = fmt.Sprintf("%s[%d].c", sv, k)
		case types.Bool:
			v = fmt.Sprintf("%s[%d].b", sv, k)
		}
		stores = append(stores, p.store(v))
	}
	g.hoist = append(g.hoist, fmt.Sprintf("if (!%s) { %s }", se, strings.Join(stores, " ")))
	g.gc = true
	errS := g.newTemp(types.TString, fmt.Sprintf("(%s ? %s : CGR_STR_EMPTY())", se, se), false)
	errArg := &ast.CExpr{Base: ast.Base{Pos: e.Pos, T: types.TString}, Code: errS}
	nArg := &ast.CExpr{Base: ast.Base{Pos: e.Pos, T: types.TInt}, Code: fmt.Sprint(len(targets))}
	return g.call(&ast.Call{Base: e.Base, Func: e.Func, Args: []ast.Expr{errArg, nArg}})
}

// multiAssign generates a, b = e1, e2 as Go does: first the indexes on the left and the values on the right (into
// temporaries, rooted where they are references), then the assignments from left to right. A value that cannot change
// in between (a constant, a variable that is not assigned here) needs no temporary: a, b = b, a gets two, a[i], a[j] =
// a[j], a[i] only the values.
func (g *gen) multiAssign(s *ast.MultiAssign) {
	assigned := map[*ast.Var]bool{}
	for _, l := range s.LHS {
		if id, ok := l.(*ast.Ident); ok {
			assigned[id.Var] = true
		}
	}
	stable := func(e ast.Expr) bool {
		switch x := e.(type) {
		case *ast.IntLit, *ast.FloatLit, *ast.BoolLit, *ast.CharLit:
			return true
		case *ast.Ident:
			return x.Lit != nil || (x.Var != nil && !assigned[x.Var])
		}
		return false
	}
	temp := func(e ast.Expr, t *types.Type) ast.Expr {
		if stable(e) {
			return e
		}
		if t.Kind == types.UntypedInt {
			t = types.TInt
		}
		v := g.newTemp(t, g.expr(e), false)
		return &ast.CExpr{Base: ast.Base{Pos: e.Position(), T: e.Type()}, Code: v}
	}
	g.nlabel++
	sp := fmt.Sprintf("_spM%d", g.nlabel)
	g.line("{")
	g.ind++
	g.line("size_t %s = cgr_sp;", sp)
	// the indexes on the left (at every level: a[i][j]), and a variable that is the owner of a target and is assigned
	for _, a := range s.Assigns {
		for x := a.LHS; ; {
			if ix, ok := x.(*ast.Index); ok {
				ix.Index = temp(ix.Index, ix.Index.Type())
				if id, ok := ix.X.(*ast.Ident); ok && id.Var != nil && assigned[id.Var] {
					ix.X = temp(ix.X, ix.X.Type())
					break
				}
				x = ix.X
			} else if sel, ok := x.(*ast.Selector); ok {
				if id, ok := sel.X.(*ast.Ident); ok && id.Var != nil && assigned[id.Var] {
					sel.X = temp(sel.X, sel.X.Type())
					break
				}
				x = sel.X
			} else {
				break
			}
		}
	}
	for i, a := range s.Assigns {
		t := a.RHS.Type()
		if t.Kind == types.UntypedInt {
			t = s.LHS[i].Type()
		}
		a.RHS = temp(a.RHS, t)
	}
	for _, h := range g.hoist {
		g.line("%s", h)
	}
	g.hoist, g.temps = nil, nil
	g.gc = false
	for _, a := range s.Assigns {
		g.stmt(a)
	}
	g.line("CGR_POPTO(%s);", sp)
	g.line("cgr_gc();")
	g.ind--
	g.line("}")
}

// funcValue: named function fn as a value, a function object (without captured values) whose #call is a wrapper with
// the extra first parameter of a call through a value.
func (g *gen) funcValue(fn *ast.FuncDecl) string {
	w := "cgr_fw_" + fn.CName
	if g.fwDone == nil {
		g.fwDone = map[*ast.FuncDecl]bool{}
	}
	if !g.fwDone[fn] {
		g.fwDone[fn] = true
		var params, pass []string
		params = append(params, "void *self_")
		for i, p := range fn.Params {
			params = append(params, fmt.Sprintf("%sa%d", ctype(p.T), i))
			pass = append(pass, fmt.Sprintf("a%d", i))
		}
		fmt.Fprintf(&g.runDecl, "static %s%s(%s);\n", retC(fn.Ret), w, strings.Join(params, ", "))
		call := fmt.Sprintf("%s(%s)", fn.CName, strings.Join(pass, ", "))
		if fn.Ret.Kind == types.Void {
			fmt.Fprintf(&g.fwDefs, "static void %s(%s) { (void)self_; %s; }\n", w, strings.Join(params, ", "), call)
		} else {
			fmt.Fprintf(&g.fwDefs, "static %s%s(%s) { (void)self_; return %s; }\n", retC(fn.Ret), w, strings.Join(params, ", "), call)
		}
	}
	return g.newTemp(funcType(fn), fmt.Sprintf("cgr_fnval_new(CGR_TID_FNVAL, (int64_t)(intptr_t)&%s)", w), false)
}

func funcType(fn *ast.FuncDecl) *types.Type {
	var ps []*types.Type
	for _, p := range fn.Params {
		ps = append(ps, p.T)
	}
	return types.NewFunc(ps, fn.Ret)
}

// funcLit makes the closure object of a function literal: #call and the captured values (as fields of the object).
func (g *gen) funcLit(e *ast.FuncLit) string {
	si := e.Decl.Closure
	o := g.newTemp(si.Type, structC(si)+"_new()", false)
	g.hoist = append(g.hoist, fmt.Sprintf("((%s *)%s)->f_call = (int64_t)(intptr_t)&%s;", structC(si), o, e.Decl.CName))
	for i, v := range e.Captured {
		g.hoist = append(g.hoist, g.fstore("(("+structC(si)+" *)"+o+")", si.Fields[i+1], v.CName))
	}
	return "((cgr_fnobj *)" + o + ")"
}

// appendTo gives the C code that appends the arguments of e (a.append(x, ...)) to the array x: element by element,
// or all elements of an argument that is an array of the same type.
func (g *gen) appendTo(e *ast.Call, x string) string {
	at := e.Args[0].Type()
	mac := "CGR_APPEND"
	if at.Elem.IsHeap() {
		mac = "CGR_APPEND_REF"
	}
	var parts []string
	for _, a := range e.Args[1:] {
		if a.Type() == at { // a whole array: all its elements
			parts = append(parts, fmt.Sprintf("CGR_APPEND_ALL(%s, %s, %t)", x, g.expr(a), at.Elem.IsHeap()))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s(%s, %s, %s)", mac, elemC(at), x, g.expr(a)))
	}
	return strings.Join(parts, "; ")
}
