package style

import (
	"math"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// Track is an outline to move along.
type Track struct {
	steps  []step
	length float64
	closed bool
	start  icon.Point
}

// step is a short straight piece of one: how it's headed at its ends
// (radians) follows the curve it's of.
type step struct {
	a, b   icon.Point
	n      float64 // its length
	ha, hb float64
}

// NewTrack is segs to move along: all its pieces, one after another.
func NewTrack(segs []icon.Seg) *Track {
	t := &Track{}
	var at, start icon.Point
	line := func(to icon.Point) {
		if d := math.Hypot(to.X-at.X, to.Y-at.Y); d > 0 {
			h := math.Atan2(to.Y-at.Y, to.X-at.X)
			t.steps = append(t.steps, step{at, to, d, h, h})
			t.length += d
		}
		at = to
	}
	for i, s := range segs {
		switch s.Op {
		case icon.MoveTo:
			if at, start = s.P[0], s.P[0]; i == 0 {
				t.start = at
			}
		case icon.LineTo:
			line(s.P[0])
		case icon.CubeTo:
			const parts = 48
			p := [4]icon.Point{at, s.P[0], s.P[1], s.P[2]}
			point := func(u float64) icon.Point {
				v := 1 - u
				a, b, c, d := v*v*v, 3*v*v*u, 3*v*u*u, u*u*u
				return icon.Point{X: a*p[0].X + b*p[1].X + c*p[2].X + d*p[3].X, Y: a*p[0].Y + b*p[1].Y + c*p[2].Y + d*p[3].Y}
			}
			// How it's headed (false: it stands still there).
			heading := func(u float64) (float64, bool) {
				v := 1 - u
				a, b, c := v*v, 2*v*u, u*u
				x := a*(p[1].X-p[0].X) + b*(p[2].X-p[1].X) + c*(p[3].X-p[2].X)
				y := a*(p[1].Y-p[0].Y) + b*(p[2].Y-p[1].Y) + c*(p[3].Y-p[2].Y)
				return math.Atan2(y, x), math.Hypot(x, y) > 1e-9
			}
			for k := range parts {
				u0, u1 := float64(k)/parts, float64(k+1)/parts
				n := len(t.steps)
				if line(point(u1)); len(t.steps) == n {
					continue
				}
				st := &t.steps[n]
				if h, ok := heading(u0); ok {
					st.ha = h
				}
				if h, ok := heading(u1); ok {
					st.hb = h
				}
			}
			at = p[3]
		case icon.Close:
			line(start)
		}
	}
	t.closed = len(segs) > 0 && segs[len(segs)-1].Op == icon.Close
	return t
}

// Length is how long it is.
func (t *Track) Length() float64 { return t.length }

// At is the point d along it, and how it's headed there (radians). Past
// its ends is at them, or, if it's closed, further round.
func (t *Track) At(d float64) (x, y, heading float64) {
	if len(t.steps) == 0 {
		return t.start.X, t.start.Y, 0
	}
	if t.closed {
		if d = math.Mod(d, t.length); d < 0 {
			d += t.length
		}
	}
	d = min(max(d, 0), t.length)
	for i, s := range t.steps {
		if d > s.n && i < len(t.steps)-1 {
			d -= s.n
			continue
		}
		f := min(d/s.n, 1)
		return s.a.X + (s.b.X-s.a.X)*f, s.a.Y + (s.b.Y-s.a.Y)*f, s.ha + math.Remainder(s.hb-s.ha, 2*math.Pi)*f
	}
	return
}

// Moved is where o's path (t) puts a box's anchor, and how far it's
// turned there (radians).
func (o *Offset) Moved(t *Track) (x, y, angle float64) {
	x, y, h := t.At(o.along(t.length))
	return x, y, o.turned(h)
}

// along is offset-distance on a path so long.
func (o *Offset) along(length float64) float64 {
	return float64(o.Distance.Resolve(float32(length)))
}

func (o *Offset) turned(heading float64) float64 {
	a := o.Rotate * math.Pi / 180
	if !o.Fixed {
		a += heading
	}
	return a
}

// MovedRay is Moved for a ray, in a w×h box, from (x, y); size is the
// moving box's longer side.
func (o *Offset) MovedRay(x, y, w, h, size float64) (float64, float64, float64) {
	r := o.Ray
	a := r.Angle * math.Pi / 180
	dx, dy := math.Sin(a), -math.Cos(a)
	l, rt, t, b := math.Abs(x), math.Abs(w-x), math.Abs(y), math.Abs(h-y)
	n := 0.0
	switch r.Size {
	case "closest-side":
		n = min(l, rt, t, b)
	case "farthest-side":
		n = max(l, rt, t, b)
	case "closest-corner":
		n = math.Hypot(min(l, rt), min(t, b))
	case "farthest-corner":
		n = math.Hypot(max(l, rt), max(t, b))
	case "sides":
		if x < 0 || y < 0 || x > w || y > h {
			break
		}
		n = math.Inf(1)
		for _, e := range [][2]float64{{dx, w - x}, {-dx, x}, {dy, h - y}, {-dy, y}} {
			if e[0] > 1e-9 {
				n = min(n, e[1]/e[0])
			}
		}
	}
	if r.Contain {
		n = max(0, n-size/2)
	}
	d := o.along(n)
	return x + dx*d, y + dy*d, o.turned(a - math.Pi/2)
}

// placeOffset is fs with its offset worked out: the anchor (ax, ay) goes to
// (x, y), all from the transform's origin.
func placeOffset(fs []TransformFn, x, y, ax, ay, angle float64) []TransformFn {
	for i, f := range fs {
		if f.Name == "offset" {
			out := append([]TransformFn(nil), fs...)
			out[i] = offsetTurn(x, y, ax, ay, angle)
			return out
		}
	}
	return fs
}

// PlaceOffset is s's transforms, its box's anchor being moved along its path
// to (x, y) from its border box's corner, and turned by angle. (ox, oy) is
// its transform's origin from there, and bx, by, w and h what that's of.
func (s *Style) PlaceOffset(x, y, angle float64, ox, oy, bx, by, w, h float32) []TransformFn {
	ax, ay := ox, oy
	if a := s.Offset.Anchor; a != nil {
		ax, ay = bx+a[0].Resolve(w), by+a[1].Resolve(h)
	}
	return placeOffset(s.Transforms, x-float64(ox), y-float64(oy), float64(ax-ox), float64(ay-oy), angle)
}
