package std

import (
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var placeholderRe = regexp.MustCompile(`\{[a-zA-Z]+\}`)

func placeholders(s string) string {
	p := placeholderRe.FindAllString(s, -1)
	sort.Strings(p)
	return strings.Join(p, " ")
}

// English is the default and the fallback: it must exist and contain every id. Every other language may only use ids
// that English has, with the same placeholders.
func TestTables(t *testing.T) {
	var en *Table
	for _, tb := range Tables() {
		if tb.Lang == "en" {
			en = tb
		}
	}
	if en == nil {
		t.Fatal("no English table")
	}
	for _, tb := range Tables() {
		if len(tb.Texts) == 0 {
			t.Errorf("%s: empty table", tb.Lang)
		}
		for id, txt := range tb.Texts {
			e, ok := en.Texts[id]
			if !ok {
				t.Errorf("%s: id %q does not exist in en", tb.Lang, id)
				continue
			}
			if placeholders(e) != placeholders(txt) {
				t.Errorf("%s: id %q has placeholders [%s], en has [%s]", tb.Lang, id, placeholders(txt), placeholders(e))
			}
		}
	}
}

// Every id the standard library asks for with text.get("...") or text.format("...", ...) exists in English. Ids that
// are put together at run time (like "time.month." + n) are checked through their prefix.
func TestLibraryIDs(t *testing.T) {
	var en *Table
	for _, tb := range Tables() {
		if tb.Lang == "en" {
			en = tb
		}
	}
	use := regexp.MustCompile(`text\.(?:get|format)\("([^"]+)"`)
	n := 0
	fs.WalkDir(lib, "lib", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		src, _ := fs.ReadFile(lib, path)
		for _, m := range use.FindAllStringSubmatch(string(src), -1) {
			id := m[1]
			n++
			if strings.HasSuffix(id, ".") {
				found := false
				for k := range en.Texts {
					found = found || strings.HasPrefix(k, id)
				}
				if !found {
					t.Errorf("%s: no id starting with %q in en", path, id)
				}
			} else if _, ok := en.Texts[id]; !ok {
				t.Errorf("%s: id %q does not exist in en", path, id)
			}
		}
		return nil
	})
	if n == 0 {
		t.Fatal("no text ids found in the standard library")
	}
}

// The module text must get its generated tables: the marker must be found (it was not when Git checked the library
// out with CRLF line endings on Windows, and every program using text failed with "unknown function 'lookup'").
func TestTextTables(t *testing.T) {
	b, ok := Read("text")
	if !ok {
		t.Fatal("no module text")
	}
	src := string(b)
	for _, f := range []string{"func codes()", "func lookup(", "func progLookup(", "func progIndex("} {
		if !strings.Contains(src, f) {
			t.Errorf("module text has no %s", f)
		}
	}
	if strings.Contains(src, "// TABLES") {
		t.Error("the marker // TABLES was not replaced")
	}
	crlf := fillTables(strings.ReplaceAll("package text\n\n// TABLES\n", "\n", "\r\n"), nil)
	if strings.Contains(crlf, "// TABLES") || !strings.Contains(crlf, "func lookup(") {
		t.Errorf("the marker was not replaced in a source with CRLF line endings:\n%s", crlf)
	}
}
