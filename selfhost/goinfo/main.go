// Command goinfo loads a program as cgrc does, checks it with the information for an editor (check.CheckInfo), and
// prints the names it recorded, followed by the errors, in the text form that infodump.cgr prints for the checker
// written in cgr: the two are compared to check the port (see ../compare-info.sh).
//
//	go run ./selfhost/goinfo [-lib] main.cgr
package main

import (
	"fmt"
	"os"

	"cgr/internal/check"
	"cgr/internal/diag"
	"cgr/internal/load"
)

func main() {
	args := os.Args[1:]
	library := false
	if len(args) > 0 && args[0] == "-lib" {
		library, args = true, args[1:]
	}
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: goinfo [-lib] main.cgr")
		os.Exit(2)
	}
	mods, err := load.Program(args[0])
	if err != nil {
		printErr(err)
		return
	}
	var info check.Info
	_, err = check.CheckInfo(mods, library, &info)
	for _, r := range info.Refs {
		def := "-"
		if r.Def.Line > 0 {
			def = fmt.Sprintf("%s:%d:%d", r.Def.File, r.Def.Line, r.Def.Col)
		}
		fmt.Printf("%s:%d:%d %s %s %s %v %q\n", r.Pos.File, r.Pos.Line, r.Pos.Col, r.Name, r.Kind, def, r.IsDef, r.Detail)
	}
	if err != nil {
		printErr(err)
	}
}

func printErr(err error) {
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
}
