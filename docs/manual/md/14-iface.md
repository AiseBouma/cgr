# Interfaces {#interfaces}

An interface is a set of methods. Every struct that has those methods belongs to it, without declaring so.

```cgr
type Shape interface {
	area() float
	name() string
}

type Circle struct { r float }
func (c Circle) area() float  { return math.PI * c.r * c.r }
func (c Circle) name() string { return "circle" }

type Rect struct { w, h float }
func (r Rect) area() float  { return r.w * r.h }
func (r Rect) name() string { return "rectangle" }

shapes := []Shape{Circle{r: 1}, Rect{w: 2, h: 3}}
for _, s := range shapes {
	println(s.name(), s.area())         // the method of the actual type
}
```

* A struct belongs to an interface if it has all its methods with the same parameter and result types. Where a struct
  is used as an interface, the compiler checks this and names the method that is missing or different.
* An interface with fewer methods accepts a value of an interface with more methods.
* An interface value is a reference to the object: a method that changes fields changes the object itself. `==`
  compares the content: the same struct type inside with equal fields (also against a struct: `shape == Circle{r: 1}`).
* An interface has **no default value**: a variable, a field (in a struct literal) or `make([]Shape, n)` needs a value.
  Use `Option<Shape>` for "maybe nothing", and `chan Option<Shape>` instead of `chan Shape`.
* Interfaces can come from other modules (`os.Writer`, `http.Handler`) and can be stored anywhere except in a value
  sent to another worker.

## Back to the concrete type

```cgr
switch x := s.(type) {
case Circle:
	println("radius", x.r)          // x is a Circle
case Rect:
	println("width", x.w)
default:
}

switch s.(Circle) {                 // x.(T) gives an Option<T>: never a panic
case Some(c):
	println(c.r)
case None:
}
```

In a case with several types, the bound name keeps the interface type. A type switch on a generic struct names the
instance: `case Box<int>:`.
