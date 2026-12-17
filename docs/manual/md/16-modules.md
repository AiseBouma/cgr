# Modules and visibility {#modules}

Every source file is a **module** with its own namespace (or a folder of files is one: see below). The main file holds `main`; other files are imported with a
path from the directory of the main file, without `.cgr`:

```cgr
import "geometry/shape"         // geometry/shape.cgr
import m "math"                 // an alias of your own (also for the standard library)

func main() {
	c := shape.Circle{r: 2}     // a type from a module
	println(c.area())           // its methods come with it
	println(shape.square(3).area(), m.sqrt(2.0))
}
```

* The module name is the last part of the path. With `import name "path"` you choose another name; that is needed when
  two imports have the same last part or the last part is not a valid name.
* Imports come first in a file. Modules may not import each other in a cycle; the error message shows the cycle.
* Names from a module are used as `module.name`: `shape.area(x)`, `var c shape.Circle`, `[]shape.Circle`,
  `shape.MAX`. Inside a module its own names are used without prefix. Two modules may declare the same name.
* **Visibility**: everything at the top level is public, unless it is declared `private` (`private func`,
  `private type`, `private const`, also on methods). Fields of a public struct are public.
* Methods can only be declared on structs of the same module (which may be several files: see below).
* The **standard library** modules (all of them: see [the overview](#stdlib)) are always available without import.
  Their names are taken: your own top-level
  declarations and imports cannot use them, and a file next to the main program cannot be called `strings.cgr` (a
  module in a subdirectory can, imported under another name: `import t "util/strings"`). A local variable may hide a
  module name within its scope.
* The whole program becomes one C file with only the functions reachable from `main`.

## Modules of several files {#folder-modules}

When there is no file `shapes.cgr` but a folder `shapes/` with `.cgr` files, `import "shapes"` makes all files of the
folder (except the `_test.cgr` files) one module:

```
main.cgr            import "shapes"
shapes/shape.cgr    type Shape interface { ... }, private func square(x float) float
shapes/circle.cgr   type Circle struct { r float }, func (c Circle) area() float { return 3.0 * square(c.r) }
shapes/rect.cgr     type Rect ..., and also func (c Circle) diameter() float
```

* The files share one namespace: a file uses what another declares, also `private` names, and may add **methods** to
  the structs of another file of the module.
* The imports of one file count for every file of the module.
* A file and a folder with the same name (`shapes.cgr` and `shapes/`) is an error, and so is importing one file of a
  folder module on its own (`import "shapes/circle"` next to `import "shapes"`).
* `cgrc test` counts a test file in such a folder to the whole module (when there is no `x.cgr` next to
  `x_test.cgr`, or when the program imports the folder); `cgrc doc shapes` shows the whole module.
* Modules of one file work as before, also in a subfolder: `import "util/fmtx"` is `util/fmtx.cgr`.

See `examples/folders`. cgr GUI Designer uses this: the generated `gui/gui.cgr` and your `gui/handlers.cgr` form the
module `gui`, so your handlers are methods of the generated type.

Errors and panics in a module name its file: `panic: division by zero (lib/calc.cgr line 2)`.

## Packages: modules of other projects {#packages}

A **package** is a git repository with cgr modules. A project lists the packages it uses in `cgr.mod`, next to its
main file (or in a directory above it), and `cgrc get` keeps it up to date:

```text
cgrc get github.com/ann/geom             add a package: its newest version tag
cgrc get github.com/ann/geom@v1.2.0      a version (a tag), a branch (@main) or a commit (@3f2a9c1)
cgrc get -u                              every package to its newest version
cgrc get github.com/ann/geom@none        remove it
cgrc get                                 fetch everything cgr.mod needs
```

An import path whose first part contains a dot is a module of a package: `"github.com/ann/geom/shape"` is
`shape.cgr` in the repository `github.com/ann/geom`, and `"github.com/ann/geom"` alone is its file `geom.cgr`. Inside
a package, the files import each other with paths without a dot, from the root of the package.

```cgr
import "github.com/ann/geom"
import "github.com/ann/geom/shape"

func main() {
	println(shape.area(geom.Point{x: 3, y: 4}))
}
```

`cgr.mod` has one line per package, and may say how this project itself is called, for which version of the language
it is written, and where a package comes from while you work on it:

```text
module example.com/notes
cgr 0.9
require github.com/ann/geom v1.2.0
replace github.com/ann/geom => ../geom
```

* A **version** is a tag like `v1.2.0`, or `v0.0.0-` and the first 12 hex digits of a commit without a tag.
* A package can need other packages (its own `cgr.mod`). Of every package the **highest version** that anything needs
  is used (minimal version selection, as in Go).
* `cgr.sum` records the commit and a hash of the files of every package. Keep it with `cgr.mod`: a build on another
  computer then gets exactly the same code, and a tag that was moved or files that changed are an error (`cgrc get
  path@version` accepts the new state).
* Packages are fetched with git from `https://<path>` (so git's settings apply: credentials, `url.<base>.insteadOf`),
  into the cache (`CGR_CACHE`, or `cgr/pkg` in the cache directory of the system). `cgrc`, `cgrc test` and `cgrc app`
  fetch what is missing by themselves; the editor does not, and says `run cgrc get`.
* `replace` gives a package a directory (relative to `cgr.mod`) or another git URL.
* `cgr 0.9` is the version of the language the project is written for (`cgrc get` writes it in a new `cgr.mod`;
  `cgrc version` shows the version this `cgrc` knows). See [Compatibility](#compatibility).

## Compatibility {#compatibility}

Until version 1.0 the language may still change; every change that can break code is in the changelog. Each module is
compiled with the rules of the version its project (or package) asks for in `cgr.mod`, so a change that would break
existing code, such as a new keyword or [reserved word](#lexical), applies only to modules of the version that brought
it, or later. A package written for an older version keeps compiling as it did, next to code of the current version.

* Without a `cgr.mod`, or without a `cgr` line in it, a module counts as the current version.
* A project or package that asks for a newer version than `cgrc` knows is an error that says to update `cgrc`.
* The standard library is always of the current version.

From version 1.0 on, cgr will promise what Go promises with Go 1: a program written for 1.x keeps compiling and works
the same with every later 1.y, apart from fixes of security problems and of mistakes in the language description.


