# random {#mod-random}

Random numbers with xoshiro256** (fast, a period of 2^256 - 1, statistically strong). `below` and `between` are
unbiased. Every worker has its own generator, seeded from the operating system, so every run differs.

```cgr
println(random.between(1, 6))          // a die
i := random.below(names.len())         // a random index
if random.chance(0.1) { ... }
deck.shuffle()                         // any array, in a random order
random.seed(42)                        // repeatable from here on, in this worker
r := random.new(42)                    // a generator of your own, with the same methods
key := random.secureBytes(32)          // for secrets: from the operating system
```

Use `secureBytes` and `secureBelow` for keys, tokens and passwords: the output of xoshiro can be predicted.
`below(n)` with `n < 1` and `between(lo, hi)` with `hi < lo` are a panic.

{{api:random}}
