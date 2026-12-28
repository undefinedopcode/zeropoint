package layout

import (
	"math"
	"sort"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Gradients are drawn on the CPU into an image the size of their tile
// (or smaller: they're smooth, and stretched), cached by the painter.

// gstop is a resolved colour stop: where it is along the gradient line
// (in px, or for conic gradients in turns), premultiplied colour, and
// for a hint the midpoint it puts before the next stop.
type gstop struct {
	pos  float64
	c    [4]float64
	hint float64 // < 0: none; else where the halfway colour is, 0..1 of the gap
}

// resolveStops places colour stops on a gradient line length long
// (CSS Images 3 §3.4.3): unplaced ends at 0 and the length, positions
// kept in order, unplaced ones spaced evenly between placed ones; hints
// become the next gap's midpoint.
func resolveStops(grad *style.Gradient, length float64) []gstop {
	stops := grad.Stops
	type st struct {
		pos     float64
		has     bool
		c       style.Color
		hint    bool
		hintPos float64
	}
	var ss []st
	for _, s := range stops {
		p := 0.0
		if s.HasPos {
			p = float64(s.Pos.Resolve(float32(length)))
		}
		ss = append(ss, st{pos: p, has: s.HasPos, c: s.Color, hint: s.Hint})
	}
	// Hints at the ends mean nothing.
	for len(ss) > 0 && ss[0].hint {
		ss = ss[1:]
	}
	for len(ss) > 0 && ss[len(ss)-1].hint {
		ss = ss[:len(ss)-1]
	}
	if len(ss) == 0 {
		return nil
	}
	if !ss[0].has {
		ss[0].pos, ss[0].has = 0, true
	}
	if last := len(ss) - 1; !ss[last].has {
		ss[last].pos, ss[last].has = length, true
	}
	// In order: a position less than one before it is moved up to it.
	maxSoFar := math.Inf(-1)
	for i := range ss {
		if ss[i].has {
			if ss[i].pos < maxSoFar {
				ss[i].pos = maxSoFar
			}
			maxSoFar = ss[i].pos
		}
	}
	// Unplaced runs: evenly between their neighbours (hints don't count).
	for i := 0; i < len(ss); i++ {
		if ss[i].has {
			continue
		}
		j := i
		for j < len(ss) && !ss[j].has {
			j++
		}
		a, b := ss[i-1].pos, ss[j].pos
		var colors []int
		for k := i; k < j; k++ {
			if !ss[k].hint {
				colors = append(colors, k)
			}
		}
		for n, k := range colors {
			ss[k].pos, ss[k].has = a+(b-a)*float64(n+1)/float64(len(colors)+1), true
		}
		i = j
	}
	legacy := grad.Legacy()
	var out []gstop
	var last style.Color
	for i, s := range ss {
		if s.hint {
			continue
		}
		g := gstop{pos: s.pos, c: premulColor(s.c), hint: -1}
		if i > 0 && ss[i-1].hint && len(out) > 0 {
			prev := &out[len(out)-1]
			if gap := s.pos - prev.pos; gap > 0 {
				prev.hint = math.Max(0, math.Min(1, (ss[i-1].pos-prev.pos)/gap))
			}
		}
		if n := len(out); !legacy && n > 0 && s.pos > out[n-1].pos {
			// Blended in another space: in short straight steps.
			// (Their ends too: what a colour hasn't, it takes from the one
			// it's blended with, on each side.)
			const steps = 128
			prev := out[n-1]
			out[n-1].hint = -1
			for k := 0; k <= steps; k++ {
				u := float64(k) / steps
				out = append(out, gstop{pos: prev.pos + u*(s.pos-prev.pos), c: premulColor(grad.Mix(last, s.c, hinted(u, prev.hint))), hint: -1})
			}
		}
		last = s.c
		out = append(out, g)
	}
	return out
}

// hinted is how far the colour has gone u of the way between two stops,
// halfway being at hint (<0: in the middle).
func hinted(u, hint float64) float64 {
	switch {
	case hint < 0:
		return u
	case hint == 0:
		return 1
	case hint >= 1:
		return 0
	}
	return math.Pow(u, math.Log(0.5)/math.Log(hint))
}

func premulColor(c style.Color) [4]float64 {
	a := float64(c.A)
	return [4]float64{float64(c.R) * a, float64(c.G) * a, float64(c.B) * a, a}
}

// colorAt is the colour at t along the stops (the ends padded).
func colorAt(stops []gstop, t float64) [4]float64 {
	if t <= stops[0].pos {
		return stops[0].c
	}
	// (the first that's not before it)
	i := 1 + sort.Search(len(stops)-1, func(i int) bool { return !(t > stops[i+1].pos) })
	if i < len(stops) {
		a, b := stops[i-1], stops[i]
		if b.pos <= a.pos {
			return b.c
		}
		u := (t - a.pos) / (b.pos - a.pos)
		u = hinted(u, a.hint)
		var c [4]float64
		for k := range 4 {
			c[k] = a.c[k] + (b.c[k]-a.c[k])*u
		}
		return c
	}
	return stops[len(stops)-1].c
}

// gradientPixels draws a gradient for a w×h (CSS px) box into pw×ph
// pixels: premultiplied RGBA bytes.
func gradientPixels(g *style.Gradient, w, h float64, pw, ph int) []byte {
	pix := make([]byte, 4*pw*ph)
	if pw <= 0 || ph <= 0 || w <= 0 || h <= 0 {
		return pix
	}
	var length float64
	var param func(x, y float64) float64
	switch g.Kind {
	case "linear":
		angle := g.Angle
		if g.Corner != [2]int{} {
			// Toward a side or corner: perpendicular to the diagonal
			// through the other two corners.
			angle = math.Atan2(float64(g.Corner[0])*h, -float64(g.Corner[1])*w)
		}
		sin, cos := math.Sin(angle), math.Cos(angle)
		length = math.Abs(w*sin) + math.Abs(h*cos)
		// From the start point: (centre) - (dir) × length/2.
		param = func(x, y float64) float64 {
			return (x-w/2)*sin - (y-h/2)*cos + length/2
		}
	case "radial":
		cx := float64(g.PosX.Resolve(float32(w)))
		cy := float64(g.PosY.Resolve(float32(h)))
		rx, ry := radialSize(g, cx, cy, w, h)
		if rx <= 0 || ry <= 0 {
			// Degenerate: the last stop's colour (a sliver of the first).
			rx, ry = 1e-6, 1e-6
		}
		length = rx
		param = func(x, y float64) float64 {
			dx, dy := (x-cx)/rx, (y-cy)/ry
			return math.Sqrt(dx*dx+dy*dy) * rx
		}
	case "conic":
		cx := float64(g.PosX.Resolve(float32(w)))
		cy := float64(g.PosY.Resolve(float32(h)))
		length = 1
		param = func(x, y float64) float64 {
			a := math.Atan2(x-cx, -(y-cy)) - g.Angle
			t := a / (2 * math.Pi)
			return t - math.Floor(t)
		}
	default:
		return pix
	}
	stops := resolveStops(g, length)
	if len(stops) == 0 {
		return pix
	}
	first, last := stops[0].pos, stops[len(stops)-1].pos
	period := last - first
	if g.Repeating && !(period > 0) { // (all of it's the last colour)
		stops = stops[len(stops)-1:]
	}
	sx, sy := w/float64(pw), h/float64(ph)
	for py := range ph {
		y := (float64(py) + 0.5) * sy
		for px := range pw {
			x := (float64(px) + 0.5) * sx
			t := param(x, y)
			if g.Repeating && period > 0 {
				t = first + math.Mod(t-first, period)
				if t < first {
					t += period
				}
			}
			c := colorAt(stops, t)
			i := 4 * (py*pw + px)
			for k := range 4 {
				pix[i+k] = uint8(math.Max(0, math.Min(1, c[k]))*255 + 0.5)
			}
		}
	}
	return pix
}

// radialSize is a radial gradient's ending shape's radii.
func radialSize(g *style.Gradient, cx, cy, w, h float64) (rx, ry float64) {
	if g.Size == "" {
		rx = float64(g.RX.Resolve(float32(w)))
		ry = float64(g.RY.Resolve(float32(h)))
		if g.Circle {
			ry = rx
		}
		return
	}
	dl, dr, dt, db := math.Abs(cx), math.Abs(w-cx), math.Abs(cy), math.Abs(h-cy)
	closest := g.Size == "closest-side" || g.Size == "closest-corner"
	pick := math.Max
	if closest {
		pick = math.Min
	}
	sx, sy := pick(dl, dr), pick(dt, db)
	switch g.Size {
	case "closest-side", "farthest-side":
		if g.Circle {
			r := pick(sx, sy)
			return r, r
		}
		return sx, sy
	}
	// Corners: the closest or farthest one.
	if g.Circle {
		r := math.Hypot(sx, sy)
		return r, r
	}
	// An ellipse with the sides' ratio through the corner.
	if sy == 0 {
		return sx, 0
	}
	ratio := sx / sy
	rx = math.Sqrt(sx*sx + sy*sy*ratio*ratio)
	return rx, rx / ratio
}
