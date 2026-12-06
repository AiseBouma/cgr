package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The values of db.exec and friends are checked by the compiler.
func TestSQLiteErrors(t *testing.T) {
	dir := t.TempDir()
	open := "func main() {\n\tdb := sqlite.open(\":memory:\") else {\n\t\treturn\n\t}\n\t"
	cases := []struct{ src, want string }{
		{"type P struct { x int }\n" + open + "db.exec(\"INSERT INTO t VALUES (?)\", P{x: 1})\n}\n",
			"db.exec: a value of type P cannot be stored in SQLite (int, float, string, bool, []byte, time.Time, an Option of those, or a sqlite.Value)"},
		{open + "db.query(\"SELECT ?\", []int{1})\n}\n", "db.query: a value of type []int cannot be stored in SQLite"},
		{open + "var o Option<[]int> = None\n\tdb.exec(\"SELECT ?\", o)\n}\n", "Option<[]int> cannot be stored"},
		{open + "db.insert()\n}\n", "insert needs the SQL"},
		{open + "db.exec(5)\n}\n", "cannot use"},
	}
	for i, c := range cases {
		f := filepath.Join(dir, fmt.Sprintf("p%d.cgr", i))
		os.WriteFile(f, []byte(c.src), 0o644)
		_, err := compileFile(f)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: expected an error with %q, got %v", c.src, c.want, err)
		}
	}
}

// A database in a file: it stays after close, a read-only connection cannot write, two connections see each other's
// changes, and scan, getters and values of every kind work.
func TestSQLiteFile(t *testing.T) {
	dir := t.TempDir()
	src := `type Item struct {
	id    int
	name  string
	price float
	data  []byte
	ok    bool
	extra Option<int>
}

func main() {
	step() else err {
		println("error:", err)
	}
}

func step() Result<bool, string> {
	db := sqlite.open("items.db")?
	db.script("CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT, price REAL, data BLOB, ok BOOLEAN, extra INTEGER)")?
	var e Option<int> = Some(7)
	var b byte = 200
	db.insert("INSERT INTO item (name, price, data, ok, extra) VALUES (?, ?, ?, ?, ?)", "pen", 1.5, []byte{0, 1, b}, true, e)?
	db.insert("INSERT INTO item (name, price, data, ok, extra) VALUES (?, ?, ?, ?, ?)", 'x', 2, []byte{}, false, None)?
	db.close()
	ro := sqlite.openReadOnly("items.db")?
	println(ro.exec("DELETE FROM item"))
	w := sqlite.open("items.db")?
	w.exec("UPDATE item SET price = price * ? WHERE name = ?", 2, "pen")?
	for _, r := range ro.query("SELECT * FROM item ORDER BY id")? {
		println(r, r.getFloat("price"), r.getBytes("data"), r.getString("price"), r.isNull("extra"), r.has("nope"))
	}
	println(sqlite.scan<Item>(ro.query("SELECT * FROM item ORDER BY id")?)?)
	switch ro.queryRow("SELECT * FROM item WHERE id = ?", 1)? {
	case Some(r):
		println(sqlite.scanRow<Item>(r))
	case None:
	}
	println(sqlite.openReadOnly("missing.db"))
	ro.close()
	w.close()
	return Ok(true)
}
`
	f := filepath.Join(dir, "main.cgr")
	os.WriteFile(f, []byte(src), 0o644)
	exe := buildFile(t, f, "-g", "-fsanitize=address,undefined", "-fno-strict-aliasing")
	var so, sb bytes.Buffer
	cmd := exec.Command(exe)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGR_TRACE=1")
	cmd.Stdout, cmd.Stderr = &so, &sb
	cmd.Run()
	out, se := so.String(), sb.String()
	want := `Err(sqlite: attempt to write a readonly database)
{id: 1, name: "pen", price: 3, data: <3 bytes>, ok: 1, extra: 7} 3 ` + "\x00\x01\xc8" + ` 3 false false
{id: 2, name: "x", price: 2, data: <0 bytes>, ok: 0, extra: NULL} 2  2 true false
[{1 pen 3 [0 1 200] true Some(7)} {2 x 2 [] false None}]
Ok({1 pen 3 [0 1 200] true Some(7)})
Err(sqlite: missing.db: unable to open database file)
`
	if out != want {
		t.Errorf("got:\n%q\nexpected:\n%q\n%s", out, want, se)
	}
	if !allFreed(se) {
		t.Errorf("objects stay alive: %s", se)
	}
}
