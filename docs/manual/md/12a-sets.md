# Sets {#sets}

A `set<T>` holds every element once. Like a map it is a hash table in insertion order: `has`, `add` and `delete` take
constant time on average, and `range` and `values()` give the elements in the order they were added.

```cgr
var seen set<string>                            // empty
seen.add("apple")                               // true: it was new
seen.add("apple")                               // false: it was there already
primes := set<int>{2, 3, 5, 7}                  // a literal
println(primes.has(5), primes.len())            // true 4
for p := range primes {                         // in insertion order
	println(p)
}
words := []string{"b", "a", "b"}.toSet()        // set[b a]
```

| Operation | Meaning |
|-----------|---------|
| `s.add(x)` | puts `x` in the set (at the end of the order); `true` if it was new |
| `s.addAll(xs)` | adds every element of the array `xs`; gives `s` back |
| `s.has(x)` | whether `x` is in the set |
| `s.delete(x)` | removes `x`; `true` if it was there |
| `s.len()` | the number of elements |
| `s.values()` | a new array with the elements, in insertion order |
| `s.sorted()` | a new array with the elements in their natural order (the set stays as it is) |
| `s.sort()`, `s.sort(less)` | puts the elements in their natural order, or that of `less(a, b T) bool`; gives `s` back |
| `s.clear()` | removes everything |
| `s.copy()` | a new set with the same elements (adding to one leaves the other alone) |
| `s.clone()` | a new set with copies of the elements too, all the way down (see Structs) |
| `s.union(o)` | a new set: the elements of `s`, then those of `o` that `s` does not have |
| `s.intersect(o)` | a new set: the elements of `s` that `o` has too |
| `s.difference(o)` | a new set: the elements of `s` that `o` does not have |
| `s.isSubset(o)` | whether every element of `s` is in `o` |
| `s.equals(o)` | whether `s` and `o` have the same elements, in any order |
| `a.toSet()` | a new set with the elements of the array `a` (each once, in order of first appearance) |
| `for x := range s` | the elements, in order (one name: a set has no positions) |

**Elements** can be of the types a map key can have (see [Maps](#maps)): `int`, `uint`, `byte`, `char`, `bool`,
`string`, and arrays, `Option`s, tuples, structs and enums of those, or a type with methods `hash` and `equals`. An
element counts by content and the set keeps a copy, as with map keys:

```cgr
type Pos struct { x, y int }

var visited set<Pos>
visited.add(Pos{x: 0, y: 0})
println(visited.has(Pos{x: 0, y: 0}))           // true: another Pos with the same fields
```

**No index.** `s[x]` is not possible: `s.has(x)` asks whether `x` is in the set, `s.values()` gives the elements as an
array.

**Order and sorting** work as for maps: `range` may change the set (it goes over the elements there were at the start),
an element that is added again after `delete` goes to the end, and `sort` changes the order of the set itself until
the next `add`. The natural order is that of `a.sort()` (see [Arrays](#arrays)); for other elements pass a function:

```cgr
names := set<string>{"pear", "Apple", "fig"}
println(names.sorted())                         // [Apple fig pear]
names.sort(func(a, b string) bool {             // by length
	return a.len() < b.len()
})
println(names)                                  // set[fig pear Apple]
```

A set is a reference: `==` and `s.equals(o)` compare the elements, `sameObject(s, o)` whether it is the same set.
`s.copy()` is a new set with the same elements, `s.clone()` also copies the elements. As the set keeps its own copy
of each element, changing the struct you added does not change the set either way. `println(s)` shows `set[1 2 3]`, and `json.encode` writes a set as a
JSON array (and reads one back, leaving out repeats). In a field of a struct literal the type may be left out:
`Holder{ids: {1, 2}}`.
