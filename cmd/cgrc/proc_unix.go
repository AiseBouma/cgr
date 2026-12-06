//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// newGroup starts c in a process group of its own, so killGroup ends it with its children.
func newGroup(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func killGroup(c *exec.Cmd) {
	syscall.Kill(-c.Process.Pid, syscall.SIGTERM)
	c.Process.Kill()
}
