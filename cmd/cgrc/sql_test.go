package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The values of db.exec and friends of the module sql are checked by the compiler, as those of sqlite.
func TestSQLErrors(t *testing.T) {
	dir := t.TempDir()
	open := "func main() {\n\tdb := sql.open(\"postgres://localhost/x\") else {\n\t\treturn\n\t}\n\t"
	cases := []struct{ src, want string }{
		{"type P struct { x int }\n" + open + "db.exec(\"INSERT INTO t VALUES (?)\", P{x: 1})\n}\n",
			"db.exec: a value of type P cannot be stored in the database (int, float, string, bool, []byte, time.Time, an Option of those, or a sql.Value)"},
		{open + "db.query(\"SELECT ?\", []int{1})\n}\n", "db.query: a value of type []int cannot be stored in the database"},
		{open + "db.insert()\n}\n", "insert needs the SQL"},
		{open + "var s sqlite.Value = sqlite.Value.Null\n\tdb.exec(\"SELECT ?\", s)\n}\n", "a value of type sqlite.Value cannot be stored"},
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

// What works without a database server: addresses, the errors of open, and the values of rows.
func TestSQLOffline(t *testing.T) {
	src := `func main() {
	for _, a := range []string{"postgres://ann:p%40ss@db.example:6543/shop?tls=verify&ca=ca.pem&timeout=3", "mysql://root@localhost/x",
		"mariadb://u:p@[::1]/d", "redis://x", "postgres://localhost/x?tls=sometimes"} {
		println(sql.parseAddress(a))
	}
	println(sql.open("postgres://localhost/x?tls=sometimes"))
	println(sql.open("mariadb://u:p@127.0.0.1:1/d?timeout=2"))
	println(sql.openWith(sql.Options{driver: "oracle"}))
	r := sql.Row{columns: []string{"n", "f", "t", "b", "z"}, kinds: []string{"", "numeric", "", "bool", ""},
		values: []sql.Value{sql.Value.Int(42), sql.Value.Text("12.50"), sql.Value.Text("2026-11-22 10:30:15.25+01"), sql.Value.Bool(true), sql.Value.Null}}
	println(r, r.getInt("f"), r.getFloat("f"), r.getString("n"), r.getBool("b"), r.getTime("t"), r.isNull("z"), r.has("q"))
}
`
	want := `Ok({postgres db.example 6543 ann p@ss shop verify ca.pem 3})
Ok({mariadb localhost 0 root  x   0})
Ok({mariadb ::1 0 u p d   0})
Err(sql: the address starts with postgres:// or mariadb:// (mysql://), not "redis")
Ok({postgres localhost 0   x sometimes  0})
Err(sql: tls is disable, prefer, require or verify, not "sometimes")
Err(sql: cannot connect to 127.0.0.1:1: the connection was refused (nothing listens there))
Err(sql: the driver is "postgres" or "mariadb", not "oracle")
{n: 42, f: "12.50", t: "2026-11-22 10:30:15.25+01", b: true, z: NULL} 13 12.5 42 true 2026-11-22 09:30:15 +00:00 true false
`
	if got := runProgram(t, src, ""); got != want {
		t.Errorf("got:\n%s\nexpected:\n%s", got, want)
	}
}

// Against real servers, when the environment names them (with a user that may create tables in the database):
//
//	CGR_TEST_POSTGRES=postgres://cgr:secret@127.0.0.1/cgrtest CGR_TEST_MARIADB=mariadb://cgr:secret@127.0.0.1/cgrtest go test -run SQLServers
func TestSQLServers(t *testing.T) {
	for _, env := range []string{"CGR_TEST_POSTGRES", "CGR_TEST_MARIADB"} {
		addr := os.Getenv(env)
		t.Run(env, func(t *testing.T) {
			if addr == "" {
				t.Skip(env + " is not set")
			}
			src := strings.ReplaceAll(sqlServerProgram, "ADDRESS", addr)
			if got := runProgram(t, src, ""); got != sqlServerOutput {
				t.Errorf("got:\n%s\nexpected:\n%s", got, sqlServerOutput)
			}
		})
	}
}

const sqlServerProgram = `type Book struct {
	id       int
	title    string
	year     int
	price    float
	lent     bool
	added    time.Time
	note     Option<string>
	cover    []byte
	keywords []string
}

func main() {
	library() else err {
		println("error:", err)
	}
}

func library() Result<bool, string> {
	db := sql.open("ADDRESS")?
	defer db.close()
	pg := db.driver() == "postgres"
	db.script("DROP TABLE IF EXISTS cgr_loan; DROP TABLE IF EXISTS cgr_book")?
	if pg {
		db.script("CREATE TABLE cgr_book (id SERIAL PRIMARY KEY, title TEXT NOT NULL, year INT, price NUMERIC(8,2), lent BOOLEAN NOT NULL DEFAULT false, added TIMESTAMPTZ, note TEXT, cover BYTEA, keywords JSONB); CREATE TABLE cgr_loan (book INT NOT NULL REFERENCES cgr_book(id), who TEXT NOT NULL)")?
	} else {
		db.script("CREATE TABLE cgr_book (id INT AUTO_INCREMENT PRIMARY KEY, title VARCHAR(200) NOT NULL, year INT, price DECIMAL(8,2), lent BOOLEAN NOT NULL DEFAULT false, added DATETIME(6), note TEXT, cover BLOB, keywords JSON) ENGINE=InnoDB; CREATE TABLE cgr_loan (book INT NOT NULL, who VARCHAR(50) NOT NULL, FOREIGN KEY (book) REFERENCES cgr_book(id)) ENGINE=InnoDB")?
	}
	added := time.dateUTC(2026, 11, 22, 10, 30, 15).add(123456 * time.MICROSECOND)
	returning := ""
	if pg {
		returning = " RETURNING id"
	}
	var none Option<string>
	id1 := db.insert("INSERT INTO cgr_book (title, year, price, added, note, cover, keywords) VALUES (?, ?, ?, ?, ?, ?, ?)" + returning,
		"The C Programming Language", 1978, 39.95, added, Some("K&R"), []byte{0, 1, 2, 255}, json.encode([]string{"c", "classic"}))?
	id2 := db.insert("INSERT INTO cgr_book (title, year, price, added, note, cover, keywords) VALUES (?, ?, ?, ?, ?, ?, ?)" + returning,
		"Grüße aus 'Köln'", 2015, 12.5, added, none, []byte{}, "[]")?
	println("ids", id1, id2)
	println("changed", db.exec("UPDATE cgr_book SET lent = ? WHERE year < ?", true, 2000)?)
	for _, r := range db.query("SELECT id, title, year, price, lent, added, note, cover FROM cgr_book ORDER BY id")? {
		println(r.getInt("id"), r.getString("title"), r.getInt("year"), r.getFloat("price"), r.getBool("lent"), r.getTime("added").unixNano(),
			r.isNull("note"), hash.hex(r.getBytes("cover")))
	}
	for _, b := range sql.scan<Book>(db.query("SELECT * FROM cgr_book ORDER BY id")?)? {
		println(b.id, b.title, b.price, b.lent, b.added, b.note, b.cover.len(), b.keywords)
	}
	println(db.queryRow("SELECT count(*) AS n FROM cgr_book WHERE title = ?", "x'); DROP TABLE cgr_book; --")?.or(sql.Row{}).getInt("n"))
	println(db.queryRow("SELECT title FROM cgr_book WHERE id = ?", 99)?.isNone())
	r := db.transaction(func() Result<bool, string> {
		db.exec("INSERT INTO cgr_loan (book, who) VALUES (?, ?)", id1, "Ann")?
		db.exec("DELETE FROM cgr_book WHERE id = ?", id1)? // the loan refers to it: an error, and nothing changes
		return Ok(true)
	})
	println("transaction failed:", r.isErr(), "loans:", db.queryRow("SELECT count(*) AS n FROM cgr_loan")?.or(sql.Row{}).getInt("n"))
	println(db.query("SELECT * FROM cgr_nope").isErr(), db.exec("UPDATE cgr_book SET year = ? WHERE id = ?", 1).isErr(), db.ping())
	db.script("DROP TABLE cgr_loan; DROP TABLE cgr_book")?
	return Ok(true)
}
`

const sqlServerOutput = `ids 1 2
changed 1
1 The C Programming Language 1978 39.95 true 1795343415123456000 false 000102ff
2 Grüße aus 'Köln' 2015 12.5 false 1795343415123456000 true 
1 The C Programming Language 39.95 true 2026-11-22 10:30:15 +00:00 Some(K&R) 4 [c classic]
2 Grüße aus 'Köln' 12.5 false 2026-11-22 10:30:15 +00:00 None 0 []
0
true
transaction failed: true loans: 0
true true Ok(true)
`

// examples/sql compiles, and runs against the servers of TestSQLServers when they are named.
func TestSQLExample(t *testing.T) {
	exe := buildFile(t, "../../examples/sql/main.cgr", "-O2", "-fno-strict-aliasing")
	for _, env := range []string{"CGR_TEST_POSTGRES", "CGR_TEST_MARIADB"} {
		address := os.Getenv(env)
		if address == "" {
			continue
		}
		out, err := exec.Command(exe, address).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "loans: 1\nbooks now: 4\n") {
			t.Errorf("%s: %v\n%s", env, err, out)
		}
	}
}
