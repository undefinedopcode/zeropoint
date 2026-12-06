package layout

import "testing"

// Asked only for its width, a flex container finds its items' widths and
// not their heights (a row's width is its items' along it; a column's,
// its widest item's, when their widths don't depend on their heights):
// what it'd have found laying them out, without laying them out.
func TestFlexComputeWidthNoHeights(t *testing.T) {
	heights := 0
	item := func(mn, mx float32, free bool) *Node {
		return &Node{Style: NewStyle(), WidthFree: free,
			Measure: func(k [2]float32, a [2]AvailableSpace) [2]float32 {
				heights++
				w := orF(k[0], mx)
				if a[0].IsMinContent() {
					w = orF(k[0], mn)
				}
				return [2]float32{w, 100 / max(w, 1)}
			},
			MeasureWidth: func(k [2]float32, a [2]AvailableSpace) float32 {
				if a[0].IsMinContent() {
					return orF(k[0], mn)
				}
				return orF(k[0], mx)
			}}
	}
	for _, dir := range []FlexDirection{Row, Column} {
		for _, space := range []AvailableSpace{MinContent, MaxContent, Definite(9)} {
			width := func(free bool) (float32, int) {
				n := &Node{Style: NewStyle()}
				n.Style.Display = Flex
				n.Style.Direction = dir
				n.Style.Gap = [2]float32{2, 2}
				n.Style.Padding = Edges{Left: 1, Right: 3}
				n.Children = []*Node{item(3, 10, free), item(5, 7, free)}
				heights = 0
				return ComputeWidth(n, space), heights
			}
			want, _ := width(false) // the items laid out
			got, measured := width(true)
			if got != want {
				t.Errorf("direction %d, %v: width %v, laid out %v", dir, space, got, want)
			}
			if measured != 0 {
				t.Errorf("direction %d, %v: %d items' heights found", dir, space, measured)
			}
		}
	}
}

// A row too narrow for its items leaves out those that may go, lowest
// Collapse first (the later of equals first), until the rest fit at
// their smallest; the row's min-content width leaves them all out.
func TestFlexCollapse(t *testing.T) {
	row := func(width float32) (*Node, []*Node) {
		fixed := func(w float32, collapse int) *Node {
			s := NewStyle()
			s.Size = [2]Dimension{Length(w), Length(10)}
			s.Shrink = 0
			s.Collapse = collapse
			return &Node{Style: s}
		}
		grow := NewStyle()
		grow.Grow, grow.Basis = 1, Length(0)
		grow.MinSize[0] = Length(20)
		kids := []*Node{fixed(10, 0), fixed(10, 2), {Style: grow}, fixed(10, 1), fixed(10, 1), fixed(10, 0)}
		n := &Node{Style: NewStyle(), Children: kids}
		n.Style.Gap = [2]float32{2, 2}
		n.Style.Size[0] = Length(width)
		return n, kids
	}
	// Smallest: 5 fixed items of 10, the growing one's 20, 5 gaps of 2.
	for _, c := range []struct {
		width float32
		gone  []int
	}{
		{100, nil},
		{80, nil},
		{79, []int{4}},
		{68, []int{4}},
		{67, []int{3, 4}},
		{56, []int{3, 4}},
		{55, []int{1, 3, 4}},
		{10, []int{1, 3, 4}}, // the rest overflow
	} {
		n, kids := row(c.width)
		Compute(n, 200, 50)
		for i, k := range kids {
			want := false
			for _, g := range c.gone {
				want = want || g == i
			}
			if k.Layout.Collapsed != want || want && k.Layout.W != 0 {
				t.Errorf("width %v: item %d collapsed %v (w %v), want %v", c.width, i, k.Layout.Collapsed, k.Layout.W, want)
			}
		}
		if c.width == 56 && kids[5].Layout.X+kids[5].Layout.W != 56 {
			t.Errorf("width 56: the last item ends at %v", kids[5].Layout.X+kids[5].Layout.W)
		}
	}
	n, _ := row(0)
	n.Style.Size[0] = Auto
	if w := ComputeWidth(n, MinContent); w != 10+20+10+2*2 {
		t.Errorf("min-content width %v, want %v", w, 10+20+10+2*2)
	}
}
