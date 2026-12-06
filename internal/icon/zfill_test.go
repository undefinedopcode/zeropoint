package icon

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// fillEvery is fill as it was: every edge tested at every sample row.
func fillEvery(cov []float32, w, h int, polys []polygon, evenOdd bool) {
	var xs []crossing
	const weight = 1.0 / subRows
	for py := range h {
		for sr := range subRows {
			y := float64(py) + (float64(sr)+0.5)/subRows
			xs = xs[:0]
			for _, p := range polys {
				for i := range p {
					a, b := p[i], p[(i+1)%len(p)]
					if (a.Y <= y) == (b.Y <= y) {
						continue
					}
					dir := 1
					if b.Y < a.Y {
						dir = -1
					}
					x := a.X + (y-a.Y)/(b.Y-a.Y)*(b.X-a.X)
					if math.IsNaN(x) || math.IsInf(x, 0) {
						continue
					}
					xs = append(xs, crossing{x, dir})
				}
			}
			slices.SortFunc(xs, func(a, b crossing) int {
				switch {
				case a.x < b.x:
					return -1
				case a.x > b.x:
					return 1
				}
				return 0
			})
			wind := 0
			for i := 0; i+1 < len(xs); i++ {
				wind += xs[i].dir
				inside := wind != 0
				if evenOdd {
					inside = wind%2 != 0
				}
				if inside {
					spanEvery(cov[py*w:(py+1)*w], xs[i].x, xs[i+1].x, weight)
				}
			}
		}
	}
}

// fill covers what filling every edge at every row did: random polygons
// (overlapping, self-crossing, partly or wholly off the canvas, with
// horizontal edges, points on sample rows, and infinities and NaNs), and
// a chart's strokes.
func TestFillSameAsEveryEdge(t *testing.T) {
	const w, h = 40, 30
	rng := rand.New(rand.NewPCG(1, 2))
	coord := func(lim float64) float64 {
		switch rng.IntN(20) {
		case 0:
			return (math.Round(rng.Float64()*lim*subRows) + 0.5) / subRows // on a sample row
		case 4:
			return math.Round(rng.Float64()*lim*subRows) / subRows // between two
		case 1:
			return math.Round(rng.Float64() * lim)
		case 2:
			return -5 - rng.Float64()*10
		case 3:
			return lim + rng.Float64()*10
		}
		return rng.Float64()*(lim+10) - 5
	}
	check := func(name string, polys []polygon, evenOdd bool) {
		got, want := make([]float32, w*h), make([]float32, w*h)
		fill(got, w, h, polys, evenOdd)
		fillEvery(want, w, h, polys, evenOdd)
		for i := range got {
			if math.Abs(float64(got[i]-want[i])) > 1e-5 {
				t.Fatalf("%s: pixel %d,%d: %v, want %v ", name, i%w, i/w, got[i], want[i])
			}
		}
	}
	for n := range 2000 {
		var polys []polygon
		for range 1 + rng.IntN(4) {
			p := make(polygon, 2+rng.IntN(8))
			for i := range p {
				p[i] = Point{coord(w), coord(h)}
				if i > 0 && rng.IntN(5) == 0 {
					p[i].Y = p[i-1].Y // horizontal
				}
			}
			if rng.IntN(50) == 0 {
				p[0].Y = []float64{math.Inf(1), math.Inf(-1), math.NaN()}[rng.IntN(3)]
			}
			if rng.IntN(50) == 0 {
				p[0].X = math.Inf(1)
			}
			polys = append(polys, p)
		}
		check("random", polys, n%2 == 0)
		// And in a window: the same there, nothing elsewhere.
		x0, y0 := rng.IntN(w), rng.IntN(h)
		win := rect{x0, y0, x0 + rng.IntN(w-x0+1), y0 + rng.IntN(h-y0+1)}
		got, want := make([]float32, w*h), make([]float32, w*h)
		fillIn(got, w, h, polys, n%2 == 0, win)
		fillEvery(want, w, h, polys, n%2 == 0)
		for i := range got {
			x, y := i%w, i/w
			in := x >= win.x0 && x < win.x1 && y >= win.y0 && y < win.y1
			if (in && math.Abs(float64(got[i]-want[i])) > 1e-5) || (!in && got[i] != 0) {
				t.Fatalf("window %v: pixel %d,%d: %v, want %v (in it: %v)", win, x, y, got[i], want[i], in)
			}
		}
	}
	lines, _ := chartPaths(3, 30, w, h)
	for _, l := range lines {
		for _, join := range []Join{JoinMiter, JoinRound} {
			check("chart", strokeJoined(flatten(l, Identity.Apply), 0.75, StrokeStyle{Width: 1.5, Join: join}), false)
		}
	}
}

// spanEvery is span as it was: each whole pixel added to.
func spanEvery(row []float32, x0, x1 float64, weight float32) {
	x0, x1 = math.Max(0, x0), math.Min(float64(len(row)), x1)
	if x1 <= x0 {
		return
	}
	i0, i1 := int(x0), int(x1)
	if i0 == i1 {
		row[i0] += weight * float32(x1-x0)
		return
	}
	row[i0] += weight * float32(float64(i0+1)-x0)
	for i := i0 + 1; i < i1; i++ {
		row[i] += weight
	}
	if i1 < len(row) {
		row[i1] += weight * float32(x1-float64(i1))
	}
}
