package check

import (
	"fmt"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/diag"
	"cgr/internal/types"
)

// ---------- json.encode(x), json.decode<T>(s) ----------
//
// cgr has no reflection: at run time a program does not know the fields of its structs. Instead, the compiler writes
// the conversion: for json.encode(x) with x of type T it makes a module (in cgr, like the map and sort templates) with
// a function enc<i> and dec<i> for T and for every type T contains (fields, elements, map values, Options). Those
// functions build or read a json.Value; encode, pretty, toValue, decode and fromValue of the module are what the
// call becomes.
//
// The conversion per type:
//   int, byte          a number (decoding checks that it is whole, and 0..255 for a byte)
//   float, bool, string as such; char: a string of one character
//   []byte             a base64 string (as Go does)
//   []T                an array
//   map<K, V>          an object; the keys as text (int, byte, char and bool keys are converted)
//   Option<T>          null for None
//   a struct           an object with the fields in their order; when decoding, a missing field (or null) keeps its
//                      default value, and unknown fields are ignored
//   time.Time          a string in RFC 3339, in UTC ("2026-11-19T13:03:05.000000000+00:00"); read back as UTC
//   json.Value         as it is
// Interfaces, functions, channels, links and Result cannot be converted: a compile error says where they are.

var jsonMagic = map[string]bool{"encode": true, "pretty": true, "toValue": true, "decode": true, "fromValue": true}

var jsonMagicDetail = map[string]string{
	"encode": "func encode(x T) string", "pretty": "func pretty(x T) string", "toValue": "func toValue(x T) Value",
	"decode": "func decode<T>(s string) Result<T, string>", "fromValue": "func fromValue<T>(v Value) Result<T, string>",
}

// jsonCall checks json.encode(x), json.pretty(x), json.toValue(x), json.decode<T>(s) and json.fromValue<T>(v).
func (c *checker) jsonCall(e *ast.Call, name string) *types.Type {
	if len(e.Args) != 1 {
		c.fail(e.Pos, "json.%s expects 1 argument, got %d", name, len(e.Args))
	}
	var t *types.Type
	switch name {
	case "decode", "fromValue":
		if len(e.TypeArgs) != 1 {
			c.fail(e.Pos, "json.%s needs the type to read as a type argument: json.%s<Server>(...)", name, name)
		}
		t = c.resolve(e.TypeArgs[0])
		want := types.TString
		if name == "fromValue" {
			want = c.jsonValueType()
		}
		c.assignable(want, c.valueTo(e.Args[0], want), e.Args[0])
	default:
		if len(e.TypeArgs) != 0 {
			c.fail(e.Pos, "json.%s takes no type argument: the type is that of its argument", name)
		}
		markData(e.Args[0])
		t = c.value(e.Args[0])
		if t.Kind == types.UntypedInt {
			t = types.TInt
		}
	}
	m := c.jsonCodec(e.Pos, name, t)
	fn := scopeOf(m).funcs[name]
	e.Func = fn
	c.fn.Calls = append(c.fn.Calls, fn)
	return fn.Ret
}

func (c *checker) jsonValueType() *types.Type {
	return scopeOf(c.std["json"]).structs["Value"].Type
}

func isNamed(t *types.Type, name string) bool {
	return t.Kind == types.Struct && t.String() == name
}

// jsonCodec returns the module with the conversion functions for type t (made the first time).
func (c *checker) jsonCodec(pos diag.Pos, call string, t *types.Type) *ast.Module {
	if c.inst.codecs == nil {
		c.inst.codecs = map[*types.Type]*ast.Module{}
	}
	if m := c.inst.codecs[t]; m != nil {
		return m
	}
	list, index := c.jsonTypes(pos, "json."+call, t)

	var b strings.Builder
	aliases := map[string]*types.Type{}
	for i, t := range list {
		aliases[fmt.Sprintf("T%d", i)] = t
	}
	b.WriteString(`func encode(x T0) string {
	return enc0(x, 0).encode()
}

func pretty(x T0) string {
	return enc0(x, 0).pretty()
}

func toValue(x T0) json.Value {
	return enc0(x, 0)
}

func decode(s string) Result<T0, string> {
	v := json.parse(s)?
	return dec0(v, "$")
}

func fromValue(v json.Value) Result<T0, string> {
	return dec0(v, "$")
}

// wrong: the message when the JSON at path is not what type T needs (want: the id of a description).
private func wrong(path, want string, v json.Value) string {
	return text.format("json.decode.type", map<string, string>{"path": path, "want": text.get(want), "found": text.get("json.kind." + v.kind())})
}

private func deep(depth int) {
	if depth > 1000 {
		fail("json.encode: the value is nested more than 1000 levels deep (does it contain itself?)")
	}
}

private func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

private func fail(msg string)
`)
	for i, t := range list {
		jsonFuncs(&b, i, t, index)
	}
	m := c.instantiate("jsoncodec", b.String(), aliases, false, nil)
	c.inst.codecs[t] = m
	return m
}

// jsonFuncs writes enc<i>(x T<i>, depth int) json.Value and dec<i>(v json.Value, path string) Result<T<i>, string>.
func jsonFuncs(b *strings.Builder, i int, t *types.Type, index map[*types.Type]int) {
	fmt.Fprintf(b, "\nprivate func enc%d(x T%d, depth int) json.Value {\n", i, i)
	enc := func(format string, args ...any) { fmt.Fprintf(b, "\t"+format+"\n", args...) }
	asType := func(asX, want, wrap string) { // the decoder of a simple value: v.asX() with a check
		fmt.Fprintf(b, "\tswitch v.%s() {\n\tcase Some(x):\n\t\treturn Ok(%s)\n\tcase None:\n\t}\n\treturn Err(wrong(path, %q, v))\n", asX, wrap, want)
	}
	switch {
	case t.IsEnum(): // "Leaf", or {"Node": {"left": ..., "value": ...}}
		enc("deep(depth)")
		enc("switch x {")
		for _, v := range t.Struct.Variants {
			if len(v.Params) == 0 {
				enc("case %s:", v.Name)
				enc("	return json.str(%q)", v.Name)
				continue
			}
			var names []string
			fields := "json.object()"
			for k, p := range v.Params {
				names = append(names, fmt.Sprintf("f%d", k))
				fields += fmt.Sprintf(".set(%q, enc%d(f%d, depth + 1))", p, index[v.Types[k]], k)
			}
			enc("case %s(%s):", v.Name, strings.Join(names, ", "))
			enc("	return json.object().set(%q, %s)", v.Name, fields)
		}
		enc("}")
	case isNamed(t, "json.Value"):
		enc("return x")
	case isNamed(t, "time.Time"):
		enc(`return json.str(x.utc().format("yyyy-MM-dd'T'HH:mm:ss.SSSSSSSSSZZ"))`)
	case t == types.TBytes:
		enc("return json.str(base64.encode(x))")
	case t.IsMap():
		k, v := t.Struct.MapKey, t.Struct.MapVal
		enc("deep(depth)")
		enc("o := json.object()")
		enc("for k, e := range x {")
		enc("\to.set(%s, enc%d(e, depth + 1))", mapKeyText(k), index[v])
		enc("}")
		enc("return o")
	case t.IsSet(): // a JSON array
		enc("deep(depth)")
		enc("a := json.array()")
		enc("for e := range x {")
		enc("\ta.add(enc%d(e, depth + 1))", index[t.Struct.SetElem])
		enc("}")
		enc("return a")
	case t.Kind == types.Array:
		enc("deep(depth)")
		enc("a := json.array()")
		enc("for e := range x {")
		enc("\ta.add(enc%d(e, depth + 1))", index[t.Elem])
		enc("}")
		enc("return a")
	case t.Kind == types.Option:
		enc("switch x {")
		enc("case Some(e):")
		enc("\treturn enc%d(e, depth + 1)", index[t.Elem])
		enc("case None:")
		enc("}")
		enc("return json.null()")
	case t.IsTuple(): // an array: [1, "a"]
		enc("deep(depth)")
		enc("a := json.array()")
		for i, e := range t.Struct.Tuple {
			enc("a.add(enc%d(x.%d, depth + 1))", index[e], i)
		}
		enc("return a")
	case t.Kind == types.Struct:
		enc("deep(depth)")
		enc("o := json.object()")
		for _, f := range t.Struct.Fields {
			enc("o.set(%q, enc%d(x.%s, depth + 1))", f.Name, index[f.Type], f.Name)
		}
		enc("return o")
	case t.Kind == types.Int:
		enc("return json.integer(x)")
	case t.Kind == types.Byte:
		enc("return json.integer(int(x))")
	case t.Kind == types.Uint:
		enc("return json.unsigned(x)")
	case t.Kind == types.Float:
		enc("return json.number(x)")
	case t.Kind == types.Bool:
		enc("return json.boolean(x)")
	case t.Kind == types.Char:
		enc("return json.str(string(x))")
	case t.Kind == types.String:
		enc("return json.str(x)")
	}
	b.WriteString("}\n")

	fmt.Fprintf(b, "\nprivate func dec%d(v json.Value, path string) Result<T%d, string> {\n", i, i)
	switch {
	case t.IsEnum():
		var names []string
		for _, v := range t.Struct.Variants {
			names = append(names, v.Name)
		}
		enc("name := v.stringOr(\"\")")
		enc("var f json.Value")
		enc(`if v.kind() == "object" && v.len() == 1 {`)
		enc("	name = v.keys()[0]")
		enc("	f = v.get(name)")
		enc("}")
		enc("switch name {")
		for _, v := range t.Struct.Variants {
			enc("case %q:", v.Name)
			if len(v.Params) == 0 {
				enc("	return Ok(T%d.%s)", i, v.Name)
				continue
			}
			enc(`	if f.kind() != "object" {`)
			enc(`		return Err(wrong(path + %q, "json.want.object", f))`, "."+v.Name)
			enc("	}")
			var args []string
			for k, p := range v.Params {
				enc("	var f%d T%d", k, index[v.Types[k]])
				enc("	if !f.get(%q).isNull() {", p)
				enc("		f%d = dec%d(f.get(%q), path + %q)?", k, index[v.Types[k]], p, "."+v.Name+"."+p)
				enc("	}")
				args = append(args, fmt.Sprintf("f%d", k))
			}
			enc("	return Ok(T%d.%s(%s))", i, v.Name, strings.Join(args, ", "))
		}
		enc("}")
		enc(`return Err(text.format("json.decode.variant", map<string, string>{"path": path, "enum": %q, "variants": %q}))`, t.String(), strings.Join(names, ", "))
	case isNamed(t, "json.Value"):
		enc("return Ok(v)")
	case isNamed(t, "time.Time"):
		enc(`s := v.stringOr("")`)
		enc(`for layout := range []string{"yyyy-MM-dd'T'HH:mm:ss.SSSSSSSSSZZ", "yyyy-MM-dd'T'HH:mm:ss.SSSSSSZZ", "yyyy-MM-dd'T'HH:mm:ss.SSSZZ", "yyyy-MM-dd'T'HH:mm:ssZZ"} {`)
		enc("\tswitch time.parse(layout, s) {")
		enc("\tcase Ok(t):")
		enc("\t\treturn Ok(t.utc())")
		enc("\tcase Err(_):")
		enc("\t}")
		enc("}")
		enc(`return Err(wrong(path, "json.want.time", v))`)
	case t == types.TBytes:
		enc("switch v.asString() {")
		enc("case Some(s):")
		enc("\tswitch base64.decode(s) {")
		enc("\tcase Ok(b):")
		enc("\t\treturn Ok(b)")
		enc("\tcase Err(_):")
		enc("\t}")
		enc("case None:")
		enc("}")
		enc(`return Err(wrong(path, "json.want.base64", v))`)
	case t.IsMap():
		k, val := t.Struct.MapKey, t.Struct.MapVal
		enc(`if v.kind() != "object" {`)
		enc(`	return Err(wrong(path, "json.want.object", v))`)
		enc("}")
		enc("var out T%d", i)
		enc("for key := range v.keys() {")
		enc("\tp := path + \".\" + key")
		b.WriteString(mapKeyFromText(k))
		enc("\tout[k] = dec%d(v.get(key), p)?", index[val])
		enc("}")
		enc("return Ok(out)")
	case t.IsSet():
		enc(`if v.kind() != "array" {`)
		enc(`	return Err(wrong(path, "json.want.array", v))`)
		enc("}")
		enc("var out T%d", i)
		enc("for n, e := range v.items() {")
		enc("\tout.add(dec%d(e, path + \"[\" + strings.itoa(n) + \"]\")?)", index[t.Struct.SetElem])
		enc("}")
		enc("return Ok(out)")
	case t.Kind == types.Array:
		enc(`if v.kind() != "array" {`)
		enc(`	return Err(wrong(path, "json.want.array", v))`)
		enc("}")
		enc("var out []T%d(v.len())", index[t.Elem])
		enc("for n, e := range v.items() {")
		enc("\tout.append(dec%d(e, path + \"[\" + strings.itoa(n) + \"]\")?)", index[t.Elem])
		enc("}")
		enc("return Ok(out)")
	case t.Kind == types.Option:
		enc("if v.isNull() {")
		enc("\tvar none T%d", i)
		enc("\treturn Ok(none)")
		enc("}")
		enc("return Ok(Some(dec%d(v, path)?))", index[t.Elem])
	case t.IsTuple():
		enc(`if v.kind() != "array" || v.len() != %d {`, len(t.Struct.Tuple))
		enc(`	return Err(wrong(path, "json.want.tuple", v))`)
		enc("}")
		var parts []string
		for k, e := range t.Struct.Tuple {
			parts = append(parts, fmt.Sprintf("dec%d(v.at(%d), path + \"[%d]\")?", index[e], k, k))
		}
		enc("return Ok((%s))", strings.Join(parts, ", "))
	case t.Kind == types.Struct:
		enc(`if v.kind() != "object" {`)
		enc(`	return Err(wrong(path, "json.want.object", v))`)
		enc("}")
		enc("var r T%d", i)
		for _, f := range t.Struct.Fields {
			enc("if !v.get(%q).isNull() {", f.Name)
			enc("\tr.%s = dec%d(v.get(%q), path + %q)?", f.Name, index[f.Type], f.Name, "."+f.Name)
			enc("}")
		}
		enc("return Ok(r)")
	case t.Kind == types.Int:
		asType("asInt", "json.want.integer", "x")
	case t.Kind == types.Byte:
		enc("switch v.asInt() {")
		enc("case Some(x):")
		enc("\tif x >= 0 && x <= 255 {")
		enc("\t\treturn Ok(byte(x))")
		enc("\t}")
		enc("case None:")
		enc("}")
		enc(`return Err(wrong(path, "json.want.byte", v))`)
	case t.Kind == types.Uint:
		asType("asUint", "json.want.unsigned", "x")
	case t.Kind == types.Float:
		asType("asNumber", "json.want.number", "x")
	case t.Kind == types.Bool:
		asType("asBool", "json.want.bool", "x")
	case t.Kind == types.Char:
		enc(`s := v.stringOr("")`)
		enc("if s.len() == 1 {")
		enc("\treturn Ok(s[0])")
		enc("}")
		enc(`return Err(wrong(path, "json.want.char", v))`)
	case t.Kind == types.String:
		asType("asString", "json.want.string", "x")
	}
	b.WriteString("}\n")
}

// mapKeyText: a map key k as the name of a JSON field.
func mapKeyText(k *types.Type) string {
	switch k.Kind {
	case types.Int:
		return "strings.itoa(k)"
	case types.Byte:
		return "strings.itoa(int(k))"
	case types.Uint:
		return "strings.utoa(k)"
	case types.Char:
		return "string(k)"
	case types.Bool:
		return "boolText(k)"
	}
	return "k"
}

// mapKeyFromText: statements that turn the field name key into k, the map key (or return an error).
func mapKeyFromText(k *types.Type) string {
	bad := func(want string) string {
		return fmt.Sprintf("\t\treturn Err(text.format(\"json.decode.key\", map<string, string>{\"path\": path, \"key\": key, \"want\": text.get(%q)}))\n", want)
	}
	switch k.Kind {
	case types.Int, types.Byte:
		s := "\tvar k int\n\tswitch strings.atoi(key) {\n\tcase Ok(n):\n\t\tk = n\n\tcase Err(_):\n" + bad("json.want.integer") + "\t}\n"
		if k.Kind == types.Byte {
			s = strings.Replace(s, "var k int", "var k byte", 1)
			s = strings.Replace(s, "\t\tk = n\n", "\t\tif n < 0 || n > 255 {\n"+bad("json.want.byte")+"\t\t}\n\t\tk = byte(n)\n", 1)
		}
		return s
	case types.Uint:
		return "\tvar k uint\n\tswitch strings.atou(key) {\n\tcase Ok(n):\n\t\tk = n\n\tcase Err(_):\n" + bad("json.want.unsigned") + "\t}\n"
	case types.Char:
		return "\tif key.len() != 1 {\n" + bad("json.want.char") + "\t}\n\tk := key[0]\n"
	case types.Bool:
		return "\tk := key == \"true\"\n\tif !k && key != \"false\" {\n" + bad("json.want.bool") + "\t}\n"
	}
	return "\tk := key\n"
}

// jsonTypes lists t and every type it contains, each with a number (t is 0), and reports a type that cannot be JSON;
// what starts the message ("json.encode", "bindAll").
func (c *checker) jsonTypes(pos diag.Pos, what string, t *types.Type) ([]*types.Type, map[*types.Type]int) {
	d := c.deriveTypes(t, func(d *derivation, t *types.Type) []part {
		if isNamed(t, "json.Value") || isNamed(t, "time.Time") || t == types.TBytes { // converted as a whole
			return nil
		}
		var ps []part
		for _, p := range c.contents(d, t, false) {
			if !p.key { // (the keys of a map are text: checked below)
				ps = append(ps, p)
			}
		}
		return ps
	}, func(t *types.Type, path string) { // (the path in a message explains where a type that cannot be converted is)
		where := ""
		if path != "" {
			where = " (" + path + ")"
		}
		if in := t.Info(); in.NoJSON {
			if in.JSONWhy != "" {
				where += ": " + in.JSONWhy
			}
			c.fail(pos, "%s: %s cannot be converted to JSON%s", what, t, where)
		}
		if t.IsMap() {
			switch t.Struct.MapKey.Kind {
			case types.Int, types.Byte, types.Uint, types.Char, types.Bool, types.String:
			default:
				c.fail(pos, "%s: %s cannot be converted to JSON%s: the keys of a JSON object are text, and a %s key has no "+
					"text form; use a map with string keys", what, t, where, t.Struct.MapKey)
			}
		}
	})
	return d.list, d.index
}
