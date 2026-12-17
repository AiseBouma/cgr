# A tour of cgr {#tour}

This chapter shows the main features in one go. Each of them is described in detail in Part II.

## Variables, types and functions

```cgr
var count int             // 0: every variable has a value right away
name := "Ann"             // the type (string) comes from the value
const MAX = 100           // a constant; names of constants are written in capitals

func area(w, h float) float {
	return w * h
}
```

The basic types are `int` (64-bit, wraps on overflow), `uint` (64-bit unsigned), `byte`, `float` (64-bit IEEE 754),
`bool`, `char` (a Unicode character) and `string` (immutable UTF-8 text). There are no implicit conversions between
them: write `float(n)` or `int(f)`.

## Structs, methods and arrays

```cgr
type Point struct {
	x, y int
}

func (p Point) shift(dx int) {
	p.x += dx                // a struct is a reference: this changes the caller's Point
}

points := []Point{{x: 1, y: 2}, {x: 3}}
points.append(Point{y: 9})
points[0].shift(10)
println(points.len(), points[0].x)   // 3 11
```

## Maps

```cgr
age := map<string, int>{"ann": 31}
age["bob"] = 42
println(age["ann"], age.get("carl").or(-1), age.has("bob"))   // 31 -1 true
for name, a := range age {          // in insertion order
	println(name, a)
}
```

## No nil: Option and Result

```cgr
func parsePort(s string) Result<int, string> {
	n := strings.atoi(s)?                  // ? returns the error to the caller
	if n < 1 || n > 65535 {
		return Err("port out of range: " + s)
	}
	return Ok(n)
}

switch parsePort("8080") {
case Ok(p):
	println("port", p)
case Err(e):
	println("error:", e)
}

if p := parsePort("8080") {             // short form: only when there is a value
	println("port", p)
} else err {
	println("error:", err)
}
```

## Enums

```cgr
type Shape enum {
	Circle(r float)
	Rect(w, h float)
}

func area(s Shape) float {
	switch s {                        // every variant, or a default: the compiler checks
	case Circle(r):
		return 3.0 * r * r
	case Rect(w, h):
		return w * h
	}
}

println(area(Shape.Rect(2.0, 3.0)), Shape.Circle(1.5))    // 6 Circle(1.5)
```

## Interfaces and generics

```cgr
type Shape interface {
	area() float
}

type Square struct { side float }
func (s Square) area() float { return s.side * s.side }

func largest<T>(xs []T) Option<T> {
	if xs.len() == 0 {
		return None
	}
	best := xs[0]
	for _, x := range xs {
		if best < x {
			best = x
		}
	}
	return Some(best)
}

var s Shape = Square{side: 2}
println(s.area(), largest([]int{3, 9, 2}).or(0))   // 4 9
```

## Coroutines and workers

```cgr
func produce(n int, out chan int) {
	for i := 1; i <= n; i++ {
		out <- i * i
	}
	out.close()
}

c := make(chan int)
run produce(5, c)                  // a coroutine
for v := range c {
	print(v, " ")                  // 1 4 9 16 25
}
```

`worker f(...)` starts a function on another thread instead; workers communicate through `link T`, which works like a
channel but copies the values.

## Modules and the standard library

```cgr
import "geometry/shape"            // geometry/shape.cgr, next to the main program

words := strings.split("a,b,c", ",")
data := os.readFile("notes.txt")?
println(json.encode(points), time.now().format("dd-MM-yyyy"))
```

The modules of the standard library (`strings`, `math`, `time`, `os`, `json`, `http`, ...) need no import.
