package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"cgr/internal/codegen"
)

// compileAndRun compiles a .cgr file through the whole pipeline (with AddressSanitizer)
// and returns the stdout and stderr of the program.
func compileAndRun(t *testing.T, path string, flags ...string) (stdout, stderr string) {
	return compileAndRunEnv(t, path, nil, flags...)
}

func compileAndRunEnv(t *testing.T, path string, env []string, flags ...string) (stdout, stderr string) {
	t.Helper()
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler found")
	}
	csrc, err := compileFile(path) // (from its file: embed.file reads next to it)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	dir := t.TempDir()
	cfile := filepath.Join(dir, "p.c")
	exe := filepath.Join(dir, "p")
	if err := os.WriteFile(cfile, []byte(csrc), 0o644); err != nil {
		t.Fatal(err)
	}
	args := append(append(append([]string{"-pthread"}, flags...), "-o", exe, cfile), codegen.Libs(csrc)...)
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("C compilation failed: %v\n%s", err, out)
	}
	var so, se bytes.Buffer
	cmd := exec.Command(exe)
	cmd.Env = append(append(os.Environ(), "CGR_TRACE=1", "LC_ALL=", "LC_MESSAGES=", "LANG=C"), env...)
	cmd.Stdout, cmd.Stderr = &so, &se
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s: program failed: %v\n%s", path, err, se.String())
	}
	return so.String(), se.String()
}

// allFreed: the program reports (with CGR_TRACE=1) per heap how many objects are still alive: main and every worker. That
// must be 0 everywhere.
func allFreed(stderr string) bool {
	return strings.Contains(stderr, "still alive: 0") && !regexp.MustCompile(`still alive: [1-9]`).MatchString(stderr)
}

func TestWorkersThreadSanitizer(t *testing.T) {
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler found")
	}
	src, err := os.ReadFile("../../tests/workers_tsan.cgr")
	if err != nil {
		t.Fatal(err)
	}
	csrc, err := compile(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cfile, exe := filepath.Join(dir, "p.c"), filepath.Join(dir, "p")
	os.WriteFile(cfile, []byte(csrc), 0o644)
	if out, err := exec.Command(cc, "-g", "-O1", "-pthread", "-fsanitize=thread", "-fno-strict-aliasing", "-o", exe, cfile, "-lm").CombinedOutput(); err != nil {
		t.Skipf("ThreadSanitizer not available: %v\n%s", err, out)
	}
	want, _ := os.ReadFile("../../examples/workers.out")
	for i := 0; i < 5; i++ {
		var so, se bytes.Buffer
		cmd := exec.Command(exe)
		cmd.Stdout, cmd.Stderr = &so, &se
		if err := cmd.Run(); err != nil || strings.Contains(se.String(), "ThreadSanitizer") {
			t.Fatalf("run %d: %v\n%s", i, err, se.String())
		}
		if !strings.Contains(string(want), strings.TrimSpace(strings.SplitN(so.String(), "\n", 2)[0])) {
			t.Fatalf("run %d: unexpected output\n%s", i, so.String())
		}
	}
}

// buildFile compiles a program with modules (the main file at path) to an executable.
func buildFile(t *testing.T, path string, flags ...string) string {
	t.Helper()
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler found")
	}
	csrc, err := compileFile(path)
	if err != nil {
		t.Fatalf("%v", err)
	}
	dir := t.TempDir()
	cfile, exe := filepath.Join(dir, "p.c"), filepath.Join(dir, "p")
	os.WriteFile(cfile, []byte(csrc), 0o644)
	args := append(append(append([]string{"-pthread"}, flags...), "-o", exe, cfile), codegen.Libs(csrc)...)
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("C compilation failed: %v\n%s", err, out)
	}
	return exe
}

// project writes files (path -> content) to a temporary directory and returns the path of main.cgr.
func project(t *testing.T, files map[string]string) string {
	dir := t.TempDir()
	for name, src := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "main.cgr")
}

// The time library against Go's time package: format random moments (UTC and local in Europe/Amsterdam, with
// daylight saving time), components, weekday, day of the year, parse back, and addDate.
func TestTimeAgainstGo(t *testing.T) {
	ams, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Skip("no time zone database")
	}
	isoDay := func(tm time.Time) int { return (int(tm.Weekday())+6)%7 + 1 }
	expect := func(tm time.Time) string {
		return fmt.Sprintf("%s %s %s %d %d %d", tm.Format("2006-01-02 15:04:05.000000000 -07:00"), tm.Weekday(), tm.Month(), isoDay(tm), tm.YearDay(), tm.Unix())
	}
	r := rand.New(rand.NewSource(7))
	var src strings.Builder
	var want strings.Builder
	src.WriteString("func show(t time.Time) {\n\tprintln(t.format(\"yyyy-MM-dd HH:mm:ss.SSSSSSSSS ZZ EEEE MMMM\"), t.weekday(), t.yearDay(), t.unix())\n}\n")
	src.WriteString("func back(t time.Time) {\n\tswitch time.parseUTC(\"yyyy-MM-dd'T'HH:mm:ss.SSSSSSSSSZ\", t.utc().format(\"yyyy-MM-dd'T'HH:mm:ss.SSSSSSSSSZ\")) {\n\tcase Ok(u):\n\t\tprintln(u.equal(t))\n\tcase Err(e):\n\t\tprintln(e)\n\t}\n}\n")
	src.WriteString("func main() {\n")
	for i := 0; i < 400; i++ {
		ns := r.Int63n(9e18)*2 - 9e18 // about 1684 .. 2255 (an int in nanoseconds goes from 1677 to 2262)
		tm := time.Unix(0, ns).UTC()
		fmt.Fprintf(&src, "\tshow(time.unixNano(%d).utc())\n\tback(time.unixNano(%d))\n", ns, ns)
		want.WriteString(expect(tm) + "\ntrue\n")
		if y := tm.Year(); y >= 1970 && y < 2100 {
			fmt.Fprintf(&src, "\tshow(time.unixNano(%d))\n", ns)
			want.WriteString(expect(tm.In(ams)) + "\n")
		}
	}
	// around the daylight saving changes of 2026 (29 March and 25 October) and addDate across them
	for _, s := range []string{"2026-03-29T00:59:59Z", "2026-03-29T01:00:00Z", "2026-10-25T00:59:59Z", "2026-10-25T01:00:00Z", "2026-10-25T01:30:00Z"} {
		tm, _ := time.Parse(time.RFC3339, s)
		fmt.Fprintf(&src, "\tshow(time.unix(%d))\n", tm.Unix())
		want.WriteString(expect(tm.In(ams)) + "\n")
	}
	src.WriteString("\tshow(time.date(2026, 3, 28, 12, 0, 0).addDate(0, 0, 1))\n\tshow(time.date(2026, 1, 31, 9, 0, 0).addDate(0, 1, 0))\n\tshow(time.dateUTC(2024, 12, 31, 23, 0, 0).addDate(0, 2, 0))\n")
	want.WriteString(expect(time.Date(2026, 3, 29, 12, 0, 0, 0, ams)) + "\n" + expect(time.Date(2026, 1, 31, 9, 0, 0, 0, ams).AddDate(0, 1, 0)) + "\n" +
		expect(time.Date(2024, 12, 31, 23, 0, 0, 0, time.UTC).AddDate(0, 2, 0)) + "\n")
	src.WriteString("}\n")
	dir := t.TempDir()
	path := filepath.Join(dir, "times.cgr")
	os.WriteFile(path, []byte(src.String()), 0o644)
	exe := buildFile(t, path, "-O1")
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "TZ=Europe/Amsterdam", "LC_ALL=", "LC_MESSAGES=", "LANG=C")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	got, exp := strings.Split(string(out), "\n"), strings.Split(want.String(), "\n")
	for i := range exp {
		if i >= len(got) || got[i] != exp[i] {
			g := "(nothing)"
			if i < len(got) {
				g = got[i]
			}
			t.Fatalf("line %d:\ngot      %s\nexpected %s", i+1, g, exp[i])
		}
	}
}

// Which strings of a program are translated: text, but not data (comparisons, case values, map keys, arguments of
// the standard library, receivers, []byte(s), constants, strings without letters, strings between backquotes).
func TestTranslations(t *testing.T) {
	files := map[string]string{
		"main.cgr": "const k = \"word\"\n" +
			"func show(s string) string { return s }\n" +
			"func main() {\n" +
			"text.setLanguage(`nl`)\n" +
			"println(\"word\", show(\"word\"), `word`, k, text.translate(k), \", \")\n" +
			"x := \"word\"\n" +
			"println(x == \"word\", x < \"word\")\n" +
			"switch x {\ncase \"word\":\nprintln(1)\ndefault:\nprintln(2)\n}\n" +
			"var m map<string, string>\n" +
			"m[\"word\"] = \"word\"\n" +
			"m.set(\"word2\", \"word\")\n" +
			"println(m.has(\"word\"), m[\"word\"], m[\"word2\"], map<string, int>{\"word\": 1}.keys())\n" +
			"println(strings.contains(\"a word\", \"word\"), \"word\".len(), []byte(\"word\").len())\n" +
			"println(text.fill(\"word {x}\", map<string, string>{\"x\": \"word\"}), \"other\")\n" +
			"println(\"string(rope)\", \"string(text)\")\n" +
			"}\n",
		"translations/en.txt": "\"string(rope)\" = \"string\"\n\"string(text)\" = \"string\"\n",
		"translations/nl.txt": "# test\n\"word\" = \"woord\"\n\"word {x}\" = \"{x} woord\"\n\", \" = \"; \"\n\"wrod\" = \"typo\"\n\"other\" = \"\"\n\"string(rope)\" = \"touw\"\n",
		"translations/de.txt": "\"word\" = \"Wort\"\n",
	}
	main := project(t, files)
	_, mod, err := compileProgram(main)
	if err != nil {
		t.Fatal(err)
	}
	// always shown: a string that is text in one place and data in another
	warnings := strings.Join(mod.Warnings, "\n")
	if !strings.Contains(warnings, `"word" is translated here`) || strings.Contains(warnings, "does not occur") {
		t.Errorf("warnings:\n%s", warnings)
	}
	// only with -translations: unused and missing translations (not for English, the language of the program)
	tw := strings.Join(mod.TableWarnings, "\n")
	for _, w := range []string{`"wrod" does not occur`, `", " does not occur`, `"string(text)" has no translation into nl`,
		`"other" has no translation into nl`, `"word {x}" has no translation into de`} {
		if !strings.Contains(tw, w) {
			t.Errorf("expected a warning with %q, got:\n%s", w, tw)
		}
	}
	if strings.Contains(tw, "into en") || strings.Contains(tw, `"string(rope)" has no translation into nl`) {
		t.Errorf("unexpected warning:\n%s", tw)
	}
	exe := buildFile(t, main, "-g", "-fsanitize=address,undefined", "-fno-strict-aliasing")
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "CGR_TRACE=1", "LC_ALL=", "LC_MESSAGES=", "LANG=C")
	var se bytes.Buffer
	cmd.Stderr = &se
	out, err := cmd.Output()
	want := "woord woord word word woord , \n" + // the constant itself is not translated, text.translate(k) is
		"false true\n2\n" + // x is "woord": compared with the untranslated "word"
		"true woord woord [word]\n" + // keys are data, values are text
		"true 4 4\n" + // arguments of the standard library, a receiver, []byte(s)
		"woord woord other\n" + // the first argument of text.fill is text; an empty translation is not used
		"touw string\n" // the same word in two meanings: without a Dutch translation the English one is used
	if err != nil || string(out) != want || !allFreed(se.String()) {
		t.Errorf("got %q, %v, expected %q\n%s", out, err, want, se.String())
	}
	// the table for translators: every translatable string, with the existing translations
	table, _ := stringsTable(mod, "nl")
	for _, w := range []string{`"word" = "woord"`, `"other" = ""`, `"word {x}" = "{x} woord"`, `# "wrod" = "typo"`} {
		if !strings.Contains(table, w) {
			t.Errorf("table without %q:\n%s", w, table)
		}
	}
	if strings.Contains(table, `"a word"`) || strings.Contains(table, "\"word2\"") {
		t.Errorf("table with data strings:\n%s", table)
	}
	// errors in a table
	for _, c := range []struct{ file, src, want string }{
		{"translations/nl.txt", "\"a\" \"b\"\n", "a line of a translation table is \"source\" = \"translation\""},
		{"translations/nl.txt", "\"a\" = \"b\"\n\"a\" = \"c\"\n", "nl.txt:2:1: \"a\" is already translated on line 1"},
		{"translations/NL.txt", "\"a\" = \"b\"\n", "the name of a translation table is a language code"},
		{"translations/nl.txt", "\"a = \"b\"\n", "unterminated string"},
	} {
		_, err := compileFile(project(t, map[string]string{"main.cgr": "func main() {}", c.file: c.src}))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: expected an error with %q, got %v", c.src, c.want, err)
		}
	}
}

// The module os: files, directories, streams (also stdin), the process, and the errors (in the language of the user).
func TestOS(t *testing.T) {
	src := `
type Upper struct { out os.File }
func (u Upper) write(s string) Result<int, string> { return u.out.write(strings.upper(s)) }

func opt(o Option<string>) string {
	switch o {
	case Some(s):
		return "Some(" + s + ")"
	case None:
	}
	return "None"
}

// report writes to any os.Writer: a File, or a type of our own
func report(w os.Writer, s string) Result<int, string> { return w.write(s + "\n") }

func work(dir string) Result<bool, string> {
	os.mkdirAll(dir + "/a/b/c")?
	os.mkdirAll(dir + "/a/b")?
	println(os.writeFile(dir + "/f.txt", "one\ntwo\r\n\nthree")?, os.appendFile(dir + "/f.txt", "\nfour\n")?)
	f := os.open(dir + "/f.txt")?
	defer f.close()
	n := 0
	for {
		switch f.readLine() {
		case Some(l):
			n++
			print("[", l, "]")
		case None:
			break
		}
	}
	println(" lines:", n, opt(f.error()))
	info := os.stat(dir + "/f.txt")?
	println(info.name, info.size, info.isDir, os.stat(dir + "/a")?.isDir, time.since(info.modified) < time.HOUR)
	w := os.create(dir + "/g.bin")?
	w.writeBytes([]byte{0, 255, 10})?
	w.write("é")?
	w.close()?
	b := os.readBytes(dir + "/g.bin")?
	println(b.len(), b[1], b[4], os.readFile(dir + "/g.bin")?.len())
	println(os.listDir(dir)?, os.listDir(dir + "/a/b/c")?.len(), os.exists(dir + "/g.bin"), os.isDir(dir + "/g.bin"))
	os.rename(dir + "/g.bin", dir + "/a/h.bin")?
	println(os.exists(dir + "/g.bin"), os.exists(dir + "/a/h.bin"))
	report(os.stdout(), "to stdout")?
	report(Upper{out: os.stdout()}, "shouting")?
	println(os.args().len(), os.args()[2], opt(os.getenv("CGR_OS_TEST")), opt(os.getenv("CGR_OS_NOPE")))
	in := os.stdin()
	print("name? ")
	switch in.readLine() {
	case Some(name):
		println("hello", name)
	case None:
	}
	println(in.readAll()?.len())
	return Ok(true)
}

func show(r Result<bool, string>) {
	switch r {
	case Ok(_):
		println("ok")
	case Err(e):
		println("error:", e)
	}
}

func remove(path string) Result<bool, string> { return os.remove(path) }

func main() {
	dir := os.args()[1]
	show(work(dir))
	show(remove(dir + "/a"))
	show(os.mkdir(dir + "/a"))
	show(remove(dir + "/missing"))
	f := os.open(dir + "/f.txt")
	switch f {
	case Ok(g):
		g.close()
		switch g.readAll() {
		case Ok(_):
		case Err(e):
			println("error:", e)
		}
	case Err(e):
	}
	text.setLanguage(` + "`nl`" + `)
	switch os.readFile(dir + "/a") {
	case Ok(_):
	case Err(e):
		println(e)
	}
	switch os.stat(dir + "/nope") {
	case Ok(_):
	case Err(e):
		println(e)
	}
	os.exit(7)
}
`
	dir := t.TempDir()
	path := filepath.Join(dir, "ostest.cgr")
	os.WriteFile(path, []byte(src), 0o644)
	data := filepath.Join(dir, "data")
	os.Mkdir(data, 0o755)
	asan := []string{"-g", "-fsanitize=address,undefined", "-fno-strict-aliasing"}
	for _, v := range []struct{ flags, env []string }{{asan, nil}, {asan, []string{"CGR_BATCH=0"}}, {asan, []string{"CGR_FASTFREE=0"}},
		{[]string{"-O2", "-fno-strict-aliasing"}, nil}} {
		flags := v.flags
		exe := buildFile(t, path, flags...)
		os.RemoveAll(data)
		os.Mkdir(data, 0o755)
		cmd := exec.Command(exe, data, "second")
		cmd.Env = append(append(os.Environ(), "LC_ALL=", "LC_MESSAGES=", "LANG=C", "CGR_OS_TEST=yes"), v.env...)
		cmd.Stdin = strings.NewReader("Ann\nrest of\ninput\n")
		var se bytes.Buffer
		cmd.Stderr = &se
		out, err := cmd.Output()
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 7 {
			t.Errorf("%v: expected exit code 7, got %v\n%s", flags, err, se.String())
		}
		want := "15 6\n" +
			"[one][two][][three][four] lines: 5 None\n" +
			"f.txt 21 false true true\n" +
			"5 255 169 4\n" +
			"[a f.txt g.bin] 0 true false\n" +
			"false true\n" +
			"to stdout\nSHOUTING\n" +
			"3 second Some(yes) None\n" +
			"name? hello Ann\n" +
			"14\n" +
			"ok\n" +
			"error: cannot remove \"" + data + "/a\": the directory is not empty\n" +
			"error: cannot create directory \"" + data + "/a\": it already exists\n" +
			"error: cannot remove \"" + data + "/missing\": the file or directory does not exist\n" +
			"error: the file is not open\n" +
			"kan \"" + data + "/a\" niet lezen: het is een map\n" +
			"geen informatie over \"" + data + "/nope\": het bestand of de map bestaat niet\n"
		if string(out) != want || strings.Contains(se.String(), "Sanitizer") {
			t.Errorf("%v: got\n%s\nexpected\n%s\n%s", flags, out, want, se.String())
		}
	}
}

// xoshiro256** with splitmix64 seeding, as in the reference implementation (to check the module random against).
func xoshiro(seed uint64, n int) []int64 {
	x := seed
	split := func() uint64 {
		x += 0x9e3779b97f4a7c15
		z := x
		z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
		z = (z ^ (z >> 27)) * 0x94d049bb133111eb
		return z ^ (z >> 31)
	}
	s := [4]uint64{split(), split(), split(), split()}
	rotl := func(v uint64, k int) uint64 { return (v << k) | (v >> (64 - k)) }
	var out []int64
	for i := 0; i < n; i++ {
		out = append(out, int64(rotl(s[1]*5, 7)*9))
		t := s[1] << 17
		s[2] ^= s[0]
		s[3] ^= s[1]
		s[1] ^= s[2]
		s[0] ^= s[3]
		s[2] ^= t
		s[3] = rotl(s[3], 45)
	}
	return out
}

// The module random: the generator against the reference, the C generator (random.seed) against the one in cgr
// (random.new), the distribution of below and between, perm, shuffle (also with heap elements), and the errors.
func TestRandom(t *testing.T) {
	src := `
type P struct { n int; name string }

func main() {
	for seed := range []int{0, 42, -1} {
		r := random.new(seed)
		for i := 0; i < 5; i++ {
			print(r.next(), " ")
		}
		println()
	}
	// the generator of the worker (C) and an Rng (cgr) give the same numbers
	random.seed(7)
	r := random.new(7)
	same := true
	for i := 0; i < 10000; i++ {
		if random.below(1000) != r.below(1000) || random.between(-5, 5) != r.between(-5, 5) || random.fraction() != r.fraction() {
			same = false
		}
	}
	println("same:", same)
	// below: every value about equally often (chi-square with 9 degrees of freedom; 99.9%: below 27.9)
	counts := make([]int, 10)
	n := 200000
	for i := 0; i < n; i++ {
		counts[random.below(10)]++
	}
	chi := 0.0
	for c := range counts {
		d := float(c) - float(n) / 10.0
		chi += d * d / (float(n) / 10.0)
	}
	println("chi ok:", chi < 27.9)
	// between: the bounds are reached, never passed; the whole range of int works
	lo := 100
	hi := 0
	for i := 0; i < 10000; i++ {
		v := random.between(1, 6)
		lo = math.min(lo, v)
		hi = math.max(hi, v)
	}
	println(lo, hi, random.between(3, 3), random.between(math.MIN_INT, math.MAX_INT) == random.between(math.MIN_INT, math.MAX_INT))
	// fraction in [0, 1), the mean of normal
	fmin := 1.0
	fmax := 0.0
	sum := 0.0
	for i := 0; i < 100000; i++ {
		f := random.fraction()
		if f < fmin { fmin = f }
		if f > fmax { fmax = f }
		sum += random.normal(3.0, 2.0)
	}
	println(fmin >= 0.0, fmax < 1.0, fmin < 0.001, fmax > 0.999, math.abs(int(sum / 100000.0 * 100.0) - 300) < 3)
	// perm is a permutation
	p := random.perm(1000)
	seen := make([]bool, 1000)
	for v := range p {
		seen[v] = true
	}
	all := true
	for b := range seen {
		all = all && b
	}
	println("perm:", all, p.len(), random.perm(0).len(), r.perm(5).len())
	// shuffle keeps the elements, also references; and it changes the order
	var ps []P
	for i := 0; i < 50; i++ {
		ps.append(P{n: i, name: "p" + strings.itoa(i)})
	}
	ps.append(ps[0])
	ps.shuffle()
	total := 0
	moved := 0
	for i, q := range ps {
		total += q.n
		if q.n != i { moved++ }
	}
	words := []string{"a", "b", "c"}
	words.shuffle()
	words.sort()
	var empty []int
	empty.shuffle()
	println("shuffle:", total, moved > 25, words)
	println("secure:", random.secureBytes(32).len(), string(random.secureBytes(16)) != string(random.secureBytes(16)), random.secureBelow(10) < 10)
}
`
	dir := t.TempDir()
	path := filepath.Join(dir, "rnd.cgr")
	os.WriteFile(path, []byte(src), 0o644)
	var want strings.Builder
	for _, seed := range []int64{0, 42, -1} {
		for _, v := range xoshiro(uint64(seed), 5) {
			fmt.Fprintf(&want, "%d ", v)
		}
		want.WriteString("\n")
	}
	want.WriteString("same: true\nchi ok: true\n1 6 3 false\ntrue true true true true\nperm: true 1000 0 5\nshuffle: 1225 true [a b c]\nsecure: 32 true true\n")
	asan := []string{"-g", "-fsanitize=address,undefined", "-fno-strict-aliasing"}
	for _, v := range []struct{ flags, env []string }{{asan, nil}, {asan, []string{"CGR_BATCH=0"}}, {asan, []string{"CGR_FASTFREE=0"}},
		{[]string{"-O2", "-fno-strict-aliasing"}, nil}} {
		exe := buildFile(t, path, v.flags...)
		cmd := exec.Command(exe)
		cmd.Env = append(append(os.Environ(), "CGR_TRACE=1"), v.env...)
		var se bytes.Buffer
		cmd.Stderr = &se
		out, err := cmd.Output()
		if err != nil || string(out) != want.String() || !allFreed(se.String()) {
			t.Errorf("%v %v: %v\ngot\n%s\nexpected\n%s\n%s", v.flags, v.env, err, out, want.String(), se.String())
		}
	}
	// errors: a panic inside the library, with the place where the program called it
	for _, c := range []struct{ call, want string }{
		{"random.below(0)", "panic: random.below(n) needs n >= 1 (called at line 2)\n"},
		{"random.between(2, 1)", "panic: random.between(lo, hi) needs lo <= hi (called at line 2)\n"},
		{"random.new(1).below(-3)", "panic: Rng.below(n) needs n >= 1 (called at line 2)\n"},
	} {
		p := filepath.Join(dir, "fail.cgr")
		os.WriteFile(p, []byte("func main() {\n\tprintln("+c.call+")\n}\n"), 0o644)
		exe := buildFile(t, p)
		var se bytes.Buffer
		cmd := exec.Command(exe)
		cmd.Stderr = &se
		err := cmd.Run()
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 2 || se.String() != c.want {
			t.Errorf("%s: expected %q with exit code 2, got %v %q", c.call, c.want, err, se.String())
		}
	}
	// the type checker knows shuffle
	if _, err := compile([]byte("func main() { a := []int{1}\na.shuffle(1) }")); err == nil || !strings.Contains(err.Error(), "shuffle takes no arguments") {
		t.Errorf("got %v", err)
	}
}

// runProgram compiles src (as a file in a temporary directory) and runs it with AddressSanitizer and in the stress
// modes, and once optimized; every run must give the same output, without objects left alive. It returns the output.
func runProgram(t *testing.T, src string, stdin string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "prog.cgr")
	os.WriteFile(path, []byte(src), 0o644)
	asan := []string{"-g", "-fsanitize=address,undefined", "-fno-strict-aliasing"}
	first := ""
	for i, v := range []struct{ flags, env []string }{{asan, nil}, {asan, []string{"CGR_BATCH=0"}}, {asan, []string{"CGR_FASTFREE=0"}},
		{[]string{"-O2", "-fno-strict-aliasing"}, nil}} {
		exe := buildFile(t, path, v.flags...)
		cmd := exec.Command(exe)
		cmd.Env = append(append(os.Environ(), "CGR_TRACE=1", "LC_ALL=", "LC_MESSAGES=", "LANG=C"), v.env...)
		cmd.Stdin = strings.NewReader(stdin)
		var se bytes.Buffer
		cmd.Stderr = &se
		out, err := cmd.Output()
		if err != nil || !allFreed(se.String()) {
			t.Fatalf("%v %v: %v\n%s\n%s", v.flags, v.env, err, out, se.String())
		}
		if i == 0 {
			first = string(out)
		} else if string(out) != first {
			t.Fatalf("%v %v: other output:\n%s", v.flags, v.env, out)
		}
	}
	return first
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// The coroutine switch of our own (x86-64 and aarch64): values in registers and on the stack survive a switch, also
// floats and deep recursion, in many coroutines at once; and a switch is fast.
func TestCoroutineSwitch(t *testing.T) {
	src := `
// work computes the same with and without switches in between: every level of the recursion keeps ints and floats
// (in registers, with -O2) across a yield.
func work(n int, x float, switching bool) float {
	if n == 0 {
		return x
	}
	a := n * 7 + 3
	b := x * 1.5 + float(n)
	if switching {
		yield()
	}
	c := work(n - 1, b / 3.0, switching)
	if switching {
		yield()
	}
	return c + float(a) * b - x
}

func runner(id int, out chan float) {
	out <- work(200 + id, float(id) + 0.25, true)
}

func pong(in chan int, out chan int) {
	for v := range in {
		out <- v + 1
	}
}

func main() {
	out := make(chan float, 100)
	for id := 0; id < 100; id++ {
		run runner(id, out)
	}
	sum := 0.0
	for id := 0; id < 100; id++ {
		sum += <-out
	}
	want := 0.0
	for id := 0; id < 100; id++ {
		want += work(200 + id, float(id) + 0.25, false)
	}
	println("same:", sum == want)
	// a round trip: two switches and two channel operations
	a := make(chan int)
	b := make(chan int)
	run pong(a, b)
	n := 200000
	begin := time.now()
	for i := 0; i < n; i++ {
		a <- i
		<-b
	}
	println("fast:", time.since(begin) / n < 200)
	a.close()
}
`
	dir := t.TempDir()
	path := filepath.Join(dir, "sw.cgr")
	os.WriteFile(path, []byte(src), 0o644)
	for _, flags := range [][]string{{"-O2", "-fno-strict-aliasing"}, {"-O2", "-fno-strict-aliasing", "-DCGR_UCONTEXT"},
		{"-g", "-fsanitize=address,undefined", "-fno-strict-aliasing"}} {
		exe := buildFile(t, path, flags...)
		out, err := exec.Command(exe).Output()
		want := "same: true\nfast: true\n"
		if len(flags) > 2 { // swapcontext, and the sanitizer: only the result counts
			want = "same: true\n"
			out = []byte(strings.SplitAfter(string(out), "\n")[0])
		}
		if err != nil || string(out) != want {
			t.Errorf("%v: %v %q", flags, err, out)
		}
	}
}

// The modules net and http: TCP (echo server with a coroutine per connection and with a worker per connection),
// time limits, close while another coroutine waits, UDP, listenShared in two workers, names, and HTTP (client and
// server in one program, chunked answers, keep-alive, forms, errors). Both pollers: epoll and poll().
func TestNet(t *testing.T) {
	src := `
func has(r Result<bool, string>, what string) string {
	switch r {
	case Ok(_):
		return "ok"
	case Err(e):
		if strings.contains(e, what) {
			return what
		}
		return e
	}
}

func errOf<T>(r Result<T, string>, what string) string {
	switch r {
	case Ok(_):
		return "no error"
	case Err(e):
		if strings.contains(e, what) {
			return what
		}
		return e
	}
}

func echo(c net.Conn) {
	defer c.close()
	for {
		switch c.readLine() {
		case Some(line):
			c.writeLine(strings.upper(line))
		case None:
			return
		}
	}
}

func acceptor(l net.Listener, n int, workers bool) {
	for i := 0; i < n; i++ {
		switch l.accept() {
		case Ok(c):
			if workers {
				worker echo(c)
			} else {
				run echo(c)
			}
		case Err(e):
			println(e)
			return
		}
	}
}

func client(addr string, id int, done chan string) {
	switch net.dial(addr) {
	case Ok(c):
		total := 0
		for i := 0; i < 40; i++ {
			c.writeLine("msg" + strings.itoa(i) + strings.repeat("x", id * 100))
			switch c.readLine() {
			case Some(s):
				total += s.len()
			case None:
			}
		}
		c.close()
		done <- "client " + strings.itoa(id) + " " + strings.itoa(total)
	case Err(e):
		done <- e
	}
}

func echoTest(workers bool) {
	switch net.listen("127.0.0.1:0") {
	case Ok(l):
		run acceptor(l, 6, workers)
		done := make(chan string)
		for i := 0; i < 6; i++ {
			run client(l.addr(), i, done)
		}
		var res []string
		for i := 0; i < 6; i++ {
			res.append(<-done)
		}
		res.sort()
		println(res)
		l.close()
	case Err(e):
		println(e)
	}
}

func reader(c net.Conn, done chan string) {
	done <- errOf(c.read(10), "has been closed")
}

func sharedServer(port int, out link string) {
	switch net.listenShared("127.0.0.1:" + strings.itoa(port)) {
	case Ok(l):
		out <- "listening"
		l.setTimeout(300)
		for {
			switch l.accept() {
			case Ok(c):
				c.readLine()
				c.writeLine("ok")
				c.close()
			case Err(_):
				l.close()
				out <- "done"
				return
			}
		}
	case Err(e):
		out <- e
	}
}

// a raw HTTP server that answers in chunks, with a body that arrives in pieces
func chunked(l net.Listener) {
	switch l.accept() {
	case Ok(c):
		for {
			switch c.readLine() {
			case Some(s):
				if s == "" {
					c.write("HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\nX-Test: a\r\nX-Test: b\r\n\r\n")
					c.write("5\r\nhello\r\n")
					yield()
					c.write("1;ext=1\r\n \r\nA\r\n" + strings.repeat("w", 10) + "\r\n0\r\nTrailer: x\r\n\r\n")
					c.close()
					return
				}
			case None:
				return
			}
		}
	case Err(e):
		println(e)
	}
}

type Counter struct {
	n int
}

func (s Counter) handle(r http.Request) http.Response {
	s.n++
	if r.path == "/echo" {
		name := "?"
		switch r.param("name") {
		case Some(v):
			name = v
		case None:
		}
		return http.reply(200, r.method + " " + name + " " + strings.itoa(r.body.size()))
	}
	if r.path == "/json" {
		return http.replyType(200, "application/json", json.encode(r.headers["x-list"]))
	}
	return http.reply(404, "no " + r.path)
}

func serveHTTP(l net.Listener, c Counter, out chan string) {
	switch http.serveOn(l, c) {
	case Ok(_):
		out <- "stopped after " + strings.itoa(c.n)
	case Err(e):
		out <- e
	}
}

func show(r Result<http.Response, string>) {
	switch r {
	case Ok(resp):
		x := ""
		switch resp.header("X-TEST") {
		case Some(v):
			x = v
		case None:
		}
		println(resp.status, resp.body, x)
	case Err(e):
		println("error:", e)
	}
}

func hello(r http.Request) http.Response { return http.reply(200, "hi " + r.path) }

func keepAlive(addr string) {
	switch net.dial(addr) {
	case Ok(c):
		// two requests over one connection, the second with a body of a few KB
		body := strings.repeat("b", 5000)
		c.write("GET /x HTTP/1.1\r\nHost: h\r\n\r\nPOST /y HTTP/1.1\r\nHost: h\r\nContent-Length: 5000\r\nConnection: close\r\n\r\n" + body)
		switch c.readAll() {
		case Ok(s):
			println(strings.split(s, "\r\n").len(), strings.contains(s, "hi /x"), strings.contains(s, "hi /y"), strings.contains(s, "Connection: close"))
		case Err(e):
			println(e)
		}
		c.close()
	case Err(e):
		println(e)
	}
}

func isNone(o Option<string>) bool {
	switch o {
	case Some(_):
		return false
	case None:
		return true
	}
}

func freeAgain(port int) string {
	switch net.listen("127.0.0.1:" + strings.itoa(port)) {
	case Ok(l):
		l.close()
		return "ok"
	case Err(e):
		return e
	}
}

func main() {
	echoTest(false)
	echoTest(true)

	// time limits, and close while another coroutine waits
	switch net.listen("127.0.0.1:0") {
	case Ok(l):
		l.setTimeout(20)
		println(errOf(l.accept(), "time limit"))
		switch net.dial(l.addr()) {
		case Ok(a):
			switch l.accept() {
			case Ok(b):
				println(a.remoteAddr() == b.localAddr(), b.remoteAddr() == a.localAddr())
				a.setTimeout(20)
				println(errOf(a.read(10), "time limit"))
				a.setTimeout(0)
				done := make(chan string)
				run reader(a, done)
				yield()
				a.close()
				println(<-done, errOf(a.read(1), "not open"), has(a.close(), "not open"))
				b.writeLine("after close")
				switch b.readLine() {
				case Some(s):
					println("?", s)
				case None:
					println("end", isNone(b.error()))
				}
				b.close()
			case Err(e):
				println(e)
			}
		case Err(e):
			println(e)
		}
		l.close()
	case Err(e):
		println(e)
	}
	println(errOf(net.dial("127.0.0.1:1"), "refused"), errOf(net.dial("no port"), "host:port"),
		errOf(net.dial("[::1"), "host:port"), errOf(net.dial("nonexistent.invalid:80"), "unknown host"))

	// UDP
	switch net.udp("127.0.0.1:0") {
	case Ok(u):
		switch net.udp("127.0.0.1:0") {
		case Ok(v):
			v.sendTo([]byte("ping"), u.addr())
			switch u.receive() {
			case Ok(p):
				println(string(p.data), p.from == v.addr())
				u.sendTo([]byte("pong"), p.from)
				switch v.receive() {
				case Ok(q):
					println(string(q.data))
				case Err(e):
					println(e)
				}
			case Err(e):
				println(e)
			}
			v.setTimeout(20)
			println(errOf(v.receive(), "time limit"))
			v.close()
		case Err(e):
			println(e)
		}
		u.close()
	case Err(e):
		println(e)
	}

	// two workers that listen on one port
	port := 0
	switch net.listen("127.0.0.1:0") {
	case Ok(t):
		port = t.port()
		t.close()
	case Err(e):
		println(e)
	}
	out := make(link string)
	worker sharedServer(port, out)
	worker sharedServer(port, out)
	println(<-out, <-out)
	answers := 0
	for i := 0; i < 20; i++ {
		switch net.dial("127.0.0.1:" + strings.itoa(port)) {
		case Ok(c):
			c.writeLine("hi")
			switch c.readLine() {
			case Some(s):
				if s == "ok" {
					answers++
				}
			case None:
			}
			c.close()
		case Err(e):
			println(e)
		}
	}
	println(answers, <-out, <-out)
	println(freeAgain(port))

	// names and addresses
	switch net.lookup("localhost") {
	case Ok(ips):
		println(ips.len() > 0)
	case Err(e):
		println(e)
	}
	switch net.splitHostPort("[::1]:8080") {
	case Ok(hp):
		println(hp.host, hp.port, net.joinHostPort(hp.host, hp.port), net.joinHostPort("a.b", 1))
	case Err(e):
		println(e)
	}

	// HTTP
	switch net.listen("127.0.0.1:0") {
	case Ok(l):
		c := Counter{}
		stopped := make(chan string)
		run serveHTTP(l, c, stopped)
		base := "http://" + l.addr()
		show(http.get(base + "/echo?name=" + http.escape("Ann & Bé")))
		show(http.post(base + "/echo", "application/x-www-form-urlencoded", "a=1&name=form+user%21"))
		show(http.send("PUT", base + "/echo", map<string, string>{"X-List": "1"}, strings.repeat("é", 3000), 5000))
		show(http.send("GET", base + "/json", map<string, string>{"x-list": "a", "X-List": "b"}, "", 0))
		show(http.get(base + "/nothing"))
		show(http.send("HEAD", base + "/echo", map<string, string>{}, "", 0))
		l.close()
		println(<-stopped)
	case Err(e):
		println(e)
	}
	switch net.listen("127.0.0.1:0") {
	case Ok(l):
		run chunked(l)
		show(http.get("http://" + l.addr() + "/c"))
		l.close()
	case Err(e):
		println(e)
	}
	switch net.listen("127.0.0.1:0") {
	case Ok(l):
		stopped := make(chan string)
		run serveHTTP2(l, stopped)
		keepAlive(l.addr())
		l.close()
		println(<-stopped)
	case Err(e):
		println(e)
	}
	println(errOf(http.get("https://127.0.0.1:1/"), "refused"), errOf(http.get("ftp://x"), "invalid URL"),
		errOf(http.get("http:///x"), "invalid URL"), errOf(http.get("http://127.0.0.1:1/"), "refused"))
	println(http.escape("a b/c?d=é~"), http.unescape("a+b%2Fc%3fd%3D%C3%A9~%zz"), http.statusText(404))
}

func serveHTTP2(l net.Listener, out chan string) {
	switch http.serveOn(l, http.handlerOf(hello)) {
	case Ok(_):
		out <- "stopped"
	case Err(e):
		out <- e
	}
}
`
	want := `[client 0 190 client 1 4190 client 2 8190 client 3 12190 client 4 16190 client 5 20190]
[client 0 190 client 1 4190 client 2 8190 client 3 12190 client 4 16190 client 5 20190]
time limit
true true
time limit
has been closed not open not open
end true
refused host:port host:port unknown host
ping true
pong
time limit
listening listening
20 done done
ok
true
::1 8080 [::1]:8080 a.b:1
200 GET Ann & Bé 0 
200 POST form user! 21 
200 PUT ? 6000 
200 "a, b" 
404 no /nothing 
200  
stopped after 6
200 hello wwwwwwwwww a, b
10 true true true
stopped
refused invalid URL invalid URL refused
a%20b%2Fc%3Fd%3D%C3%A9~ a b/c?d=é~%zz Not Found
`
	got := runProgram(t, src, "")
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	// the same with poll() instead of epoll
	dir := t.TempDir()
	path := filepath.Join(dir, "prog.cgr")
	os.WriteFile(path, []byte(src), 0o644)
	exe := buildFile(t, path, "-g", "-fsanitize=address,undefined", "-fno-strict-aliasing", "-DCGR_NET_POLL")
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "CGR_TRACE=1")
	var se bytes.Buffer
	cmd.Stderr = &se
	out, err := cmd.Output()
	if err != nil || string(out) != want || !allFreed(se.String()) {
		t.Errorf("poll(): %v\n%s\n%s", err, out, se.String())
	}
}

// captureStdout runs f and gives what it wrote to stdout.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	w.Close()
	os.Stdout = old
	return <-done
}

// cgrc test: a project with a main program, a module with a private function, passing, failing, fatal, skipped and
// panicking tests.
func TestTestCommand(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler")
	}
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "lib"), 0o755)
	write := func(name, src string) { os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644) }
	write("main.cgr", "import \"lib/shapes\"\n\nfunc double(x int) int {\n\treturn x * 2\n}\n\nfunc main() {\n\tprintln(double(shapes.area(2, 3)))\n}\n")
	write("main_test.cgr", `func testDouble(t testing.T) {
	if double(3) != 6 {
		t.error("double(3) is wrong")
	}
}

func testFails(t testing.T) {
	got := double(2)
	t.logf("computing %d", got)
	if got != 5 {
		t.errorf("double(2) = %d, want %d", got, 5)
	}
}

func testFatal(t testing.T) {
	t.fatal("stop here")
	t.log("never")
}

func testPanics(t testing.T) {
	a := []int{1}
	println(a[3])
}

func testSkipped(t testing.T) {
	t.skip("not today")
}
`)
	write("lib/shapes.cgr", "func area(w, h int) int {\n\treturn mul(w, h)\n}\n\nprivate func mul(a, b int) int {\n\treturn a * b\n}\n")
	write("lib/shapes_test.cgr", "func testArea(t testing.T) {\n\tif area(2, 3) != 6 {\n\t\tt.errorf(\"area = %d\", area(2, 3))\n\t}\n}\n\nfunc testPrivate(t testing.T) {\n\tif mul(4, 5) != 20 {\n\t\tt.error(\"mul\")\n\t}\n}\n")
	var status int
	out := captureStdout(t, func() { status = testMain([]string{dir + "/..."}) })
	for _, want := range []string{
		"ok  \t" + filepath.Join(dir, "lib/shapes"),
		"--- FAIL: testFails", "main_test.cgr:9: computing 4", "main_test.cgr:11: double(2) = 4, want 5",
		"--- FAIL: testFatal", "main_test.cgr:16: stop here",
		"--- FAIL: testPanics", "panic: index out of range",
		"FAIL\t" + filepath.Join(dir, "main"),
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	for _, not := range []string{"never", "testDouble", "testSkipped", "testArea"} {
		if strings.Contains(out, not) {
			t.Errorf("%q should not be in:\n%s", not, out)
		}
	}
	if status != 1 {
		t.Errorf("status %d, want 1", status)
	}
	out = captureStdout(t, func() { status = testMain([]string{"-v", "-run", "Double|Skip", dir}) })
	for _, want := range []string{"=== RUN   testDouble", "--- PASS: testDouble", "main_test.cgr:26: not today", "--- SKIP: testSkipped", "ok  \t"} {
		if !strings.Contains(out, want) {
			t.Errorf("-v: missing %q in:\n%s", want, out)
		}
	}
	if status != 0 {
		t.Errorf("-run: status %d, want 0", status)
	}
	// a test with a wrong signature, and a test file on its own (without a module next to it)
	write("solo_test.cgr", "func add(a, b int) int { return a + b }\n\nfunc testAdd(t testing.T) {\n\tif add(1, 2) != 3 {\n\t\tt.error(\"bad\")\n\t}\n}\n\nfunc testBad(x int) {}\n")
	out = captureStdout(t, func() { status = testMain([]string{filepath.Join(dir, "solo_test.cgr")}) })
	if !strings.Contains(out, "test testBad must be func testBad(t testing.T)") || status != 1 {
		t.Errorf("wrong signature: %d\n%s", status, out)
	}
	write("solo_test.cgr", "func add(a, b int) int { return a + b }\n\nfunc testAdd(t testing.T) {\n\tif add(1, 2) != 3 {\n\t\tt.error(\"bad\")\n\t}\n}\n")
	out = captureStdout(t, func() { status = testMain([]string{filepath.Join(dir, "solo_test.cgr")}) })
	if !strings.Contains(out, "ok  \t") || status != 0 {
		t.Errorf("solo: %d\n%s", status, out)
	}
	// compile errors in t.errorf are checked like fmt.sprintf
	write("solo_test.cgr", "func testAdd(t testing.T) {\n\tt.errorf(\"%d\", \"x\")\n}\n")
	out = captureStdout(t, func() { status = testMain([]string{filepath.Join(dir, "solo_test.cgr")}) })
	if !strings.Contains(out, "%d needs an integer, not string") || !strings.Contains(out, "[build failed]") {
		t.Errorf("errorf: %d\n%s", status, out)
	}
}

// cgrc fmt -l / -w on files and directories.
func TestFmtCommand(t *testing.T) {
	dir := t.TempDir()
	messy := filepath.Join(dir, "a.cgr")
	os.WriteFile(messy, []byte("func main(){\nx:=1+2\nprintln(x)}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.cgr"), []byte("func main() {\n\tprintln(1)\n}\n"), 0o644)
	out := captureStdout(t, func() { fmtMain([]string{"-l", dir}) })
	if strings.TrimSpace(out) != messy {
		t.Errorf("-l: %q", out)
	}
	captureStdout(t, func() { fmtMain([]string{"-w", messy}) })
	b, _ := os.ReadFile(messy)
	if string(b) != "func main() {\n\tx := 1 + 2\n\tprintln(x) }\n" {
		t.Errorf("-w: %q", b)
	}
	os.WriteFile(messy, []byte("func main() { x := }\n"), 0o644)
	if status := fmtMain([]string{"-l", messy}); status != 2 {
		t.Errorf("a syntax error: status %d", status)
	}
}

// t.panics, t.panicsWith and testing.catch: the function runs in a copy of the process.
func TestPanicsInTests(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "calc.cgr"), []byte("func divide(a, b int) int {\n\treturn a / b\n}\n\nfunc at(a []int, i int) int {\n\treturn a[i]\n}\n\nfunc main() {\n\tprintln(divide(6, 3))\n}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "calc_test.cgr"), []byte(`func divideByZero() {
	println(divide(1, 0))
}

func outOfRange() {
	println(at([]int{1, 2}, 5))
}

func fine() {
	println("no panic here")
}

func testPanics(t testing.T) {
	t.panics(divideByZero)
	t.panicsWith(outOfRange, "index out of range")
}

func testWrongText(t testing.T) {
	t.panicsWith(outOfRange, "division")
}

func testNoPanic(t testing.T) {
	t.panics(fine)
}

func testCatch(t testing.T) {
	if msg := testing.catch(divideByZero) {
		t.logf("caught: %s", msg)
	} else {
		t.error("expected a panic")
	}
	if testing.catch(fine).isSome() {
		t.error("fine panicked")
	}
	println("still here")
}
`), 0o644)
	var status int
	out := captureStdout(t, func() { status = testMain([]string{"-v", dir}) })
	for _, want := range []string{
		"--- PASS: testPanics",
		"calc_test.cgr:19: the function panicked with \"index out of range (line 6)\", which does not contain \"division\"",
		"--- FAIL: testWrongText",
		"calc_test.cgr:23: the function did not panic", "--- FAIL: testNoPanic",
		"calc_test.cgr:28: caught: division by zero (line 2)", "still here", "--- PASS: testCatch",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if status != 1 {
		t.Errorf("status %d", status)
	}
	// the same under AddressSanitizer
	out = captureStdout(t, func() { status = testMain([]string{"-asan", "-run", "Panics|Catch", dir}) })
	if status != 0 || strings.Contains(out, "AddressSanitizer") {
		t.Errorf("-asan: %d\n%s", status, out)
	}
}

// A test that ends while a server connection waits for its handler passes under AddressSanitizer: when main returns,
// the objects of the waiting coroutines are released without closing their sockets, which the leak check reported.
func TestAsanServerBusyAtEnd(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil || runtime.GOOS == "windows" {
		t.Skip("no C compiler with AddressSanitizer")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "busy_test.cgr"), []byte(`import "http"
import "net"
import "testing"
import "time"

type Slow struct{}

func (s Slow) handle(r http.Request) http.Response {
	time.sleep(300 * time.MILLISECOND)
	return http.reply(200, "slow")
}

func testBusy(t testing.T) {
	l := net.listen("127.0.0.1:0") else err {
		t.fatal(err)
		return
	}
	run http.serveOn(l, Slow{})
	if http.send("GET", "http://" + l.addr() + "/", map<string, string>{}, "", 100).isOk() {
		t.error("no time limit")
	}
}
`), 0o644)
	var status int
	out := captureStdout(t, func() { status = testMain([]string{"-asan", dir}) })
	if status != 0 || strings.Contains(out, "Sanitizer") {
		t.Errorf("-asan: %d\n%s", status, out)
	}
}

// A select over channels and links together, under ThreadSanitizer: a channel case (this worker) and a link case
// (another worker) can fire at the same moment.
func TestMixedSelectThreadSanitizer(t *testing.T) {
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler found")
	}
	src, err := os.ReadFile("../../examples/mixedselect.cgr")
	if err != nil {
		t.Fatal(err)
	}
	csrc, err := compile(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cfile, exe := filepath.Join(dir, "p.c"), filepath.Join(dir, "p")
	os.WriteFile(cfile, []byte(csrc), 0o644)
	if out, err := exec.Command(cc, "-g", "-O1", "-pthread", "-fsanitize=thread", "-fno-strict-aliasing", "-o", exe, cfile, "-lm").CombinedOutput(); err != nil {
		t.Skipf("ThreadSanitizer not available: %v\n%s", err, out)
	}
	want, _ := os.ReadFile("../../examples/mixedselect.out")
	for i := 0; i < 5; i++ {
		var so, se bytes.Buffer
		cmd := exec.Command(exe)
		cmd.Stdout, cmd.Stderr = &so, &se
		if err := cmd.Run(); err != nil || strings.Contains(se.String(), "ThreadSanitizer") {
			t.Fatalf("run %d: %v\n%s", i, err, se.String())
		}
		if so.String() != string(want) {
			t.Fatalf("run %d: unexpected output\n%s", i, so.String())
		}
	}
}

// cgrc doc: the standard library, a declaration, a method, a search over all modules, a module of your own, private
// declarations, the source, and the JSON for the manual (every public function of the standard library has a comment).
func TestDocCommand(t *testing.T) {
	run := func(args ...string) (string, int) {
		var status int
		out := captureStdout(t, func() { status = docMain(args) })
		return out, status
	}
	expect := func(out string, status int, wants ...string) {
		t.Helper()
		if status != 0 {
			t.Errorf("status %d:\n%s", status, out)
		}
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Errorf("missing %q in:\n%s", w, out)
			}
		}
	}
	out, st := run()
	expect(out, st, "strings   working with text.", "net       TCP connections", "builtin")
	out, st = run("strings")
	expect(out, st, "module strings // the standard library", "func split(s, sep string) []string", "\nfunc trim(s string) string\n")
	if strings.Contains(out, "isWordByte") {
		t.Errorf("a private function is shown:\n%s", out)
	}
	out, st = run("strings.split")
	expect(out, st, "func split(s, sep string) []string\n    split splits s at every sep")
	out, st = run("strings", "Split") // case is ignored when nothing matches exactly
	expect(out, st, "func split(s, sep string)")
	out, st = run("net.Conn")
	expect(out, st, "type Conn struct { ... }\n    Conn is a TCP connection", "func (c Conn) readLine() Option<string>")
	out, st = run("net.Conn.readLine")
	expect(out, st, "readLine reads the next line")
	out, st = run("readLine") // in every module
	expect(out, st, "module net", "module os")
	out, st = run("fmt.sscanf") // written by the compiler
	expect(out, st, "func sscanf(text string, format string, variables ...) Result<int, string>")
	out, st = run("testing.T.errorf")
	expect(out, st, "func (t T) errorf(format string, args ...)")
	out, st = run("-src", "strings.trim")
	expect(out, st, "func trim(s string) string {", "\n}\n")
	out, st = run("-u", "strings.isWordByte")
	expect(out, st, "func isWordByte(c byte) bool")
	out, st = run("builtin")
	expect(out, st, "println(x, ...)", "o.isSome()")
	if _, st := run("strings.splt"); st != 1 {
		t.Errorf("an unknown name: status %d", st)
	}
	// a module of your own
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "geo"), 0o755)
	os.WriteFile(filepath.Join(dir, "geo", "shape.cgr"), []byte("// shape: shapes.\n\n// Circle is round.\ntype Circle struct {\n\tr float\n}\n\n// area of the circle.\nfunc (c Circle) area() float {\n\treturn 3.14 * c.r * c.r\n}\n\nprivate func helper() {}\n\nconst PI = 3.14 // about\n"), 0o644)
	wd, _ := os.Getwd()
	os.Chdir(dir)
	defer os.Chdir(wd)
	out, st = run("geo/shape")
	expect(out, st, "module shape // import \"geo/shape\"", "shape: shapes.", "const PI = 3.14", "type Circle struct { ... }\n    func (c Circle) area() float")
	out, st = run("geo/shape.Circle.area")
	expect(out, st, "func (c Circle) area() float\n    area of the circle.")
	out, st = run("-all", "geo/shape")
	expect(out, st, "type Circle struct {\n\tr float\n}\n    Circle is round.")
	os.Chdir(wd)
	// JSON: every public function and type of the standard library is documented
	out, st = run("-json")
	expect(out, st)
	var mods map[string]struct {
		Doc     string
		Entries []struct{ Kind, Name, Recv, Sig, Doc string }
	}
	if err := json.Unmarshal([]byte(out), &mods); err != nil {
		t.Fatal(err)
	}
	for name, m := range mods {
		if m.Doc == "" {
			t.Errorf("module %s has no comment at the top", name)
		}
		for _, e := range m.Entries {
			if e.Doc == "" && e.Kind != "const" {
				t.Errorf("%s.%s has no comment", name, strings.TrimPrefix(e.Recv+"."+e.Name, "."))
			}
		}
	}
}

// The module zip against Go's archive/zip: an archive from Go (with data descriptors, as the Wails designer's .gui
// files) is read by cgr, and an archive from cgr is read and checked by Go.
func TestZip(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: "gui.json", Method: zip.Deflate, Modified: time.Date(2025, 3, 4, 5, 6, 8, 0, time.Local)})
	w.Write(bytes.Repeat([]byte(`{"version":1}`), 500))
	w, _ = zw.Create("stored/naïve.txt")
	w.Write([]byte("x"))
	w, _ = zw.CreateHeader(&zip.FileHeader{Name: "empty", Method: zip.Store})
	zw.Close()
	os.WriteFile(filepath.Join(dir, "go.zip"), buf.Bytes(), 0o644)
	src := `func main() {
	b := os.readBytes("` + filepath.ToSlash(dir) + `/go.zip") else {
		panic("readBytes")
	}
	files := zip.read(b) else {
		panic("read")
	}
	for _, f := range files {
		println(f.name, f.data.len(), f.modified.year())
	}
	println(string(files[0].data[..13]), files[0].modified.month(), files[0].modified.second())
	out := zip.write([]zip.File{zip.File{name: "a/b.txt", data: []byte(strings.repeat("ab", 3000))}, zip.File{name: "tiny", data: []byte("t")}})
	os.writeBytes("` + filepath.ToSlash(dir) + `/cgr.zip", out) else {
		panic("write")
	}
	println(zip.read(out[..out.len() - 30]), zip.readLimit(out, 10))
}
`
	want := "gui.json 6500 2025\nstored/naïve.txt 1 1980\nempty 0 1980\n{\"version\":1} 3 8\nErr(zip: it is not a zip archive) Err(zip: a/b.txt is too large)\n"
	got := runProgram(t, src, "")
	got = regexp.MustCompile(`naïve.txt 1 \d+\nempty 0 \d+`).ReplaceAllString(got, "naïve.txt 1 1980\nempty 0 1980")
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	zr, err := zip.OpenReader(filepath.Join(dir, "cgr.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for i, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc) // (checks the CRC-32)
		rc.Close()
		if err != nil || (i == 0 && (f.Name != "a/b.txt" || f.Method != zip.Deflate || string(data) != strings.Repeat("ab", 3000))) ||
			(i == 1 && (f.Name != "tiny" || f.Method != zip.Store || string(data) != "t")) {
			t.Errorf("%d %s: %v %q", i, f.Name, err, data)
		}
	}
}
