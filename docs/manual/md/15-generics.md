# Generics {#generics}

Structs and functions can have type parameters:

```cgr
type Stack<T> struct {
	items []T
}

func (s Stack<T>) push(x T) {
	s.items.append(x)
}

func (s Stack<T>) pop() Option<T> {
	n := s.items.len()
	if n == 0 {
		return None
	}
	x := s.items[n - 1]
	s.items = s.items[..n - 1]
	return Some(x)
}

type Pair<A, B> struct {
	first  A
	second B
}

func max<T>(a, b T) T {
	if a < b {
		return b
	}
	return a
}

s := Stack<string>{}
s.push("a")
p := Pair<int, string>{first: 1, second: "one"}
println(max(3, 7), max("x", "b"), max(1, 2.5))      // 7 x 2.5
```

* **Type arguments** follow the name: `Stack<int>`, `Pair<string, []int>`, `lib.List<Point>`. In a call they are
  inferred from the arguments (`max(3, 7)` is `max<int>`); write them when they cannot be inferred, as in
  `empty<int>()`. In a call you may give the first type argument (`max<float>(1, 2)`). In a struct literal they are
  always written, except for `{...}` whose type is known from its place.
* **Methods** of a generic struct repeat the type parameters in the receiver: `func (s Stack<T>) push(x T)`. A method
  has no type parameters of its own.
* **A method is checked when it is used.** The body of a method of an instance is checked (and compiled) only when
  the program calls it, so a generic struct can have methods that only some type arguments allow:
  `func (b Box<T>) total() T` with `s = s + x` is fine for `Box<P>` as long as `total` is not called on it; a call
  gives the error, with the call: `operator + cannot be applied to P and P (in Box<P>.total, called at main.cgr:19:11)`.
  Maps and sets use this too: `m.sortedKeys()` and `s.sorted()` need keys with an order only when they are called.
  The same holds for a signature that the type arguments do not allow: `grid.Grid<T>` has `at(p Point) Option<T>`,
  so a `grid.Grid<Option<grid.Point>>` (the cell each cell was reached from, in a search) has every method but `at`,
  and only a call of `at` is an error: `grid.Grid<Option<grid.Point>> has no method 'at' with these type arguments:
  Option<Option<grid.Point>> is not supported (an Option cannot hold an Option)`.
  (With a constraint whose types are known, every method is still checked for each of those types.)
* **Instances.** For every combination of type arguments the compiler makes a separate copy (an *instance*) and checks
  it with the types filled in, as C++ templates do. `Stack<int>` is an ordinary type: it can be stored in maps, used in
  interfaces and type switches, encoded as JSON and sent to workers. There is no run-time cost.
* **Checked per instance.** `max` needs `<` on `T`, so `max(p, q)` with structs is an error, reported at the line in
  `max` with the instance and the place of use: `operator < cannot be applied to P and P (in max<P>, used at main.cgr:12:9)`.
  A generic that is never used is not checked, unless its type parameters have constraints (see below).
* Recursive types (`type Tree<T> struct { value T; kids []Tree<T> }`) and recursive generic functions work. A type that
  would use itself with an ever larger type stops at 100 instances with an error.
* A generic function can be a function value where the function type is known (`var f func(int, int) int = math.max`,
  an argument of a function type, a value of a map of functions): that type binds its type parameters.
  `f := math.max` is an error, because nothing says what `T` is.

## Constraints {#constraints}

A constraint after a type parameter says which type arguments are allowed:

```cgr
// a built-in constraint
func largest<T: Ordered>(xs []T) Option<T> { ... }
// a union of types
func describe<T: int | string | bool>(x T) string { ... }
// an interface: S has the methods of Shape
func report<S: Shape>(shapes []S) { ... }

// a named constraint: a list of types
type Real interface {
	int | float
}

func mean<T: Real>(xs []T) float {
	return float(sum(xs)) / float(xs.len())
}

// a generic struct; its methods write Counter<K>
type Counter<K: Key> struct {
	counts map<K, int>
}
```

A constraint is one or more terms separated by `|`; a type argument must match one of them. A term is a type, an
interface (the type argument has its methods but stays its own type: no interface value, no dynamic dispatch), a
named constraint, or one of the built-in constraints:

| Constraint   | Allows |
|--------------|--------|
| `Number`     | `int`, `byte`, `uint`, `float`, and types with the methods `add`, `sub`, `mul`, `div` and `cmp` (`bigint.Int`) |
| `Integer`    | `int`, `byte`, `uint`, and types with `add`, `sub`, `mul`, `div`, `rem` and `cmp` (`bigint.Int`) |
| `Ordered`    | the numbers, `char`, `string`, and types with a method `cmp`: the types with `<` and `>` |
| `Comparable` | the types with `==`: everything except function values and links (directly, or in an `Option`, `Result` or tuple) |
| `Key`        | the types of map keys: `int`, `uint`, `byte`, `char`, `bool`, `string`, arrays, `Option`s, tuples, structs and enums of those, and types with `hash` and `equals` |

A constraint is checked in two places.

**At the use.** A type argument that does not satisfy the constraint is an error at the place of the call or the type,
not somewhere in the body:

```
main.cgr:12:13: largest: Point does not satisfy the constraint T: Ordered: Ordered allows the types with < and >: ...
main.cgr:14:9: report: int does not satisfy the constraint S: Shape: int has no methods, so it does not implement Shape
```

**At the declaration.** When every type parameter of a generic has a constraint with a known set of types (the
built-in constraints and unions of types, not interfaces), the compiler checks the body with each of those types, one
parameter at a time, also when the generic is not used yet. So a mistake is found in the generic itself:

```cgr
func half<T: Number>(x T) T {
	return x % 2        // error: operator % cannot be applied to float (in half<float>: T: Number allows float)
}
```

even if the program only calls `half(4)`. Write `T: Integer` for that body. This gives the guarantee that Go and Rust
give: a type argument that satisfies the constraint compiles. Two exceptions: `bigint.Int` is not part of this check
(it is checked per instance when it is used), and a type parameter whose constraint contains an interface is checked
per instance, as one without a constraint.

A type parameter without a constraint still allows every type. The names of the built-in constraints are not reserved
words: a type with the same name in the module takes precedence. A constraint cannot use a type parameter
(`<T, U: []T>`), a named constraint lists types but no methods, and it is not a type: `var x Real` is an error.
