# regexp {#mod-regexp}

Regular expressions with the syntax of Go (RE2). Write a pattern as a raw string between backquotes, so that a `\`
needs no escape.

```cgr
re := regexp.compile(`(\d+)-(\d+) (\w): (\w+)`)?
g := re.groups("1-3 a: abcde")                   // Some(["1-3 a: abcde" "1" "3" "a" "abcde"])
nums := regexp.mustCompile(`\d+`).findAll(text)  // every match, left to right
date := regexp.mustCompile(`(?P<year>\d{4})-(?P<month>\d\d)`)
println(date.replace("2026-11", "${month}/${year}"), date.named("on 2026-11"))
title := regexp.mustCompile(`\b\w`).replaceFunc(s, func(m string) string { return strings.upper(m) })
```

| Syntax | Meaning |
|--------|---------|
| `.` | any character but `\n` (with `(?s)` also `\n`) |
| `[abc]` `[a-z]` `[^0-9]` `[[:alpha:]]` | one of the characters; `^` first: none of them |
| `\d \w \s` (`\D \W \S`) | a digit, word character, white space (not): ASCII, as in Go |
| `\pL \p{Lu} \p{Ll} \pN \pP` | a letter, upper case, lower case letter (in any script), digit (`0`..`9`), punctuation |
| `^ $` | the start and end of the text (with `(?m)`: of every line); `\A \z` always of the text |
| `\b \B` | a word boundary, not a word boundary |
| `(x)` `(?:x)` `(?P<name>x)` | a group, a group without capture, a named group (also `(?<name>x)`) |
| `x\|y` | x or y (x is preferred) |
| `x* x+ x? x{n} x{n,} x{n,m}` | repetition, as often as possible; with `?` after it (`x*?`) as rarely as possible |
| `(?i) (?s) (?m)`, `(?i:x)` | flags: case does not matter, `.` matches `\n`, `^ $` per line |
| `\n \t \x41 \x{263A} \.` | escapes; a `\` before punctuation makes it an ordinary character |

`groups` gives the match and its groups (`""` for a group that took no part), `groupsAll` those of every match,
`named` the named groups as a map. In `replace`, `$1` or `${1}` is a group, `${name}` a named group, `$0` the whole
match and `$$` a dollar sign. Matches do not overlap; positions count in characters. A wrong pattern is an error with
its place: ``regexp: missing ) at position 4 in `(a|b` ``.

The module is written in cgr (`internal/std/lib/regexp.cgr`). Matching takes time linear in the length of the text: the
pattern becomes a small program that runs every possibility side by side (a Pike VM), so there is no exponential
backtracking, with the same leftmost-first results as Go and Perl.

{{api:regexp}}
