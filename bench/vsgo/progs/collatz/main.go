package main

import "fmt"

func main() {
	best := 0
	bestN := 0
	for n := 1; n < 3000000; n++ {
		x := n
		steps := 0
		for x != 1 {
			if x%2 == 0 {
				x /= 2
			} else {
				x = 3*x + 1
			}
			steps++
		}
		if steps > best {
			best = steps
			bestN = n
		}
	}
	fmt.Println(bestN, best)
}
