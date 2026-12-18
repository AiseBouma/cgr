// Command gocgen loads and checks a program as cgrc does and prints the C that the code generator (internal/codegen)
// writes for it, before LineDirectives (with the markers of the sections and functions). cgen.cgr prints the same for
// the code generator written in cgr; the two are compared to check the port (see ../compare-c.sh).
//
//	go run ./selfhost/gocgen main.cgr
package main

import (
	"fmt"
	"os"

	"cgr/internal/check"
	"cgr/internal/codegen"
	"cgr/internal/diag"
	"cgr/internal/load"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gocgen main.cgr")
		os.Exit(2)
	}
	mods, err := load.Program(os.Args[1])
	if err == nil {
		var all = mods
		all, err = check.Check(mods)
		if err == nil {
			fmt.Print(codegen.Generate(all))
			return
		}
	}
	if l, ok := err.(*diag.List); ok {
		for _, e := range l.Errs {
			fmt.Printf("error: %s\n", e)
		}
	} else {
		fmt.Printf("error: %s\n", err)
	}
}
