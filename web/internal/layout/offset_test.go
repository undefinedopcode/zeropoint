package layout

import (
	"math"
	"testing"
)

// Where motion paths put a 40x20 box at 6, 3 in a 380x250 one, as Chrome
// has it: its corners' extent.
func TestOffsetPath(t *testing.T) {
	const path = `offset-path: path("M10 20L110 20L110 120"); `
	for _, c := range []struct {
		css        string
		x, y, w, h float64
	}{
		{path + "offset-distance: 50%", 96, 13, 40, 20},
		{path + "offset-distance: 150px", 106, 53, 20, 40},
		{path + "offset-distance: 400px", 106, 103, 20, 40},
		{path + "offset-distance: 30px; offset-rotate: 0deg", 26, 13, 40, 20},
		{path + "offset-distance: 130px; offset-anchor: 100% 10px", 106, 13, 20, 40},
		{path + "offset-distance: 130px; transform-origin: 0 0", 96, 53, 20, 40},
		{`offset-path: path("M10 20H110V120Z"); offset-distance: 400px`, 54.6, 13, 40, 20},
		{`offset-path: border-box; offset-distance: 30px`, 10, -10, 40, 20},
		{`offset-path: circle(50px); offset-distance: 25%`, 170, 165, 40, 20},
		{`offset-path: circle(50px at 20px 30px); offset-distance: 25%`, 0, 70, 40, 20},
		{`offset-path: ray(90deg at -20px 30px sides); offset-distance: 100%`, -40, 20, 40, 20},
		{`offset-path: ray(180deg closest-side contain); offset-distance: 100%; offset-rotate: 0deg`, 170, 220, 40, 20},
		{`offset-path: url(#none)`, -14, -7, 40, 20},
	} {
		pg, doc := lay(t, `<!doctype html><style>body{margin:0}</style><div style="width:380px;height:250px;overflow:hidden"><div id=a style='width:40px;height:20px;margin:3px 0 0 6px;`+c.css+`'>`, 600)
		b := boxOf(t, pg, doc, "a")
		m, _, ok := transformOf(b)
		if !ok {
			t.Errorf("%s: it isn't moved", c.css)
			continue
		}
		x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for i := range 4 {
			x, y := float64(b.X)+float64(i&1)*float64(b.W), float64(b.Y)+float64(i>>1)*float64(b.H)
			x, y = m[0]*x+m[1]*y+m[2], m[3]*x+m[4]*y+m[5]
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
		}
		for i, v := range [4][2]float64{{x0, c.x}, {y0, c.y}, {x1 - x0, c.w}, {y1 - y0, c.h}} {
			if math.Abs(v[0]-v[1]) > .1 {
				t.Errorf("%s: at %.1f %.1f %.1f %.1f, want %v %v %v %v (%d)", c.css, x0, y0, x1-x0, y1-y0, c.x, c.y, c.w, c.h, i)
				break
			}
		}
	}
}
