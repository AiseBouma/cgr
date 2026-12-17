# embed {#mod-embed}

Files that become part of the program when it is compiled, so the executable needs nothing next to it:

```cgr
logo := embed.file("logo.png")          // []byte
help := embed.text("help.txt")          // string (the file must be UTF-8)
site := embed.dir("frontend")           // map<string, []byte>: "index.html", "css/app.css", ...
```

The path is a string constant, relative to the directory of the source file that contains the call. `embed.dir`
takes every file below the directory (names with `/`, sorted), except names that start with a dot. The compiler reads
the files when the program is compiled: a missing one is a compile error, and a changed file needs a new build. Every
call gives a new copy of the data.

{{api:embed}}
