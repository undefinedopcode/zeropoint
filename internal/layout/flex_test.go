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
