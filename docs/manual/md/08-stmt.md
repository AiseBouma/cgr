# Statements and control flow {#stmt}

## if

```cgr
if x > 0 {
	println("positive")
} else if x < 0 {
	println("negative")
} else {
	println("zero")
}

if v := ages.get(name); v.isSome() { ... }    // with an initial statement
if age := ages.get(name) { ... }               // with the value of an Option or Result (see Short forms)
```

The condition must be a `bool`. The braces are required, and `else` stays on the line of the closing brace. An
initial statement (`if v := f(); v > 0 {`) declares variables for the whole `if`/`else` chain. A struct literal with names or
without fields works in the header of `if`, `for` or `switch` (`for x := range Counter{} {`, `if p == P{x: 1} {`); one
with values only needs parentheses there (`if (P{1, 2}).x == 1 {`), because `{a, b` could also start a block.

## for

```cgr
for {                                 // forever (until break or return)
	...
}
for n > 1 {                           // while
	n = n / 2
}
for i := 0; i < 10; i++ {             // counting
	...
}
for x := range items { ... }          // the elements of an array (or characters, map values, channel values)
for i, x := range items { ... }       // position and element
for k, v := range ages { ... }        // key and value of a map, in insertion order
for i, _ := range s { ... }           // only the positions
for line := f.readLine() { ... }      // as long as an Option or Result gives a value
```

`range` works on arrays, strings (positions and characters, counted in characters), maps and channels or links (the
received values until the channel is closed). **With one name, `range` gives the values**, not the positions as in Go;
the compiler warns about `a[x]` in `for x := range a` over integers, which indexes `a` with its own elements.
The loop variables are new in every iteration; assigning to them does not change the array. The array or string is
evaluated once; for an array the length at the start counts. A map may be changed during `range`: deleted keys are
skipped, new keys are not visited.

### Your own iterators

`range` also works on your own types. It accepts three kinds of value:

* a value with a method `next() Option<T>`: the loop calls it until it gives `None`;
* a value with a method `iter()` that gives such an iterator (so every loop over a tree starts a new walk);
* a function `func() Option<T>`, such as a closure that counts down.

```cgr
type Countdown struct { n int }
func (c Countdown) next() Option<int> {
	if c.n == 0 { return None }
	c.n -= 1
	return Some(c.n + 1)
}

for x := range (Countdown{n: 3}) { print(x, " ") }     // 3 2 1
for i, x := range tree { ... }                       // i counts from 0
```

This is *pull* style: the loop asks for each value. Go 1.23 uses *push* style (`func(yield func(T) bool)`), where the
loop body becomes a function; in cgr that body could not `return` from the function around the loop, so cgr asks the
iterator instead. `break`, `continue` and `return` work as in any loop. A generator that keeps its state in a running
coroutine is simply a channel (`for v := range c`). See `examples/iterators.cgr`.

`break` leaves the innermost loop, `continue` goes to its next iteration. There are no labels.

## switch on values

```cgr
switch cmd {
case "add", "plus":
	total += n
case "reset":
	total = 0
default:
	println("unknown command", cmd)
}
```

A value `switch` works on `int`, `uint`, `byte`, `char`, `bool` and `string`. The case values are literals or
constants, without duplicates. There is no fall-through. **`break` and `continue` inside a `switch` act on the
surrounding loop**, which makes `for { switch ... }` convenient.

## switch on Option and Result

```cgr
switch m.get("ann") {
case Some(age):
	println("ann is", age)
case None:
	println("no ann")
}

switch os.readFile(path) {
case Ok(text):
	process(text)
case Err(e):
	println("cannot read:", e)
}
```

A pattern `switch` must be complete: every variant appears, or there is a `default`. Each case has one pattern; in
the parentheses is a name that is bound to the value, or `_`. See [Option and Result](#option); for the common case
with one interesting branch there are [short forms](#let): `if x := e {`, `x := e else {` and `for x := e {`.

## Type switch

```cgr
switch x := shape.(type) {
case Circle:
	println("radius", x.r)        // x is a Circle here
case Square, Rectangle:
	println(x.area())             // several types: x stays a Shape
default:
}
```

See [Interfaces](#interfaces).

## defer

`defer f(x)` postpones a call until the function returns, at every `return` (also an early return through `?`) and at
the end of the function. The arguments are evaluated immediately. Several defers run in reverse order.

```cgr
func copyFile(from, to string) Result<int, string> {
	in := os.open(from)?
	defer in.close()
	out := os.create(to)?
	defer out.close()
	text := in.readAll()?
	return out.write(text)
}
```

Your own functions and methods, `print`/`println` and `close()` of a channel or link can be deferred. A panic in a
coroutine or worker runs its defers before the coroutine stops (see [Panics](#panics)); a panic in `main` stops the
program at once, without them.

## panic {#panics}

`panic("message")` stops on purpose, as an index out of range or a missing map key does. A panic **stops only the
coroutine where it happens**: the message goes to stderr with the line and the coroutine (`panic: index out of range
(line 12) [coroutine 7 stops]`), the deferred calls of that coroutine run (the last one first), its values are
released, and the rest of the program goes on. A server thus survives an error in one request.

```cgr
func handle(c net.Conn) {
	defer c.close()                       // also after a panic
	n := strings.atoi(c.readLine().or("")) else {
		panic("not a number")             // [coroutine 7 stops]; the server goes on
	}
	c.writeLine(strings.itoa(100 / n))
}
```

* In the function of a worker a panic stops that worker (`[worker 2 stops]`).
* **A panic inside the standard library** also says where your program called it: `panic: math.mod: division by
  zero (std/math.cgr line 86, called at line 14)`, or for a function written in C `panic: index out of range in
  strings.substr (called at line 3)`. When the library calls your code back (the comparison of a sort), its
  calls of the library do not count once it has returned.
* **Too deep a recursion** is a panic too: `panic: stack overflow: too deep a recursion [coroutine 7 stops]`. A
  coroutine has a C stack of 256 KB (some thousands of calls deep; `CGR_COSTACK=kb` gives more), `main` and workers
  that of their thread (8 MB on Linux). (On Linux; on Windows too deep a recursion stops the program.)
* **A panic as an error**: `done := worker f(x)` and `done := run f(x)` give a `link Result<R, string>` (for `run` a
  `chan Result<R, string>`), with `R` the result of `f` (`bool` if it has none). Exactly one value arrives when `f`
  ends: `Ok(result)` (`Ok(true)` without a result), or `Err(message)` if it panicked. That panic is not printed; the
  parent decides what to do. The worker or coroutine still stops and its deferred calls still run.

```cgr
done := run handle(req)
switch <-done {
case Ok(_):
	served += 1
case Err(e):
	println("request failed:", e)        // the server goes on
}
```
* In `main` a panic stops the program with exit code 2, as in Go; so does a panic of the runtime itself (out of
  memory), and every panic when the environment variable `CGR_PANIC=exit` is set.
* There is no `recover`. Code that should go on after an error uses `Option` and `Result`; a panic is for a bug,
  which a parent can contain with `done := ...` (above).
  A coroutine that waits for a value from one that stopped waits in vain, unless a deferred call sends it something.
* `panic(...)` ends a function as `return` does: no `return` is needed after it.
* All values of one `println` are computed before anything is printed: a panic in one of them prints nothing.

## return

A function with a result must end with a `return` on every path. An `if`/`else` whose branches both return, a complete
`switch` whose branches all return, and a `for {}` without `break` count as returning.

## Blocks

`{ ... }` makes a block with its own scope. An expression on its own as a statement must be a call, a receive (`<-c`)
or a call with `?` (`os.mkdir(path)?`).
