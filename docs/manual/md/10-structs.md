# Structs and methods {#structs}

## Structs

```cgr
type Person struct {
	name    string
	age     int
	friends []Person
	email   Option<string>
}

p := Person{name: "Ann", age: 31}       // fields that are left out get their default value
p.age++
q := Person{}                           // all fields at their default value
var r Person                            // the same
```

A struct literal names its fields (`Point{x: 1, y: 2}`); there is no positional form. A struct is a **reference**:
assigning it or passing it gives the same object; `==` compares the fields (`sameObject(a, b)` whether it is the same
object, see [Equality](#equality)). A copy is made explicitly:

```cgr
b := a.copy()     // shallow: a new struct with the same fields; a field that is a reference (struct, array, map)
                  // still points to the same object as in a
c := a.clone()    // deep: also copies everything a refers to, all the way down
```

`clone` keeps the shape of the data: an object that is shared in `a` (two fields pointing to the same struct) is
shared in the clone too, and a cycle (a list that points back to its start) becomes a cycle of new objects. It works
on everything that can go to another worker, and fails at compile time for what cannot be copied (a channel, an
interface). A struct with a method or field of its own named `copy` or `clone` keeps it: that is called instead.

Inside a literal of an array, a map or another struct, `{...}` without a type takes the type that is expected there:

```cgr
class := []Person{{name: "Ann"}, {name: "Bob", friends: {{name: "Carl"}}}}
grid := [][]int{{1, 2, 3}, {4, 5, 6}}
```

## Methods

```cgr
type Point struct {
	x, y float
}

func (p Point) plus(q Point) Point {
	return Point{x: p.x + q.x, y: p.y + q.y}
}

func (p Point) scale(f float) {
	p.x *= f                            // changes the object itself
	p.y *= f
}

a := Point{x: 1, y: 2}
a.scale(2)
println(a.plus(a).x)                    // 4
```

A method is declared with a receiver `(name Type)` before its name. Because a struct is a reference, the receiver
is too: a method can change the fields. There is no difference between value and pointer receivers. Methods can only
be declared on structs of the same module, and a method may not have the name of one of the struct's fields. The
receiver can be any expression of the type: `a[i].name()`, `f().name()`, `(Point{x: 1}).plus(b)`.

A struct may define `less(other T) bool`; `a.sort()` then uses it as the natural order of an array of that struct.

## Primitives {#primitives}

A struct is an object on the heap that variables refer to: `b := a` gives a second name for the same struct. For
small values that are made and thrown away in large numbers (a position, a vector, a colour) that costs an
allocation each time. A **primitive** is a struct that is a value, like an `int`:

```cgr
type Point primitive {
	x, y int
}

a := Point{x: 1, y: 2}
b := a                      // a copy
b.x = 10                    // a is still {1 2}
ps := []Point{a, b}         // one block of memory: no object per point
ps[0].y = 5                 // changes the element in the array
println(a == Point{x: 1, y: 2})   // true: == compares the fields
```

* The fields are `int`, `uint`, `byte`, `float`, `bool`, `char` or other primitives (no strings, arrays or other
  references), so a primitive is stored inline: in a variable, a field of a struct, an array element, a map.
  Making one, passing it and returning it cost no allocation. Its default value has all fields 0.
* `b := a`, passing it to a function and storing it make a **copy**; a method gets a copy of its receiver. `p.x = 1`
  changes the primitive in `p` itself: a variable, a field (`s.pos.x = 1`) or an array element (`a[i].x = 1`). A
  primitive in a map (`m[k].x = 1`) or returned by a function is a copy, so changing it there is an error; assign a
  new value instead.
* A primitive has methods (also [operators](#operators)), `toString`, `equals` and `hash` as a struct has, can be
  a map key or set element (with fields that can be keys) and is converted to JSON. `==` compares the fields
  (or uses `equals`).
* A primitive cannot be an interface value (an interface refers to an object), has no `sameObject`, `copy` or
  `clone` (it is copied anyway), cannot contain itself and has no type parameters.
* `grid.Point` is a primitive.

## Operators {#operators}

A struct or enum gets the arithmetic operators and the ordering from methods with these names; there is nothing
else to declare:

| Expression | Calls |
|------------|-------|
| `a + b`, `a - b`, `a * b`, `a / b`, `a % b` | `a.add(b)`, `a.sub(b)`, `a.mul(b)`, `a.div(b)`, `a.rem(b)` |
| `-a` | `a.neg()` |
| `a < b`, `a <= b`, `a > b`, `a >= b` | `a.cmp(b) < 0` and so on (`cmp` returns a negative number, 0 or a positive number) |
| `a += b` (and `-= *= /= %=`), `a++`, `a--` | `a = a.add(b)`, ... (the method must give the same type again) |

```cgr
type Vec struct {
	x, y float
}

func (a Vec) add(b Vec) Vec { return Vec{x: a.x + b.x, y: a.y + b.y} }
func (a Vec) mul(k float) Vec { return Vec{x: a.x * k, y: a.y * k} }
func (a Vec) neg() Vec { return Vec{x: -a.x, y: -a.y} }

v := Vec{x: 1, y: 2}
w := (v + Vec{x: 3, y: 4}) * 0.5             // Vec{x: 2, y: 3}
v += w
println(-v)                                  // {-3 -5}
```

* The **parameter** of the method says what may stand on the right (`mul(k float)`: `v * 2.5`), its **result** what
  the expression gives (a method `div(b Money) float` makes `a / b` a `float`). The value with the methods stands on
  the left: `2.5 * v` is an error.
* **Ints mix in** when the module of the type has a function `of(n int) T`: an `int`, `byte` or integer constant on
  either side becomes `of(n)` first, so `m + 50`, `1000 - m` and `m == 0` work. [bigint.Int](#mod-bigint) works that
  way; it has no other special treatment.
* `==` and `!=` are [equality](#equality) as for every type (a method `equals` decides); `<` and friends need `cmp`.
* The bit operators, `&&` and `||` cannot be given to a type. A method with one of the names that returns nothing,
  or has other parameters, is an ordinary method.
* The constraints of generics count these methods: `Ordered` allows a type with `cmp`, `Number` one with `add`, `sub`,
  `mul`, `div` and `cmp`, `Integer` also `rem` (see [Generics](#generics)).

