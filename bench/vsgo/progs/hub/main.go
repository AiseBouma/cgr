package main

import "fmt"

type Node struct {
	val  int
	next *Node
	link *Node
}

func main() {
	hubA := &Node{val: 1}
	hubB := &Node{val: 2}
	first := &Node{val: 0}
	h := first
	for i := 1; i < 1000; i++ {
		h = &Node{val: i, next: h}
	}
	first.next = h // ring of 1000 objects
	p := h
	total := 0
	// Every round of 1000 steps hangs all 1000 objects on hubA, the next round on hubB:
	// one object with 1000 incoming references that disappear again in the same order.
	for i := 0; i < 2000000; i++ {
		if (i/1000)%2 == 0 {
			p.link = hubA
		} else {
			p.link = hubB
		}
		total += p.link.val
		p = p.next
	}
	fmt.Println(total)
}
