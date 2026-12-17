# Coroutines and channels {#coroutines}

## Coroutines

`run f(x)` starts `f` as a new coroutine. Coroutines of a worker share one thread and take turns: exactly one runs at a
time, and they switch only where a coroutine waits — a channel operation that cannot proceed, `yield()`,
`time.sleep`, waiting for the network — or ends. This makes their behaviour deterministic and free of data races: between
two waiting points a coroutine is alone.

```cgr-program
type Job struct {
	name string
	size int
}

func handler(id int, jobs chan Job, done chan string) {
	for j := range jobs {                   // until jobs is closed and empty
		done <- j.name + " by " + strings.itoa(id)
	}
}

func main() {
	jobs := make(chan Job, 10)              // buffered
	done := make(chan string)               // unbuffered
	run handler(1, jobs, done)
	run handler(2, jobs, done)
	for i := 0; i < 4; i++ {
		jobs <- Job{name: "job" + strings.itoa(i)}
	}
	jobs.close()
	for i := 0; i < 4; i++ {
		println(<-done)
	}
}
```

* The arguments of `run` are evaluated right away. A result of the function is thrown away, unless you write
  `done := run f(x)`: then `done` is a `chan Result<R, string>` that gets the result, or the panic as an `Err` (see
  [Panics](#panics)). `run p.m(x)` runs a method.
* A coroutine that computes for a long time without waiting holds up the others; call `yield()` now and then.
* When `main` ends, the program ends, also if coroutines are still waiting.
* If every coroutine (of every worker) waits, the program stops with `panic: all coroutines are waiting: deadlock`.

## Channels

| Operation | Meaning |
|-----------|---------|
| `make(chan T)`, `make(chan T, n)` | an unbuffered channel, or one with a buffer of `n` |
| `c <- v` | send: waits until a receiver takes it (unbuffered) or there is room in the buffer |
| `<-c` | receive: waits until a value is there |
| `c.close()` | after this, receivers get the rest of the buffer and then the default value of `T` |
| `c.len()` | the number of values in the buffer |
| `for v := range c` | receives until the channel is closed and empty |

Sending on a closed channel, or closing twice, is a panic. A channel is a reference; the default value of a `chan T`
variable is a new unbuffered channel. A channel of a type without default value (an interface) is not possible: use
`chan Option<T>`.

## select

`select` waits for the first of several channel operations:

```cgr
for {
	select {
	case v := <-results:
		println(v)
	case v, ok := <-other:        // ok is false when the channel is closed and empty
		if !ok {
			return
		}
	case cmds <- next:
		next++
	default:                      // if nothing can proceed right away
		yield()
	}
}
```

If several cases are ready, one is chosen pseudo-randomly (fair); the choices are reproducible, and `CGR_SEED=n`
selects another sequence. Without `default`, `select` waits on all channels at once. `break` and `continue` inside a
`select` act on the surrounding loop. `select {}` waits forever. Channels and links (between workers, see [Workers](#workers)) can be mixed in one
`select`, for example a result from a worker and a local timeout channel.
