# About this manual {#about}

{{logo:cgr-small.png}}

This is the programmer's manual of **cgr**, a statically typed programming language that compiles to C.

**The name.** cgr is pronounced "cigar" (hence the logo). It is called cgr because it is inspired by **C**, **G**o
and **R**ust: from C it takes its target and its speed (a program becomes one C file and a native executable), from
Go its syntax, its simplicity and its coroutines, and from Rust the safety without a garbage collector: no null
(`Option` and `Result`, the `?` operator), enums with data, and `switch` statements that must handle every case.

**cgr is meant for beginning and seasoned programmers alike.** It is *simple*: few concepts, with one way to do
most things, no null references, no undefined behaviour and no memory to free by hand, with error messages that say
what is wrong and where. And it is *complete*: the standard library and the tools cover what real programs need
(files, networking with HTTP and WebSockets, JSON, SQLite, encryption, templates, desktop apps with a GUI designer,
parallel workers, tests, formatting and an editor with errors while you type), so you do not outgrow it. A beginner
can start with Part I and the tour; an experienced programmer will find the precise rules in Part II and the
reference in Part III.

The manual assumes that you have written a few programs before, in any language. Readers who know a language of the
C family (Go, C, Java, C#, JavaScript) will find much that is familiar; the differences from Go are pointed out where
they matter.

The manual has four parts:

* **Part I, Getting started** explains what cgr is, how to build the compiler, and walks through a first program.
* **Part II, The language** describes the language itself: types, statements, functions, structs, error handling with
  `Option` and `Result`, enums, interfaces, generics, modules, coroutines and workers, and how memory is managed.
* **Part III, The standard library** describes every module that comes with the compiler, with a reference of its
  functions and types.
* **Part IV, Tools** covers the compiler's options, the editor support for Visual Studio Code and the language server,
  and the environment variables of the runtime.

The appendices list the keywords and reserved names, the most important differences from Go, and the current
limitations of the language.

**cgr GUI Designer**, the drag-and-drop designer for the GUI of cgr desktop apps, has a manual of its own: the
**cgr GUI Designer Manual** (`cgr-designer-manual.pdf`). This manual describes the module `webview` it builds on, and
gives an overview of the designer in [cgr GUI Designer](#designer).

**Conventions.** Code is set in a fixed-width font. A complete program starts with `func main()`; shorter fragments
show only the lines that matter and assume they are inside a function. In the descriptions of functions, `T`, `K` and
`V` stand for any type. "Panic" means that the program stops with an error message and exit code 2.
