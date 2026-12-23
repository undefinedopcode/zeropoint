package layout

import (
	"slices"
	"testing"
)

func TestSliceTiles(t *testing.T) {
	for _, c := range []struct {
		how       string
		room, len float32
		at        []float32
		size      float32
	}{
		{"stretch", 100, 30, []float32{10}, 100},
		{"repeat", 100, 40, []float32{0, 40, 80}, 40},
		{"round", 100, 30, []float32{10, 10 + 100./3, 10 + 200./3}, 100. / 3},
		{"round", 10, 30, []float32{10}, 10},
		{"space", 100, 30, []float32{12.5, 45, 77.5}, 30},
		{"space", 20, 30, []float32{}, 30},
	} {
		at, size := sliceTiles(c.how, 10, c.room, c.len)
		near := func(a, b float32) bool { return a-b < .01 && b-a < .01 }
		if !slices.EqualFunc(at, c.at, near) || !near(size, c.size) {
			t.Errorf("%s %v in %v: %v %v, want %v %v", c.how, c.len, c.room, at, size, c.at, c.size)
		}
	}
}
