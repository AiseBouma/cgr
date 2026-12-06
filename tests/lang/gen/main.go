// Command gen writes the test vectors of tests/lang/testdata: operations on numbers with their results, computed by
// Go with the rules of cgr (which are those of Go, except where noted). Run it from tests/lang: go run ./gen
package main

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"strconv"
	"strings"
)

var r = rand.New(rand.NewSource(1))

func edgeInts() []int64 {
	return []int64{0, 1, -1, 2, -2, 3, 7, 8, 63, 64, 65, 100, -100, 255, 256, 1 << 31, -(1 << 31), 1<<31 - 1, 1 << 32,
		1<<62 + 12345, math.MaxInt64, math.MinInt64, math.MaxInt64 - 1, math.MinInt64 + 1, 1000000007, -999999999999}
}

func randInt() int64 {
	switch r.Intn(4) {
	case 0:
		e := edgeInts()
		return e[r.Intn(len(e))]
	case 1:
		return int64(r.Intn(2000) - 1000)
	case 2:
		return int64(r.Uint64())
	default:
		return int64(r.Int31()) - 1<<30
	}
}

func ints(w *strings.Builder) {
	ops := []string{"+", "-", "*", "/", "%", "&", "|", "^", "&^", "<<", ">>", "<", "==", "neg", "not"}
	for i := 0; i < 4000; i++ {
		op := ops[i%len(ops)]
		a, b := randInt(), randInt()
		var want string
		switch op {
		case "+":
			want = fmt.Sprint(a + b)
		case "-":
			want = fmt.Sprint(a - b)
		case "*":
			want = fmt.Sprint(a * b)
		case "/", "%":
			if b == 0 {
				want = "panic"
			} else if op == "/" {
				want = fmt.Sprint(a / b)
			} else {
				want = fmt.Sprint(a % b)
			}
		case "&":
			want = fmt.Sprint(a & b)
		case "|":
			want = fmt.Sprint(a | b)
		case "^":
			want = fmt.Sprint(a ^ b)
		case "&^":
			want = fmt.Sprint(a &^ b)
		case "<<", ">>":
			b = int64(r.Intn(140) - 5)
			if b < 0 {
				want = "panic"
			} else if op == "<<" {
				want = fmt.Sprint(a << uint64(b))
			} else {
				want = fmt.Sprint(a >> uint64(b))
			}
		case "<":
			want = fmt.Sprint(a < b)
		case "==":
			if r.Intn(3) == 0 {
				b = a
			}
			want = fmt.Sprint(a == b)
		case "neg":
			want = fmt.Sprint(-a)
		case "not":
			want = fmt.Sprint(^a)
		}
		fmt.Fprintf(w, "%s %d %d %s\n", op, a, b, want)
	}
	// the corners that C does not define: MIN / -1 and MIN % -1
	fmt.Fprintf(w, "/ %d -1 %d\n", int64(math.MinInt64), int64(math.MinInt64))
	fmt.Fprintf(w, "%% %d -1 0\n", int64(math.MinInt64))
}

func uints(w *strings.Builder) {
	ops := []string{"+", "-", "*", "/", "%", "&", "|", "^", "<<", ">>", "<", "not"}
	for i := 0; i < 3000; i++ {
		op := ops[i%len(ops)]
		a, b := uint64(randInt()), uint64(randInt())
		var want string
		switch op {
		case "+":
			want = fmt.Sprint(a + b)
		case "-":
			want = fmt.Sprint(a - b)
		case "*":
			want = fmt.Sprint(a * b)
		case "/", "%":
			if b == 0 {
				want = "panic"
			} else if op == "/" {
				want = fmt.Sprint(a / b)
			} else {
				want = fmt.Sprint(a % b)
			}
		case "&":
			want = fmt.Sprint(a & b)
		case "|":
			want = fmt.Sprint(a | b)
		case "^":
			want = fmt.Sprint(a ^ b)
		case "<<", ">>":
			b = uint64(r.Intn(130))
			if op == "<<" {
				want = fmt.Sprint(a << b)
			} else {
				want = fmt.Sprint(a >> b)
			}
		case "<":
			want = fmt.Sprint(a < b)
		case "not":
			want = fmt.Sprint(^a)
		}
		fmt.Fprintf(w, "%s %d %d %s\n", op, a, b, want)
	}
}

func bytes(w *strings.Builder) {
	ops := []string{"+", "-", "*", "/", "%", "&", "|", "^", "<<", ">>", "<", "not"}
	for i := 0; i < 2000; i++ {
		op := ops[i%len(ops)]
		a, b := byte(r.Intn(256)), byte(r.Intn(256))
		if r.Intn(5) == 0 {
			b = []byte{0, 1, 255, 128, 127}[r.Intn(5)]
		}
		var want string
		switch op {
		case "+":
			want = fmt.Sprint(a + b)
		case "-":
			want = fmt.Sprint(a - b)
		case "*":
			want = fmt.Sprint(a * b)
		case "/", "%":
			if b == 0 {
				want = "panic"
			} else if op == "/" {
				want = fmt.Sprint(a / b)
			} else {
				want = fmt.Sprint(a % b)
			}
		case "&":
			want = fmt.Sprint(a & b)
		case "|":
			want = fmt.Sprint(a | b)
		case "^":
			want = fmt.Sprint(a ^ b)
		case "<<", ">>":
			b = byte(r.Intn(20))
			if op == "<<" {
				want = fmt.Sprint(a << b)
			} else {
				want = fmt.Sprint(a >> b)
			}
		case "<":
			want = fmt.Sprint(a < b)
		case "not":
			want = fmt.Sprint(^a)
		}
		fmt.Fprintf(w, "%s %d %d %s\n", op, a, b, want)
	}
}

func randFloat() float64 {
	switch r.Intn(6) {
	case 0:
		e := []float64{0, 1, -1, 0.1, 0.2, 0.3, 0.5, 1.5, 2.5, -2.5, 1e300, -1e300, 1e-300, 5e-324, math.MaxFloat64,
			math.SmallestNonzeroFloat64, math.Inf(1), math.Inf(-1), math.NaN(), math.Copysign(0, -1), 1e21, 1e20, 123456789012345678,
			9007199254740993, 0.000001, 0.0000001, 100, 1e6, 3.141592653589793}
		return e[r.Intn(len(e))]
	case 1:
		return float64(r.Intn(2000)-1000) / 8
	case 2:
		return math.Float64frombits(r.Uint64())
	case 3:
		return r.NormFloat64() * math.Pow(10, float64(r.Intn(40)-20))
	default:
		return r.Float64() * 1000
	}
}

// show is %v as cgr prints a float (that of Go).
func show(f float64) string {
	return fmt.Sprint(f)
}

// lit writes a float so that cgr reads it back exactly (17 digits), or a name.
func lit(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	case f == 0 && math.Signbit(f):
		return "-0"
	}
	return strconv.FormatFloat(f, 'g', 17, 64)
}

// toInt is int(f) in cgr: rounded half away from zero, saturated at the limits (NaN: 0).
func toInt(f float64) int64 {
	if math.IsNaN(f) {
		return 0
	}
	x := math.Round(f)
	if x >= 9223372036854775807 {
		return math.MaxInt64
	}
	if x <= -9223372036854775808 {
		return math.MinInt64
	}
	return int64(x)
}

func floats(w *strings.Builder) {
	ops := []string{"+", "-", "*", "/", "<", "==", "show", "int", "neg"}
	for i := 0; i < 4000; i++ {
		op := ops[i%len(ops)]
		a, b := randFloat(), randFloat()
		var want string
		switch op {
		case "+":
			want = show(a + b)
		case "-":
			want = show(a - b)
		case "*":
			want = show(a * b)
		case "/":
			want = show(a / b)
		case "<":
			want = fmt.Sprint(a < b)
		case "==":
			if r.Intn(3) == 0 {
				b = a
			}
			want = fmt.Sprint(a == b)
		case "show":
			want = show(a)
		case "int":
			want = fmt.Sprint(toInt(a))
		case "neg":
			want = show(-a)
		}
		fmt.Fprintf(w, "%s %s %s %s\n", op, lit(a), lit(b), want)
	}
	// int to float and back
	for _, n := range edgeInts() {
		fmt.Fprintf(w, "float %d 0 %s\n", n, show(float64(n)))
	}
}

func main() {
	for name, f := range map[string]func(*strings.Builder){"ints": ints, "uints": uints, "bytes": bytes, "floats": floats} {
		var w strings.Builder
		f(&w)
		if err := os.WriteFile("testdata/"+name+".txt", []byte(w.String()), 0o644); err != nil {
			panic(err)
		}
	}
}
