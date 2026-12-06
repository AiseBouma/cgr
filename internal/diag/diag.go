// Package diag holds the positions and error handling shared by all compiler phases.
package diag

import (
	"fmt"
	"strings"
)

// Pos is a place in the source code. File is the file name (empty for a program without a file, as in tests).
type Pos struct {
	File      string
	Line, Col int
}

func (p Pos) String() string {
	if p.File != "" {
		return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Col)
	}
	return fmt.Sprintf("%d:%d", p.Line, p.Col)
}

type Error struct {
	Pos Pos
	Msg string
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Pos, e.Msg) }

func Errorf(pos Pos, format string, args ...any) *Error {
	return &Error{Pos: pos, Msg: fmt.Sprintf(format, args...)}
}

// Recover turns an *Error panic into an ordinary error. Usage: defer diag.Recover(&err)
func Recover(err *error) {
	if r := recover(); r != nil {
		if e, ok := r.(*Error); ok {
			*err = e
			return
		}
		panic(r)
	}
}

// MaxErrors: the compiler goes on after an error, to report more at once, and stops after this many.
const MaxErrors = 12

// List collects the errors of a compilation (in the order they are found, without duplicates). As an error it gives
// one line per error.
type List struct {
	Errs    []*Error
	TooMany bool // there were more than MaxErrors
}

// TooMany is panicked by Add when the list is full: the phase that collects stops at once.
type TooMany struct{}

// Add records e; with more than MaxErrors errors it panics with TooMany.
func (l *List) Add(e *Error) {
	for _, x := range l.Errs {
		if x.Pos == e.Pos && x.Msg == e.Msg {
			return
		}
	}
	if len(l.Errs) == MaxErrors {
		l.TooMany = true
		panic(TooMany{})
	}
	l.Errs = append(l.Errs, e)
}

// Err returns the list as an error, or nil if it is empty.
func (l *List) Err() error {
	if len(l.Errs) == 0 {
		return nil
	}
	return l
}

func (l *List) Error() string {
	var b strings.Builder
	for i, e := range l.Errs {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(e.Error())
	}
	if l.TooMany {
		fmt.Fprintf(&b, "\ntoo many errors (stopped after %d)", MaxErrors)
	}
	return b.String()
}

// Collect runs f, records an *Error it panics with in l, and lets TooMany through. It reports whether f went well.
func (l *List) Collect(f func()) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			e, isErr := r.(*Error)
			if !isErr {
				panic(r)
			}
			l.Add(e)
			ok = false
		}
	}()
	f()
	return true
}

// RecoverList is Recover for a phase that collects errors in l: an *Error is added, and the list (if not empty) is
// the result. Usage: defer diag.RecoverList(&l, &err)
func RecoverList(l *List, err *error) {
	if r := recover(); r != nil {
		switch e := r.(type) {
		case *Error:
			func() {
				defer func() {
					if r := recover(); r != nil {
						if _, ok := r.(TooMany); !ok {
							panic(r)
						}
					}
				}()
				l.Add(e)
			}()
		case TooMany:
		default:
			panic(r)
		}
	}
	if *err == nil {
		*err = l.Err()
	}
}
