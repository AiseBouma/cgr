package main

import (
	"os/exec"
	"runtime"
	"testing"
	"time"
)

// A program ends while a worker waits for input on stdin, which stays open: at the end of main, with os.exit and with a
// panic it must end, with its exit code, instead of hanging (testdata/readerexit.cgr). The waiting read held the lock
// of stdin, and exit() waited for that lock to flush the streams.
func TestEndWhileReading(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("run by the Windows test kit")
	}
	exe := buildFile(t, "testdata/readerexit.cgr")
	for _, c := range []struct {
		how  string
		code int
	}{{"end", 0}, {"exit", 3}, {"panic", 2}} {
		cmd := exec.Command(exe, c.how)
		in, err := cmd.StdinPipe() // (kept open until the program has ended)
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
			if code := cmd.ProcessState.ExitCode(); code != c.code {
				t.Errorf("%s: exit code %d, want %d", c.how, code, c.code)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("%s: the program did not end", c.how)
			cmd.Process.Kill()
			<-done
		}
		in.Close()
	}
}
