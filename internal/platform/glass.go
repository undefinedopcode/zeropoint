package platform

import "math"

// GlassRects approximates the regions by whole-pixel rectangles (x, y, w,
// h each) for a windowing system that takes a region of rectangles: a
// rounded corner as strips stepping in, step pixels high, each inset as
// far as the curve is at its middle.
func GlassRects(gs []GlassRegion, step int, out []int32) []int32 {
	out = out[:0]
	step = max(step, 1)
	for _, g := range gs {
		x0, y0 := round(g.X), round(g.Y)
		x1, y1 := round(g.X+g.W), round(g.Y+g.H)
		if x1 <= x0 || y1 <= y0 {
			continue
		}
		// The corners' radii, at most half the sides.
		var r [4]int
		for i, v := range g.Radii {
			r[i] = min(round(v), (x1-x0)/2, (y1-y0)/2)
		}
		top, bot := max(r[0], r[1]), max(r[2], r[3])
		strip := func(ya, yb, rl, rr, dl, dr int) {
			l, rt := inset(rl, dl), inset(rr, dr)
			out = append(out, int32(x0+l), int32(ya), int32(x1-x0-l-rt), int32(yb-ya))
		}
		for y := 0; y < top; y += step {
			h := min(step, top-y)
			// How far below the top edge the strip's middle is, for each
			// corner: the curve is inset by r - sqrt(r² - (r-d)²).
			strip(y0+y, y0+y+h, r[0], r[1], y*2+h, y*2+h)
		}
		if mid := y1 - bot; mid > y0+top {
			out = append(out, int32(x0), int32(y0+top), int32(x1-x0), int32(mid-y0-top))
		}
		for y := 0; y < bot; y += step {
			h := min(step, bot-y)
			strip(y1-y-h, y1-y, r[3], r[2], y*2+h, y*2+h)
		}
	}
	return out
}

// inset is how far a corner of radius r curves in, a distance d/2 from
// its edge (d is twice it, to keep it whole).
func inset(r, d int) int {
	if r <= 0 || d >= 2*r {
		return 0
	}
	c := float64(r) - float64(d)/2 // from the corner's centre
	return int(math.Round(float64(r) - math.Sqrt(float64(r*r)-c*c)))
}

func round(v float32) int { return int(math.Round(float64(v))) }
