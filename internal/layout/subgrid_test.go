package layout

import "testing"

// Rows spanning a max-content 1fr grid as subgrids of its columns: their
// labels size the first column, for all of them, and each lays its own
// out on the grid's columns (less its padding, at its ends).
func TestSubgridColumns(t *testing.T) {
	leaf := func(w, h float32) *Node {
		return &Node{Style: NewStyle(), Measure: func(k [2]float32, a [2]AvailableSpace) [2]float32 {
			return [2]float32{orF(k[0], w), orF(k[1], h)}
		}}
	}
	grid := &Node{Style: NewStyle()}
	grid.Style.Display = Grid
	grid.Style.Columns = []Track{{Kind: TrackMaxContent}, {Kind: TrackFr, Value: 1}}
	grid.Style.Gap = [2]float32{0, 4}
	grid.Style.Size[0] = Length(500)
	var rows []*Node
	for i, w := range []float32{40, 60, 58} {
		r := &Node{Style: NewStyle(), Children: []*Node{leaf(w, 20), leaf(10, 20)}}
		r.Style.Display = Grid
		r.Style.Subgrid = [2]bool{true, false}
		r.Style.Column = Placement{Start: 1, End: 3}
		if i == 2 {
			r.Style.Padding = Edges{Left: 5, Right: 7}
		}
		rows = append(rows, r)
	}
	grid.Children = rows
	ComputeExact(grid, Definite(500), MaxContent)
	if got := grid.Tracks[0]; len(got) != 2 || got[0] != 63 || got[1] != 437 {
		t.Fatalf("the grid's columns %v, want [63 437] (the widest label, with its row's padding)", got)
	}
	for i, r := range rows {
		want := []float32{63, 437}
		if i == 2 {
			want = []float32{58, 430}
		}
		if got := r.Tracks[0]; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
			t.Errorf("row %d's columns %v, want %v", i, got, want)
		}
		label, bar := r.Children[0].Layout, r.Children[1].Layout
		x := float32(0)
		if i == 2 {
			x = 5
		}
		if label.X != x || bar.X != x+want[0] || r.Layout.W != 500 || r.Layout.H != 20 {
			t.Errorf("row %d: %+v, label %+v, bar %+v", i, r.Layout, label, bar)
		}
	}
}
