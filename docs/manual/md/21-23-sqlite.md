# sqlite {#mod-sqlite}

Databases in a file (or in memory) with SQL, through SQLite. SQLite is part of cgr: a program with a database needs
no library on the system. (The first build of a program that uses `sqlite` compiles SQLite into the cache of cgrc,
which takes about half a minute; after that it is only linked.)

```cgr
type Note struct {
	id    int
	title string
	done  bool
	added time.Time
}

func notes() Result<bool, string> {
	db := sqlite.open("notes.db")?             // made when it does not exist; ":memory:" for one in memory
	defer db.close()
	db.script("CREATE TABLE IF NOT EXISTS note (id INTEGER PRIMARY KEY, title TEXT NOT NULL, done BOOLEAN, added TEXT)")?
	id := db.insert("INSERT INTO note (title, done, added) VALUES (?, ?, ?)", "milk", false, time.now())?
	db.exec("UPDATE note SET done = ? WHERE id = ?", true, id)?
	for _, r := range db.query("SELECT id, title FROM note WHERE done = ?", true)? {
		println(r.getInt("id"), r.getString("title"))
	}
	for _, n := range sqlite.scan<Note>(db.query("SELECT * FROM note")?)? {
		println(n.title, n.added)
	}
	return Ok(true)
}
```

## Statements and values

| Method | Gives |
|---|---|
| `db.script(sql)` | runs one or more statements without parameters (a schema, a migration) |
| `db.exec(sql, values...)` | runs one statement; the number of rows it changed |
| `db.insert(sql, values...)` | runs an INSERT; the rowid of the new row |
| `db.query(sql, values...)` | all rows, as `[]sqlite.Row` |
| `db.queryRow(sql, values...)` | the first row, as an `Option<Row>` |
| `db.transaction(f)` | runs `f`; COMMIT when it gives `Ok`, ROLLBACK when it gives `Err` |

The **values** for the `?` in the SQL follow it as arguments, as many as there are `?`. They may be `int`, `byte`,
`uint`, `float`, `string`, `char`, `bool` (stored as 1 and 0), `[]byte`, `time.Time` (stored as text in RFC 3339, in
UTC), an `Option` of one of those (`None` is NULL) or a `sqlite.Value`. The compiler checks them, as it checks the
arguments of `fmt.printf`. A value never becomes part of the SQL itself, so it cannot change the statement: there is
no SQL injection. (`execValues`, `insertValues`, `queryValues` and `queryRowValues` take the values as a
`[]sqlite.Value`.)

## Rows

A `Row` gives its values by column name: `getInt`, `getFloat`, `getString`, `getBool`, `getBytes`, `isNull`, and
`get` for the `sqlite.Value` itself (`Null`, `Int(n)`, `Real(f)`, `Text(s)`, `Blob(b)`). A column that is not there
is a panic. `println(r)` shows `{id: 1, title: "milk"}`.

`sqlite.scan<T>(rows)` turns rows into structs: every field gets the column with its name; a missing column or NULL
keeps the default value. A column declared `BOOLEAN` gives a `bool`, text that holds JSON fills an array or struct
field, and a `time.Time` field reads what a `time.Time` value was stored as. `sqlite.scanRow<T>(row)` does one row.

## Errors and connections

Errors are `Err` with SQLite's message: `sqlite: UNIQUE constraint failed: note.title`. Foreign keys are enforced.
`exec`, `insert` and `query` take one statement; several are an error (use `script`).

A connection is used by one call at a time; a call blocks its worker while SQLite works, so give long work a worker of
its own (with its own connection). Several connections to one file work together: a write waits up to 5 seconds for
another (busy timeout). `sqlite.openReadOnly(path)` opens an existing file for reading only.

{{api:sqlite}}
