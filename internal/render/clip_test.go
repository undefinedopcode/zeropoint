package render

import "testing"

// A clip in a clip is as round at each corner as whichever has its corner
// there, and square where it's cut.
func TestClipCorners(t *testing.T) {
	view := Clip{Rect: Rect{0, 0, 500, 300}}
	card := Clip{Rect: Rect{10, 10, 100, 80}, Radius: 12}
	for _, c := range []struct {
		name string
		a, b Clip
		want [4]float32
	}{
		{"in view", view, card, [4]float32{12, 12, 12, 12}},
		{"flush at the top", card, Clip{Rect: Rect{10, 10, 100, 30}}, [4]float32{12, 12, 0, 0}},
		{"inside", card, Clip{Rect: Rect{30, 30, 20, 20}}, [4]float32{}},
		{"cut at the top", Clip{Rect: Rect{0, 40, 500, 300}}, card, [4]float32{0, 0, 12, 12}},
		{"one corner", view, Clip{Rect: Rect{10, 10, 100, 80}, Radius: 30, Square: 0b1011}, [4]float32{0, 0, 30, 0}},
	} {
		for _, got := range []Clip{c.a.and(c.b), c.b.and(c.a)} {
			var r [4]float32
			for i := range r {
				r[i] = got.At(i)
			}
			if r != c.want {
				t.Errorf("%s: %v, want %v", c.name, r, c.want)
			}
		}
	}
	if p := (&Clip{Radius: 30, Square: 0b1011}).Packed(); p != 11*4096+30 {
		t.Errorf("packed %v", p)
	}
}
