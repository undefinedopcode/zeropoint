package icon

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

// A stroke's outline covers what its quads and joins (strokeJoined's
// polygons) did: the same, for miters and bevels; for round joins and
// caps, but for a sliver here and there (strokeJoined's whole discs reach
// in past the insides of corners of segments shorter than the width).
func TestOutlineSameAsQuads(t *testing.T) {
	const w, h = 48, 40
	rng := rand.New(rand.NewPCG(3, 4))
	worst := map[Join]float64{}
	for n := range 3000 {
		var subs []subpath
		for range 1 + rng.IntN(2) {
			pts := make(polygon, 1+rng.IntN(7))
			for i := range pts {
				pts[i] = Point{rng.Float64()*(w+8) - 4, rng.Float64()*(h+8) - 4}
				switch {
				case i > 0 && rng.IntN(8) == 0:
					pts[i] = pts[i-1] // repeated
				case i > 1 && rng.IntN(8) == 0: // straight on, or back
					d := pts[i-1].sub(pts[i-2])
					pts[i] = pts[i-1].add(d.mul([]float64{0.5, -0.7}[rng.IntN(2)]))
				case i > 0 && rng.IntN(6) == 0:
					pts[i] = pts[i-1].add(Point{rng.Float64() - 0.5, rng.Float64() - 0.5}) // short
				}
			}
			// (Closed, there and back between two points: strokeJoined had
			// caps on it with some joins; TestOutlineThereAndBack.)
			subs = append(subs, subpath{pts: pts, closed: rng.IntN(3) == 0 && len(dedupe(pts)) > 2})
		}
		st := StrokeStyle{Width: 0.5 + rng.Float64()*6, Join: Join(rng.IntN(3)), Cap: Cap(rng.IntN(3)), MiterLimit: []float64{0, 1, 2, 10}[rng.IntN(4)]}
		hw := st.Width / 2
		got, want := make([]float32, w*h), make([]float32, w*h)
		fill(got, w, h, outline(subs, hw, st), false)
		// (strokeJoined's round joins skip a square cap after a repeated
		// first point: given none.)
		ref := make([]subpath, len(subs))
		for i, s := range subs {
			ref[i] = subpath{pts: dedupe(s.pts), closed: s.closed}
		}
		fill(want, w, h, strokeJoined(ref, hw, st), false)
		round := st.Join == JoinRound || st.Cap == CapRound
		short := false // a segment shorter than the width
		for _, s := range ref {
			for i := 0; i+1 < len(s.pts); i++ {
				short = short || s.pts[i+1].sub(s.pts[i]).len() < 2*hw
			}
		}
		far, more := 0.0, 0.0
		for i := range got {
			g, w := float64(min(got[i], 1)), float64(min(want[i], 1))
			far, more = max(far, math.Abs(g-w)), max(more, g-w)
		}
		tol := 1e-4
		if round {
			tol = 0.06 // (arcs' points aren't discs')
		}
		switch {
		case round && short:
			// strokeJoined's whole discs reach past the insides of corners
			// and butt ends by short segments: the outline covers no more.
			if more > tol {
				t.Fatalf("case %d: %+v: a pixel more by %.3f\n%v", n, st, more, subs)
			}
		case far > tol:
			t.Fatalf("case %d: %+v: a pixel off by %.3f\n%v", n, st, far, subs)
		default:
			worst[st.Join] = max(worst[st.Join], far)
		}
	}
	t.Logf("worst: %v", worst)
}

// A straight line's outline is its rectangle.
func TestOutlineLine(t *testing.T) {
	o := outline([]subpath{{pts: polygon{{0, 0}, {10, 0}}}}, 1, StrokeStyle{Cap: CapButt})
	if got := fmt.Sprint(o); got != "[[{0 1} {10 1} {10 -1} {0 -1}]]" {
		t.Error(got)
	}
}

// A closed path between two points has joins at both, no caps (as SVG
// has it): flat ends with miters (beyond their limit) and round with
// round joins.
func TestOutlineThereAndBack(t *testing.T) {
	const w, h = 20, 10
	for _, c := range []struct {
		join     Join
		cap      Cap
		pastEnds bool
	}{{JoinMiter, CapSquare, false}, {JoinBevel, CapRound, false}, {JoinRound, CapButt, true}} {
		cov := make([]float32, w*h)
		fill(cov, w, h, outline([]subpath{{pts: polygon{{5, 5}, {15, 5}}, closed: true}}, 2, StrokeStyle{Join: c.join, Cap: c.cap}), false)
		mid, past := cov[5*w+10], cov[5*w+3]
		if mid < 0.99 || (past > 0.5) != c.pastEnds {
			t.Errorf("%+v: middle %v, past the end %v", c, mid, past)
		}
	}
}
