# template {#mod-template}

Text with holes, filled in from data: generated code, HTML pages, mails, reports. The syntax is a part of Go's
`text/template`:

```cgr
t := template.parse("Dear {{.name}},\n{{range .orders}}- {{.item}}: {{.price}}\n{{else}}no orders\n{{end}}")?
s := t.render(json.toValue(customer))?
println(template.render("{{.a | upper}}", json.parse("{\"a\": \"x\"}")?)?)    // in one go
```

| Action | Meaning |
|--------|---------|
| `{{.}}`, `{{.name}}`, `{{.user.email}}`, `{{.items.0}}` | the data, a field, an element (counted from 0); missing: nothing |
| `{{$}}`, `{{$.title}}` | the data the template started with (inside `range` and `with`) |
| `{{if .x}} ... {{else if .y}} ... {{else}} ... {{end}}` | `false`, `0`, `""`, JSON `null`, `[]` and `{}` count as false |
| `{{range .items}} ... {{else}} ... {{end}}` | for each element (objects: each value, by sorted key); `$index`, `$key`; `else` when empty |
| `{{with .user}} ... {{else}} ... {{end}}` | `.` becomes `.user` when that is not false |
| `{{define "row"}} ... {{end}}`, `{{template "row" .x}}` | a part of its own, used with a value |
| `{{len .x}}`, `{{upper .s}}`, `{{lower .s}}`, `{{json .x}}`, `{{join .tags ", "}}` | functions |
| `{{eq .a "x"}}`, `{{ne .a .b}}`, `{{not .x}}`, `{{and .a .b}}`, `{{or .a "default"}}` | comparisons and logic |
| `{{.name \| upper}}` | a pipe: the value becomes the last argument of the function |
| `{{/* comment */}}`, `{{- ...}}`, `{{... -}}` | a comment; remove the white space before or after |

* The data is a `json.Value`: cgr has no reflection, and `json.toValue(x)` turns any value (structs, arrays, maps,
  `Option`) into one. A string is written as it is, a number and arrays and objects as JSON, a JSON `null` (such as `None`) as nothing.
* `parseHTML` escapes `& < > " '` in everything the actions write, except what goes through `raw`.
* Errors (when parsing and when filling in) name the line: `template: line 3: {{end}} is missing`.

{{api:template}}
