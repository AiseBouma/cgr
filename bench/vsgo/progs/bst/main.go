package main

import "fmt"

type Tree struct {
	key         int
	left, right *Tree
}

func insert(t *Tree, k int) *Tree {
	if t == nil {
		return &Tree{key: k}
	}
	if k < t.key {
		t.left = insert(t.left, k)
	} else if k > t.key {
		t.right = insert(t.right, k)
	}
	return t
}

func height(t *Tree) int {
	if t == nil {
		return 0
	}
	l := height(t.left)
	r := height(t.right)
	if l > r {
		return l + 1
	}
	return r + 1
}

func sum(t *Tree) int {
	if t == nil {
		return 0
	}
	return sum(t.left) + t.key + sum(t.right)
}

func main() {
	x := 12345
	var root *Tree
	for i := 0; i < 500000; i++ {
		x = (x*1103515245 + 12345) % 2147483648
		root = insert(root, x)
	}
	fmt.Println(height(root), sum(root))
}
