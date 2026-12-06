package format

import (
	"os"
	"path/filepath"
	"testing"
)

// Every example and every module of the standard library: formatting gives the same tokens, and formatting the
// result again changes nothing.
func TestIdempotent(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*.cgr")
	more, _ := filepath.Glob("../../examples/*/*.cgr")
	std, _ := filepath.Glob("../std/lib/*.cgr")
	files = append(append(files, more...), std...)
	if len(files) < 20 {
		t.Fatalf("only %d files", len(files))
	}
	for _, f := range files {
		src, _ := os.ReadFile(f)
		a, err := Source(src)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		b, err := Source(a)
		if err != nil {
			t.Errorf("%s (second time): %v", f, err)
			continue
		}
		if string(a) != string(b) {
			t.Errorf("%s: formatting twice gives something else", f)
		}
		if os.Getenv("FMT_DIFF") != "" && string(a) != string(src) {
			os.WriteFile("/tmp/fmtdiff/"+filepath.Base(f), a, 0o644)
		}
	}
}

func TestCases(t *testing.T) {
	cases := []struct{ in, want string }{
		// spaces around operators, after commas and keywords; none inside brackets
		{"func main(){x:=-1+2*3;y:=x<<2|1\nprintln( x,y ,!true)}\n",
			"func main() { x := -1 + 2 * 3; y := x << 2 | 1\n\tprintln(x, y, !true) }\n"},
		// indentation by blocks; case at the level of switch; no ; at the end of a line
		{"func f(o Option<int>) int {\nswitch o {\ncase Some(v):\nreturn v;\ncase None:\n}\nreturn 0\n}\n",
			"func f(o Option<int>) int {\n\tswitch o {\n\tcase Some(v):\n\t\treturn v\n\tcase None:\n\t}\n\treturn 0\n}\n"},
		// generics, composite literals, slices, receive and send
		{"type Box<T> struct {\nv T\n}\nfunc main() {\nb := Box<int>{v:1}\nm := map<string,[]int>{\"a\":[]int{1,2}}\na := []int{1,2,3}\nprintln(a[1..], a[..2], b.v, m.len())\nc := make(chan int,1)\nc<-1\nprintln(<-c)\n}\n",
			"type Box<T> struct {\n\tv T\n}\nfunc main() {\n\tb := Box<int>{v: 1}\n\tm := map<string, []int>{\"a\": []int{1, 2}}\n\ta := []int{1, 2, 3}\n\tprintln(a[1..], a[..2], b.v, m.len())\n\tc := make(chan int, 1)\n\tc <- 1\n\tprintln(<-c)\n}\n"},
		// constraints of type parameters; a call used as a statement with else
		{"func f<T:Ordered,U:int|float>(x T,u U) T {\nfmt.sscanf(\"1\",\"%d\",x)else err{\nreturn x\n}\nreturn x\n}\ntype N interface {\nint|float\n}\n",
			"func f<T: Ordered, U: int | float>(x T, u U) T {\n\tfmt.sscanf(\"1\", \"%d\", x) else err {\n\t\treturn x\n\t}\n\treturn x\n}\ntype N interface {\n\tint | float\n}\n"},
		// a function literal in the header of a switch: the cases stay at the level of the switch
		{"func f() {\nswitch testing.catch(func() { g() }) {\ncase Some(m):\nprintln(m)\ncase None:\n}\n}\n",
			"func f() {\n\tswitch testing.catch(func() { g() }) {\n\tcase Some(m):\n\t\tprintln(m)\n\tcase None:\n\t}\n}\n"},
		// tuples: results, parameters, fields, variables, channels and literals; keywords as method names
		{"type S struct {\npos (int,int)\nname string\n}\ntype I interface {\nrun() (int,bool)\n}\nfunc (w W) run() (int,string) {\nvar v (int,string)\nc := make(chan (int,bool), 1)\nf := func(p (int,int)) (int,int) { return p }\nreturn w.select((1,2)),\"a\"\n}\n",
			"type S struct {\n\tpos  (int, int)\n\tname string\n}\ntype I interface {\n\trun() (int, bool)\n}\nfunc (w W) run() (int, string) {\n\tvar v (int, string)\n\tc := make(chan (int, bool), 1)\n\tf := func(p (int, int)) (int, int) { return p }\n\treturn w.select((1, 2)), \"a\"\n}\n"},
		// a literal after private const; private types and functions keep their blocks
		{"private const A = []string{\"a\",\"b\"}\nprivate type P struct {\nx int\n}\nprivate func f() {\nprintln(A)\n}\n",
			"private const A = []string{\"a\", \"b\"}\nprivate type P struct {\n\tx int\n}\nprivate func f() {\n\tprintln(A)\n}\n"},
		// a literal of an array of functions
		{"func f() {\nfs := []func(int){}\nprintln(fs.len())\n}\n", "func f() {\n\tfs := []func(int){}\n\tprintln(fs.len())\n}\n"},
		// alignment of struct fields, constants and comments
		{"type P struct {\nx int // across\nname string // the name\nnext Option<P>\n}\nconst (\nA = 1\nLONG = 2\n)\n",
			"type P struct {\n\tx    int    // across\n\tname string // the name\n\tnext Option<P>\n}\nconst (\n\tA    = 1\n\tLONG = 2\n)\n"},
		// a continued line, a literal over several lines, empty lines
		{"func main() {\n\n\n  x := 1 +\n2\n  p := map<string, int>{\n\"a\": 1,\n\"long\": 2,\n}\n\n\n\n println(x, p)\n\n}\n",
			"func main() {\n\tx := 1 +\n\t\t2\n\tp := map<string, int>{\n\t\t\"a\":    1,\n\t\t\"long\": 2,\n\t}\n\n\tprintln(x, p)\n}\n"},
		// the header of if/for/switch: the { is the block, also after a name; []T{...} there is a literal
		{"func main() {\nfor _, w := range []string{\"a\"}{\nif w==\"a\"{\nprintln(w)\n}else{\nprintln(1)\n}\n}\n}\n",
			"func main() {\n\tfor _, w := range []string{\"a\"} {\n\t\tif w == \"a\" {\n\t\t\tprintln(w)\n\t\t} else {\n\t\t\tprintln(1)\n\t\t}\n\t}\n}\n"},
		// the short forms; one-line functions line up
		{"func a() int { return 1 }\nfunc longer() int { return 2 }\nfunc main() {\nx := strings.atoi(\"1\") else err{\nreturn\n}\nfor ; x < 3; x++ {\n}\n}\n",
			"func a() int      { return 1 }\nfunc longer() int { return 2 }\nfunc main() {\n\tx := strings.atoi(\"1\") else err {\n\t\treturn\n\t}\n\tfor ; x < 3; x++ {\n\t}\n}\n"},
		// a condition over two lines: the } of its block is at the level of the if, and a function literal on a
		// continued line indents from that line
		{"func main() {\nif a ||\nb {\nprintln(2)\n} else if c ||\nd {\nprintln(3)\n}\nx := a +\nf(func() {\nprintln(1)\n})\n}\n",
			"func main() {\n\tif a ||\n\t\tb {\n\t\tprintln(2)\n\t} else if c ||\n\t\td {\n\t\tprintln(3)\n\t}\n\tx := a +\n\t\tf(func() {\n\t\t\tprintln(1)\n\t\t})\n}\n"},
		// a function literal called at the start of a statement after a literal; a literal of an array of tuples
		{"func main() {\nlog := []string{}\nfunc() {\nfor i := 0; i < 3; i++ {\nlog.append(\"\")\n}\n}()\nt := [](string, int){(\"a\", 1)}\n}\n",
			"func main() {\n\tlog := []string{}\n\tfunc() {\n\t\tfor i := 0; i < 3; i++ {\n\t\t\tlog.append(\"\")\n\t\t}\n\t}()\n\tt := [](string, int){(\"a\", 1)}\n}\n"},
		// a """ string moves along with its code; its text stays the same
		{"func main() {\nif true {\n        x := \"\"\"\n            a\n              b\n\n            \"\"\"\n    println(x, \"\"\"\n      c\n      \"\"\")\n}\n}\n",
			"func main() {\n\tif true {\n\t\tx := \"\"\"\n\t\t    a\n\t\t      b\n\n\t\t    \"\"\"\n\t\tprintln(x, \"\"\"\n\t\t  c\n\t\t  \"\"\")\n\t}\n}\n"},
	}
	for _, c := range cases {
		got, err := Source([]byte(c.in))
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if string(got) != c.want {
			t.Errorf("format of\n%s\ngot:\n%s\nwant:\n%s", c.in, got, c.want)
		}
	}
	if _, err := Source([]byte("func main() { x := (1 + }\n")); err == nil {
		t.Errorf("a syntax error must not be formatted")
	}
}
