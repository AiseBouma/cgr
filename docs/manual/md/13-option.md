# Option, Result and error handling {#option}

cgr has no `nil` and no exceptions. A value that may be missing is an `Option<T>`; a computation that can fail returns
a `Result<T, E>`. The error type `E` can be anything; the standard library uses `string` with a message in the
language of the user.

Where this manual mentions null, it is always the null of another format: JSON's `null`, SQL's `NULL` or
JavaScript's `null`. In cgr those are ordinary values (`json.null()`, `sqlite.Value.Null`, an `Option` that is `None`),
never a reference that points to nothing.

## Making and unpacking

```cgr
func find(names []string, who string) Option<int> {
	for i, n := range names {
		if n == who {
			return Some(i)
		}
	}
	return None
}

func parseAge(s string) Result<int, string> {
	n := strings.atoi(s)?
	if n < 0 || n > 150 {
		return Err("not a plausible age: " + s)
	}
	return Ok(n)
}

switch parseAge(input) {
case Ok(age):
	println("age", age)
case Err(e):
	println("error:", e)
}
```

`None`, `Ok` and `Err` take their full type from the context (a declared type, a `return`, an argument, a field), so
`x := None` alone is not possible; write `var x Option<int> = None`.

A `switch` on an `Option` or `Result` must handle every case (or have a `default`). The name in a pattern is bound to
the value inside the branch; `_` ignores it.

## Short forms: if, else and for with := {#let}

A `switch` with two branches is often more than you need. Three short forms take the value out of an `Option` or a
`Result` with `:=`, in an `if`, after a declaration with `else`, and in a `for`:

```cgr
if port := cfg.get("port") {          // if there is a value, call it port
	listen(port)                      // port is an int here, not an Option<int>
} else {
	println("no port configured")
}

port := cfg.get("port") else {        // or else leave
	return Err("no port configured")
}
listen(port)                          // from here on port is a plain int

for line := f.readLine() {            // as long as there is a value
	process(line)
}
```

**`if x := e { ... }`** runs the block when `e` is `Some(v)` or `Ok(v)`, with `x` bound to `v`. The `else` branch
(optional, also `else if ...`) runs for `None` or `Err`. With a `Result`, `else name { ... }` gives the error a name:

```cgr
if n := strings.atoi(s) {
	total += n
} else err {
	println("not a number:", err)
}
```

The name only exists inside the first block. An `if` with `:=` and without `;` is always this form; with a condition
it is the ordinary `if`: `if v := m.get(k); v.isSome() { ... }`.

**`x := e else { ... }`** declares `x` with the value of `e` for the rest of the block. When `e` has no value, the
`else` block runs; it **must leave**: end it with `return`, `break` or `continue` (the compiler checks this). With a
`Result`, `x := e else err { ... }` names the error. This form is often clearer than `?`, because you choose what
happens:

```cgr
func port(cfg Config) Result<int, string> {
	text := cfg.values.get("port") else {
		return Err("no port configured")
	}
	n := strings.atoi(text) else err {
		return Err("port: " + err)
	}
	return Ok(n)
}

for _, w := range strings.fields(text) {
	n := strings.atoi(w) else {
		continue                      // skip words that are not numbers
	}
	total += n
}
```

When only success matters and not the value, leave out the name: **`f() else { ... }`** (or `f() else err { ... }`)
is a statement that runs the block when the call gives `None` or `Err`, the same as `_ := f() else { ... }`. Because
no value is bound, this block does not have to leave; after it the program goes on:

```cgr
os.writeFile(path, data) else err {
	println("cannot save:", err)
	return
}
```

**`x = e else { ... }`** assigns the value of `e` to a variable, field or element that exists already. When `e`
has no value the block runs, and it **may end normally**: `x` then keeps its value. **`return e else { ... }`**
returns the value of `e`; its block must leave, as with `:=`.

```cgr
port = strings.atoi(text) else {
	println("not a port number, keeping", port)
}

func portOf(text string) int {
	return strings.atoi(text) else {
		return 8080
	}
}
```

**`for x := e { ... }`** evaluates `e` before every round and runs the body as long as it gives a value; at `None` or
`Err` the loop stops. `break` and `continue` work as usual.

```cgr
cur := list                           // an Option<Node>
for n := cur {
	println(n.value)
	cur = n.next
}
```

All three are short for a `switch` (`case Some(x): ... case None: ...`); they compile to the same code. Use the full
`switch` when both branches do real work.

## The ? operator

`x?` unpacks `x`: for `Ok(v)` or `Some(v)` it gives `v`; for `Err(e)` or `None` it returns from the current function
with that same `Err(e)` or `None`.

* On a `Result`, the function must return a `Result` with the same error type.
* On an `Option`, the function must return an `Option`.
* A call with `?` can stand alone as a statement when only the error matters: `os.mkdir(path)?`.

```cgr
func loadConfig(path string) Result<Config, string> {
	text := os.readFile(path)?
	return json.decode<Config>(text)
}
```

## Helpers on Option

| Method | Meaning |
|--------|---------|
| `o.isSome()`, `o.isNone()` | whether there is a value |
| `o.or(d)` | the value, or `d` for `None` (`d` is always evaluated) |

```cgr
port := cfg.get("port").or(8080)
if cache.get(key).isNone() {
	cache[key] = compute(key)
}
```

A `Result` has the same helpers, and two more:

```cgr
text := os.readFile(path).or("")          // the value, or "" for Err
if strings.atoi(s).isErr() { ... }           // isOk() and isErr()
n := strings.atoi(s).ok()                    // Option<int>: Some for Ok, None for Err
e := strings.atoi(s).err()                   // Option<string>: the error, None for Ok
```

`==` and `!=` compare two `Option`s or two `Result`s of the same type: equal when they are the same variant with equal
values (`==` on the values, by content). The right side takes its type from the left: `o == None`, `r == Ok(1)`. `Option<Option<T>>` does not exist.

## Panics

Programming errors stop the program with a *panic*: a message, the place, and exit code 2. Panics happen for an index
or slice out of range, too much automatic array growth, a negative length, division by zero, a negative shift count,
a missing map key with `m[k]`, sending on a closed channel, changing a constant, a deadlock, and running out of
memory. There is no `recover`. Expected failures (a missing file, invalid input) are `Result` values, not panics.
