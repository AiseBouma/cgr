//go:build windows

package main

import (
	"os/exec"
	"strconv"
)

func newGroup(c *exec.Cmd) {}

// killGroup ends c and the processes it started (npm starts node).
func killGroup(c *exec.Cmd) {
	exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(c.Process.Pid)).Run()
	c.Process.Kill()
}
