// Command gen writes the vectors of the tests of the standard library (tests/std): results computed by Go's own
// packages (fmt, strconv, strings, regexp, encoding/json, encoding/base64, encoding/csv, net/url, path), with
// positions converted to characters where cgr counts in characters. Run it from tests/std: go run ./gen
package main

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"hash/fnv"
	"math"
	"math/big"
	"math/rand"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"text/template"
	"time"
	"unicode/utf8"
)

var r = rand.New(rand.NewSource(2))

// lit writes s as a cgr string literal.
func lit(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, c := range s {
		switch {
		case c == '"':
			b.WriteString(`\"`)
		case c == '\\':
			b.WriteString(`\\`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\t':
			b.WriteString(`\t`)
		case c == '\r':
			b.WriteString(`\r`)
		case c < 32 || c == 127 || c == utf8.RuneError || (c >= 0x80 && c < 0xA0):
			fmt.Fprintf(&b, `\u{%X}`, c)
		default:
			b.WriteRune(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func charLit(c rune) string {
	switch {
	case c == '\'':
		return `'\''`
	case c == '\\':
		return `'\\'`
	case c < 32 || c > 126:
		return fmt.Sprintf(`'\u{%X}'`, c)
	}
	return "'" + string(c) + "'"
}

func intLit(n int64) string {
	if n == math.MinInt64 {
		return "math.MIN_INT"
	}
	if n < 0 {
		return fmt.Sprintf("(%d)", n)
	}
	return fmt.Sprint(n)
}

func floatLit(f float64) string {
	s := strconv.FormatFloat(f, 'g', 17, 64)
	if !strings.ContainsAny(s, ".e") {
		s += ".0"
	}
	if f < 0 {
		return "(" + s + ")"
	}
	return s
}

// ---------- fmt ----------

var flagSets = []string{"", "-", "+", " ", "0", "#", "-+", "+0", "#0", " 0", "-#"}
var widths = []string{"", "", "1", "4", "9", "15"}
var precs = []string{"", "", ".0", ".1", ".3", ".8"}

// format makes a format with random flags, width and precision. (Not %#v: that is Go syntax, which cgr does not have.)
func format(verbs string) string {
	verb := verbs[r.Intn(len(verbs))]
	flags := flagSets[r.Intn(len(flagSets))]
	if verb == 'v' {
		flags = strings.ReplaceAll(flags, "#", "")
	}
	return "%" + flags + widths[r.Intn(len(widths))] + precs[r.Intn(len(precs))] + string(verb)
}

func randInt() int64 {
	e := []int64{0, 1, -1, 7, 42, -42, 255, 256, 65, 0x263A, 0x1F600, 1 << 31, math.MaxInt64, math.MinInt64, -1234567}
	if r.Intn(2) == 0 {
		return e[r.Intn(len(e))]
	}
	return r.Int63n(2000000) - 1000000
}

func randFloat() float64 {
	e := []float64{0, 1, -1, 0.5, 2.5, -2.5, 0.1, 1e6, 1e21, 1e20, 1e-5, 1e-7, 123456.789, 3.141592653589793, -0.0001234,
		1.5e300, 5e-324, 999.9999, 0.05, 0.15, 0.25, 0.35, 1234567890123}
	if r.Intn(2) == 0 {
		return e[r.Intn(len(e))]
	}
	return (r.Float64() - 0.5) * math.Pow(10, float64(r.Intn(20)-8))
}

var sampleStrings = []string{"", "a", "hello", "héllo wörld", "日本語", "😀x", "tab\there", "quote\"s", "back\\slash", "new\nline",
	"\x01ctl", "ünïcödé text", "a b c"}
var sampleChars = []rune{'a', 'Z', '0', ' ', 'é', '€', '😀', '日', '\n', '\'', '"', '\\', 0x1, 0x7f, 0xa0}

func fmtCases() []string {
	var out []string
	add := func(format string, argLit string, want string) {
		out = append(out, fmt.Sprintf("\tcheck(fmt.sprintf(%s, %s), %s, %s)", lit(format), argLit, lit(want), lit(format+" "+argLit)))
	}
	for i := 0; i < 700; i++ {
		f := format("dbOoxXv")
		n := randInt()
		add(f, intLit(n), fmt.Sprintf(f, n))
	}
	for i := 0; i < 150; i++ { // integers as characters
		f := format("cqU")
		n := []int64{65, 0x263A, 0x1F600, 233, 10, 0x7f, 39}[r.Intn(7)]
		add(f, intLit(n), fmt.Sprintf(f, rune(n)))
	}
	for i := 0; i < 300; i++ {
		f := format("cqUdvx")
		c := sampleChars[r.Intn(len(sampleChars))]
		want := ""
		if f[len(f)-1] == 'v' { // cgr: %v of a char is the character
			want = fmt.Sprintf(f[:len(f)-1]+"c", c)
		} else {
			want = fmt.Sprintf(f, c)
		}
		add(f, charLit(c), want)
	}
	for i := 0; i < 800; i++ {
		f := format("feEgGv")
		x := randFloat()
		add(f, floatLit(x), fmt.Sprintf(f, x))
	}
	for i := 0; i < 400; i++ {
		f := format("sqxXv")
		s := sampleStrings[r.Intn(len(sampleStrings))]
		add(f, lit(s), fmt.Sprintf(f, s))
	}
	for i := 0; i < 100; i++ {
		f := format("sqxX")
		s := sampleStrings[r.Intn(len(sampleStrings))]
		add(f, "[]byte("+lit(s)+")", fmt.Sprintf(f, []byte(s)))
	}
	for i := 0; i < 60; i++ {
		f := format("tv")
		b := r.Intn(2) == 0
		add(f, fmt.Sprint(b), fmt.Sprintf(f, b))
	}
	// arrays: the flags apply to every element
	for i := 0; i < 80; i++ {
		f := format("vdx")
		xs := []int64{randInt(), randInt(), 3}
		add(f, fmt.Sprintf("[]int{%s, %s, %s}", intLit(xs[0]), intLit(xs[1]), intLit(xs[2])), fmt.Sprintf(f, xs))
	}
	for i := 0; i < 60; i++ {
		f := format("vsq")
		xs := []string{sampleStrings[r.Intn(len(sampleStrings))], sampleStrings[r.Intn(len(sampleStrings))]}
		add(f, fmt.Sprintf("[]string{%s, %s}", lit(xs[0]), lit(xs[1])), fmt.Sprintf(f, xs))
	}
	// several verbs and text, %%, * and [n]
	for i := 0; i < 100; i++ {
		f1, f2 := format("dx"), format("sq")
		n := randInt()
		s := sampleStrings[r.Intn(len(sampleStrings))]
		f := "<" + f1 + "|" + f2 + "|%%>"
		out = append(out, fmt.Sprintf("\tcheck(fmt.sprintf(%s, %s, %s), %s, %s)", lit(f), intLit(n), lit(s), lit(fmt.Sprintf(f, n, s)), lit(f)))
	}
	for i := 0; i < 50; i++ {
		w := r.Intn(30) - 15
		p := r.Intn(8) // (a negative precision: Go writes %!(BADPREC), cgr takes it as none)
		x := randFloat()
		out = append(out, fmt.Sprintf("\tcheck(fmt.sprintf(\"%%*.*f|%%[1]*d\", %d, %d, %s), %s, \"* and [n]\")", w, p, floatLit(x),
			lit(fmt.Sprintf("%*.*f|%[1]*d", w, p, x))))
	}
	return out
}

func writeTest(file, header string, funcName string, lines []string) {
	var b strings.Builder
	b.WriteString(header)
	for k := 0; k*200 < len(lines); k++ {
		end := (k + 1) * 200
		if end > len(lines) {
			end = len(lines)
		}
		fmt.Fprintf(&b, "\nfunc test%s%d(t testing.T) {\n", funcName, k+1)
		b.WriteString("\tbad := 0\n\tcheck := func(got string, want string, what string) {\n\t\tif got != want && bad < 30 {\n\t\t\tt.errorf(\"%s: got %q, want %q\", what, got, want)\n\t\t\tbad++\n\t\t}\n\t}\n")
		b.WriteString(strings.Join(lines[k*200:end], "\n"))
		b.WriteString("\n}\n")
	}
	if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
		panic(err)
	}
}

// ---------- data files ----------

func save(name string, v any) {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile("testdata/"+name, b, 0o644); err != nil {
		panic(err)
	}
}

// chars converts a byte position in s to a character position.
func chars(s string, b int) int {
	if b < 0 {
		return b
	}
	return utf8.RuneCountInString(s[:b])
}

type ConvCase struct {
	In    string `json:"in"`
	Kind  string `json:"kind"` // atoi, atou, atof
	Ok    bool   `json:"ok"`
	Value string `json:"value"` // the value as Go writes it (%v), when ok
}

func convCases() []ConvCase {
	var out []ConvCase
	ints := []string{"0", "1", "-1", "+5", "42", "-0", "007", "9223372036854775807", "-9223372036854775808",
		"9223372036854775808", "-9223372036854775809", "18446744073709551615", "18446744073709551616", "", " 1", "1 ",
		"1_000", "0x10", "1e3", "12a", "--1", "+-1", "٣", "1.0", "99999999999999999999999"}
	for i := 0; i < 200; i++ {
		ints = append(ints, strconv.FormatInt(r.Int63()-r.Int63(), 10))
	}
	for _, s := range ints {
		n, err := strconv.ParseInt(s, 10, 64)
		out = append(out, ConvCase{s, "atoi", err == nil, fmt.Sprint(n)})
		u, err := strconv.ParseUint(strings.TrimPrefix(s, "+"), 10, 64) // (cgr's atou takes a + too)
		if strings.HasPrefix(s, "+-") || strings.HasPrefix(s, "++") {
			err = strconv.ErrSyntax
		}
		out = append(out, ConvCase{s, "atou", err == nil, fmt.Sprint(u)})
	}
	floats := []string{"0", "1", "-1", "0.1", ".5", "5.", "-.5", "1e10", "1E-10", "1e308", "1e309", "-1e309", "2e-308",
		"4.9e-324", "2e-324", "1e-400", "inf", "-Inf", "+INF", "infinity", "nan", "NaN", "", " 1", "1 ", "1_0", "0x1p-2",
		"1.7976931348623157e308", "1.7976931348623159e308", "0.30000000000000004", "123456789012345678901234567890",
		"2.2250738585072011e-308", "2.2250738585072012e-308", "1e", "e1", "1.2.3", "--1", "+.e1", "9007199254740993",
		"0.000000000000000000000000000000000000000000001", "100000000000000016777215", "1.0000000000000002",
		"3.14159265358979323846264338327950288"}
	for i := 0; i < 400; i++ {
		var s string
		switch r.Intn(4) {
		case 0:
			s = strconv.FormatFloat(math.Float64frombits(r.Uint64()), 'g', -1, 64)
		case 1:
			s = strconv.FormatFloat(r.NormFloat64()*math.Pow(10, float64(r.Intn(40)-20)), 'e', r.Intn(25), 64)
		case 2: // many digits
			var b strings.Builder
			for k := 0; k < 1+r.Intn(40); k++ {
				b.WriteByte(byte('0' + r.Intn(10)))
			}
			if r.Intn(2) == 0 {
				b.WriteString(".")
				for k := 0; k < r.Intn(40); k++ {
					b.WriteByte(byte('0' + r.Intn(10)))
				}
			}
			if r.Intn(2) == 0 {
				fmt.Fprintf(&b, "e%d", r.Intn(700)-350)
			}
			s = b.String()
		default:
			s = strconv.FormatFloat(float64(r.Int63n(1<<53))/float64(int64(1)<<r.Intn(60)), 'f', -1, 64)
		}
		floats = append(floats, s)
	}
	for _, s := range floats {
		f, err := strconv.ParseFloat(s, 64)
		ok := err == nil
		if ne, isNum := err.(*strconv.NumError); isNum && ne.Err == strconv.ErrRange {
			ok = false // out of range: an error in both
		}
		if strings.Contains(s, "_") || strings.HasPrefix(strings.ToLower(strings.TrimLeft(s, "+-")), "0x") {
			continue // (Go accepts underscores and hex floats only in some forms; not compared)
		}
		out = append(out, ConvCase{s, "atof", ok, strconv.FormatFloat(f, 'g', -1, 64)})
	}
	return out
}

type StrCase struct {
	F    string   `json:"f"`
	Args []string `json:"args"`
	N    int      `json:"n"`
	Want string   `json:"want"` // %q of the result list, or the result
}

var strSamples = []string{"", "a", "abc", "abcabc", "a,b,,c", " lead and trail  ", "\t tabs\t\n", "héllo wörld", "日本語の日本",
	"ÄÖÜ äöü ß", "Straße", "ΑΒΓ αβγ", "Привет мир", "x😀y😀z", "aaa", "a.b.c", "A-B_C d", "\u00a0nbsp\u00a0", "MiXeD CaSe",
	"one two  three\tfour\nfive", "ǅ title", "ﬁ ligature", "İstanbul", "ΣΑΣ σας"}

func strCases() []StrCase {
	var out []StrCase
	unq := func(s string) string {
		u, err := strconv.Unquote(`"` + s + `"`)
		if err != nil {
			return s
		}
		return u
	}
	subs := []string{"", "a", "b", "abc", ",", " ", "ö", "日本", "😀", "xyz", "aa", ".", "ß"}
	list := func(xs []string) string { return fmt.Sprintf("%q", xs) }
	for _, s0 := range strSamples {
		s := unq(s0)
		for _, sub := range subs {
			out = append(out, StrCase{"index", []string{s, sub}, 0, fmt.Sprint(chars(s, strings.Index(s, sub)))})
			out = append(out, StrCase{"lastIndex", []string{s, sub}, 0, fmt.Sprint(chars(s, strings.LastIndex(s, sub)))})
			out = append(out, StrCase{"contains", []string{s, sub}, 0, fmt.Sprint(strings.Contains(s, sub))})
			out = append(out, StrCase{"hasPrefix", []string{s, sub}, 0, fmt.Sprint(strings.HasPrefix(s, sub))})
			out = append(out, StrCase{"hasSuffix", []string{s, sub}, 0, fmt.Sprint(strings.HasSuffix(s, sub))})
			if sub != "" {
				out = append(out, StrCase{"count", []string{s, sub}, 0, fmt.Sprint(strings.Count(s, sub))})
				out = append(out, StrCase{"split", []string{s, sub}, 0, list(strings.Split(s, sub))})
				for _, n := range []int{1, 2, 3} {
					out = append(out, StrCase{"splitN", []string{s, sub}, n, list(strings.SplitN(s, sub, n))})
				}
				out = append(out, StrCase{"replace", []string{s, sub, "<>"}, 0, strings.ReplaceAll(s, sub, "<>")})
				out = append(out, StrCase{"trimPrefix", []string{s, sub}, 0, strings.TrimPrefix(s, sub)})
				out = append(out, StrCase{"trimSuffix", []string{s, sub}, 0, strings.TrimSuffix(s, sub)})
				out = append(out, StrCase{"trimChars", []string{s, sub}, 0, strings.Trim(s, sub)})
				if b, a, ok := strings.Cut(s, sub); ok {
					out = append(out, StrCase{"cut", []string{s, sub}, 0, list([]string{b, a})})
				} else {
					out = append(out, StrCase{"cut", []string{s, sub}, 0, "None"})
				}
			}
		}
		out = append(out, StrCase{"fields", []string{s}, 0, list(strings.Fields(s))})
		out = append(out, StrCase{"trim", []string{s}, 0, strings.TrimSpace(s)})
		out = append(out, StrCase{"trimLeft", []string{s}, 0, strings.TrimLeftFunc(s, func(c rune) bool {
			return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f' || c == 0x85 || c == 0xA0
		})})
		out = append(out, StrCase{"upper", []string{s}, 0, strings.ToUpper(s)})
		out = append(out, StrCase{"lower", []string{s}, 0, strings.ToLower(s)})
		out = append(out, StrCase{"repeat", []string{s}, 3, strings.Repeat(s, 3)})
		rs := []rune(s)
		for i, j := 0, len(rs)-1; i < j; i, j = i+1, j-1 {
			rs[i], rs[j] = rs[j], rs[i]
		}
		out = append(out, StrCase{"reverse", []string{s}, 0, string(rs)})
		out = append(out, StrCase{"lines", []string{s}, 0, list(linesOf(s))})
		for _, n := range []int{0, 3, 12} {
			out = append(out, StrCase{"padLeft", []string{s}, n, strings.Repeat("*", max(0, n-utf8.RuneCountInString(s))) + s})
		}
		out = append(out, StrCase{"equalFold", []string{s, strings.ToUpper(s)}, 0, fmt.Sprint(strings.EqualFold(s, strings.ToUpper(s)))})
	}
	return out
}

// linesOf: the lines of s, as strings.lines in cgr: \n or \r\n, without an empty last line.
func linesOf(s string) []string {
	if s == "" {
		return []string{}
	}
	ls := strings.Split(s, "\n")
	if ls[len(ls)-1] == "" {
		ls = ls[:len(ls)-1]
	}
	for i := range ls {
		ls[i] = strings.TrimSuffix(ls[i], "\r")
	}
	return ls
}

type ReCase struct {
	Pattern string     `json:"pattern"`
	Err     bool       `json:"err"`
	Input   string     `json:"input"`
	Find    *string    `json:"find"`
	Index   []int      `json:"index"` // in characters
	All     []string   `json:"all"`
	Groups  []string   `json:"groups"`
	Repl    string     `json:"repl"`
	Replace string     `json:"replace"`
	Split   []string   `json:"split"`
	GroupsA [][]string `json:"groupsAll"`
}

func reCases() []ReCase {
	patterns := []string{`a`, `a*`, `a+?`, `(a|ab)(c|bcd)(d*)`, `\d+`, `\w+`, `\s+`, `[a-c]+`, `[^a-c]+`, `^\w+`, `\w+$`,
		`(?m)^\w+$`, `(?i)héllo`, `(?s)a.b`, `a.b`, `\bwor`, `\Bor`, `x*`, `(\d+)-(\d+)`, `(?P<y>\d{4})-(?P<m>\d\d)`,
		`[[:alpha:]]+`, `[[:digit:][:space:]]+`, `\pL+`, `\p{Lu}`, `\PL+`, `.`, `^`, `$`, `\A.`, `.\z`,
		`(a)|(b)`, `(a)?(b)?`, `a{2,3}`, `a{2,}?`, `(?:ab)+`, `[\d\-]+`, `\.`, `\\`, `[]a]`, `[^]a]`, `(`, `a**`, `[z-a]`,
		`\x{263a}|\x41`, `日本`, `[日本]+`, `😀+`, `(?i)straße`, `(a*)*`, `(a|b)*c`, `^$`, `\d{0}`, `a|`, `|a`} // (not in cgr: scripts as \p{Greek}, the flag U)
	inputs := []string{"", "a", "aaa", "abcd", "abcbcd", "xabcdx", "hello world", "Héllo HÉLLO héllo", "a\nb\nc", "a\nb",
		"12-34 and 2026-11 and 5", "αβγ ABC def", "日本語 日本", "x😀😀y", "aab ab b ba", "  spaced   out ", "]a]b"}
	var out []ReCase
	unq := func(s string) string {
		u, _ := strconv.Unquote(`"` + s + `"`)
		return u
	}
	for _, p0 := range patterns {
		p := strings.ReplaceAll(p0, `\\`, `\`)
		re, err := regexp.Compile(p)
		if err != nil {
			out = append(out, ReCase{Pattern: p, Err: true})
			continue
		}
		for _, in0 := range inputs {
			in := unq(in0)
			c := ReCase{Pattern: p, Input: in}
			if loc := re.FindStringIndex(in); loc != nil {
				f := in[loc[0]:loc[1]]
				c.Find = &f
				c.Index = []int{chars(in, loc[0]), chars(in, loc[1])}
			}
			c.All = re.FindAllString(in, -1)
			if c.All == nil {
				c.All = []string{}
			}
			if g := re.FindStringSubmatch(in); g != nil {
				c.Groups = g
			}
			c.GroupsA = re.FindAllStringSubmatch(in, -1)
			if c.GroupsA == nil {
				c.GroupsA = [][]string{}
			}
			c.Repl = []string{"<$0>", "[$1]", "${1}x", "$$", "-", "${y}/${m}"}[r.Intn(6)]
			c.Replace = re.ReplaceAllString(in, c.Repl)
			c.Split = re.Split(in, -1)
			out = append(out, c)
		}
	}
	return out
}

type B64Case struct {
	Bytes []int  `json:"bytes"`
	Std   string `json:"std"`
	URL   string `json:"url"`
}

func b64Cases() ([]B64Case, []map[string]any) {
	var out []B64Case
	for n := 0; n < 70; n++ {
		b := make([]byte, n%20+n/20*37)
		r.Read(b)
		ints := make([]int, len(b))
		for i, x := range b {
			ints[i] = int(x)
		}
		out = append(out, B64Case{ints, base64.StdEncoding.EncodeToString(b), base64.RawURLEncoding.EncodeToString(b)}) // (encodeURL: without padding)
	}
	// decoding: what Go's StdEncoding (and RawStdEncoding without padding) accepts
	var dec []map[string]any
	for _, s := range []string{"", "YQ==", "YQ", "YWI=", "YWI", "YWJj", "Y", "YQ=", "YQ===", "Y Q==", "YQ==\n", "Y\nQ==",
		"!!!!", "YW=j", "YWJjZA==", "YWJjZA", "_-8=", "/+8=", "AAAA", "A===", "Zm9vYmFy", "Zm9vYmE="} {
		in := s
		if u, err := strconv.Unquote(`"` + s + `"`); err == nil {
			in = u
		}
		clean := strings.NewReplacer("\n", "", "\r", "").Replace(in)
		b, err := base64.StdEncoding.DecodeString(clean)
		if err != nil && !strings.HasSuffix(clean, "=") {
			b, err = base64.RawStdEncoding.DecodeString(clean)
		}
		ints := []int{}
		for _, x := range b {
			ints = append(ints, int(x))
		}
		dec = append(dec, map[string]any{"in": in, "ok": err == nil, "bytes": ints})
	}
	return out, dec
}

type CsvCase struct {
	Rows [][]string `json:"rows"`
	Text string     `json:"text"`
}

func csvCases() []CsvCase {
	cells := []string{"", "a", "b c", "x,y", "q\"uote", "line\nbreak", " lead", "trail ", "\"", ",", "é€😀", "a\r\nb", "#"}
	var out []CsvCase
	for i := 0; i < 80; i++ {
		var rows [][]string
		cols := 1 + r.Intn(4)
		for k := 0; k < 1+r.Intn(4); k++ {
			var row []string
			for c := 0; c < cols; c++ {
				v, _ := strconv.Unquote(`"` + cells[r.Intn(len(cells))] + `"`)
				row = append(row, v)
			}
			if len(row) == 1 && row[0] == "" {
				row[0] = "z" // (an empty line is skipped when reading)
			}
			rows = append(rows, row)
		}
		var b bytes.Buffer
		w := csv.NewWriter(&b)
		w.WriteAll(rows)
		out = append(out, CsvCase{rows, b.String()})
	}
	return out
}

type PathCase struct {
	F    string   `json:"f"`
	Args []string `json:"args"`
	Want string   `json:"want"`
}

func pathCases() []PathCase {
	ps := []string{"", ".", "..", "/", "//", "a", "a/", "/a", "a/b", "a//b", "a/./b", "a/../b", "../a", "../../a/b/..",
		"/../a", "a/b/c/../../..", "a/b.txt", "a/b.tar.gz", ".hidden", "a/.hidden", "a.b/c", "/a/b/", "x/y/z.", "é/日本.txt"}
	var out []PathCase
	for _, p := range ps {
		out = append(out, PathCase{"clean", []string{p}, path.Clean(p)})
		out = append(out, PathCase{"base", []string{p}, path.Base(p)})
		out = append(out, PathCase{"dir", []string{p}, path.Dir(p)})
		ext := path.Ext(p)
		if b := path.Base(p); strings.LastIndex(b, ".") == 0 {
			ext = "" // (cgr: .hidden has no extension)
		}
		out = append(out, PathCase{"ext", []string{p}, ext})
		out = append(out, PathCase{"isAbs", []string{p}, fmt.Sprint(path.IsAbs(p))})
		for _, q := range []string{"", "b", "/c", "../d", "e/"} {
			out = append(out, PathCase{"join", []string{p, q}, joinNonEmpty(p, q)})
		}
	}
	// ([!a-c]: cgr negates, as a shell does; Go does not)
	pats := []string{"*", "*.go", "a*b", "a?c", "[abc]x", "[a-c]*", "[^a]?", "\\*", "*/*", "a/*/c", "", "?", "*.*"}
	names := []string{"", "a", "abc", "a.go", "ab", "axb", "bx", "dx", "*", "a/b", "a/x/c", "a/b/c", "abbbb", "é", ".go"}
	for _, pt0 := range pats {
		pt, _ := strconv.Unquote(`"` + pt0 + `"`)
		for _, n := range names {
			ok, err := path.Match(pt, n)
			if err == nil {
				out = append(out, PathCase{"match", []string{pt, n}, fmt.Sprint(ok)})
			}
		}
	}
	return out
}

// joinNonEmpty is path.join in cgr: empty parts are left out, the result is cleaned ("" when all are empty).
func joinNonEmpty(a, b string) string {
	var ps []string
	for _, p := range []string{a, b} {
		if p != "" {
			ps = append(ps, p)
		}
	}
	if len(ps) == 0 {
		return ""
	}
	return path.Clean(strings.Join(ps, "/"))
}

type JsonCase struct {
	In    string `json:"in"`
	Valid bool   `json:"valid"`
	Canon string `json:"canon"` // keys sorted, strings as Go's %q, numbers as %v of the float64
}

func canon(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return fmt.Sprint(x)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case string:
		return strconv.Quote(x)
	case []any:
		parts := []string{}
		for _, e := range x {
			parts = append(parts, canon(e))
		}
		return "[" + strings.Join(parts, ",") + "]"
	case map[string]any:
		keys := []string{}
		for k := range x {
			keys = append(keys, k)
		}
		sortStrings(keys)
		parts := []string{}
		for _, k := range keys {
			parts = append(parts, strconv.Quote(k)+":"+canon(x[k]))
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	panic("?")
}

func sortStrings(a []string) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

func jsonCases() ([]JsonCase, []map[string]string) {
	docs := []string{`null`, `true`, `false`, `0`, `-0`, `1`, `-1`, `1.5`, `1e3`, `1E-3`, `-1.25e+2`, `0.1`, `123456789012345678901234567890`,
		`9007199254740993`, `1e400`, `-1e400`, `1e-400`, `""`, `"a"`, `"\u00e9"`, `"\ud83d\ude00"`, `"\ud83d"`, `"\udc00x"`,
		`"\n\t\r\b\f\/\\\""`, `"é😀"`, `[]`, `[1,2,3]`, `[[[]]]`, `{}`, `{"a":1}`, `{"b":2,"a":1}`, `{"a":1,"a":2}`,
		`{"a":{"b":[1,{"c":null}]}}`, ` [ 1 , 2 ] `, "\n{\"x\" :\t[true]}\r\n",
		// invalid
		``, ` `, `nul`, `True`, `01`, `-01`, `1.`, `.5`, `-`, `+1`, `1e`, `1e+`, `0x10`, `NaN`, `Infinity`, `[1,]`, `[,1]`, `{"a":1,}`,
		`{a:1}`, `{'a':1}`, `'a'`, `"a`, `"\x41"`, `"\u12"`, `"\uZZZZ"`, "\"tab\there\"", "\"nl\nhere\"", `[1 2]`, `{"a" 1}`,
		`{"a":1 "b":2}`, `[`, `]`, `{`, `}`, `1 2`, `[1]x`, `// c`, `/* c */ 1`, `[1]/**/`, "\"\x00\"", `"\u0000"`}
	// deep nesting and random documents
	docs = append(docs, strings.Repeat("[", 500)+strings.Repeat("]", 500))
	var gen func(d int) any
	gen = func(d int) any {
		switch k := r.Intn(7); {
		case d > 4 || k == 0:
			return []any{nil, true, false, float64(r.Intn(1000) - 500), r.NormFloat64() * 1e5, "s", "é\"\\\n", ""}[r.Intn(8)]
		case k <= 3:
			a := []any{}
			for i := 0; i < r.Intn(4); i++ {
				a = append(a, gen(d+1))
			}
			return a
		default:
			m := map[string]any{}
			for i := 0; i < r.Intn(4); i++ {
				m[[]string{"a", "b", "k", "ü", "", "x y"}[r.Intn(6)]] = gen(d + 1)
			}
			return m
		}
	}
	for i := 0; i < 150; i++ {
		b, _ := json.Marshal(gen(0))
		docs = append(docs, string(b))
	}
	var out []JsonCase
	for _, d0 := range docs {
		d := d0
		if u, err := strconv.Unquote(`"` + d0 + `"`); err == nil && strings.Contains(d0, "\\") && !strings.HasPrefix(d0, `"`) {
			d = u
		}
		var v any
		err := json.Unmarshal([]byte(d), &v)
		c := JsonCase{In: d, Valid: err == nil}
		if err == nil {
			c.Canon = canon(v)
		}
		out = append(out, c)
	}
	// encoding of strings and numbers (as Go, without escaping < > &)
	var enc []map[string]string
	for _, s := range []string{"", "a", "é😀", "\"\\/", "\n\r\t\b\f", "\x00\x01\x1f\x7f", "<&>", "\u2028\u2029", "\ufeff", "\xff\xfe"} {
		u, _ := strconv.Unquote(`"` + s + `"`)
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		e.Encode(u)
		enc = append(enc, map[string]string{"kind": "string", "in": u, "want": strings.TrimSuffix(b.String(), "\n")})
	}
	for _, f := range []float64{0, 1, -1, 0.1, 1.5, 100, 1e6, 1e20, 1e21, 1e-6, 1e-7, 123456789, 1.0000000000000002, 5e-324, 1.7976931348623157e308, -0.5} {
		b, _ := json.Marshal(f)
		enc = append(enc, map[string]string{"kind": "float", "in": strconv.FormatFloat(f, 'g', -1, 64), "want": string(b)})
	}
	return out, enc
}

// ---------- bigint ----------

type BigCase struct {
	Op   string `json:"op"`
	A    string `json:"a"`
	B    string `json:"b"`
	Want string `json:"want"`
}

func randBig() *big.Int {
	n := new(big.Int)
	switch r.Intn(4) {
	case 0:
		n.SetInt64(r.Int63n(20) - 10)
	case 1:
		n.SetInt64(r.Int63() - r.Int63())
	default:
		b := make([]byte, 1+r.Intn(60))
		r.Read(b)
		n.SetBytes(b)
		if r.Intn(2) == 0 {
			n.Neg(n)
		}
	}
	return n
}

func bigCases() []BigCase {
	var out []BigCase
	edges := []string{"0", "1", "-1", "999999999", "1000000000", "-1000000000", "999999999999999999", "1000000000000000000",
		"9223372036854775807", "-9223372036854775808", "9223372036854775808", "18446744073709551616"}
	vals := []*big.Int{}
	for _, e := range edges {
		n, _ := new(big.Int).SetString(e, 10)
		vals = append(vals, n)
	}
	for i := 0; i < 300; i++ {
		vals = append(vals, randBig())
	}
	for i := 0; i < 1500; i++ {
		a, b := vals[r.Intn(len(vals))], vals[r.Intn(len(vals))]
		add := func(op string, v *big.Int) { out = append(out, BigCase{op, a.String(), b.String(), v.String()}) }
		switch i % 7 {
		case 0:
			add("add", new(big.Int).Add(a, b))
		case 1:
			add("sub", new(big.Int).Sub(a, b))
		case 2:
			add("mul", new(big.Int).Mul(a, b))
		case 3:
			if b.Sign() != 0 {
				add("div", new(big.Int).Quo(a, b)) // toward zero
				add("rem", new(big.Int).Rem(a, b))
				m := new(big.Int).Mod(a, b) // Euclidean: >= 0; cgr's mod has the sign of b (the remainder of rounding down)
				if m.Sign() != 0 && b.Sign() < 0 {
					m.Add(m, b)
				}
				add("mod", m)
			}
		case 4:
			add("gcd", new(big.Int).GCD(nil, nil, new(big.Int).Abs(a), new(big.Int).Abs(b)))
		case 5:
			e := r.Intn(30)
			out = append(out, BigCase{"pow", a.String(), fmt.Sprint(e), new(big.Int).Exp(a, big.NewInt(int64(e)), nil).String()})
		case 6:
			out = append(out, BigCase{"cmp", a.String(), b.String(), fmt.Sprint(a.Cmp(b))})
		}
	}
	for _, s := range []string{"+7", "-0", "000123", "-000", "", "-", "+", "12a", " 1", "1 ", "1e3", "0x10"} {
		n, ok := new(big.Int).SetString(s, 10)
		want := "error"
		if ok && !strings.HasPrefix(s, "0x") {
			want = n.String()
		}
		out = append(out, BigCase{"parse", s, "", want})
	}
	return out
}

// ---------- hash, crypto, gzip, zip ----------

func hashCases() []map[string]string {
	var out []map[string]string
	inputs := []string{"", "a", "abc", "The quick brown fox jumps over the lazy dog", "é😀", strings.Repeat("x", 55),
		strings.Repeat("y", 56), strings.Repeat("z", 64), strings.Repeat("0123456789", 100), "\x00\x01\xff"}
	for i := 0; i < 20; i++ {
		b := make([]byte, r.Intn(300))
		r.Read(b)
		inputs = append(inputs, string(b))
	}
	for _, s0 := range inputs {
		s := s0
		if u, err := strconv.Unquote(`"` + s0 + `"`); err == nil && strings.Contains(s0, "\\x") {
			s = u
		}
		b := []byte(s)
		m5 := md5.Sum(b)
		s1 := sha1.Sum(b)
		s2 := sha256.Sum256(b)
		s5 := sha512.Sum512(b)
		key := []byte("key " + fmt.Sprint(len(s)))
		h2 := hmac.New(sha256.New, key)
		h2.Write(b)
		h5 := hmac.New(sha512.New, key)
		h5.Write(b)
		f := fnv.New64a()
		f.Write(b)
		out = append(out, map[string]string{"hex": hex.EncodeToString(b), "md5": hex.EncodeToString(m5[:]), "sha1": hex.EncodeToString(s1[:]),
			"sha256": hex.EncodeToString(s2[:]), "sha512": hex.EncodeToString(s5[:]), "key": string(key),
			"hmac256": hex.EncodeToString(h2.Sum(nil)), "hmac512": hex.EncodeToString(h5.Sum(nil)),
			"crc32": fmt.Sprint(crc32.ChecksumIEEE(b)), "fnv1a": fmt.Sprint(int64(f.Sum64()))})
	}
	return out
}

func cryptoCases() map[string]any {
	// AES-256-GCM sealed by Go (nonce, data, tag), and Ed25519 signatures of fixed seeds
	var gcm []map[string]string
	for i := 0; i < 20; i++ {
		key := make([]byte, 32)
		r.Read(key)
		nonce := make([]byte, 12)
		r.Read(nonce)
		plain := make([]byte, r.Intn(100))
		r.Read(plain)
		extra := []byte{}
		if i%2 == 1 {
			extra = []byte("record " + fmt.Sprint(i))
		}
		blk, _ := aes.NewCipher(key)
		g, _ := cipher.NewGCM(blk)
		sealed := g.Seal(append([]byte{}, nonce...), nonce, plain, extra)
		gcm = append(gcm, map[string]string{"key": hex.EncodeToString(key), "plain": hex.EncodeToString(plain),
			"extra": hex.EncodeToString(extra), "sealed": hex.EncodeToString(sealed)})
	}
	var sig []map[string]string
	for i := 0; i < 20; i++ {
		seed := make([]byte, 32)
		r.Read(seed)
		priv := ed25519.NewKeyFromSeed(seed)
		msg := make([]byte, r.Intn(200))
		r.Read(msg)
		sig = append(sig, map[string]string{"seed": hex.EncodeToString(seed), "public": hex.EncodeToString(priv.Public().(ed25519.PublicKey)),
			"msg": hex.EncodeToString(msg), "sig": hex.EncodeToString(ed25519.Sign(priv, msg))})
	}
	return map[string]any{"gcm": gcm, "sign": sig}
}

func gzipCases() []map[string]string {
	var out []map[string]string
	datas := [][]byte{{}, []byte("a"), []byte(strings.Repeat("hello gzip ", 5000))}
	for i := 0; i < 10; i++ {
		b := make([]byte, r.Intn(70000))
		r.Read(b)
		if i%2 == 0 {
			for k := range b {
				b[k] = "abcab "[int(b[k])%6]
			}
		}
		datas = append(datas, b)
	}
	for i, d := range datas {
		var buf bytes.Buffer
		w, _ := gzip.NewWriterLevel(&buf, []int{gzip.NoCompression, gzip.BestSpeed, gzip.DefaultCompression, gzip.BestCompression, gzip.HuffmanOnly}[i%5])
		w.Write(d)
		w.Close()
		out = append(out, map[string]string{"plain": hex.EncodeToString(d), "gz": hex.EncodeToString(buf.Bytes())})
	}
	// two members after each other (as cat a.gz b.gz): one text
	var buf bytes.Buffer
	for _, part := range []string{"first ", "second"} {
		w := gzip.NewWriter(&buf)
		w.Write([]byte(part))
		w.Close()
	}
	out = append(out, map[string]string{"plain": hex.EncodeToString([]byte("first second")), "gz": hex.EncodeToString(buf.Bytes())})
	return out
}

func zipCase() map[string]any {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	files := map[string][]byte{"a.txt": []byte("hello"), "dir/b.bin": make([]byte, 3000), "empty": {}, "é/日本.txt": []byte("unicode name")}
	r.Read(files["dir/b.bin"])
	names := []string{"a.txt", "dir/b.bin", "empty", "é/日本.txt"}
	want := map[string]string{}
	for i, n := range names {
		method := zip.Deflate
		if i%2 == 1 {
			method = zip.Store
		}
		f, _ := w.CreateHeader(&zip.FileHeader{Name: n, Method: method, Modified: time.Date(2026, 11, 22, 10, 30, 0, 0, time.UTC)})
		f.Write(files[n])
		want[n] = hex.EncodeToString(files[n])
	}
	w.Close()
	return map[string]any{"zip": hex.EncodeToString(buf.Bytes()), "files": want}
}

// ---------- math, time ----------

func mathCases() []map[string]any {
	var out []map[string]any
	xs := []float64{0, 1, -1, 0.5, -0.5, 1.5, 2.5, -2.5, 3.7, -3.7, 1e10, 1e-10, 100, 2, math.Pi, 1e300, 4.5, 0.49999999999999994}
	for i := 0; i < 60; i++ {
		xs = append(xs, (r.Float64()-0.5)*math.Pow(10, float64(r.Intn(12)-4)))
	}
	for _, x := range xs {
		out = append(out, map[string]any{"x": x, "floor": math.Floor(x), "ceil": math.Ceil(x), "round": math.Round(x),
			"trunc": math.Trunc(x), "sqrt": nanNull(math.Sqrt(x)), "sin": math.Sin(x), "cos": math.Cos(x),
			"exp": nanNull(math.Exp(x)), "log": nanNull(math.Log(x)), "pow": nanNull(math.Pow(math.Abs(x), 1.5))})
	}
	return out
}

func nanNull(f float64) any {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return f
}

// timeCases: moments in UTC, with what Go says of them; the cgr layout and the Go layout of formats.
func timeCases() map[string]any {
	var mom []map[string]any
	// (a Time is an int of nanoseconds: from 1678 up to 2262)
	secs := []int64{0, -1, 86399, 86400, 951782400, 951868800, 4102444800, -2208988800, 1700000000, 2147483647, 2147483648,
		-9000000000, 9000000000}
	for i := 0; i < 100; i++ {
		secs = append(secs, r.Int63n(18000000000)-9000000000)
	}
	for _, s := range secs {
		t := time.Unix(s, int64(r.Intn(1000))*1000000).UTC()
		mom = append(mom, map[string]any{"unix": s, "nanos": t.Nanosecond(), "year": t.Year(), "month": int(t.Month()),
			"day": t.Day(), "hour": t.Hour(), "minute": t.Minute(), "second": t.Second(), "weekday": int(t.Weekday()),
			"yearDay": t.YearDay(), "format": t.Format("2006-01-02 15:04:05.000 Mon January"),
			"plus": t.AddDate(1, 13, 40).Format("2006-01-02 15:04:05")})
	}
	return map[string]any{"moments": mom}
}

// ---------- template (Go's text/template on the same data), url ----------

type TplCase struct {
	Tpl  string `json:"tpl"`
	Data string `json:"data"` // JSON
	Want string `json:"want"`
	Err  bool   `json:"err"`
}

func tplCases() []TplCase {
	datas := []string{
		`{"name":"Ann","age":31,"admin":true,"tags":["a","b","c"],"user":{"email":"ann@x.nl","city":"Delft"},"empty":[],"zero":0,"no":false,"s":""}`,
		`{"name":"Bob & <Co>","age":0,"admin":false,"tags":[],"user":{"email":"","city":"Zwolle"},"empty":[],"zero":0,"no":false,"s":"x"}`,
		`{"name":"","age":7,"admin":true,"tags":["x"],"user":{"email":"e","city":""},"empty":[],"zero":1,"no":true,"s":"é"}`,
	}
	tpls := []string{
		`Hello {{.name}}!`, `{{.user.email}} in {{.user.city}}`, `{{if .admin}}admin{{else}}user{{end}}`,
		`{{if .admin}}A{{else if .age}}B{{else}}C{{end}}`, `{{range .tags}}[{{.}}]{{end}}`, `{{range .tags}}{{.}}{{else}}none{{end}}`,
		`{{range .empty}}x{{else}}empty{{end}}`, `{{with .user}}{{.city}}/{{.email}}{{end}}`, `{{with .s}}s={{.}}{{else}}no s{{end}}`,
		`{{len .tags}} tags, {{len .name}} chars`, `{{if eq .name "Ann"}}yes{{else}}no{{end}}`,
		`{{if not .no}}not no{{end}}`, `{{if and .admin .age}}both{{end}}`, `{{or .s "default"}}`, `{{and .admin .name}}`,
		`a {{- " b " -}} c`, `a  {{/* comment */}}  b`, `{{"\"quoted\""}} {{12}} {{true}}`, // (not {{.tags.1}}: an element by number is cgr only)
		`{{define "row"}}<{{.}}>{{end}}{{range .tags}}{{template "row" .}}{{end}}`, `{{$.name}}{{range .tags}}{{$.age}}{{end}}`,
		`{{range .tags}}{{if eq . "b"}}B{{else}}{{.}}{{end}}{{end}}`, `{{.name | len}}`, `{{if .zero}}z{{end}}{{if .empty}}e{{end}}`,
		`{{range .tags}}{{range $.tags}}.{{end}}|{{end}}`, `line1
  {{- if .admin}}
  admin
  {{- end}}
end`, `{{.missing}}`, `{{.user.missing}}`,
		// errors
		`{{if .admin}}`, `{{end}}`, `{{.name`, `{{range}}{{end}}`, `{{template "nope"}}`, `{{nofunc .x}}`, `{{else}}`,
	}
	var out []TplCase
	for _, t := range tpls {
		for _, d := range datas {
			var v any
			json.Unmarshal([]byte(d), &v)
			tp, err := template.New("t").Option("missingkey=zero").Parse(t)
			c := TplCase{Tpl: t, Data: d}
			if err != nil {
				c.Err = true
			} else {
				var b bytes.Buffer
				if err := tp.Execute(&b, v); err != nil {
					c.Err = true
				} else {
					c.Want = strings.ReplaceAll(b.String(), "<no value>", "")
				}
			}
			out = append(out, c)
		}
	}
	return out
}

type UrlCase struct {
	In       string `json:"in"`
	Ok       bool   `json:"ok"`
	Scheme   string `json:"scheme"`
	User     string `json:"user"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Path     string `json:"path"`
	Query    string `json:"query"`
	Fragment string `json:"fragment"`
}

func urlCases() []UrlCase {
	ins := []string{"https://example.com", "https://example.com/", "HTTP://Example.COM:8080/a/b?x=1&y=2#top", "http://ann@host/p",
		"http://ann:secret@host:81/", "https://[::1]:8443/x", "https://[2001:db8::1]/", "http://host/a?b?c", "http://host/#frag?x",
		"/relative/path?q=1", "relative", "?only=query", "#only", "ftp://files.example.org/pub/file.txt", "http://h:0/",
		"http://h:65535/", "http://h:65536/", "http://h:abc/", "http://h:/", "http://a b/", "https://例え.jp/パス", "http://h/a%20b",
		"mailto:ann@example.com", "file:///etc/hosts", "http://h?x=1", "HTTPS://USER@HOST.NL", "http://h/a/./b/../c", "", "http://a+b:p%40ss+x@h/", "http://h:+80/", "http://h:-1/", "http://h\\x/"}
	var out []UrlCase
	for _, in := range ins {
		u, err := url.Parse(in)
		c := UrlCase{In: in, Ok: err == nil}
		if err == nil {
			c.Scheme = u.Scheme
			if u.User != nil {
				c.User = u.User.Username()
				if pw, ok := u.User.Password(); ok {
					c.User += ":" + pw
				}
			}
			c.Host = strings.ToLower(u.Hostname()) // (cgr: in lower case)
			c.Port, _ = strconv.Atoi(u.Port())
			c.Path = u.Path // (decoded, as cgr)
			if u.Opaque != "" {
				c.Path = u.Opaque // mailto:ann@example.com
			}
			c.Query = u.RawQuery
			c.Fragment = u.EscapedFragment()
			if u.Port() != "" && (c.Port < 0 || c.Port > 65535) {
				c.Ok = false
			}
		}
		out = append(out, c)
	}
	return out
}

func main() {
	save("template.json", tplCases())
	save("url.json", urlCases())
	save("bigint.json", bigCases())
	save("hash.json", hashCases())
	save("crypto.json", cryptoCases())
	save("gzip.json", gzipCases())
	save("zip.json", zipCase())
	save("math.json", mathCases())
	save("time.json", timeCases())
	jc, je := jsonCases()
	save("json.json", map[string]any{"parse": jc, "encode": je})
	save("conv.json", convCases())
	save("strings.json", strCases())
	save("regexp.json", reCases())
	enc, dec := b64Cases()
	save("base64.json", map[string]any{"encode": enc, "decode": dec})
	save("csv.json", csvCases())
	save("path.json", pathCases())
	writeTest("fmtgen_test.cgr", "// Generated by go run ./gen: fmt.sprintf against Go's fmt.Sprintf (what cgr does differently: %v of a char is the\n// character). Do not edit.\n",
		"Sprintf", fmtCases())
}
