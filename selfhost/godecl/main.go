// Command godecl loads a program as cgrc does and prints what the declaring phases of the checker (internal/check)
// make of it, followed by the errors, in the text form that decldump.cgr prints for the checker written in cgr: the
// two are compared to check the port (see ../compare-decl.sh).
//
//	go run ./selfhost/godecl main.cgr
package main

import (
	"fmt"
	"os"

	"cgr/internal/check"
	"cgr/internal/diag"
	"cgr/internal/load"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: godecl main.cgr")
		os.Exit(2)
	}
	mods, err := load.Program(os.Args[1])
	if err != nil {
		if l, ok := err.(*diag.List); ok {
			for _, e := range l.Errs {
				fmt.Printf("error: %s\n", e)
			}
			if l.TooMany {
				fmt.Println("error: too many errors")
			}
		} else {
			fmt.Printf("error: %s\n", err)
		}
		return
	}
	fmt.Print(check.DeclDump(mods))
}
