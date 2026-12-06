package types

import "testing"

// Every shape has its row in Shapes.
func TestShapesComplete(t *testing.T) {
	for s := Shape(0); s < NumShapes; s++ {
		if Shapes[s].Name == "" {
			t.Errorf("shape %d has no row in Shapes", s)
		}
	}
}
