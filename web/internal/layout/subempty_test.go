package layout

import "testing"

// What's absolutely positioned in a subgrid with nothing else in it goes
// by the tracks it has of its grid.
func TestEmptySubgridTracks(t *testing.T) {
	p, doc := lay(t, `<div style="display:grid;grid-template:repeat(5,10px)/repeat(5,10px);width:50px">
		<div style="display:grid;position:relative;grid-template:subgrid/subgrid;grid-column:span 5;grid-row:span 5">
		<i id=m style="position:absolute;grid-column:4;grid-row:3;width:5px;height:5px"></i></div></div>`, 200)
	if b := boxOf(t, p, doc, "m"); b.X != 38 || b.Y != 28 {
		t.Errorf("at %v, %v; want 38, 28 (8 of it the margin)", b.X, b.Y)
	}
}
