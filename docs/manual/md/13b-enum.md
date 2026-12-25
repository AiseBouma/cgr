# Enums {#enum}

An **enum** is a type whose value is one of a fixed set of **variants**; a variant can carry data. `Option` and
`Result` are enums that are built in; with `enum` you make your own:

```cgr
type Shape enum {
	Circle(r float)
	Rect(w, h float)
	Triangle(a, b, c float)
}

func area(s Shape) float {
	switch s {
	case Circle(r):
		return 3.0 * r * r
	case Rect(w, h):
		return w * h
	case Triangle(a, b, c):
		p := (a + b + c) / 2.0
		return math.sqrt(p * (p - a) * (p - b) * (p - c))
	}
}

func main() {
	shapes := []Shape{Shape.Circle(1.0), Shape.Rect(2.0, 3.0), Shape.Triangle(3.0, 4.0, 5.0)}
	for _, s := range shapes {
		println(s, area(s))          // Circle(1) 3, Rect(2, 3) 6, Triangle(3, 4, 5) 6
	}
}
```

## Making a value

A value is made with the name of the enum and the variant: `Shape.Circle(1.0)` with the values of its fields in
order; a variant without fields is just its name, `Dir.North` (see below). An enum from another module is
`geo.Shape.Circle(1.0)`.

The **default value** of an enum (`var s Shape`, a field, a new array element) is its **first variant**, with the
default values of its fields: `Circle(0)` here. So the order of the variants matters: put the variant that makes the
best default first. The first variant also cannot contain the enum itself (see
[An enum that contains itself](#enum-self)).

## Unpacking with switch

A `switch` on an enum has one `case` per variant, as a switch on an `Option`:

* `case Circle(r):` binds the fields of the variant to names (in order); `_` skips a field: `case Rect(w, _):`.
* A variant with fields may also be written without names when they are not needed: `case Circle:`. A variant
  without fields is just its name: `case North:`.
* Several variants in one case are possible when they bind no names: `case Rect(_, _), Triangle(_, _, _):`.
* **The switch must be complete**: every variant appears, or there is a `default`. The compiler names what is
  missing: `the switch on Shape is not complete: Triangle is missing`.
* A complete switch whose branches all `return` counts as a return at the end of the function.

An enum has no fields that can be read directly (`s.r` is an error): the data of a variant is only available in its
branch, so it can never be read from the wrong variant.

## Enums without data

An enum whose variants have no fields is a plain list of names, as an `enum` in C or Java:

```cgr
type Dir enum {
	North
	East
	South
	West
}

func turnRight(d Dir) Dir {
	switch d {
	case North:
		return Dir.East
	case East:
		return Dir.South
	case South:
		return Dir.West
	case West:
		return Dir.North
	}
}

if d == Dir.North { ... }            // == and != compare the variant
```

`==` and `!=` work on enums with data too: the same variant with equal values (`Shape.Circle(1.0) ==
Shape.Circle(1.0)`). To find out which variant a value is and use its values, use a `switch`.

## Recursive enums

A variant can contain the enum itself, which makes trees and expressions natural:

```cgr
type Expr enum {
	Num(n int)
	Add(a, b Expr)
	Mul(a, b Expr)
	Neg(x Expr)
}

func eval(e Expr) int {
	switch e {
	case Num(n):
		return n
	case Add(a, b):
		return eval(a) + eval(b)
	case Mul(a, b):
		return eval(a) * eval(b)
	case Neg(x):
		return 0 - eval(x)
	}
}

e := Expr.Add(Expr.Num(2), Expr.Mul(Expr.Num(3), Expr.Neg(Expr.Num(4))))
println(eval(e), e)                  // -10 Add(Num(2), Mul(Num(3), Neg(Num(4))))
```

## An enum that contains itself {#enum-self}

In `Expr` above the first variant, `Num(n int)`, does not contain an `Expr`, so its default value `Num(0)` is simple.
When the first variant does contain the enum, its default value would contain another default value, and so on
without end. The compiler refuses that:

```cgr
type Expr enum {
	Add(a, b Expr)                     // error: Expr.Add cannot contain Expr
	Num(n int)
}
```

```text
the first variant of an enum is its default value, so its fields get default values; Expr.Add cannot contain Expr
(that default would be infinitely large): put a variant that does not contain it first (here Num), or a placeholder
without fields such as Dummy
```

There are three ways out:

* **Put a variant first that does not contain the enum**, here `Num`, as in the example above. This is the usual
  solution: nothing is added, and `Num(0)` is a sensible default.
* **Add a placeholder variant without fields** as the first, when no variant makes a good default (or every variant
  contains the enum). Call it `Dummy`, so that it is clear it exists only to be the default:

  ```cgr
  type Expr enum {
  	Dummy                              // only the default value
  	Add(a, b Expr)
  	Neg(x Expr)
  }
  ```

  The price: every `switch` on `Expr` must handle `Dummy` too (`case Dummy:`, or a `default`).
* **Make the field an `Option`**, whose default is `None`: `Node(left Option<Tree>, value int, right Option<Tree>)`
  has the default `Node(None, 0, None)`.

Only the first variant is affected: later variants may contain the enum freely, as `Add(a, b Expr)` does in the
first example.

## What else works

* **Methods**: `func (s Shape) area() float { switch s { ... } }`, as on a struct of the same module.
* **Printing**: `println` and `%v` show `Circle(1.5)`, `Rect(2, 3)`, `North`; `%+v` with the names of the fields:
  `Rect(w:2, h:3)`.
* **Map keys** (compared by content), arrays, fields, function parameters and results, links to workers (the value is
  copied), `private type Shape enum`.
* An enum is a reference, like a struct: assigning it gives the same value, which never changes (a variant's data can
  only be read). Because of that, all default values of an enum whose first variant holds nothing that can change (no
  fields, or only numbers, bool, char, strings and Options) are one shared object (per worker): `sameObject` is true
  for two of them. If that first variant has no fields, writing it (`Tree.Nil`) gives the same shared object. With an array, a map or a struct in the first variant every default is an object of its own.


## Generic enums

An enum can have type parameters:

```cgr
type Tree<T> enum {
	Leaf
	Node(left Tree<T>, value T, right Tree<T>)
}

func insert<T: Ordered>(t Tree<T>, x T) Tree<T> {
	switch t {
	case Leaf:
		return Tree.Node(Tree.Leaf, x, Tree.Leaf)        // the type arguments come from the result type
	case Node(l, v, r):
		if x < v { return Tree.Node(insert(l, x), v, r) }
		return Tree.Node(l, v, insert(r, x))
	}
}

var t Tree<int> = Tree.Leaf
e := Tree<string>.Node(Tree.Leaf, "x", Tree.Leaf)      // explicit type arguments
```

Where the type is known (a typed variable, an argument, a `return`, a field), `Tree.Leaf` is enough; otherwise write
the type arguments (`Tree<int>.Leaf`). The compiler says so if they are missing.

## Enums in JSON

`json.encode` and `json.decode` work on enums, *externally tagged* (as Rust's serde does): a variant without fields is
its name as a string, a variant with fields an object with one key, the name, whose value holds the fields.

```cgr
println(json.encode(Dir.North))              // "North"
println(json.encode(Shape.Rect(2.0, 3.0)))   // {"Rect":{"w":2,"h":3}}
s := json.decode<Shape>(`{"Circle":{"r":1.5}}`)?
```

Reading accepts both forms; a missing field keeps its default value. An unknown name gives an error that lists the
variants. In webview bindings an enum becomes a union type in TypeScript and JSDoc:
`{Circle: {r: number}} | {Rect: {w: number, h: number}} | ...`, and `Dir` becomes `"North" | "East" | "South" | "West"`. See `examples/genericenums.cgr`.

## How it works

The compiler stores an enum as a struct with a hidden tag (the number of the variant) and one field per field of a
variant. The fields of the first variant hold their values directly (so that the default value is the first
variant); the fields of the other variants are `Option`s, `None` while the enum is another variant, so an unused
variant costs no objects and a recursive variant is possible. A `switch` on an enum becomes a switch on the tag, with
the fields bound in each branch.
