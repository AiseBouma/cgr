# Arrays, slices and strings {#arrays}

## Arrays

`[]T` is a growable array of elements of type `T`, which can be any type, also arrays (`[][]int`). An array is a
reference: `b := a` is the same array, and a function that receives an array works on the caller's. `a.copy()`
(the same as `a[..]`) is a new array with the same elements, which for structs and arrays means the same objects;
`a.clone()` also copies those (see Structs).

```cgr
primes := []int{2, 3, 5, 7}
var a []int                  // empty
var b []int(1000)            // empty, with room for 1000 elements (only a hint)
m := make([]Point, 5)        // 5 elements, each a new Point
a.append(1, 2, 3)            // appends to a itself
a.append(primes)             // an array of the same type: all its elements
a[0] = 10
a[10] = 6                    // writing past the end extends a; the gap gets default values
println(a.len(), a[2])
```

| Method | Meaning |
|--------|---------|
| `a.len()` | the number of elements |
| `a.size()` | the number of bytes, for an array of numbers, `bool` or `char` |
| `a.append(x, ...)` | appends elements (or all elements of arrays of the same type) to `a` itself, and gives `a` back |
| `a.pop()` | removes the last element and returns it as an `Option` (`None` for an empty array) |
| `a.truncate(n)` | keeps the first `n` elements (`n` at most `a.len()`, otherwise a panic) |
| `a.sort()`, `a.sort(less)`, `a.sort(true)`, `a.sort(less, true)` | sorts `a` itself (see below), and gives `a` back |
| `a.shuffle()` | puts the elements in a random order |
| `a.join(sep)` | for a `[]string`: one string with `sep` in between (`sep` is optional) |
| `a.contains(x)`, `a.index(x)`, `a.count(x)` | whether `x` is in `a`, its first position (or -1), how often |
| `a.equals(b)` | the same elements in the same order (the same as `a == b`) |
| `a.sum()`, `a.min()`, `a.max()` | the sum (numbers); the smallest and largest as an `Option` (`None` when empty) |
| `a.unique()` | a new array without repeats, in order of first appearance |
| `a.toSet()` | a new [set](#sets) with the elements (each once) |
| `a.reverse()` | the elements of `a` itself in the opposite order, and gives `a` back |

**Helpers.** `contains` to `toSet` are the generic functions of the module [slices](#mod-slices) with the array as
the first argument: `a.contains(x)` is `slices.contains(a, x)`. `contains`, `index`, `count` and `equals` compare with
`==`, so by content, also for structs (`unique` works on the types a map key can have). `m.sortedKeys()` gives the
keys of a map sorted, `s.sorted()` the elements of a set. Every public function of `slices` whose first parameter is an array is such a method,
and its constraint says which elements it accepts: `sum` needs `Number`, `min` and `max` `Ordered`, `contains`
`Comparable`, `unique` and `toSet` `Key` (see [Generics](#generics)); `[]bool{true}.sum()` is an error that names the
constraint.

```cgr
a := []int{3, 1, 2, 3}
println(a.contains(2), a.index(3), a.count(3))    // true 0 2
println(a.sum(), a.max().or(0), a.unique())         // 9 3 [3 1 2]
seen := map<string, int>{"b": 1, "a": 2}
println(seen.sortedKeys())                         // [a b]
```

**A stack.** `append` and `pop` make an array a stack; `for x := a.pop() { ... }` empties it from the top:

```cgr
stack := []Point{start}
for p := stack.pop() {
	for _, n := range neighbours(p) {
		stack.append(n)
	}
}
```

`pop` is not available on an array of `Option`s (it would give an `Option<Option<T>>`); use `a[a.len() - 1]` and
`a.truncate(a.len() - 1)` there.

**Indexing.** Reading `a[i]` outside `0 <= i < a.len()` is a panic. Writing `a[i] = x` with `i >= a.len()` extends
the array to `i + 1`, filling the gap with default values. Automatic growth is limited to a new length of 256, twice
the current length, or the expected size, whichever is largest; beyond that it is a panic (to catch a wrong index
like `a[1000000000]`). Writing through a path extends too: `a[i].x = v`, `a[i][j] = v`, `a[i].append(v)`.

**Sorting.** Without a comparison, `sort` uses `<` for numbers and characters, the method `less(other T) bool` of a
struct, and for strings a case-insensitive order (`"ape"`, `"Apple"`, `"banana"`; use `a.sort(strings.less)` for code
point order). With a function `less(a, b T) bool` you choose the order yourself. The default sort is an in-place
introsort, O(n log n); with `true` it is a stable merge sort.

```cgr
func byAge(a, b Person) bool { return a.age < b.age }
people.sort(byAge, true)          // stable: equal ages keep their order
```

**Chaining.** `append`, `sort` and `reverse` change the array itself and also give it back, so they can be chained
and used as a value. What they give back is the same array, not a copy: no memory is allocated for it.

```cgr
keys := counts.keys().reverse()               // keys() makes a new array; reverse turns it around
top := scores.values().sort().reverse()       // from high to low
xs := []int{}.append(4, 2, 8).sort()          // [2 4 8]
b := a.append(1)                              // a and b are the same array: a has the 1 too
```

## Slices are copies

`a[i..j]` is a **new array** with the elements from `i` up to (not including) `j`. `a[i..]` goes to the end, `a[..j]`
starts at the beginning, `a[..]` copies the whole array.

```cgr
a := []int{10, 20, 30, 40, 50}
println(a[1..3], a[..2], a[3..])     // [20 30] [10 20] [40 50]
b := a[1..]
b[0] = 99                            // a is unchanged
```

Unlike Go, a slice never shares memory with the original. The elements are copied as values: for elements that are
references (structs, arrays) the slice holds the same objects. Outside `0 <= i <= j <= a.len()` a slice is a panic.

## Strings

A `string` is immutable UTF-8 text; a `char` is one Unicode character.

```cgr
s := "héllo 😀"
println(s.len(), s.size())    // 7 characters, 11 bytes
println(s[1])                 // é: the second character
println(s[1..3])              // él: characters 1 up to 3
for i, c := range s {         // positions and characters
	println(i, c)
}
t := s + "!" + '€'            // a new string
```

* `s.len()` is the number of characters, `s.size()` the number of bytes; both cost nothing.
* `s[i]` is the `i`-th character (a `char`). Consecutive indexes are O(1), also for non-ASCII text.
* `s[i..j]`, `s[i..]`, `s[..j]` are substrings, counted in characters.
* Strings are immutable: `s[i] = c` is an error. `s += t` gives `s` a new string; building a string with `+=` in a loop
  is cheap (amortized: only the added part is copied); `strings.Builder` avoids even the new string object per piece.
* `==`, `<` etc. compare by content.
* `[]byte(s)` and `[]char(s)` give the bytes or characters; `string(b)` and `string(cs)` convert back.
* The module `strings` has more: `split`, `join`, `contains`, `index`, `replace`, `trim`, `upper`, `lower`, `lines`,
  `fields`, `ints` ([strings](#mod-strings)).

A `char` can be compared but not used in arithmetic: `int(c)` gives the code point and `char(i)` makes a character.
`c.digit()` gives the value of a digit: `'0'`..`'9'` give 0..9, `'a'`..`'z'` and `'A'`..`'Z'` give 10..35 (as in base
36, so hexadecimal works too), every other character gives -1:

```cgr
sum := 0
for _, c := range "9183" {
	sum += c.digit()                // 21
}
n := 0
for _, c := range "ff" {
	n = n * 16 + c.digit()          // 255
}
```
