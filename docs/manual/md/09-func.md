# Functions {#functions}

## Declaring and calling

```cgr
func add(a, b int) int {
	return a + b
}

func greet(name string) {          // no result
	println("hello", name)
}

func divide(a, b float) Result<float, string> {
	if b == 0 {
		return Err("division by zero")
	}
	return Ok(a / b)
}
```

Parameters are listed as `name type`; consecutive parameters of the same type share it (`a, b int`). A function has
at most one result; for several values that result is a tuple (see below). Functions may be declared in any order and
may be recursive.

Parameters are like local variables: assigning to a parameter changes only the local name. A struct, array or map
that is passed is the caller's object, so changing its contents is visible to the caller.

`main` is the function where the program starts. It has no parameters and no result; the command-line arguments
are in `os.args()` and `os.exit(code)` sets an exit code.

## Several results: tuples {#tuples}

A **tuple** is a value of two or more elements, of the same or different types: `(int, string)`. A function that
returns several values returns a tuple, and the caller takes it apart:

```cgr
func divmod(a, b int) (int, int) {
	return a / b, a % b                // the same as return (a / b, a % b)
}

func minmax(xs []int) (int, int) {
	lo, hi := xs[0], xs[0]
	for _, x := range xs {
		lo = math.min(lo, x)
		hi = math.max(hi, x)
	}
	return lo, hi
}

q, r := divmod(17, 5)                  // 3 2: one new variable per element
_, hi := minmax([]int{3, 1, 4})        // _ skips an element
var x, y int
x, y = divmod(9, 4)                    // into existing variables
t := minmax([]int{3, 1, 4})            // or keep the tuple
println(t, t.0, t.1)                   // (1, 4) 1 4
```

* **Making and reading**: `(a, b)` makes a tuple (`(1, "x", true)` has three elements); `t.0`, `t.1`, ... read its
  elements, also nested: `t.1.0`. The number of names when taking it apart must equal the number of elements.
* **A tuple is a value that cannot change**: `t.0 = 5` is an error; make a new one (`t = (5, t.1)`). Assigning or
  passing a tuple therefore behaves as a copy.
* **`==` and `!=` compare the elements** (when they can be compared), so a tuple can be a map key:
  `map<(int, int), string>{(0, 0): "origin"}`.
* A tuple type can be used everywhere a type can: `[](string, int)`, `Option<(int, int)>`, `chan (int, bool)`,
  `link (int, string)` to a worker, a field `pos (int, int)`, a type argument `Box<(int, bool)>`, and in generic
  functions, which infer from it: `func swap<A, B>(t (A, B)) (B, A) { return t.1, t.0 }`.
* `println` and `%v` show `(1, a)`; JSON writes a tuple as an array, `[1,"a"]`, and reads it back from one.

**Errors are `Result`s, not tuples.** In Go a function that can fail returns `(value, error)`. In cgr it returns a
`Result<T, E>`: only a `Result` works with `?`, with `x := f() else err { ... }` and with a `switch` that the compiler
checks, and it can never hold a value and an error at the same time. Use a tuple for several values that belong
together, and wrap it in a `Result` when the function can fail:

```cgr
func parsePoint(s string) Result<(int, int), string> {
	xs := strings.split(s, ",")
	if xs.len() != 2 {
		return Err("expected x,y: " + s)
	}
	return Ok((strings.atoi(xs[0])?, strings.atoi(xs[1])?))
}

func area(s string) Result<int, string> {
	x, y := parsePoint(s)?             // ? passes the error on; then the tuple is taken apart
	return Ok(x * y)
}
```

Use a struct instead of a tuple when the values have meanings worth naming, or when the type is used in many places:
`p.x` and `p.y` say more than `t.0` and `t.1`.

## Function values

Every named function, also from a module or the standard library, can be used as a value:

```cgr
func double(x int) int { return x * 2 }

func apply(xs []int, f func(int) int) []int {
	var out []int
	for _, x := range xs {
		out.append(f(x))
	}
	return out
}

var f func(int) int = double
println(f(21), apply([]int{1, 2, 3}, double))         // 42 [2 4 6]
ops := map<string, func(int, int) int>{"+": plus, "*": times}
println(ops["*"](6, 7))
upper := strings.upper                                // from the standard library
```

The type is written as `func(int, string) bool`, or `func(int)` without a result. Function values cannot be compared
and have no default value (use `Option<func()>` for "maybe a function"). A method can be a value too:
`f := p.show` is a `func() string` that calls `show` on that `p` (the receiver is taken at that moment, as in Go;
assigning `p` later does not change `f`). That also works on an interface value, and is handy for callbacks:
pass `w.close` wherever a `func()` is expected. See `examples/methodvalues.cgr`.

## Function literals (closures) {#closures}

A function literal is a function without a name, written where a value is needed:

```cgr
println(apply([]int{1, 2, 3}, func(x int) int { return x * x }))   // [1 4 9]
people.sort(func(a, b Person) bool { return a.age < b.age })

func counter() func() int {
	n := 0
	return func() int {
		n++
		return n
	}
}

c := counter()
c()
println(c(), counter()())                             // 2 1: every counter() has its own n
```

A literal can use the variables and parameters of the functions around it: it is a **closure**. The variables are
**shared**, as in Go: when the closure changes `n`, the function around it sees the change and the other way round, also
after that function has returned. A variable of a `for i := 0; ...; i++` loop that a closure uses is a new variable in
every round (as in Go 1.22), so

```cgr
var fs []func() int
for i := 0; i < 3; i++ {
	fs.append(func() int { return i })
}
```

gives closures that return 0, 1 and 2. Range variables and names bound in a `switch` or `select` are new in every round
anyway.

* `return`, `?` and `defer` inside a literal belong to the literal; `break` and `continue` only to loops inside it.
* A literal can be called right away (`func() { ... }()`), and `defer`, `run` and `worker` accept literals and function
  values: `defer func() { log.append("done") }()`, `run func() { out <- work(x) }()`.
* A recursive literal calls itself through a variable that exists first: `visit := func(n Node) {}`, then
  `visit = func(n Node) { ... visit(k) ... }`.
* A closure can be sent to a worker like any value: it is copied with the values it captured (not with a channel).

**In memory** a function value is a heap object with the C function and, for a closure, the captured values. A
variable that is captured and also assigned is moved into a small heap object of its own (a cell), which the closure
shares with the function around it; a variable that is only read is copied into the closure.
