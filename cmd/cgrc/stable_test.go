package main

import (
	"regexp"
	"strings"
	"testing"
)

// The C code of a module does not depend on the rest of the program (the first step towards compiling modules
// separately): the functions of the standard library, of a module of the program and of a map instance come out the
// same in a program with other modules, types and functions around them.
func TestStableCNames(t *testing.T) {
	geo := "type P struct {\n\tx, y int\n}\n\nfunc area(p P) int {\n\tif p.x < 0 {\n\t\tpanic(\"negative\")\n\t}\n\treturn p.x * p.y\n}\n"
	small := project(t, map[string]string{
		"lib/geo.cgr": geo,
		"main.cgr": "import \"lib/geo\"\nfunc main() {\n\tprintln(strings.upper(\"x\"), strings.split(\"a,b\", \",\"), geo.area(geo.P{x: 2, y: 3}))\n" +
			"\tm := map<string, int>{\"a\": 1}\n\tprintln(m, json.encode(m))\n}\n",
	})
	big := project(t, map[string]string{
		"lib/geo.cgr":   geo,
		"aaa/first.cgr": "type Q struct {\n\tname string\n}\n\nfunc hello(q Q) string {\n\treturn \"hi \" + q.name\n}\n",
		"main.cgr": "import \"aaa/first\"\nimport \"lib/geo\"\n\ntype Box struct {\n\titems []string\n\tseen  set<int>\n}\n\nfunc main() {\n" +
			"\tb := Box{items: {\"q\"}}\n\tb.seen.add(3)\n\tprintln(b == Box{items: {\"q\"}, seen: {3}}, first.hello(first.Q{name: \"x\"}))\n" +
			"\trun func() {\n\t\tprintln(strings.repeat(\"z\", 2))\n\t}()\n" +
			"\tprintln(strings.upper(\"x\"), strings.split(\"a,b\", \",\"), geo.area(geo.P{x: 2, y: 3}))\n" +
			"\tm := map<string, int>{\"a\": 1}\n\tprintln(m, json.encode(m), []int{3, 1}.sort(), time.now().year() > 2000)\n}\n",
	})
	funcs := func(file string) map[string]string {
		cfileName = "p.c"
		csrc, _, err := compileProgram(file)
		if err != nil {
			t.Fatal(err)
		}
		// (the folder of the project is not part of the comparison)
		csrc = strings.ReplaceAll(csrc, strings.TrimSuffix(file, "main.cgr"), "<dir>/")
		out := map[string]string{}
		lines := strings.Split(csrc, "\n")
		start := regexp.MustCompile(`^static .*?\b(cgr_\w+)\(.*\) \{$`)
		for i := 0; i < len(lines); i++ {
			if m := start.FindStringSubmatch(lines[i]); m != nil {
				j := i + 1
				for j < len(lines) && lines[j] != "}" {
					j++
				}
				out[m[1]] = strings.Join(lines[i:j+1], "\n")
				i = j
			}
		}
		return out
	}
	a, b := funcs(small), funcs(big)
	n := 0
	for name, code := range a {
		if name == "cgr_fn_main" {
			continue
		}
		if other, ok := b[name]; !ok {
			t.Errorf("%s is missing in the bigger program", name)
		} else if other != code {
			t.Errorf("%s differs:\n%s\n----\n%s", name, code, other)
		} else {
			n++
		}
	}
	for _, want := range []string{"cgr_fn_s_strings__upper", "cgr_fn_u_lib_geo__area"} {
		if a[want] == "" {
			t.Errorf("no function %s", want)
		}
	}
	if n < 100 {
		t.Errorf("only %d functions compared", n)
	}
}
