package check

import (
	"fmt"
	"unicode"

	"cgr/internal/ast"
	"cgr/internal/diag"
)

// ---------- Translating the strings of a program ----------
//
// The programmer writes strings as they suit him. A program can have translation tables (translations/<lang>.txt,
// read by load into the main module): "source" = "translation". Every string literal of the program that is text
// (see below) and that has a translation in some table is replaced by a call of text.literal(i, s), which gives the
// translation in the current language, or s itself. A literal without any translation costs nothing.
//
// A literal is NOT translated when it is used as data, because then translating would change what the program does:
//   - an operand of a comparison (==, !=, <, <=, >, >=) and a case value of a switch;
//   - a map key (m[k], a key in a map literal, m.get/has/set/delete);
//   - an argument of a function or method of the standard library (strings.split(s, ","), t.format("dd-MM-yyyy"),
//     text.get(id), ...), except the first argument of text.fill;
//   - the receiver of a method ("abc".len()) and the operand of []byte(s) / []char(s);
//   - the value of a constant;
//   - a string without letters (", ", "\n", "-->");
//   - a string between backquotes (`...`): the programmer's own way to say "this is data";
//   - a string in the standard library itself.

// textState holds what the checker collects about the strings of the program.
type textState struct {
	main    *ast.Module
	index   map[string]int      // source string -> number (ast.TranslationKeys)
	seen    map[string]bool     // translatable literals (TextLits)
	data    map[string]diag.Pos // literals used as data: the first place
	consts  map[string]bool     // strings in the value of a constant
	literal *ast.FuncDecl       // text.literal
}

func (c *checker) initText(main *ast.Module) {
	c.text = &textState{main: main, index: map[string]int{}, seen: map[string]bool{}, data: map[string]diag.Pos{},
		consts: map[string]bool{}}
	for i, k := range ast.TranslationKeys(main.Translations) {
		c.text.index[k] = i
	}
	if m := c.std["text"]; m != nil {
		c.text.literal = scopeOf(m).funcs["literal"]
	}
}

// markData marks e as data if it is a string literal: it will not be translated.
func markData(es ...ast.Expr) {
	for _, e := range es {
		if s, ok := e.(*ast.StringLit); ok {
			s.Data = true
		}
	}
}

func hasLetter(b []byte) bool {
	for _, r := range string(b) {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// textLit is called for every string literal the checker sees.
func (c *checker) textLit(e *ast.StringLit) {
	t := c.text
	if t == nil || c.mod.Std || e.Fixed || !hasLetter(e.Value) {
		return
	}
	s := string(e.Value)
	if c.inConst { // not translated, but a table may have it for text.translate(constant): no warning
		t.consts[s] = true
		return
	}
	if e.Data {
		if _, ok := t.data[s]; !ok {
			t.data[s] = e.Pos
		}
		return
	}
	if !t.seen[s] {
		t.seen[s] = true
		t.main.TextLits = append(t.main.TextLits, ast.TextLit{Source: s, Pos: e.Pos})
	}
	if i, ok := t.index[s]; ok && t.literal != nil && c.fn != nil {
		e.Translate, e.TrIndex = t.literal, i
		c.fn.Calls = append(c.fn.Calls, t.literal)
	}
}

// textWarnings: translations whose source string is not translated anywhere in the program (a typo, a string that was
// changed or removed, or one that is only used as data).
func (c *checker) textWarnings() {
	t := c.text
	warned := map[string]bool{}
	for _, tr := range t.main.Translations {
		_, isData := t.data[tr.Source]
		switch {
		case t.seen[tr.Source] && isData:
			// the same string as text and as data: x := "yes" is translated, x == "yes" is not
			if !warned[tr.Source] {
				warned[tr.Source] = true
				var at diag.Pos
				for _, l := range t.main.TextLits {
					if l.Source == tr.Source {
						at = l.Pos
					}
				}
				t.main.Warnings = append(t.main.Warnings, fmt.Sprintf("%s: warning: %q is translated here (%s), but at %s it is "+
					"used as data and stays untranslated; write it between backquotes (`...`) where it is data, then it is never translated",
					at, tr.Source, tr.Pos, t.data[tr.Source]))
			}
		case t.seen[tr.Source], t.consts[tr.Source]:
		case isData:
			t.main.TableWarnings = append(t.main.TableWarnings, fmt.Sprintf("%s: warning: %q is only used as data in the program "+
				"(compared, a case value, a map key, an argument of the standard library, ...), so it is not translated", tr.Pos, tr.Source))
		default:
			t.main.TableWarnings = append(t.main.TableWarnings, fmt.Sprintf("%s: warning: %q does not occur as translatable text in the program "+
				"(strings between backquotes are never translated; text.translate can still use it)", tr.Pos, tr.Source))
		}
	}
	// Missing translations, per language that has a table. English is the language the program is written in and the
	// fallback, so its table only holds what must differ from the source ("string(rope)" = "string"): not reported.
	has := map[[2]string]bool{}
	for _, tr := range t.main.Translations {
		has[[2]string{tr.Lang, tr.Source}] = true
	}
	for _, lang := range t.main.TableLangs {
		if lang == "en" {
			continue
		}
		for _, l := range t.main.TextLits {
			if !has[[2]string{lang, l.Source}] {
				t.main.TableWarnings = append(t.main.TableWarnings, fmt.Sprintf("%s: warning: %q has no translation into %s", l.Pos, l.Source, lang))
			}
		}
	}
}
