package layout

import "testing"

// What rounding leaves of a box past a column's end isn't in the next one.
func TestNoSliversInColumns(t *testing.T) {
	cs := &columns{pieces: []piece{{start: 0}, {start: 385, x: 190}}}
	for _, c := range []struct {
		t, b float32
		want int
	}{{0, 385.0002, 1}, {0, 386, 2}, {385, 385.0002, 1}, {100, 200, 1}} {
		n := 0
		cs.place(&Box{}, extents{0, c.t, 400, c.b}, func(extents) { n++ })
		if n != c.want {
			t.Errorf("%v to %v: in %d columns, want %d", c.t, c.b, n, c.want)
		}
	}
}
