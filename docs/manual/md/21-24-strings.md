# strings {#mod-strings}

Functions on strings. Positions are counted in characters, as `s[i]` does. `upper`, `lower` and the case-insensitive
functions know the upper and lower case of Latin, Greek and Cyrillic letters (`c.upper()`).

Putting strings together needs no function: `+` concatenates strings and characters, and `+=` adds to the end of a
string (cheap, also in a loop: only the added part is copied). A number becomes text with `strings.itoa` (see
[Numbers as text and back](#numbers-text)); many strings with a separator in between are joined with `strings.join`.

```cgr
s := "Hello" + ", " + name                       // "Hello, ann"
s += '!'                                         // "Hello, ann!"
line := "total: " + strings.itoa(n)              // "total: 42"
csv := strings.join([]string{"a", "b", "c"}, ",") // "a,b,c"
```

```cgr
parts := strings.split("a,b,,c", ",")          // ["a" "b" "" "c"]
println(strings.join(parts, "-"), strings.upper("ok"), strings.trim("  x  "))
println(strings.index("hello", "ll"), strings.replace("a.b.c", ".", "/"))
for _, line := range strings.lines(input) {    // "\n" or "\r\n", without an empty last line
	nums := strings.ints(line)                 // "x=2, y=-18" gives [2 -18]
	words := strings.fields(line)              // split at runs of white space
}
```

```cgr
strings.cut("key=value", "=")                   // Some(["key" "value"])
strings.splitN("a=b=c", "=", 2)                  // ["a" "b=c"]
strings.padLeft("7", 3, '0')                     // "007"
strings.trimPrefix("v1.2", "v")                  // "1.2"; also trimSuffix, trimLeft, trimRight, trimChars
strings.removeChars("(06) 12-34", "() -")        // "061234": the characters anywhere, not only at the ends
strings.fieldsFunc("a1b22c", func(c char) bool { return c.isDigit() })   // ["a" "b" "c"]
```

A `char` has the tests `c.isDigit()` (`0`..`9`), `c.isLetter()` (any script), `c.isSpace()`, `c.isUpper()`, `c.isLower()`,
`c.isPunct()`, and `c.upper()`, `c.lower()`, `c.digit()`.

In `ints`, a `-` directly before the digits is a minus sign unless a letter or digit comes before it: `"x=-3"` gives
-3, `"1-3"` gives 1 and 3.

## Numbers as text and back {#numbers-text}

`itoa`, `utoa` and `ftoa` write an `int`, `uint` or `float` as text (as `println` does); `atoi`, `atou` and `atof`
read one, and return a `Result` with a message in the user's language.

```cgr
println(strings.itoa(-42), strings.ftoa(0.1), strings.utoa(^uint(0)))   // -42 0.1 18446744073709551615
switch strings.atoi("12x") {
case Ok(n):
	println(n)
case Err(e):
	println(e)                 // not an integer: "12x"
}
n := strings.atoi(input).or(0)
```

(These were the module `conv` in earlier versions of cgr.)

{{api:strings}}
