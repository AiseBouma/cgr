# Part II · The language {.part}

# Lexical elements {#lexical}

## Source files

A cgr source file is UTF-8 text with the extension `.cgr`. A string literal must be valid UTF-8; the compiler rejects
anything else.

## Comments

A comment starts with `//` and runs to the end of the line. There are no block comments. A comment directly above a
declaration is its documentation: editors show it on hover.

## Semicolons

As in Go, statements are separated by semicolons that you normally do not write: the lexer inserts one at the end of
a line that ends with a name, a literal, `)`, `]`, `}`, `return`, `break`, `continue`, `++`, `--`, `?` or the `>` that
closes a type such as `Option<int>`. Two consequences:

* An opening brace must be on the same line: `if x > 0 {`, `} else {`.
* A long expression is broken **after** an operator (`a +` at the end of the line), but not after `>` or `>>`, which
  would end the statement.

## Names

A name starts with a letter or `_` and continues with letters, digits and `_` (ASCII). Names are case-sensitive. By
convention functions, variables and fields are written in camelCase (`readFile`, `maxDepth`), types start with a
capital (`Point`, `HttpServer`), and constants are written in capitals with underscores (`MAX_SIZE`). The single
name `_` throws a value away in a `range` loop or a pattern.

## Keywords

```text
break     case      const     continue  default   defer     else      false
for       func      if        import    private   range     return    run
select    struct    switch    true      type      var       worker
```

`interface` and `primitive` are recognized after `type Name`, and `extern` at the start of a declaration ([Calling C](#clib)); both
can be used as names elsewhere. A keyword can be the name of a method (`func (w Worker) run()`,
called as `w.run()`), because a method is always written after a dot; it cannot be the name of anything else. These names are reserved and cannot be declared: `int`, `uint`,
`byte`, `float`, `bool`, `char`, `string`, `chan`, `link`, `map`, `Option`, `Result`, `Some`, `None`, `Ok`, `Err`,
`make`, `print`, `println`, `yield`, `sameObject`, `hashOf`. The names of the standard library modules (`strings`, `math`, `os`, ...) cannot
be used for your own functions, types, constants or imports.

**Reserved for later versions.** These words are no keywords yet, but they cannot be names, so that a later version
of cgr can use them without breaking programs: `async`, `await`, `impl`, `macro`, `trait`, `try`, `unsafe`, and
`nil` and `while`, which cgr does not have (the message says what to write instead). As with a keyword, they can be used
after a dot (`x.try()`), and so as the name of a method. A project that says in its `cgr.mod` that it is written for
an older version of the language (see [Compatibility](#compatibility)) may still use them as names.

## Literals

| Literal | Examples | Type |
|---------|----------|------|
| integer | `42`, `0x1F`, `0o17`, `0b1010` | an untyped integer constant (adapts to `int`, `uint`, `byte` or `float`) |
| large integer | `18446744073709551615`, `0xcbf29ce484222325` | `uint` (a value above the largest `int`) |
| float | `1.5`, `.5`, `2e10`, `1.5e-3` | `float` |
| character | `'a'`, `'é'`, `'😀'`, `'\n'` | `char` |
| string | `"text"`, `"line\n"` | `string` (translatable text) |
| raw string | `` `\d+ (\w+)` ``, `` `en` `` | `string`: no escapes, may span lines; never translated (see [Translating a program](#translate)) |
| multiline string | `"""` on its own line … `"""` (see below) | `string` (translatable text) |
| boolean | `true`, `false` | `bool` |

The escapes in character and string literals are `\n`, `\t`, `\r`, `\0`, `\\`, `\"`, `\'`, `\x1b` (two hexadecimal
digits, below `\x80`: a string is always valid UTF-8) and `\u{263A}` (a Unicode code point, 1 to 6 hexadecimal digits). A `"..."` literal is on
one line. A **raw string** between backquotes, as in Go, has no escapes (a `\` is a `\`, handy for regular
expressions) and may span several lines. A float literal needs a digit after the point (`1.0`, not `1.`).

**Strings over several lines** are written between `"""` and `"""`, as in Swift:

```cgr
const USAGE = """
	usage: grid [-v] file
	  -v   show every step
	"""

func testCount(t testing.T) {
	input := """
		..#..
		.###.
		"""
	if n := count(input, '#'); n != 4 {
		t.errorf("got %d", n)
	}
}
```

* The text starts on the line after the opening `"""` (nothing may follow it on that line) and ends before the line
  that starts with the closing `"""`.
* The indentation of the closing `"""` is removed from every line, so the text can be indented with the code around
  it. A line with text may not be indented less than the closing `"""` (that is an error); empty lines are empty.
  `USAGE` above is `"usage: grid [-v] file\n  -v   show every step"`.
* The line break before the closing `"""` is not part of the text; leave an empty line before it for a final `\n`.
* Escapes work as in `"..."`, and a `\` at the end of a line joins it with the next line. `"` and `""` need no escape.
* After the closing `"""` the line goes on with code: `f("""` … `""")`.
* `cgrc fmt` moves the lines of the text along with its code, so the text itself does not change.
