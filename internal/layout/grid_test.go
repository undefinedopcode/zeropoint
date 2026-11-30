package layout

import "testing"

func leaf(w, h float32) *Node {
	return &Node{Style: NewStyle(), Measure: func(k [2]float32, _ [2]AvailableSpace) [2]float32 {
		return [2]float32{orF(k[0], w), orF(k[1], h)}
	}}
}

func orF(a, b float32) float32 {
	if a == a {
		return a
	}
	return b
}

func TestGridTracksSpansAndAutoPlacement(t *testing.T) {
	g := &Node{Style: NewStyle()}
	g.Style.Display = Grid
	g.Style.Columns = []Track{{Kind: TrackLength, Value: 8}, {Kind: TrackFr, Value: 1}}
	g.Style.Gap = [2]float32{1, 0}
	g.Style.AlignContent = ContentStart
	header := leaf(6, 1)
	header.Style.Column = Placement{Span: 2}
	a, b := leaf(4, 2), leaf(5, 1)
	g.Children = []*Node{header, a, b}
	g.Style.Size = [2]Dimension{Length(30), Length(10)}
	Compute(g, 30, 10)
	for _, c := range []struct {
		n    *Node
		want Layout
	}{
		{header, Layout{X: 0, Y: 0, W: 30, H: 1}},
		{a, Layout{X: 0, Y: 1, W: 8, H: 2}},
		{b, Layout{X: 9, Y: 1, W: 21, H: 2}},
	} {
		l := c.n.Layout
		if l.X != c.want.X || l.Y != c.want.Y || l.W != c.want.W || l.H != c.want.H {
			t.Errorf("got %+v, want %+v", l, c.want)
		}
	}
}
