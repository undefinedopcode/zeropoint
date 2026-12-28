package layout

import "testing"

// A picture without both sides of its own is sized from its box.
func TestConcrete(t *testing.T) {
	for _, c := range [][7]float32{ // width, height, ratio; the box; what it is
		{0, 0, 2, 48, 32, 48, 24}, {0, 0, 2, 32, 48, 32, 16}, {0, 0, 2, 80, 10, 20, 10},
		{0, 0, 0, 48, 32, 48, 32}, {10, 0, 2, 48, 32, 10, 5}, {0, 10, 2, 48, 32, 20, 10}, {10, 0, 0, 48, 32, 10, 32},
	} {
		if w, h := concrete(c[0], c[1], c[2], c[3], c[4]); w != c[5] || h != c[6] {
			t.Errorf("%v: %vx%v", c, w, h)
		}
	}
}
