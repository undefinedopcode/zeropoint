package svg

import (
	"fmt"
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// Markers (zeropoint): marker-start, marker-mid and marker-end draw a
// <marker>'s content at a path's, line's, polyline's or polygon's
// vertices, turned by its orient (auto: along the path), scaled by the
// stroke's width (markerUnits), its view box into markerWidth ×
// markerHeight, refX, refY at the vertex, clipped to that box unless its
// overflow is visible. Its content inherits from the marker's ancestors,
// not the shape's; context-fill and context-stroke are the shape's.

// markable says whether an element has markers.
func markable(name string) bool {
	switch name {
	case "path", "line", "polyline", "polygon":
		return true
	}
	return false
}

// vertex is a vertex of a path, and the directions it's come in from and
// goes out in (zero: none).
type vertex struct {
	p       icon.Point
	in, out icon.Point
}

func sub(a, b icon.Point) icon.Point { return icon.Point{X: a.X - b.X, Y: a.Y - b.Y} }

// nonzero is the first of ps that isn't zero, or zero.
func nonzero(ps ...icon.Point) icon.Point {
	for _, p := range ps {
		if p.X != 0 || p.Y != 0 {
			return p
		}
	}
	return icon.Point{}
}

// vertices are a path's vertices, as markers have them.
func vertices(segs []icon.Seg) []vertex {
	var vs []vertex
	var cur, start icon.Point
	first := -1 // the subpath's first vertex
	for _, s := range segs {
		switch s.Op {
		case icon.MoveTo:
			cur, start = s.P[0], s.P[0]
			vs = append(vs, vertex{p: cur})
			first = len(vs) - 1
		case icon.LineTo, icon.CubeTo:
			if first < 0 {
				vs = append(vs, vertex{p: cur})
				first, start = 0, cur
			}
			end, d0, d1 := s.P[0], sub(s.P[0], cur), sub(s.P[0], cur)
			if s.Op == icon.CubeTo {
				end = s.P[2]
				d0 = nonzero(sub(s.P[0], cur), sub(s.P[1], cur), sub(end, cur))
				d1 = nonzero(sub(end, s.P[1]), sub(end, s.P[0]), sub(end, cur))
			}
			vs[len(vs)-1].out = d0
			vs = append(vs, vertex{p: end, in: d1})
			cur = end
		case icon.Close:
			if first < 0 {
				continue
			}
			if cur != start {
				d := sub(start, cur)
				vs[len(vs)-1].out = d
				vs = append(vs, vertex{p: start, in: d})
			}
			// A closed subpath's ends meet: each turns as a mid would.
			vs[len(vs)-1].out = vs[first].out
			vs[first].in = vs[len(vs)-1].in
			cur = start
		}
	}
	return vs
}

// angle is the direction at a vertex: halfway between those in and out.
func (v vertex) angle() float64 {
	zin, zout := v.in == (icon.Point{}), v.out == (icon.Point{})
	switch {
	case zin && zout:
		return 0
	case zin:
		return math.Atan2(v.out.Y, v.out.X)
	case zout:
		return math.Atan2(v.in.Y, v.in.X)
	}
	a, b := math.Atan2(v.in.Y, v.in.X), math.Atan2(v.out.Y, v.out.X)
	d := math.Remainder(b-a, 2*math.Pi)
	return a + d/2
}

// refNode is the element a url(#id) names, if it's one named name.
func (r *renderer) refNode(v, name string) *node {
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(v, "url(") {
		return nil
	}
	end := strings.Index(v, ")")
	if end < 0 {
		return nil
	}
	id := strings.TrimPrefix(strings.Trim(strings.TrimSpace(v[4:end]), `'"`), "#")
	if n := r.d.ids[id]; n != nil && n.name == name {
		return n
	}
	return nil
}

// stateAt is the properties an element's content inherits: from the
// root down to it.
func (r *renderer) stateAt(n *node) state {
	var chain []*node
	for e := n; e != nil; e = e.parent {
		chain = append(chain, e)
	}
	st := defaultState()
	for i := len(chain) - 1; i >= 0; i-- {
		st = r.inherit(st, r.props(chain[i]))
	}
	return st
}

// markers draws a shape's markers (segs in m, its properties st).
func (r *renderer) markers(segs []icon.Seg, m icon.Affine, st state) {
	if st.markers == [3]string{} {
		return
	}
	vs := vertices(segs)
	for i, v := range vs {
		for which := range 3 {
			if which == 0 && i != 0 || which == 1 && (i == 0 || i == len(vs)-1) || which == 2 && i != len(vs)-1 {
				continue
			}
			if mk := r.refNode(st.markers[which], "marker"); mk != nil && !r.used[mk] {
				r.used[mk] = true
				r.marker(mk, v, which == 0, m, st)
				delete(r.used, mk)
			}
		}
	}
}

// marker draws a marker at a vertex of a shape's.
func (r *renderer) marker(mk *node, v vertex, start bool, m icon.Affine, shape state) {
	p := r.props(mk)
	if p["display"] == "none" {
		return
	}
	angle := 0.0
	switch o := strings.TrimSpace(p["orient"]); o {
	case "auto":
		angle = v.angle()
	case "auto-start-reverse":
		angle = v.angle()
		if start {
			angle += math.Pi
		}
	default:
		angle = angleOf(o)
	}
	k := 1.0
	if p["markerUnits"] != "userSpaceOnUse" {
		k = shape.strokeW
	}
	mw, mh := r.lengthOr(p["markerWidth"], r.vp[0], 3), r.lengthOr(p["markerHeight"], r.vp[1], 3)
	if mw <= 0 || mh <= 0 || k <= 0 {
		return
	}
	vbx := r.d.viewBoxXform(mk, 0, 0, mw, mh)
	ref := vbx.Apply(icon.Point{X: r.refLength(p["refX"], mk, 0, mw), Y: r.refLength(p["refY"], mk, 1, mh)})
	sin, cos := math.Sincos(angle)
	box := m.Mul(icon.Affine{1, 0, 0, 1, v.p.X, v.p.Y}).Mul(icon.Affine{cos, sin, -sin, cos, 0, 0}).
		Mul(icon.Affine{k, 0, 0, k, 0, 0}).Mul(icon.Affine{1, 0, 0, 1, -ref.X, -ref.Y})
	clip := true
	switch p["overflow"] {
	case "visible", "auto":
		clip = false
	}
	if clip {
		rect := icon.RectPath(0, 0, mw, mh, 0, 0)
		if r.measure != nil {
			r.measure.push(fmt.Sprint("marker clip ", box, mw, mh))
		} else {
			r.c.PushClip(rect, box, false)
		}
	}
	ctx := r.ctx
	r.ctx = &shape
	st := r.stateAt(mk)
	vp := r.vp
	if vb := numbers(mk.attr["viewBox"]); len(vb) == 4 && vb[2] > 0 && vb[3] > 0 {
		r.vp = [2]float64{vb[2], vb[3]}
	} else {
		r.vp = [2]float64{mw, mh}
	}
	r.children(mk, box.Mul(vbx), st)
	r.vp, r.ctx = vp, ctx
	if clip {
		if r.measure != nil {
			r.measure.pop()
		} else {
			r.c.PopClip()
		}
	}
}

// refLength is a marker's refX or refY (axis 0 or 1): a number in its
// view box, or left, center, right (top, center, bottom) of it.
func (r *renderer) refLength(v string, mk *node, axis int, size float64) float64 {
	lo, span := 0.0, size
	if vb := numbers(mk.attr["viewBox"]); len(vb) == 4 && vb[2] > 0 && vb[3] > 0 {
		lo, span = vb[axis], vb[axis+2]
	}
	switch strings.TrimSpace(v) {
	case "left", "top":
		return lo
	case "center":
		return lo + span/2
	case "right", "bottom":
		return lo + span
	}
	return r.length(v, span)
}

// angleOf is an angle (deg by default, rad, grad, turn) in radians.
func angleOf(s string) float64 {
	s = strings.TrimSpace(s)
	for _, u := range []struct {
		suffix string
		k      float64
	}{{"deg", math.Pi / 180}, {"grad", math.Pi / 200}, {"rad", 1}, {"turn", 2 * math.Pi}} {
		if strings.HasSuffix(s, u.suffix) {
			return num(strings.TrimSuffix(s, u.suffix)) * u.k
		}
	}
	return num(s) * math.Pi / 180
}
