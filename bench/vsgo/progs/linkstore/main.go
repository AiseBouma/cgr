package main

import "fmt"

type Node struct {
	val  int
	next *Node
	link *Node
}

func main() {
	first := &Node{val: 0}
	h := first
	for i := 1; i < 1000; i++ {
		h = &Node{val: i, next: h}
	}
	first.next = h // ring of 1000 objects
	p := h
	total := 0
	// Every round of 1000 steps changes the target of every link field (next <-> next.next),
	// so every assignment really changes a reference.
	for i := 0; i < 20000000; i++ {
		if (i/1000)%2 == 0 {
			p.link = p.next
		} else {
			p.link = p.next.next
		}
		total += p.link.val
		p = p.next
	}
	fmt.Println(total)
}
