# Types and values {#types}

## Overview

| Type | Values | Kind |
|------|--------|------|
| `int` | 64-bit signed integer; wraps around on overflow | value |
| `uint` | 64-bit unsigned integer; wraps around modulo 2^64 | value |
| `byte` | 0 .. 255 | value |
| `float` | 64-bit IEEE 754 floating point | value |
| `bool` | `true`, `false` | value |
| `char` | one Unicode code point | value |
| `string` | immutable UTF-8 text | reference (immutable) |
| `[]T` | a growable array | reference |
| `map<K, V>` | a hash map in insertion order | reference |
| `set<T>` | a hash set in insertion order ([Sets](#sets)) | reference |
| `struct` | a record with named fields | reference |
| `enum` | one of several variants, each with its own fields ([Enums](#enum)) | reference |
| `Option<T>` | `Some(x)` or `None` | value |
| `Result<T, E>` | `Ok(x)` or `Err(e)` | value |
| `(A, B, ...)` | a tuple: two or more values, as `(1, "a")` ([Tuples](#tuples)) | value (cannot change) |
| `func(A, B) R` | a named function | value |
| interface | any struct that has certain methods | reference |
| `chan T` | a channel between coroutines | reference |
| `link T` | a channel between workers | reference |

## Values and references

Numbers, `bool`, `char`, `Option`, `Result` and function values are copied when you assign them. Structs, arrays,
maps, channels and interfaces are **references**: `b := a` gives a second name for the same object, and a function
that receives a struct can change its fields. There is no `*` or `&` in cgr; a struct variable behaves like a pointer
in Go that can never be nil. `==` compares the **content** of every value, references included: two structs are
equal when their fields are, two arrays when their elements are (see [Equality](#equality)).
`sameObject(a, b)` asks whether two names refer to the same object.

```cgr
a := Point{x: 1}
b := a              // the same object
b.x = 5
println(a.x)        // 5
c := Point{x: 5}
println(a == b, a == c)                         // true true: the same content
println(sameObject(a, b), sameObject(a, c))     // true false: c is another object
```

## Equality {#equality}

`==` and `!=` ask whether two values are the same value. cgr has no pointers, so they compare content everywhere:

| Type | Equal when |
|------|------------|
| numbers, `bool`, `char`, `string` | the same value (strings: the same characters) |
| struct | every field is equal (also nested structs, arrays and maps in it) |
| enum | the same variant with equal values |
| `[]T` | the same length and equal elements in the same order |
| `map<K, V>` | the same keys with equal values, in any order |
| `set<T>` | the same elements, in any order |
| interface | the same struct type inside, with equal content |
| `Option`, `Result`, tuple | the same variant (or all elements) with equal values |
| channel, function value | the same channel; the same function (in a struct: compared that way too) |

A struct that can contain itself (a tree with a parent link, a graph) may form a cycle; `==` notices a pair it is
already comparing and still ends. Comparing a large value costs time in proportion to its size, as in other
languages with value equality. `sameObject(a, b)` is true when `a` and `b` are the same object: for structs, arrays,
maps, sets, channels, functions and interface values, for the rare case where that matters (this task, not another
one with the same text). Links cannot be compared at all (every worker has its own handle).

A struct or enum with a method `equals(o T) bool` decides for itself: `==` on it calls that method, also when the
value is a field, an element or a map value of something else that is compared. This is for types whose fields do
not all count (a cache, a counter) or that compare in their own way (text without regard to case):

```cgr
type Word struct {
	text  string
	count int // not part of the equality
}

func (w Word) equals(o Word) bool {
	return strings.lower(w.text) == strings.lower(o.text)
}

println(Word{text: "Go", count: 1} == Word{text: "go"})   // true
```

Inside `equals` itself, `==` on its own type is an error (it would call `equals` again); compare the fields. A
private `equals`, or one with another signature, is an ordinary method. In the same way a method `toString()
string` decides how `println` and `%v` show a value (see [fmt](#mod-fmt)).

## Default values

Every variable, field and array element gets a value right away:

| Type | Default value |
|------|---------------|
| numbers, `char` | `0` |
| `bool` | `false` |
| `string` | `""` |
| `[]T`, `map<K, V>`, `set<T>` | a new, empty array, map or set |
| struct | a new struct whose fields have their default value |
| `Option<T>` | `None` |
| `Result<T, E>` | `Ok(default value of T)` |
| `chan T` | a new unbuffered channel |

Interfaces and function values have **no** default value (there is no nil): a variable of such a type must be given a
value, a struct with such a field must get it in its literal, and arrays of them grow only by `append` or literals.
Use `Option<Shape>` or `Option<func(int) int>` for "maybe nothing".

A consequence of default values is that **a struct cannot contain itself directly**: its default value would be
infinitely large. Put an `Option` or an array in between:

```cgr
type Node struct {
	value int
	next  Option<Node>     // not: next Node
	kids  []Node           // an array is fine too
}
```

## Integers

`int` is 64 bits. Arithmetic wraps around on overflow (`MAX_INT + 1` is `MIN_INT`), which is defined behaviour, not
an error. Division and remainder truncate towards zero (for rounding down, up or to the nearest, and a remainder that is never
negative, see [math](#mod-math)); division by zero is a panic. `byte` arithmetic stays in 0 .. 255.

`uint` is 64 bits without sign: `+ - *` wrap modulo 2^64, `/`, `%` and `<` are unsigned, `>>` fills with zeros.
`^uint(0)` is the largest `uint`. A `uint` does not mix with `int` without a conversion.

An integer literal or constant is *untyped*: it takes the type that is needed (`var b byte = 200`,
`var f float = 1`, `u * 31` with `u uint`), as long as the value fits.

## Floats

`float` is IEEE 754 double precision. A literal with a point or an exponent is a `float`. Division by zero gives
`+Inf`, `-Inf` or `NaN`, not a panic; `%` does not exist for floats; `NaN == NaN` is `false`. `println` writes the
shortest text that reads back exactly (`0.1`, `0.30000000000000004`, `1e+06`, `+Inf`).

## Conversions

Conversions are written as calls:

| Conversion | Meaning |
|------------|---------|
| `int(x)`, `uint(x)`, `byte(x)` | from any number or `char`; from a `float` rounded to the nearest integer, halfway away from zero (`int(2.5)` is 3); saturated at the limits; `byte` wraps |
| `float(x)` | from any integer |
| `char(i)` | the character with code point `i` (an invalid code point gives U+FFFD) |
| `string(c)`, `string(b)`, `string(cs)` | from a `char`, a `[]byte` (invalid UTF-8 becomes U+FFFD) or a `[]char` |
| `[]byte(s)`, `[]char(s)` | the UTF-8 bytes or the characters of a string |

There are no implicit conversions: `f * i` with `f float` and `i int` is an error; write `f * float(i)`.
