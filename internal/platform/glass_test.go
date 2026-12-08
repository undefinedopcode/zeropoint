package platform

import (
	"slices"
	"testing"
)

func TestGlassRects(t *testing.T) {
	if got := GlassRects([]GlassRegion{{X: 10.2, Y: 20, W: 100, H: 50}}, 2, nil); !slices.Equal(got, []int32{10, 20, 100, 50}) {
		t.Errorf("square: %v", got)
	}
	if got := GlassRects([]GlassRegion{{X: 0, Y: 0, W: 0.3, H: 50}}, 2, nil); len(got) != 0 {
		t.Errorf("empty: %v", got)
	}
	// Rounded 8 at the top left only: strips stepping in there, every
	// row covered once, the right edge straight.
	got := GlassRects([]GlassRegion{{X: 0, Y: 0, W: 100, H: 40, Radii: [4]float32{8, 0, 0, 0}}}, 2, nil)
	rows := make([]int, 40)
	prev := int32(99)
	for i := 0; i < len(got); i += 4 {
		x, y, w, h := got[i], got[i+1], got[i+2], got[i+3]
		if x+w != 100 {
			t.Errorf("strip %v: right edge %d", got[i:i+4], x+w)
		}
		if y < 8 && x > prev {
			t.Errorf("strip %v steps out", got[i:i+4])
		}
		if y < 8 {
			prev = x
		}
		for r := y; r < y+h; r++ {
			rows[r]++
		}
	}
	for r, n := range rows {
		if n != 1 {
			t.Errorf("row %d covered %d times", r, n)
		}
	}
	if got[0] < 3 || got[0] > 6 { // the first strip, 1px down a radius-8 curve
		t.Errorf("first strip inset %d", got[0])
	}
}
