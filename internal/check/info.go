package check

import (
	"fmt"
	"sort"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/types"
)

// ---------- Information for an editor ----------
//
// With CheckInfo the checker records, while it checks, every name it resolves: where it is used, where it is declared
// and what it is (Ref). The language server (internal/lsp) uses that for hover, go to definition, references and
// rename. For completion the editor's text gets the name Placeholder at the cursor: where the checker meets it, it
// records what could be there (Members) and goes on silently.

// Placeholder is the name the language server puts at the cursor to ask what can be completed there.
const Placeholder = "cgr__complete__"

// Info is what CheckInfo found out.
type Info struct {
	Refs       []Ref
	Completion []Member // what fits at the Placeholder (nil: the Placeholder was not reached)
	Completed  bool
}

// Ref is a name in the program: a use (or with IsDef its declaration) of something declared at Def.
type Ref struct {
	Pos    diag.Pos // the start of the name
	Name   string
	Def    diag.Pos // where it is declared (Line 0: built in, nowhere to go)
	Kind   string   // "variable", "constant", "function", "method", "field", "type", "interface", "module"
	Detail string   // for hover: "x int", "func f(a int) int", ...
	IsDef  bool
}

// Member is a possible completion.
type Member struct {
	Name, Kind, Detail string
}

// CheckInfo is Check (with library: CheckLibrary) that also fills in info.
func CheckInfo(mods []*ast.Module, library bool, info *Info) (all []*ast.Module, err error) {
	return checkWith(mods, library, info)
}

func (c *checker) ref(pos diag.Pos, name string, def diag.Pos, kind, detail string) {
	if c.info == nil || name == "" || name[0] == '#' || name == "_" || pos.Line == 0 {
		return
	}
	c.info.Refs = append(c.info.Refs, Ref{Pos: pos, Name: name, Def: def, Kind: kind, Detail: detail, IsDef: pos == def})
}

func (c *checker) refVar(pos diag.Pos, name string, v *ast.Var) {
	if c.info == nil || v == nil {
		return
	}
	if v.Const != nil {
		c.ref(pos, name, v.Pos, "constant", constDetail(name, v))
		return
	}
	c.ref(pos, name, v.Pos, "variable", name+" "+v.Type.String())
}

func constDetail(name string, v *ast.Var) string {
	switch l := v.Const.(type) {
	case *ast.StringLit:
		return fmt.Sprintf("const %s = %q", name, string(l.Value))
	case *ast.IntLit:
		return fmt.Sprintf("const %s = %d", name, l.Value)
	case *ast.FloatLit:
		return fmt.Sprintf("const %s = %v", name, l.Value)
	case *ast.BoolLit:
		return fmt.Sprintf("const %s = %v", name, l.Value)
	case *ast.CharLit:
		return fmt.Sprintf("const %s = %q", name, l.Value)
	}
	return fmt.Sprintf("const %s %s (computed at start-up)", name, v.Type)
}

func (c *checker) refFunc(pos diag.Pos, name string, fn *ast.FuncDecl) {
	if c.info == nil || fn == nil {
		return
	}
	kind := "function"
	if fn.Method {
		kind = "method"
	}
	if fn.Module != nil && fn.Module.Map { // a method of a map: from the template, nowhere to go
		c.ref(pos, name, diag.Pos{}, kind, funcDetail(fn))
		return
	}
	c.ref(pos, name, fn.NamePos, kind, funcDetail(fn))
}

func (c *checker) refStruct(pos diag.Pos, name string, si *types.StructInfo) {
	if c.info == nil || si == nil || si.MapKey != nil || si.SetElem != nil {
		return
	}
	c.ref(pos, name, si.Pos, "type", structDetail(si))
}

func (c *checker) refField(pos diag.Pos, f *types.Field, of *types.Type) {
	if c.info == nil || f == nil || (of.Struct != nil && (of.Struct.MapKey != nil || of.Struct.SetElem != nil)) {
		return
	}
	c.ref(pos, f.Name, f.Pos, "field", fmt.Sprintf("%s %s (field of %s)", f.Name, f.Type, of))
}

func (c *checker) refModule(id *ast.Ident, m *ast.Module) {
	if c.info == nil {
		return
	}
	def := diag.Pos{}
	for imp, dep := range c.mod.Deps {
		if dep == m && (imp.Alias == id.Name || (imp.Alias == "" && dep.Name == id.Name)) {
			def = imp.Pos
		}
	}
	what := "the standard library"
	if !m.Std {
		what = "the project"
	}
	c.ref(id.Pos, id.Name, def, "module", fmt.Sprintf("module %s (\"%s\", %s)", id.Name, m.Path, what))
}

// refTypeRef records the name of a resolved type reference (Name or module.Name).
func (c *checker) refTypeRef(tr *ast.TypeRef, t *types.Type) {
	if c.info == nil || t == nil {
		return
	}
	pos := tr.Pos
	if tr.Module != "" {
		pos.Col += len(tr.Module) + 1
	}
	switch t.Kind {
	case types.Struct:
		c.refStruct(pos, tr.Name, t.Struct)
	case types.Interface:
		c.ref(pos, tr.Name, t.Iface.Pos, "interface", ifaceDetail(t.Iface))
	}
}

func funcDetail(fn *ast.FuncDecl) string {
	var b strings.Builder
	b.WriteString("func ")
	params := fn.Params
	if fn.Method && len(params) > 0 {
		fmt.Fprintf(&b, "(%s %s) ", params[0].Name, typeOr(params[0].T, params[0].Type))
		params = params[1:]
	}
	b.WriteString(fn.Name)
	if fn.Shown != "" && strings.Contains(fn.Shown, "<") {
		b.WriteString(fn.Shown[strings.Index(fn.Shown, "<"):])
	} else if len(fn.TypeParams) > 0 && !fn.Method {
		b.WriteString(ast.TypeParamsText(fn.TypeParams, fn.Constraints))
	}
	b.WriteString("(")
	if fn.Module != nil && fn.Module.Std && fn.Module.Name == "testing" && testingMsg[fn.Name] {
		// t.error(msg), t.errorf(format, args...): the compiler adds the place of the call itself
		params = params[:len(params)-1]
		if strings.HasSuffix(fn.Name, "f") {
			b.WriteString("format string, args ...)")
			return b.String()
		}
	}
	for i, p := range params {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "%s %s", p.Name, typeOr(p.T, p.Type))
	}
	b.WriteString(")")
	if fn.Ret != nil && fn.Ret.Kind != types.Void {
		b.WriteString(" " + fn.Ret.String())
	} else if fn.Ret == nil && fn.Result != nil {
		b.WriteString(" " + typeRefString(fn.Result))
	}
	return b.String()
}

func typeOr(t *types.Type, tr *ast.TypeRef) string {
	if t != nil {
		return t.String()
	}
	return typeRefString(tr)
}

func typeRefString(tr *ast.TypeRef) string {
	if tr == nil {
		return ""
	}
	var args []string
	for _, a := range tr.Args {
		args = append(args, typeRefString(a))
	}
	switch tr.Name {
	case "[]":
		return "[]" + args[0]
	case "chan", "link":
		return tr.Name + " " + args[0]
	case "func":
		s := "func(" + strings.Join(args, ", ") + ")"
		if tr.Ret != nil {
			s += " " + typeRefString(tr.Ret)
		}
		return s
	}
	name := tr.Name
	if tr.Module != "" {
		name = tr.Module + "." + name
	}
	if len(args) > 0 {
		name += "<" + strings.Join(args, ", ") + ">"
	}
	return name
}

func structDetail(si *types.StructInfo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "type %s struct {", si.Display())
	for _, f := range si.Fields {
		fmt.Fprintf(&b, "\n\t%s %s", f.Name, f.Type)
	}
	if len(si.Fields) > 0 {
		b.WriteString("\n")
	}
	b.WriteString("}")
	return b.String()
}

func ifaceDetail(i *types.IfaceInfo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "type %s interface {", i.Name)
	for _, m := range i.Methods {
		fmt.Fprintf(&b, "\n\t%s", m.Signature())
	}
	if i.Union {
		fmt.Fprintf(&b, "\n\t%s", i.UnionText)
	}
	if len(i.Methods) > 0 || i.Union {
		b.WriteString("\n")
	}
	b.WriteString("}")
	return b.String()
}

// ---------- completion ----------

// complete records the members (fields and methods) of a value of type t, and stops the statement.
func (c *checker) complete(ms []Member) {
	if c.info != nil && !c.info.Completed {
		sort.SliceStable(ms, func(i, j int) bool { return ms[i].Name < ms[j].Name })
		c.info.Completion, c.info.Completed = ms, true
	}
	panic(silent{})
}

var builtinDocs = map[string]string{
	"len": "len() int", "size": "size() int", "append": "append(x, ...) []T: adds x to the array itself, and gives it back", "sort": "sort(less?, stable?) []T: sorts the array itself, and gives it back",
	"shuffle": "shuffle()", "join": "join(sep?) string", "close": "close()", "isSome": "isSome() bool", "isNone": "isNone() bool",
	"or":   "or(default) T: the value, or default for None (or Err)",
	"isOk": "isOk() bool", "isErr": "isErr() bool",
	"ok":          "ok() Option<T>: the value of Ok, None for Err",
	"err":         "err() Option<E>: the error of Err, None for Ok",
	"contains":    "contains(x) bool: whether x is an element",
	"index":       "index(x) int: the position of the first x, or -1",
	"count":       "count(x) int: how often x is an element",
	"equals":      "equals(b) bool: the same elements in the same order (as ==)",
	"reverse":     "reverse() []T: the elements in the opposite order (the array itself changes), and gives it back",
	"sum":         "sum() T: the sum of the elements (numbers)",
	"min":         "min() Option<T>: the smallest element, None for an empty array",
	"max":         "max() Option<T>: the largest element, None for an empty array",
	"unique":      "unique() []T: the elements without repeats, in order of first appearance",
	"sortedKeys":  "sortedKeys() []K: the keys, sorted",
	"toSet":       "toSet() set<T>: a new set with the elements (each once, in order of first appearance)",
	"sorted":      "sorted() []T: the elements in their natural order (a new array)",
	"sortByValue": "sortByValue(less?): puts the entries in the order of their values (their natural order, or less(a, b V) bool), equal values in their old order",
	"pop":         "pop() Option<T>: removes the last element and returns it (None for an empty array)",
	"truncate":    "truncate(n): keeps the first n elements (n at most len)",
	"copy":        "copy(): a shallow copy (the references in it are shared)",
	"clone":       "clone(): a deep copy of everything it refers to (shared objects and cycles are kept)",
	"digit":       "digit() int: the value of a digit: '0'..'9' gives 0..9, 'a'..'z' and 'A'..'Z' give 10..35, other characters -1",
	"isDigit":     "isDigit() bool: '0' to '9'",
	"isLetter":    "isLetter() bool: a letter (any script)",
	"isSpace":     "isSpace() bool: a space, tab, newline or other white space",
	"isUpper":     "isUpper() bool: an upper case letter",
	"isLower":     "isLower() bool: a lower case letter",
	"isPunct":     "isPunct() bool: a punctuation mark or symbol (!, ., ?, -, ...)",
	"upper":       "upper() char: the upper case form (Latin, Greek, Cyrillic)",
	"lower":       "lower() char: the lower case form (Latin, Greek, Cyrillic)",
}

func (c *checker) members(t *types.Type) []Member {
	var ms []Member
	add := func(names ...string) {
		for _, n := range names {
			ms = append(ms, Member{Name: n, Kind: "method", Detail: builtinDocs[n]})
		}
	}
	switch t.Kind {
	case types.String:
		add("len", "size")
	case types.Array:
		add("len", "size", "append", "pop", "truncate", "sort", "shuffle", "contains", "index", "count", "equals", "reverse",
			"sum", "min", "max", "unique", "toSet", "copy", "clone")
		if t.Elem == types.TString {
			add("join")
		}
	case types.Chan, types.Link:
		add("len", "close")
	case types.Option:
		add("isSome", "isNone", "or", "clone")
	case types.Result:
		add("isOk", "isErr", "or", "ok", "err", "clone")
	case types.Char:
		add("digit", "isDigit", "isLetter", "isSpace", "isUpper", "isLower", "isPunct", "upper", "lower")
	case types.Interface:
		for _, m := range t.Iface.Methods {
			ms = append(ms, Member{Name: m.Name, Kind: "method", Detail: m.Signature()})
		}
	case types.Struct:
		if t.IsTuple() { // t.0, t.1, ...
			for i, e := range t.Struct.Tuple {
				ms = append(ms, Member{Name: fmt.Sprint(i), Kind: "field", Detail: e.String()})
			}
			break
		}
		if !t.IsMapOrSet() && !t.Info().Opaque {
			for _, f := range t.Struct.Fields {
				ms = append(ms, Member{Name: f.Name, Kind: "field", Detail: f.Type.String()})
			}
		}
		for name, fn := range c.methods[t.Struct] {
			if fn.Private && fn.Module != c.mod {
				continue
			}
			ms = append(ms, Member{Name: name, Kind: "method", Detail: funcDetail(fn)})
		}
		if t.IsMap() {
			add("sortedKeys")
			add("sort")
			add("sortByValue")
		}
		if t.IsSet() {
			add("sorted")
			add("sort")
		}
		for _, n := range []string{"copy", "clone"} {
			if c.builtinCopy(t, n) && (n == "copy" && t.Info().NoCopy == "" || n == "clone" && c.notSendable(t) == "") {
				add(n)
			}
		}
		if sqlModule(t) != "" { // made by the compiler (sqlite.go)
			for name, d := range sqliteMagicDetail {
				ms = append(ms, Member{Name: name, Kind: "method", Detail: d})
			}
		}
		if isNamed(t, "webview.Window") { // made by the compiler (webview.go)
			ms = append(ms, Member{Name: "bindAll", Kind: "method", Detail: "func (w Window) bindAll(x S) Result<bool, string>"},
				Member{Name: "bindAllAs", Kind: "method", Detail: "func (w Window) bindAllAs(name string, x S) Result<bool, string>"})
		}
	}
	return ms
}

// moduleMembers: what module m offers to the current module.
func (c *checker) moduleMembers(m *ast.Module) []Member {
	sc := scopeOf(m)
	var ms []Member
	// the functions the compiler writes itself (json.encode, fmt.printf, ...)
	if m.Std && m.Name == "fmt" {
		for name, doc := range fmtDocs {
			ms = append(ms, Member{Name: name, Kind: "function", Detail: strings.SplitN(doc, "\n", 2)[0]})
		}
	}
	if m.Std && m.Name == "embed" {
		for name := range embedMagic {
			ms = append(ms, Member{Name: name, Kind: "function", Detail: embedMagicDetail[name]})
		}
	}
	if m.Std && m.Name == "json" {
		for name := range jsonMagic {
			ms = append(ms, Member{Name: name, Kind: "function", Detail: jsonMagicDetail[name]})
		}
	}
	for name, fn := range sc.funcs {
		if !fn.Private || m == c.mod {
			ms = append(ms, Member{Name: name, Kind: "function", Detail: funcDetail(fn)})
		}
	}
	for name, g := range sc.genFuncs {
		if !g.decl.Private || m == c.mod {
			ms = append(ms, Member{Name: name, Kind: "function", Detail: funcDetail(g.decl)})
		}
	}
	for name, si := range sc.structs {
		if !si.Private || m == c.mod {
			ms = append(ms, Member{Name: name, Kind: "type", Detail: "type " + name})
		}
	}
	for name, g := range sc.genStructs {
		if !g.decl.Private || m == c.mod {
			ms = append(ms, Member{Name: name, Kind: "type", Detail: "type " + name + ast.TypeParamsText(g.decl.TypeParams, g.decl.Constraints)})
		}
	}
	for name, i := range sc.ifaces {
		if !i.Private || m == c.mod {
			ms = append(ms, Member{Name: name, Kind: "interface", Detail: "type " + name + " interface"})
		}
	}
	for name, d := range sc.consts {
		if !d.Private || m == c.mod {
			ms = append(ms, Member{Name: name, Kind: "constant", Detail: "const " + name})
		}
	}
	return ms
}

var keywordList = []string{"func", "var", "const", "type", "struct", "interface", "if", "else", "for", "range", "switch",
	"case", "default", "break", "continue", "return", "select", "run", "worker", "defer", "import", "private", "true", "false"}

var builtinNames = map[string]string{
	"println": "println(x, ...)", "panic": "panic(message)", "print": "print(x, ...)", "Some": "Some(x)", "None": "None", "Ok": "Ok(x)", "Err": "Err(e)",
	"make": "make(T, n)", "yield": "yield()", "string": "string(x)", "int": "int(x)", "byte": "byte(x)", "uint": "uint(x)", "float": "float(x)",
	"char": "char(x)", "bool": "bool", "map": "map<K, V>", "set": "set<T>", "sameObject": "sameObject(a, b) bool: the same object (== compares the content)", "hashOf": "hashOf(x) int: the hash of a value that can be a map key (for writing a method hash)", "chan": "chan T", "link": "link T", "Option": "Option<T>", "Result": "Result<T, E>",
}

// scopeMembers: every name that can be used here (variables, functions, types, constants, modules, keywords).
func (c *checker) scopeMembers() []Member {
	seen := map[string]bool{}
	var ms []Member
	add := func(m Member) {
		if !seen[m.Name] && m.Name != "" && m.Name[0] != '#' {
			seen[m.Name] = true
			ms = append(ms, m)
		}
	}
	for i := len(c.scopes) - 1; i >= 0; i-- {
		for name, v := range c.scopes[i] {
			if v.Type == nil {
				continue
			}
			kind := "variable"
			if v.Const != nil {
				kind = "constant"
			}
			add(Member{Name: name, Kind: kind, Detail: v.Type.String()})
		}
	}
	for _, m := range c.moduleMembers(c.mod) {
		add(m)
	}
	for name, dep := range c.imports {
		add(Member{Name: name, Kind: "module", Detail: "module \"" + dep.Path + "\""})
	}
	for name, dep := range c.std {
		add(Member{Name: name, Kind: "module", Detail: "module \"" + dep.Path + "\" (standard library)"})
	}
	for name, d := range builtinNames {
		add(Member{Name: name, Kind: "builtin", Detail: d})
	}
	for _, k := range keywordList {
		add(Member{Name: k, Kind: "keyword"})
	}
	return ms
}

// typeMembers: the type names that can be used here.
func (c *checker) typeMembers() []Member {
	var ms []Member
	for _, n := range []string{"int", "byte", "uint", "float", "bool", "char", "string", "Option", "Result", "map", "set", "chan", "link", "func"} {
		ms = append(ms, Member{Name: n, Kind: "type"})
	}
	for _, m := range c.moduleMembers(c.mod) {
		if m.Kind == "type" || m.Kind == "interface" {
			ms = append(ms, m)
		}
	}
	for name := range c.aliases {
		ms = append(ms, Member{Name: name, Kind: "type", Detail: "type parameter"})
	}
	for name, dep := range c.imports {
		ms = append(ms, Member{Name: name, Kind: "module", Detail: "module \"" + dep.Path + "\""})
	}
	for name, dep := range c.std {
		ms = append(ms, Member{Name: name, Kind: "module", Detail: "module \"" + dep.Path + "\""})
	}
	return ms
}

// CompilerFuncs returns the functions of a module of the standard library that the compiler writes itself
// (fmt.printf, json.encode, ...), as declaration and documentation, for cgrc doc.
func CompilerFuncs(module string) [][2]string {
	var out [][2]string
	switch module {
	case "fmt":
		for _, n := range []string{"printf", "sprintf", "sscanf", "scanf"} {
			parts := strings.SplitN(fmtDocs[n], "\n\n", 2)
			out = append(out, [2]string{parts[0], parts[1]})
		}
	case "json":
		for _, n := range []string{"encode", "pretty", "decode", "toValue", "fromValue"} {
			out = append(out, [2]string{jsonMagicDetail[n], jsonMagicDocs[n]})
		}
	case "embed":
		for _, n := range []string{"file", "text", "dir"} {
			out = append(out, [2]string{embedMagicDetail[n], embedMagicDocs[n]})
		}
	}
	return out
}

var jsonMagicDocs = map[string]string{
	"encode":    "encode gives compact JSON text for a value of any type that can be JSON.",
	"pretty":    "pretty gives JSON text over several lines, indented with two spaces.",
	"decode":    "decode reads JSON text as a value of type T. An error names the place: $.servers[2].port: expected a whole number, found a string.",
	"toValue":   "toValue turns a value of any type that can be JSON into a json.Value.",
	"fromValue": "fromValue reads a json.Value as a value of type T.",
}
