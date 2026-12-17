// Command godump prints the syntax tree that the parser of cgrc (internal/parser) makes of cgr files, followed by its
// errors, in the text form that astdump.cgr prints for the parser written in cgr: the two are compared to check the
// port (see ../compare-ast.sh).
//
//	go run ./selfhost/godump file.cgr ...
//
// Every node is a line with its type and its fields that are not zero (in the order of the Go struct), followed by
// its child nodes, indented. Only what the parser fills in is printed: the fields of the checker are still empty.
package main

import (
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"

	"cgr/internal/diag"
	"cgr/internal/lexer"
	"cgr/internal/parser"
)

func main() {
	status := 0
	for _, path := range os.Args[1:] {
		src, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			status = 1
			continue
		}
		var b strings.Builder
		dumpFile(&b, src)
		os.Stdout.WriteString(b.String())
	}
	os.Exit(status)
}

// dumpFile writes the tree and the errors of one file.
func dumpFile(b *strings.Builder, src []byte) {
	toks, err := lexer.LexFile("", src)
	if err != nil {
		fmt.Fprintf(b, "lex error: %s\n", err)
		return
	}
	f, err := parser.Parse(toks)
	node(b, 0, "", reflect.ValueOf(f))
	if l, ok := err.(*diag.List); ok {
		for _, e := range l.Errs {
			fmt.Fprintf(b, "error: %s\n", e)
		}
		if l.TooMany {
			b.WriteString("error: too many errors\n")
		}
	} else if err != nil {
		fmt.Fprintf(b, "error: %s\n", err)
	}
}

var (
	posType  = reflect.TypeOf(diag.Pos{})
	kindType = reflect.TypeOf(lexer.Kind(0))
)

// node writes a node (a pointer to a struct, or an interface holding one) as a line, then its child nodes.
func node(b *strings.Builder, depth int, label string, v reflect.Value) {
	b.WriteString(strings.Repeat("  ", depth))
	b.WriteString(label)
	for v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer {
		if v.IsNil() {
			b.WriteString("nil\n")
			return
		}
		v = v.Elem()
	}
	b.WriteString(v.Type().Name())
	var children []func()
	fields(b, v, &children, depth)
	b.WriteString("\n")
	for _, c := range children {
		c()
	}
}

// fields writes the fields of struct v that are values, and adds those that are nodes to children. Embedded structs
// (ast.Base, ast.StmtBase) give their fields as if they were v's own.
func fields(b *strings.Builder, v reflect.Value, children *[]func(), depth int) {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		sf, fv := t.Field(i), v.Field(i)
		if !sf.IsExported() || fv.IsZero() || sf.Name == "Dir" { // Dir: the folder of an extern block (an absolute path)
			continue
		}
		if sf.Anonymous {
			fields(b, fv, children, depth)
			continue
		}
		if s, ok := value(fv); ok {
			fmt.Fprintf(b, " %s=%s", sf.Name, s)
			continue
		}
		name := sf.Name
		if fv.Kind() == reflect.Slice {
			for j := 0; j < fv.Len(); j++ {
				el, label := fv.Index(j), fmt.Sprintf("%s[%d]=", name, j)
				*children = append(*children, func() { node(b, depth+1, label, el) })
			}
			continue
		}
		*children = append(*children, func() { node(b, depth+1, name+"=", fv) })
	}
}

// value gives a field that is a value (not a node) as text.
func value(v reflect.Value) (string, bool) {
	switch {
	case v.Type() == posType:
		p := v.Interface().(diag.Pos)
		return fmt.Sprintf("%d:%d", p.Line, p.Col), true
	case v.Type() == kindType:
		return v.Interface().(lexer.Kind).String(), true
	}
	switch v.Kind() {
	case reflect.String:
		return quote([]byte(v.String())), true
	case reflect.Bool:
		return fmt.Sprint(v.Bool()), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return fmt.Sprint(v.Int()), true
	case reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'g', -1, 64), true
	case reflect.Slice:
		switch v.Type().Elem().Kind() {
		case reflect.Uint8:
			return quote(v.Bytes()), true
		case reflect.String, reflect.Bool:
			var s []string
			for i := 0; i < v.Len(); i++ {
				x, _ := value(v.Index(i))
				s = append(s, x)
			}
			return "[" + strings.Join(s, " ") + "]", true
		}
	}
	return "", false
}

// quote gives a string between double quotes: printable ASCII as it is (with \" and \\), every other byte as \xHH.
func quote(s []byte) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, c := range s {
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c >= 0x20 && c < 0x7f:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "\\x%02x", c)
		}
	}
	b.WriteByte('"')
	return b.String()
}
