package main

import "fmt"

type Node struct {
	val  int
	next *Node
}

func main() {
	var h *Node
	for i := 0; i < 1000000; i++ {
		h = &Node{val: i, next: h}
	}
	total := 0
	for r := 0; r < 50; r++ {
		for p := h; p != nil; p = p.next {
			total += p.val
		}
	}
	fmt.Println(total)
}
