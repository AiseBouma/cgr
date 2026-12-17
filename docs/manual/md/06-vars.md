# Variables and constants {#vars}

## Variables

```cgr
var count int                 // with a type: the default value
var name string = "Ann"       // with a type and a value
total := 0                    // short form: the type comes from the value (int)
ratio := 0.5                  // float
var buf []byte(4096)          // an empty array with room for 4096 elements (a hint)
var lo, hi int                // several of one type
x, y := 1, 2                  // several at once
```

A variable declared inside a block exists until the end of that block. A name can be declared only once in a
function: an inner block may not declare a name that an outer block of the same function already has (blocks next to
each other may use the same name). This catches a common mistake:

```cgr
total := 0
for _, x := range values {
	total := total + x      // error: 'total' is already declared at line 1; use = to change it, ...
}
```

`total := total + x` would make a new `total` that disappears at the end of the loop, and the outer one would stay 0;
`total += x` is what was meant. The rule covers `:=`, `var`, local constants, the names of `for` and `if`, and the
parameters of function literals and workers. `_` may be used again, and a local name may be that of a constant at the
top of the module.

There are no global variables: state that functions share is kept in a struct that is passed around (or in a
constant, if it never changes).

Assignments: `x = v`, `p.field = v`, `a[i] = v`, `m[k] = v`, and the compound forms `+= -= *= /= %=`, `&= |= ^= &^=
<<= >>=`, and `x++`, `x--` (statements, not expressions).

**Several at once**: `a, b = b, a` assigns several targets in one statement, as in Go: first the values on the right
and the indexes on the left are computed, from left to right; then the assignments happen from left to right. So
`a, b = b, a` swaps and `a, b = b, a % b` is a step of Euclid's algorithm:

```cgr
for i, j := 0, xs.len() - 1; i < j; i, j = i + 1, j - 1 {
	xs[i], xs[j] = xs[j], xs[i]          // reverse in place
}
```

`x, y := e1, e2` and `var a, b T = e1, e2` declare several new variables. The numbers of names and values must be equal;
`+=` and its friends take one target. `a, b := f()` takes apart the tuple that a function with several results returns (see
[Tuples](#tuples)).

## Constants

```cgr
const MAX_SIZE = 100
const GREETING string = "hello"
const (
	READ = 1 << iota          // 1: iota is the number of the line in the block
	WRITE                     // 2: a line without a value repeats the previous expression
	EXECUTE                   // 4
)

// structs, arrays, maps and results of functions: computed once at start-up, then frozen
const MONTHS = []string{"jan", "feb", "mar"}
const PRICES = map<string, int>{"apple": 2, "pear": 3}
const ORIGIN = Point{x: 0, y: 0}
const SQUARES = squares(100)
const ROOT2 = math.sqrt(2.0)
```

**Two kinds, one keyword.** A constant of type `int`, `byte`, `float`, `bool`, `char` or `string` whose value can be
computed from literals, other constants, `iota`, operators and conversions is evaluated **at compile time**. It can be
used as a `case` value, and an untyped integer constant adapts to its use like a literal. The computation follows the
run-time rules exactly (wrap-around, rounding); division by a constant zero is a compile error.

Every other constant at the top of a module — a struct, array or map, a value of another type, or a value that needs
a function call — is computed **once when the program starts**, before `main`. The compiler orders these constants by
what they need (also through the functions they call), so they may appear in any order in the file; a constant that
needs itself is a compile error. Inside a function, a constant must be known at compile time.

**Frozen.** The value of a constant can never change, not even its fields or elements:

```cgr
MONTHS[0] = "x"            // compile error: 'MONTHS' is a constant and cannot change
PRICES.delete("apple")     // compile error
mine := []string{}
mine.append(MONTHS)        // fine: a copy of your own
```

A change the compiler cannot see — through a function that receives the constant as a parameter — is stopped at run
time with `panic: cannot change the value of a constant`. Reading, copying and sharing a constant are always fine.
Every worker gets its own copy of the constants. A constant cannot hold a channel, link or interface, nor a `Result`.

**Names in capitals.** Write constant names in capitals with `_` between words. A line such as `PRICES["apple"] = 5`
then stands out as an attempt to change a constant. The standard library follows this convention (`math.PI`,
`time.SECOND`).
