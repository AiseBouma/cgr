// Package lang: the version of the cgr language that this compiler implements, the version a module asks for (the
// line `cgr 0.9` in cgr.mod), and the words that are reserved for later versions.
//
// Compatibility. Until 1.0 the language may still change; every change that breaks code is in the changelog. A module
// says in cgr.mod which version it was written for. A change that would break existing code (a new keyword, another
// meaning) applies only to modules of the version that introduced it or later (see Since), so that a module keeps
// compiling as it did. A module without a version (no cgr.mod, or no cgr line in it) counts as the current version.
package lang

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is the version of the language that this cgrc implements.
const Version = "0.9"

// V is a language version: major.minor.
type V struct{ Major, Minor int }

// Current is Version as a V.
var Current = MustParse(Version)

// Parse reads a version such as "0.9" or "1.2".
func Parse(s string) (V, error) {
	a, b, ok := strings.Cut(s, ".")
	x, err1 := strconv.Atoi(a)
	y, err2 := strconv.Atoi(b)
	if !ok || err1 != nil || err2 != nil || x < 0 || y < 0 || strings.ContainsAny(s, "+- ") {
		return V{}, fmt.Errorf("%q is not a language version (like %s)", s, Version)
	}
	return V{x, y}, nil
}

// MustParse is Parse for a version that is known to be valid.
func MustParse(s string) V {
	v, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return v
}

func (v V) String() string { return fmt.Sprintf("%d.%d", v.Major, v.Minor) }

// Less: is v older than w?
func (v V) Less(w V) bool { return v.Major < w.Major || v.Major == w.Major && v.Minor < w.Minor }

// AtLeast: is v the version w or later?
func (v V) AtLeast(w V) bool { return !v.Less(w) }

// Since says whether a module of version v gets a change that came with version since.
func Since(v V, since string) bool { return v.AtLeast(MustParse(since)) }

// Check: can this cgrc compile a module that asks for version v?
func Check(v V) error {
	if Current.Less(v) {
		return fmt.Errorf("written for cgr %s, and this cgrc knows cgr %s: update cgrc", v, Version)
	}
	return nil
}

// A reserved word cannot be a name (of a variable, function, type, field, ...), so that a later version of the
// language can use it without breaking programs. After a dot it can be used (x.try(), p.await), as a keyword can,
// and so it can be the name of a method (func (j Job) try() int), which is only ever used after a dot.
type Reserved struct {
	Since string // the language version from which it is reserved
	Hint  string // the message instead of the usual one: what to write instead (a keyword of other languages), or ""
}

// ReservedWords are the reserved words.
var ReservedWords = map[string]Reserved{
	"async":  {"0.9", ""},
	"await":  {"0.9", ""},
	"impl":   {"0.9", ""},
	"macro":  {"0.9", ""},
	"trait":  {"0.9", ""},
	"try":    {"0.9", ""},
	"unsafe": {"0.9", ""},
	"nil":    {"0.9", "cgr has no nil: use Option<T> and None for a value that may be absent"},
	"while":  {"0.9", "cgr has no while: write for condition { ... }"},
}

// ReservedIn gives the message for word as a name in a module of version v, or "" when it may be used.
func ReservedIn(word string, v V) string {
	r, ok := ReservedWords[word]
	if !ok || !Since(v, r.Since) {
		return ""
	}
	if r.Hint != "" {
		return r.Hint
	}
	return fmt.Sprintf("'%s' is reserved for a later version of cgr and cannot be a name; choose another name", word)
}
