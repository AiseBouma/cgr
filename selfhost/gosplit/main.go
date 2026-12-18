// Command gosplit reads the C that the code generator writes for a program (gocgen's output, before LineDirectives)
// and prints what cgrc makes of it to build it: the C with #line directives, the build settings of its extern blocks
// and libraries, and the parts of a build in parts (codegen.Split). csplit.cgr prints the same with the port; the two
// are compared to check it (see ../compare-split.sh).
//
//	go run ./selfhost/gosplit raw.c
package main

import (
	"fmt"
	"os"
	"strings"

	"cgr/internal/codegen"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gosplit raw.c")
		os.Exit(2)
	}
	b, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	raw := string(b)
	csrc := codegen.LineDirectives(raw, "/work/prog.c")
	fmt.Print("=== lines\n", csrc)
	f := codegen.ForeignBuild(csrc)
	fmt.Printf("=== foreign\nlibs %s\ncflags %s\nlinks %s\nsources %s\nhashes %s\n", strings.Join(f.Libs, "|"),
		strings.Join(f.CFlags, "|"), strings.Join(f.Links, "|"), strings.Join(f.Sources, "|"), strings.Join(f.Hashes, "|"))
	fmt.Printf("linux %s\nwindows %s\nsqlite %t\n", strings.Join(codegen.LibsFor(csrc, false), " "),
		strings.Join(codegen.LibsFor(csrc, true), " "), codegen.UsesSQLite(csrc))
	for _, u := range codegen.Split(raw, func(name string) string { return "/work/" + name + ".c" }) {
		fmt.Printf("=== unit %s\n%s", u.Name, u.Src)
	}
}
