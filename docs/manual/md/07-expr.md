# Expressions and operators {#expr}

## Operators

| Precedence | Operators |
|------------|-----------|
| 5 (highest) | `*  /  %  <<  >>  &  &^` |
| 4 | `+  -  \|  ^` |
| 3 | `==  !=  <  <=  >  >=` |
| 2 | `&&` |
| 1 | `\|\|` |

Unary operators: `-x`, `!b`, `^x` (all bits inverted), `<-c` (receive). The precedence is that of Go, so
`x & 1 == 0` means `(x & 1) == 0`. `&&` and `||` evaluate their right side only when needed.

* **Arithmetic** `+ - * / %` works on numbers of the same type (an untyped constant adapts). `%` is not defined for
  `float`. `+` also concatenates strings and characters: `s + t`, `s + c`, `c + s`.
* **Comparison** `== !=` compares content: numbers, `bool`, `char`, strings, and structs, arrays, maps, sets and
  interface values field by field and element by element (see [Equality](#equality)).
  `< <= > >=` work on numbers, characters and strings (by code point). `Option` and `Result` compare with `==` and
  `!=` when the values in them can: `o == Some(3)`, `o != None`, `r == Ok(1)` (the same variant with equal values).
* **Bit operators** `& | ^ &^ << >>` work on `int`, `uint` and `byte`. For shifts the left side gives the type; a
  negative count is a panic; shifting by 64 or more (8 or more for a byte) gives 0 (or -1 for a negative `int`
  shifted right). `>>` on an `int` keeps the sign, on a `uint` it fills with zeros.
* `a<-b` is a send on channel `a`, not `a < -b`.

## Evaluation order

Operands, arguments and the elements of a literal are evaluated from left to right. Every call happens in that
order, so `f() + g()` calls `f` first.

## Calls of built-in functions

| Call | Meaning |
|------|---------|
| `print(a, b, ...)` | writes the values without separator |
| `println(a, b, ...)` | writes the values separated by spaces, then a newline |
| `make([]T, n)` | an array with `n` elements at their default value |
| `make(chan T)`, `make(chan T, n)` | an unbuffered or buffered channel |
| `make(link T)`, `make(link T, n)` | a link between workers |
| `Some(x)`, `None`, `Ok(x)`, `Err(e)` | build an `Option` or `Result` |
| `yield()` | lets other coroutines run |
| `int(x)`, `string(x)`, ... | conversions (see [Types](#types)) |

`print` and `println` show every value, in the form of Go's `%v`:

```cgr
println(p)                            // {ann 31 [a b] {1 2} Some({bob 0 [] {0 0} None})}
println(o, n, strings.atoi("x"))         // Some(3) None Err(not an integer: "x")
println(map<string, int>{"a": 1})     // map[a:1]
println([]byte("hi"), 2.5, 'x')       // hi 2.5 x  ([]byte as text)
```

| Type | Shown as |
|------|----------|
| numbers, `bool`, `char`, `string` | `42`, `2.5`, `true`, `x`, `text` |
| array | `[1 2 3]`, `[{1 2} {3 4}]` (`[]byte` as text) |
| struct | its fields: `{1 ann}`; with `fmt.printf("%+v", x)` with names: `{x:1 name:ann}` |
| struct with `toString() string` | the result of `toString()`, as Go's `String()`: `bigint.Int`, `time.Time`, `json.Value` |
| `Option`, `Result` | `Some(3)`, `None`, `Ok(3)`, `Err(message)` |
| map | `map[a:1 b:2]`, in the order of the map |
| interface | the struct inside it |
| function, channel, link | `<func(int) int>`, `<chan int>`, `<link int>` |

A struct that contains itself (a list, a cycle) is cut off from 20 levels deep: `{...}`. For the types the runtime
does not know itself, the compiler writes the conversion, just as for `json.encode`.

`len`, `size`, `append`, `sort` and the like are **methods** (`a.len()`, `a.append(x)`), not functions.
