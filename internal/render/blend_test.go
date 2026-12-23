package render

import "testing"

// Over is what of a target a layer goes over, in whole pixels of it.
func TestLayerOver(t *testing.T) {
	for _, c := range []struct {
		ly   Layer
		want [4]int
	}{
		{Layer{Rect: Rect{10.5, 20, 10, 10}}, [4]int{5, 10, 11, 10}},
		{Layer{Rect: Rect{0, 0, 200, 200}}, [4]int{0, 0, 100, 50}},
		{Layer{Rect: Rect{10, 10, 10, 10}, Transform: [6]float32{2, 0, 0, 2, 0, 0}, Clip: Clip{Rect: Rect{0, 0, 30, 100}}}, [4]int{15, 10, 10, 20}},
	} {
		x, y, w, h := c.ly.Over(5, 10, 100, 50)
		if got := [4]int{x, y, w, h}; got != c.want {
			t.Errorf("%+v: %v, want %v", c.ly.Rect, got, c.want)
		}
	}
}
