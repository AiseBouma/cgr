// vsgo compares cgr with Go: the same algorithms in both languages; it builds them, checks that the
// output is equal and then runs them several times. Usage (from the project directory):
//
//	cgrc/bootstrap.sh bin/cgrc
//	go run ./bench/vsgo [-runs 5] [-only fib,list] [-cgrc bin/cgrc]
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

type result struct {
	wall []time.Duration
	cpu  []time.Duration
	rss  []int64 // KB
	out  string
}

func median(d []time.Duration) time.Duration {
	s := append([]time.Duration(nil), d...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[len(s)/2]
}

func medianInt(d []int64) int64 {
	s := append([]int64(nil), d...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[len(s)/2]
}

func run(bin string, runs int) (*result, error) {
	r := &result{}
	for i := 0; i < runs; i++ {
		var out bytes.Buffer
		cmd := exec.Command(bin)
		cmd.Stdout = &out
		start := time.Now()
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("%s: %v", bin, err)
		}
		r.wall = append(r.wall, time.Since(start))
		ru := cmd.ProcessState.SysUsage().(*syscall.Rusage)
		r.cpu = append(r.cpu, cmd.ProcessState.UserTime()+cmd.ProcessState.SystemTime())
		r.rss = append(r.rss, int64(ru.Maxrss))
		r.out = out.String()
	}
	return r, nil
}

func main() {
	runs := flag.Int("runs", 5, "number of runs per program (the median is reported)")
	only := flag.String("only", "", "comma-separated list of programs (default: all)")
	cgrc, _ := filepath.Abs("bin/cgrc")
	cgrcFlag := flag.String("cgrc", cgrc, "path to the cgr compiler")
	flag.Parse()

	dirs, _ := filepath.Glob("bench/vsgo/progs/*")
	tmp, _ := os.MkdirTemp("", "vsgo")
	defer os.RemoveAll(tmp)

	fmt.Printf("| program | Go (median) | cgr (median) | cgr/Go | CPU Go | CPU cgr | memory Go | memory cgr |\n")
	fmt.Printf("|---|---|---|---|---|---|---|---|\n")
	for _, d := range dirs {
		name := filepath.Base(d)
		if *only != "" && !strings.Contains(","+*only+",", ","+name+",") {
			continue
		}
		goBin := filepath.Join(tmp, name+".go")
		if out, err := exec.Command("go", "build", "-o", goBin, "./"+d).CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "go build %s: %v\n%s", name, err, out)
			os.Exit(1)
		}
		src := filepath.Join(tmp, name+".cgr")
		b, _ := os.ReadFile(filepath.Join(d, name+".cgr"))
		os.WriteFile(src, b, 0o644)
		cgrBin := filepath.Join(tmp, name+".cgrbin")
		if out, err := exec.Command(*cgrcFlag, "-o", cgrBin, src).CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "cgrc %s: %v\n%s", name, err, out)
			os.Exit(1)
		}
		rg, err := run(goBin, *runs)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		rc, err := run(cgrBin, *runs)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		note := ""
		if rg.out != rc.out {
			note = " ⚠ output differs"
		}
		wg, wc := median(rg.wall), median(rc.wall)
		fmt.Printf("| %s | %.3f s | %.3f s | %.2fx | %.3f s | %.3f s | %d MB | %d MB |%s\n", name,
			wg.Seconds(), wc.Seconds(), wc.Seconds()/wg.Seconds(),
			median(rg.cpu).Seconds(), median(rc.cpu).Seconds(),
			medianInt(rg.rss)/1024, medianInt(rc.rss)/1024, note)
	}
}
