package check

import (
	"fmt"
	"strings"

	"cgr/internal/ast"
	"cgr/internal/types"
)

// ---------- db.exec(sql, values...), db.insert, db.query, db.queryRow (modules sqlite and sql) ----------
//
// The values of the ? of a statement follow the SQL as arguments of any of the types SQLite can store. cgr has no
// variadic functions and no reflection, so (as for json.encode) the compiler writes a template per combination of
// argument types, with a function call(db, sql, p0, p1, ...) that converts every argument to a sqlite.Value and calls
// execValues, insertValues, queryValues or queryRowValues of the module.

var sqliteMagic = map[string]string{
	"exec":     "Result<int, string>",
	"insert":   "Result<int, string>",
	"query":    "Result<[]MOD.Row, string>",
	"queryRow": "Result<Option<MOD.Row>, string>",
}

// sqlModule gives the module of a database type with these methods (sqlite.DB or sql.DB), or "".
func sqlModule(t *types.Type) string {
	switch {
	case isNamed(t, "sqlite.DB"):
		return "sqlite"
	case isNamed(t, "sql.DB"):
		return "sql"
	}
	return ""
}

var sqliteMagicDetail = map[string]string{
	"exec":     "func (db DB) exec(sql string, values ...) Result<int, string>",
	"insert":   "func (db DB) insert(sql string, values ...) Result<int, string>",
	"query":    "func (db DB) query(sql string, values ...) Result<[]Row, string>",
	"queryRow": "func (db DB) queryRow(sql string, values ...) Result<Option<Row>, string>",
}

var sqliteMagicDocs = map[string]string{
	"exec":     "exec runs one statement with the values for its ? and gives the number of rows it changed.",
	"insert":   "insert runs an INSERT with the values for its ? and gives the id of the new row.",
	"query":    "query runs a query with the values for its ? and gives all rows.",
	"queryRow": "queryRow runs a query with the values for its ? and gives its first row, or None.",
}

// sqliteValue is the cgr expression that makes a Value of module mod (sqlite or sql) of x (of type t), or "" when t
// cannot be stored.
func sqliteValue(mod string, t *types.Type, x string) string {
	switch {
	case t.Kind == types.Int || t.Kind == types.UntypedInt:
		return mod + ".Value.Int(" + x + ")"
	case t.Kind == types.Byte || t.Kind == types.Uint:
		return mod + ".Value.Int(int(" + x + "))"
	case t.Kind == types.Float:
		return mod + ".Value.Real(" + x + ")"
	case t.Kind == types.String:
		return mod + ".Value.Text(" + x + ")"
	case t.Kind == types.Char:
		return mod + ".Value.Text(string(" + x + "))"
	case t.Kind == types.Bool:
		return mod + ".paramBool(" + x + ")"
	case t == types.TBytes:
		return mod + ".Value.Blob(" + x + ")"
	case isNamed(t, "time.Time"):
		return mod + ".paramTime(" + x + ")"
	case isNamed(t, mod+".Value"):
		return x
	}
	return ""
}

// sqliteCall checks db.exec(sql, values...) (and insert, query, queryRow) and makes it a call of the template.
func (c *checker) sqliteCall(e *ast.Call, sel *ast.Selector, mod string) *types.Type {
	if len(e.Args) == 0 {
		c.fail(e.Pos, "%s needs the SQL: db.%s(\"...\", values for the ?)", sel.Name, sel.Name)
	}
	markData(e.Args[0])
	c.assignable(types.TString, c.valueTo(e.Args[0], types.TString), e.Args[0])
	aliases := map[string]*types.Type{}
	var params, values, helpers []string
	key := mod + "." + sel.Name
	kept := []ast.Expr{sel.X, e.Args[0]}
	for i, a := range e.Args[1:] {
		if id, ok := a.(*ast.Ident); ok && id.Name == "None" { // a plain None: NULL (its type cannot be inferred)
			values = append(values, mod+".Value.Null")
			key += ",None"
			continue
		}
		kept = append(kept, a)
		markData(a)
		t := c.value(a)
		switch t.Kind {
		case types.UntypedInt:
			t = types.TInt
		}
		name := fmt.Sprintf("T%d", i)
		aliases[name] = t
		p := fmt.Sprintf("p%d", i)
		params = append(params, p+" "+name)
		key += "," + t.String()
		v := sqliteValue(mod, t, p)
		if v == "" && t.Kind == types.Option {
			if inner := sqliteValue(mod, t.Elem, "v"); inner != "" && t.Elem.Kind != types.Option && !isNamed(t.Elem, mod+".Value") {
				helpers = append(helpers, fmt.Sprintf("private func opt%d(o %s) %s.Value {\n\tswitch o {\n\tcase Some(v):\n\t\treturn %s\n\tcase None:\n\t\treturn %s.Value.Null\n\t}\n}\n", i, name, mod, inner, mod))
				v = fmt.Sprintf("opt%d(%s)", i, p)
			}
		}
		if v == "" {
			where := "SQLite"
			if mod == "sql" {
				where = "the database"
			}
			c.fail(a.Position(), "db.%s: a value of type %s cannot be stored in %s (int, float, string, bool, []byte, time.Time, an Option of those, or a %s.Value)", sel.Name, t, where, mod)
		}
		values = append(values, v)
	}
	if c.inst.sqlite == nil {
		c.inst.sqlite = map[string]*ast.Module{}
	}
	m := c.inst.sqlite[key]
	if m == nil {
		src := fmt.Sprintf("func call(db %s.DB, text string%s) %s {\n\treturn db.%sValues(text, []%s.Value{%s})\n}\n\n%s",
			mod, strings.Join(append([]string{""}, params...), ", "), strings.ReplaceAll(sqliteMagic[sel.Name], "MOD", mod), sel.Name, mod,
			strings.Join(values, ", "), strings.Join(helpers, "\n"))
		m = c.instantiate("sqliteparams", src, aliases, false, nil)
		c.inst.sqlite[key] = m
	}
	fn := scopeOf(m).funcs["call"]
	e.Args = kept
	e.Func = fn
	c.fn.Calls = append(c.fn.Calls, fn)
	return fn.Ret
}
