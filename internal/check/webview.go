package check

import (
	"fmt"
	"sort"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/types"
)

// ---------- w.bindAll(x): the methods of a struct, callable from JavaScript (module webview) ----------
//
// cgr has no reflection, so the compiler writes the glue, as for the JSON conversion (jsoncodec.go): per struct type
// a module from a template with a function bindAll(w, o) that binds every public method as "Type.method" with
// w.bind. The bound function checks the number of arguments, reads each one with json.fromValue<T> (an error names
// the parameter), calls the method, and gives its result with json.toValue: a Result<T, string> becomes the value of
// Ok or the error (a rejected Promise), a method without a result gives null. The types of the parameters and
// results must be types that JSON can carry (checked here, with a message that names the method). The main module
// keeps a description of the bound structs for cgrc bindings (bindings.js).

// bindAllCall checks w.bindAll(x) and w.bindAllAs(name, x) (w a webview.Window) and makes them a call of
// bindAll(w, x) of the template.
func (c *checker) bindAllCall(e *ast.Call, sel *ast.Selector) *types.Type {
	what := "bindAll expects 1 argument (a struct whose methods the page may call)"
	want := 1
	if sel.Name == "bindAllAs" {
		what, want = "bindAllAs expects 2 arguments (the name in JavaScript and a struct whose methods the page may call)", 2
	}
	if len(e.Args) != want {
		c.fail(e.Pos, "%s, got %d", what, len(e.Args))
	}
	name := ""
	if want == 2 {
		markData(e.Args[0])
		c.assignable(types.TString, c.valueTo(e.Args[0], types.TString), e.Args[0])
		lit, ok := e.Args[0].(*ast.StringLit)
		if id, isID := e.Args[0].(*ast.Ident); isID {
			lit, ok = id.Lit.(*ast.StringLit)
		}
		if !ok {
			c.fail(e.Args[0].Position(), "bindAllAs: the name must be a string constant (cgrc bindings writes it into bindings.js)")
		}
		name = string(lit.Value)
		if !jsIdent(name) {
			c.fail(e.Args[0].Position(), "bindAllAs: %q is not a name in JavaScript (letters, digits, _ and $)", name)
		}
	}
	x := e.Args[want-1]
	t := c.value(x)
	if t.Kind == types.UntypedInt {
		t = types.TInt
	}
	if t.Kind != types.Struct || t.IsMapOrSet() || t.IsEnum() || isNamed(t, "json.Value") || isNamed(t, "time.Time") {
		c.fail(x.Position(), "%s needs a struct whose methods the page may call, not %s", sel.Name, t)
	}
	m := c.binder(e.Pos, t, name)
	fn := scopeOf(m).funcs["bindAll"]
	e.Args = []ast.Expr{sel.X, x}
	e.Func = fn
	c.fn.Calls = append(c.fn.Calls, fn)
	return fn.Ret
}

// jsIdent: a name in JavaScript that a struct can be bound as (not one of the objects of the browser itself).
func jsIdent(s string) bool {
	if s == "" || (s[0] >= '0' && s[0] <= '9') || jsReserved[s] {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '$') {
			return false
		}
	}
	return true
}

// jsReserved: the reserved words of JavaScript and the global objects of a page that a binding must not replace.
var jsReserved = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`break case catch class const continue debugger default delete do else enum export
		extends false finally for function if import in instanceof new null return super switch this throw true try typeof
		var void while with yield let static await arguments eval implements interface package private protected public
		undefined NaN Infinity Object Array String Number Boolean Symbol BigInt Function Promise JSON Math Date Error
		RegExp Map Set WeakMap WeakSet Proxy Reflect Intl console window document self top parent frames location
		navigator history screen localStorage sessionStorage fetch alert confirm prompt setTimeout setInterval
		Window Document Node Element Event HTMLElement URL Blob File Image Audio WebSocket Worker chrome webkit`) {
		jsReserved[w] = true
	}
}

// binder returns the module with bindAll for struct type t under name (the name of the struct if ""; made the first
// time).
func (c *checker) binder(pos diag.Pos, t *types.Type, name string) *ast.Module {
	if c.inst.binders == nil {
		c.inst.binders = map[binderKey]*ast.Module{}
	}
	if m := c.inst.binders[binderKey{t, name}]; m != nil {
		return m
	}
	key := binderKey{t, name}
	if t.Struct.Generic != nil {
		c.fail(pos, "bindAll: %s is an instance of a generic struct; bind a struct of its own (it may have a field of that type)", t)
	}
	if name == "" {
		name = t.String()
		if i := strings.LastIndex(name, "."); i >= 0 {
			name = name[i+1:]
		}
		if !jsIdent(name) {
			c.fail(pos, "bindAll: %s would replace %s of the page itself; give it another name with w.bindAllAs(\"name\", x)", t, name)
		}
	}
	var methods []*ast.FuncDecl
	for _, fn := range c.methods[t.Struct] {
		if !fn.Private && len(fn.TypeParams) == 0 {
			methods = append(methods, fn)
		}
	}
	sort.Slice(methods, func(i, j int) bool {
		a, b := methods[i].Pos, methods[j].Pos
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
	if len(methods) == 0 {
		c.fail(pos, "bindAll: %s has no public methods for the page to call", t)
	}

	// the types of the template: T0 is the struct, then every type of a parameter or result
	aliases := map[string]*types.Type{"T0": t}
	alias := map[*types.Type]string{t: "T0"}
	aliasOf := func(t *types.Type) string {
		if a, ok := alias[t]; ok {
			return a
		}
		a := fmt.Sprintf("T%d", len(aliases))
		aliases[a], alias[t] = t, a
		return a
	}
	api := ast.BoundAPI{Name: name}
	var jsStructs []*types.Type
	var b strings.Builder
	b.WriteString("func bindAll(w webview.Window, o T0) Result<bool, string> {\n")
	for _, fn := range methods {
		js := name + "." + fn.Name
		bm := ast.BoundMethod{Name: fn.Name, Pos: fn.Pos}
		params := fn.Params[1:]
		fmt.Fprintf(&b, "\tw.bind(%q, func(args json.Value) Result<json.Value, string> {\n", js)
		fmt.Fprintf(&b, "\t\tif args.len() != %d {\n", len(params))
		fmt.Fprintf(&b, "\t\t\treturn Err(%q + strings.itoa(args.len()))\n\t\t}\n", fmt.Sprintf("%s expects %d argument(s), got ", js, len(params)))
		var call []string
		for i, p := range params {
			list, _ := c.jsonTypes(pos, fmt.Sprintf("bindAll: parameter %s of %s", p.Name, fn.Display()), p.T)
			jsStructs = append(jsStructs, list...)
			fmt.Fprintf(&b, "\t\ta%d := json.fromValue<%s>(args.at(%d)) else err {\n", i, aliasOf(p.T), i)
			// (the path in the error starts with $ for the argument itself: $.tags[0] becomes note.tags[0])
			fmt.Fprintf(&b, "\t\t\treturn Err(%q + strings.trimPrefix(err, \"$\"))\n\t\t}\n", fmt.Sprintf("%s: argument %s", js, p.Name))
			call = append(call, fmt.Sprintf("a%d", i))
			pn := p.Name // (a parameter called like a reserved word of JavaScript gets an _)
			if jsReserved[pn] {
				pn += "_"
			}
			bm.Params = append(bm.Params, ast.JSField{Name: pn, Type: jsType(p.T)})
		}
		invoke := "o." + fn.Name + "(" + strings.Join(call, ", ") + ")"
		ret := fn.Ret
		switch {
		case ret == nil || ret.Kind == types.Void:
			fmt.Fprintf(&b, "\t\t%s\n\t\treturn Ok(json.null())\n", invoke)
			bm.Result = "null"
		case ret.Kind == types.Result:
			if ret.Err != types.TString {
				c.fail(pos, "bindAll: %s gives %s; the error of a bound method must be a string (it becomes the message of the rejected Promise)",
					fn.Display(), ret)
			}
			list, _ := c.jsonTypes(pos, "bindAll: the result of "+fn.Display(), ret.Elem)
			jsStructs = append(jsStructs, list...)
			aliasOf(ret.Elem)
			fmt.Fprintf(&b, "\t\tswitch %s {\n\t\tcase Ok(v):\n\t\t\treturn Ok(json.toValue(v))\n\t\tcase Err(e):\n\t\t\treturn Err(e)\n\t\t}\n", invoke)
			bm.Result = jsType(ret.Elem)
		default:
			list, _ := c.jsonTypes(pos, "bindAll: the result of "+fn.Display(), ret)
			jsStructs = append(jsStructs, list...)
			aliasOf(ret)
			fmt.Fprintf(&b, "\t\treturn Ok(json.toValue(%s))\n", invoke)
			bm.Result = jsType(ret)
		}
		b.WriteString("\t})?\n")
		api.Methods = append(api.Methods, bm)
	}
	b.WriteString("\treturn Ok(true)\n}\n")
	m := c.instantiate("bindall", b.String(), aliases, false, nil)
	c.inst.binders[key] = m

	if main := c.inst.mainMod; main != nil {
		main.Bound = append(main.Bound, api)
		seen := map[string]bool{}
		for _, j := range main.JSTypes {
			seen[j.Name] = true
		}
		for _, st := range jsStructs {
			if st.Kind != types.Struct || st.IsMapOrSet() || isNamed(st, "json.Value") || isNamed(st, "time.Time") || seen[jsType(st)] {
				continue
			}
			seen[jsType(st)] = true
			jt := ast.JSType{Name: jsType(st)}
			if st.IsEnum() { // as the JSON conversion writes it: "Leaf" or {Node: {...}}
				var alts []string
				for _, v := range st.Struct.Variants {
					if len(v.Params) == 0 {
						alts = append(alts, fmt.Sprintf("%q", v.Name))
						continue
					}
					var fs []string
					for k, p := range v.Params {
						fs = append(fs, p+": "+jsType(v.Types[k]))
					}
					alts = append(alts, fmt.Sprintf("{%s: {%s}}", v.Name, strings.Join(fs, ", ")))
				}
				jt.Union = strings.Join(alts, "|")
				main.JSTypes = append(main.JSTypes, jt)
				continue
			}
			for _, f := range st.Struct.Fields {
				jt.Fields = append(jt.Fields, ast.JSField{Name: f.Name, Type: jsType(f.Type)})
			}
			main.JSTypes = append(main.JSTypes, jt)
		}
	}
	return m
}

type binderKey struct {
	t    *types.Type
	name string
}

// jsType is the type of a value of t in JavaScript, as the JSON conversion gives it (the notation of JSDoc).
func jsType(t *types.Type) string {
	switch {
	case isNamed(t, "json.Value"):
		return "any"
	case isNamed(t, "time.Time"):
		return "string"
	case t == types.TBytes:
		return "string"
	case t.IsMap():
		return "Object<string, " + jsType(t.Struct.MapVal) + ">"
	case t.IsSet():
		return "Array<" + jsType(t.Struct.SetElem) + ">"
	case t.Kind == types.Array:
		return "Array<" + jsType(t.Elem) + ">"
	case t.Kind == types.Option:
		return "(" + jsType(t.Elem) + "|null)"
	case t.Kind == types.Struct:
		s := t.String()
		if i := strings.LastIndex(s, "."); i >= 0 && !strings.Contains(s[i:], ">") {
			s = s[i+1:]
		}
		return strings.NewReplacer("<", "_", ">", "", ", ", "_", ".", "_").Replace(s)
	case t.Kind == types.Int, t.Kind == types.Byte, t.Kind == types.Uint, t.Kind == types.Float:
		return "number" // (above 2^53 JavaScript rounds: use a string for ids that large)
	case t.Kind == types.Bool:
		return "boolean"
	case t.Kind == types.Char, t.Kind == types.String:
		return "string"
	}
	return "any"
}
