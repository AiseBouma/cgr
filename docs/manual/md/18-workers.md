# Workers and links {#workers}

Coroutines share one thread. **Workers** run truly in parallel, each on its own operating system thread with its own
heap. Workers share nothing: everything sent to another worker is copied.

```cgr-program
func sum(from, to int) int {
	t := 0
	for i := from; i < to; i++ {
		t += i
	}
	return t
}

func compute(from, to int, out link int) {
	out <- sum(from, to)
}

func main() {
	n := 25000000
	out := make(link int)
	for w := 0; w < 4; w++ {
		worker compute(w * n, (w + 1) * n, out)   // four threads
	}
	total := 0
	for w := 0; w < 4; w++ {
		total += <-out
	}
	println(total)
}
```

* `worker f(x)` starts `f` (a function or method) on a new thread. The arguments, and the receiver, are copied into
  the new worker's heap. Inside a worker you can use coroutines and channels as usual.
* `link T` is a channel between workers with the same operations as `chan T`: `l <- v`, `<-l`, `l.close()`, `l.len()`,
  `for v := range l`, `select` and `make(link T, n)`. A link can be passed on (as an argument, in a struct, through
  another link). Links cannot be compared.
* **Copying.** A value sent over a link is copied with everything it refers to (structs, arrays, strings, maps,
  `Option`, `Result`, links). Shared objects and cycles stay shared and cyclic in the copy. Later changes on one side
  are not seen on the other.
* Channels, interfaces and values that contain them cannot be sent to another worker: that is a compile error.
* Every worker gets a copy of the program's start-up constants.
* `select` can wait on links and channels together: `case r := <-fromWorker:` next to `case <-quit:`.
* A panic in the function of a worker stops that worker, not the program. With `done := worker f(x)` the parent gets
  it as an `Err` on a `link Result<R, string>` (see [Panics](#panics)).
* Deadlock detection works across all workers. When `main` ends, the program ends, also if workers are still running.
* `print`/`println` write each call in one piece, even when workers print at the same time.
* A network connection (`net.Conn`) may be passed to a worker, which then uses it; see [net](#mod-net). With
  `net.listenShared` several workers can accept connections on one port.
