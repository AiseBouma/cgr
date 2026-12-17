// Command gobody loads a program as cgrc does and prints the trace of the checker (internal/check) on the bodies of its
// functions and its constants: the type of every expression and the errors (see check.BodyDump), in the text form that
// bodydump.cgr prints for the checker written in cgr. The two are compared to check the port (see ../compare-body.sh).
//
//	go run ./selfhost/gobody main.cgr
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
		fmt.Fprintln(os.Stderr, "usage: gobody main.cgr")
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
	fmt.Print(check.BodyDump(mods))
}
