# Part I · Getting started {.part}

# Introduction {#intro}

cgr (pronounced "cigar") is named after the languages that inspired it: **C**, **G**o and **R**ust. It is a compiled
language with a syntax close to Go. The compiler, `cgrc`, translates a program into a single C file
and then calls the system's C compiler to make an executable. The result is a native program without a virtual
machine and without a garbage collector.

cgr aims to be **simple and complete**, so that it suits both someone who is learning to program and someone who has
done it for years. Simple: few concepts, each with one clear meaning, and mistakes caught by the compiler or reported
with a line number instead of crashing silently. Complete: everything from reading a file to serving a web page, a
desktop window or a parallel computation is in the box, with the same rules everywhere.

## Design in a few points

* **No nil.** There is no null reference. A value that may be absent is an `Option<T>` (`Some(x)` or `None`); an
  operation that can fail returns a `Result<T, E>` (`Ok(x)` or `Err(e)`). A `switch` on them must handle every case,
  and the `?` operator passes a failure on to the caller.
* **Every variable has a value right away.** `var p Point` is a new `Point` with all fields at their default value; an
  array starts empty, a map empty, an `Option` as `None`.
* **Automatic memory management without pauses.** Structs, arrays, maps and strings live on the heap and are freed
  automatically when they can no longer be reached, also when they form cycles. There is no tracing garbage collector
  that stops the program and no reference counting; see [Memory and the runtime](#memory).
* **No undefined behaviour.** Integers wrap around on overflow, shifts are defined for every count, an index out of
  range or a division by zero is a panic with the line number.
* **Concurrency in two layers.** *Coroutines* (`run f()`) share one thread and switch only where they wait, so there
  are no data races between them. *Workers* (`worker f()`) run in parallel on their own threads, each with its own heap;
  they talk through *links*, which copy what is sent.
* **Batteries included.** The standard library has strings, numbers, time, files, JSON, hashing, random numbers,
  networking with an HTTP client and server, a priority queue, and translation of programs into other languages.
* **Helpful tools.** The compiler reports up to 12 errors at once with exact positions, and the same compiler works as
  a language server for editors (errors while you type, hover, go to definition, rename, completion).

## A first program

```cgr-program
func main() {
	println("Hello, world!")
}
```

Save it as `hello.cgr` and compile and run it with:

```sh
cgrc -run hello.cgr
```

A slightly larger example shows more of the language: a struct with a method, an array, a map, a loop and a
`switch` on an `Option`.

```cgr-program
type Item struct {
	name  string
	price int // in cents
}

func (i Item) label() string {
	return i.name + " (" + strings.itoa(i.price) + " ct)"
}

func cheapest(items []Item) Option<Item> {
	if items.len() == 0 {
		return None
	}
	best := items[0]
	for _, it := range items {
		if it.price < best.price {
			best = it
		}
	}
	return Some(best)
}

func main() {
	items := []Item{{name: "bread", price: 249}, {name: "milk", price: 119}, {name: "cheese", price: 450}}
	stock := map<string, int>{"bread": 3, "milk": 0}
	for _, it := range items {
		println(it.label(), "in stock:", stock.get(it.name).or(0))
	}
	switch cheapest(items) {
	case Some(it):
		println("cheapest:", it.name)
	case None:
		println("nothing for sale")
	}
}
```

Output:

```text
bread (249 ct) in stock: 3
milk (119 ct) in stock: 0
cheese (450 ct) in stock: 0
cheapest: milk
```
