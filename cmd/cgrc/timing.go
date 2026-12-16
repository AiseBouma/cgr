package main

// Timing of a build: with the environment variable CGR_TIME set (to anything but 0), cgrc reports on stderr how long
// each step took, so a slow build can be explained: loading and checking, generating C, compiling (each part, or
// the whole program), linking. The program itself (also its window, with the module webview) reports its own steps
// with the same variable.

import (
	"fmt"
	"os"
	"sort"
	"sync"
	"time"
)

var (
	timingOn    = os.Getenv("CGR_TIME") != "" && os.Getenv("CGR_TIME") != "0"
	timingStart = time.Now()
	timingLast  = timingStart
	timingMu    sync.Mutex
)

// tmark reports a step that ends now: its own duration and the time since cgrc started.
func tmark(step string) {
	if !timingOn {
		return
	}
	timingMu.Lock()
	defer timingMu.Unlock()
	now := time.Now()
	fmt.Fprintf(os.Stderr, "[cgrc time] %-34s %7.3fs   (at %.3fs)\n", step, now.Sub(timingLast).Seconds(), now.Sub(timingStart).Seconds())
	timingLast = now
}

// tparts reports the parts that were compiled, slowest first (at most 10), with the time each took.
func tparts(names []string, secs []float64) {
	if !timingOn || len(names) == 0 {
		return
	}
	idx := make([]int, len(names))
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(a, b int) bool { return secs[idx[a]] > secs[idx[b]] })
	for k, i := range idx {
		if k == 10 {
			fmt.Fprintf(os.Stderr, "[cgrc time]   ... and %d more\n", len(idx)-10)
			break
		}
		fmt.Fprintf(os.Stderr, "[cgrc time]   part %-28s %7.3fs\n", names[i], secs[i])
	}
}
