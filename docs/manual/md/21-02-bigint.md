# bigint {#mod-bigint}

Integers of any size, for results that do not fit in 64 bits, with the usual operators. An `Int` never changes:
every operation gives a new one.

```cgr
a := bigint.of(9223372036854775807)
b := a * a + 1
println(b)                                     // 85070591730234615847396907784232501250

f := bigint.of(1)
for i := 2; i <= 30; i++ {
	f *= i                                     // an int on one side becomes bigint.of(i)
}
println(f, f % 1000 == 0, -f < 0)

x := bigint.parse("123456789012345678901234567890")?
println(x / 7, x.mod(bigint.of(7)), bigint.of(2).pow(256))
if small := (x % 1000).toInt() {
	println(small)                              // an int again, when it fits
}
```

| Operator | Meaning |
|----------|---------|
| `a + b`, `a - b`, `a * b` | `a.add(b)`, `a.sub(b)`, `a.mul(b)` |
| `a / b`, `a % b` | `a.div(b)`, `a.rem(b)`: rounded towards zero, as on `int` (`a.mod(b)` rounds down and has the sign of `b`, as [math.mod](#mod-math): 0 .. b-1 for b > 0) |
| `-a` | `a.neg()` |
| `a < b`, `a <= b`, `a > b`, `a >= b`, `a == b`, `a != b` | by value: `a.cmp(b) < 0` and so on |
| `a += b` (and `-= *= /= %=`), `a++`, `a--` | `a = a.add(b)`, ... |

On one side an `int`, a `byte` or an integer constant may stand: it becomes `bigint.of(n)` (`a * 2`, `1 - a`,
`a == 0`). These are the [operators through methods](#operators) that every type can have. Other types (a `float`, a `uint`) and the bit operators are an error. Division by zero and a negative
exponent are a panic. The digits are stored in base 10⁹, so `toString` and `parse` are fast; multiplication is the
schoolbook method, quick enough for numbers of a few thousand digits.

{{api:bigint}}
