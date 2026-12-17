# Maps {#maps}

```cgr
var ages map<string, int>                      // empty
ages["ann"] = 31
ages["ann"]++                                  // also += etc.; the key must exist
nums := map<string, int>{"one": 1, "two": 2}   // a literal
println(ages["ann"])                           // a panic if the key is missing
println(ages.get("bob").or(0))                 // Option<int>
for name, age := range ages {                  // in insertion order
	println(name, age)
}
```

| Operation | Meaning |
|-----------|---------|
| `m[k] = v`, `m.set(k, v)` | sets the value of `k`; a new key goes at the end of the order |
| `m[k]` | the value of `k`; a panic (`key not found in map`) if it is missing |
| `m.get(k)` | `Some(v)` or `None` |
| `m.has(k)` | whether `k` is in the map |
| `m.delete(k)` | removes `k`; `true` if it was there |
| `m.len()` | the number of keys |
| `m.keys()`, `m.values()` | new arrays, in insertion order |
| `m.sortedKeys()` | a new array with the keys sorted (the map stays as it is) |
| `m.sort()`, `m.sort(less)` | puts the entries in the order of their keys: their natural order, or `less(a, b K) bool`; gives `m` back |
| `m.sortByValue()`, `m.sortByValue(less)` | puts the entries in the order of their values: their natural order, or `less(a, b V) bool`; gives `m` back |
| `m.clear()` | removes everything |
| `for k, v := range m` | also `for v := range m` (values) and `for k, _ := range m` (keys) |

**Keys** can be `int`, `uint`, `byte`, `char`, `bool`, `string`, and arrays, `Option`s, tuples, structs and enums
made of those (`map<[]int, string>`, `map<(string, int), bool>`, a struct with an array field). Not possible: `float`
(NaN is not equal to itself), maps and sets, interfaces, channels, functions and links, and a struct that contains
itself. **Values** can be of any type except `Option` (because `get` already returns an `Option`).

**Keys count by content**: a lookup with another `Point` that has the same fields finds the value, `[]int{1, 2}`
finds the key `[]int{1, 2}`. The map keeps a copy of the key (and `keys()` and `range` give copies), so changing the
original later does not affect the map. In a literal a struct key can be written as `{...}`:

```cgr
type Point struct { x, y int }

visited := map<Point, bool>{{x: 0, y: 0}: true}
visited[Point{x: 1, y: 0}] = true
println(visited.has(Point{x: 1, y: 0}))         // true
```

**Your own hash and equals.** A struct or enum with the methods `hash() int` and `equals(o T) bool` decides itself
which keys are the same, whatever its fields are (also fields that could not be part of a key otherwise). Values that
are equal must have the same hash; the builtin `hashOf(x)` gives the hash of any value that can be a key, which helps
to write `hash`:

```cgr
type Name struct {
	text string
	seen []int                                  // not part of the key
}

func (n Name) equals(o Name) bool {
	return strings.lower(n.text) == strings.lower(o.text)
}

func (n Name) hash() int {
	return hashOf(strings.lower(n.text))
}

counts := map<Name, int>{}
counts[Name{text: "Ann"}] = 1
counts[Name{text: "ANN"}] += 1                  // the same key: counts has 1 entry with value 2
```

A type with only one of the two methods cannot be a key (its `equals` would not agree with a hash made from its
fields). `equals` is also what `==` uses (see [Equality](#equality)).

**Order.** `range`, `keys()` and `values()` follow the insertion order, so a program's output does not depend on hash
values. Lookups, insertions and deletions are O(1) on average.

**Sorting** changes the order of the map itself: afterwards `range`, `keys()` and `values()` follow the new order.
It is O(n log n) and stable: entries that are equal to the comparison keep the order they had. It does not keep the
map sorted: a key added later goes at the end, as always (sort again, or use `sortedKeys` where you need it).

```cgr
stock := map<string, int>{"pear": 3, "apple": 7, "fig": 1}
stock.sort()                                    // apple fig pear
stock.sortByValue()                             // fewest first: fig pear apple
stock.sortByValue(func(a, b int) bool {         // most first: apple pear fig
	return a > b
})
for name, n := range stock {
	println(name, n)
}
```

The natural order, of the keys for `sort()` and of the values for `sortByValue()`, is that of `a.sort()` (see
[Arrays](#arrays)): numbers and characters by `<`, strings without regard to case, structs by their method
`less(other T) bool`; other types (`bool`, arrays, maps) need a function. These three methods are
functions of the module *slices* too: `slices.sortMap(m)`, `slices.sortMapBy(m, less)`, `slices.sortMapByValue(m, less)`.

**Counting** with a default: `counts[w] = counts.get(w).or(0) + 1`.

A map is a reference, like a struct: `m.copy()` is a new map with the same entries (adding to one leaves the other
alone; values that are references are shared), `m.clone()` also copies the keys and values. `println(m)` shows `map[a:1 b:2]`; `json.encode(m)` gives a JSON object
for string keys.

For a collection of keys without values, as `map<T, bool>` is often used, take a [set](#sets).
