package layout

import (
	"fmt"
	"testing"
)

func TestOutlineLoops(t *testing.T) {
	for _, c := range []struct {
		rs   [][4]float32
		want string
	}{
		{[][4]float32{{0, 0, 10, 10}}, "[[[10 0] [10 10] [0 10] [0 0]]]"},
		// One above another that's wider.
		{[][4]float32{{0, 0, 10, 10}, {0, 10, 20, 10}}, "[[[10 0] [10 10] [20 10] [20 20] [0 20] [0 0]]]"},
		{[][4]float32{{10, 0, 20, 10}, {0, 5, 20, 10}}, "[[[30 0] [30 10] [20 10] [20 15] [0 15] [0 5] [10 5] [10 0]]]"},
		// Round a hole.
		{[][4]float32{{0, 0, 30, 10}, {0, 20, 30, 10}, {0, 0, 10, 30}, {20, 0, 10, 30}}, "[[[30 0] [30 30] [0 30] [0 0]] [[10 10] [10 20] [20 20] [20 10]]]"},
		{[][4]float32{{0, 0, 0, 10}, {0, 10, 0, 10}}, "[]"},
	} {
		if got := fmt.Sprint(unionOf(c.rs)); got != c.want {
			t.Errorf("%v\ngot  %s\nwant %s", c.rs, got, c.want)
		}
	}
	l := moved(unionOf([][4]float32{{0, 0, 10, 10}, {0, 10, 20, 10}})[0], 2)
	if got, want := fmt.Sprint(l), "[[8 2] [8 12] [18 12] [18 18] [2 18] [2 2]]"; got != want {
		t.Errorf("2 in: %s; want %s", got, want)
	}
	if got, want := fmt.Sprint(meeting([][4]float32{{0, 0, 10, 10}, {20, 0, 5, 5}, {5, 10, 5, 5}, {10, 15, 5, 5}})), "[[0 2] [1] [3]]"; got != want {
		t.Errorf("groups %s; want %s", got, want)
	}
}

// An inline box's outline goes round its pieces on both lines, as one.
func TestInlineOutline(t *testing.T) {
	p, _ := lay(t, page+`<div style="font:20px/30px sans-serif;width:100px"><span style="outline:5px solid rgb(0,128,0)">`+
		`<b style="display:inline-block;width:40px;height:20px"></b><br><b style="display:inline-block;width:80px;height:20px"></b></span></div>`, 300)
	n := 0
	for _, q := range painted(p, 1, 0).Quads {
		if q.Fill.G > 0.4 && q.Fill.R == 0 {
			n++
		}
	}
	if n != 6 && n != 8 {
		t.Errorf("%d edges drawn", n)
	}
}

// The browser's own outline goes round what sticks out of a box too: not
// what's cut off or placed apart, and what's moved where it is.
func TestAutoOutline(t *testing.T) {
	for _, c := range []struct{ how, in, want string }{
		{"", "", "[[0 0 50 40] [0 0 100 20]]"},
		{"", "width:30px", "[[0 0 50 40]]"},
		{"overflow:hidden", "", "[[0 0 50 40]]"},
		{"", "position:absolute", "[[0 0 50 40]]"},
		{"", "transform:translate(10px,30px)", "[[0 0 50 40] [10 30 100 20]]"},
	} {
		p, doc := lay(t, page+`<div id=a style="width:50px;height:40px;`+c.how+`"><div style="width:100px;height:20px;`+c.in+`"></div></div>`, 300)
		pt := &painter{pg: p}
		if got := fmt.Sprint(pt.within(nil, p.BoxOf(doc.ByID("a")))); got != c.want {
			t.Errorf("%s | %s: %s; want %s", c.how, c.in, got, c.want)
		}
	}
}
