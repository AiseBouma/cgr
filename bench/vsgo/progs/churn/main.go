package main

import "fmt"

type Node struct {
	val int
}

// noinline: otherwise Go would put the object on the stack or optimize it away entirely.
//
//go:noinline
func newNode(v int) *Node {
	return &Node{val: v}
}

func main() {
	total := 0
	for i := 0; i < 20000000; i++ {
		n := newNode(i)
		total += n.val
	}
	fmt.Println(total)
}
