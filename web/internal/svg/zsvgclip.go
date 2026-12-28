package svg

import (
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Clip paths (zeropoint): clip-path="url(#c)" cuts an element to a
// <clipPath>'s shapes (in user space, or by clipPathUnits its bounding
// box's), itself cut to its own clip-path; a CSS basic shape cuts it to
// that in its reference box.

// clipSpec is a clip-path: a <clipPath>, or a basic shape.
type clipSpec struct {
	node  *node
	shape *style.Shape
}

// Clip is a clip path worked out: what's in one of its shapes, and in
// what it's itself clipped to.
type Clip struct {
	shapes []clipArea
	within *Clip
}

type clipArea struct {
	segs  []icon.Seg
	m     icon.Affine
	even  bool
	in    *Clip          // its own clip-path (nil: none)
	polys [][]icon.Point // (for Has: made when asked)
}

func (r *renderer) clipOf(v string) *clipSpec {
	v = strings.TrimSpace(v)
	switch {
	case v == "" || v == "none":
		return nil
	case strings.HasPrefix(v, "url("):
		end := strings.Index(v, ")")
		if end < 0 {
			return nil
		}
		id := strings.TrimPrefix(strings.Trim(strings.TrimSpace(v[4:end]), `'"`), "#")
		if n := r.d.ids[id]; n != nil && n.name == "clipPath" {
			return &clipSpec{node: n}
		}
		return nil
	}
	if sh, ok := style.ParseClipPath(css.Tokenize(v)); ok {
		return &clipSpec{shape: sh}
	}
	return nil
}

// clip works a clip-path out for an element whose user space m takes to
// the device, bbox its bounding box in it.
func (r *renderer) clip(cs *clipSpec, m icon.Affine, st state, bbox func() ([4]float64, bool)) *Clip {
	c := &Clip{}
	if cs.shape != nil {
		b, _ := bbox()
		switch cs.shape.Box {
		case "view-box":
			b = [4]float64{0, 0, r.vp[0], r.vp[1]}
		case "fill-box", "content-box", "padding-box":
		default: // (the stroke's box)
			if !st.stroke.none && st.strokeW > 0 {
				by := st.strokeW / 2
				b = [4]float64{b[0] - by, b[1] - by, b[2] + by, b[3] + by}
			}
		}
		if segs, err := icon.ParsePath(cs.shape.Path(float32(b[2]-b[0]), float32(b[3]-b[1]), 1)); err == nil {
			c.shapes = []clipArea{{segs: segs, m: m.Mul(icon.Affine{1, 0, 0, 1, b[0], b[1]}), even: cs.shape.EvenOdd}}
		}
		return c
	}
	cp := cs.node
	if r.used[cp] {
		return c // (in itself: nothing)
	}
	r.used[cp] = true
	defer delete(r.used, cp)
	p := r.props(cp)
	if in := r.clipOf(p["clip-path"]); in != nil {
		c.within = r.clip(in, m, st, bbox)
	}
	cm := m
	cm = r.turned(cp, p, cm, st, st)
	if cp.attr["clipPathUnits"] == "objectBoundingBox" {
		b, ok := bbox()
		if !ok {
			return c
		}
		cm = cm.Mul(icon.Affine{b[2] - b[0], 0, 0, b[3] - b[1], b[0], b[1]})
	}
	for _, k := range cp.kids {
		p := r.props(k)
		if p["display"] == "none" || p["visibility"] == "hidden" || p["visibility"] == "collapse" {
			continue
		}
		km := r.turned(k, p, cm, st, st)
		segs := r.shape(k.name, p)
		own := r.clipOf(p["clip-path"])
		e, em, epm := k, km, cm // (what it is, for that)
		if k.name == "use" {
			if ref := r.d.ids[strings.TrimPrefix(p["href"], "#")]; ref != nil {
				rp := r.props(ref)
				segs = r.shape(ref.name, rp)
				km = km.Mul(icon.Affine{1, 0, 0, 1, r.length(p["x"], r.vp[0]), r.length(p["y"], r.vp[1])})
				epm = km
				km = r.turned(ref, rp, km, st, st)
				p = rp
				if own == nil {
					own, e, em = r.clipOf(p["clip-path"]), ref, km
				}
			}
		}
		if own != nil && own.node != nil && r.used[own.node] {
			own = nil // (a clip-path in itself counts for nothing)
		}
		var in *Clip
		if own != nil {
			in = r.clip(own, em, st, func() ([4]float64, bool) { return r.bboxOf(e, epm, st, em) })
		}
		if k.name == "text" {
			var all []clipArea
			t := *r
			t.taken, t.measure, t.hits = &all, nil, nil
			ts := r.inherit(st, p)
			ts.visible = true
			t.text(k, km, ts)
			for _, a := range all {
				a.in = in
				c.shapes = append(c.shapes, a)
			}
			continue
		}
		if segs == nil {
			continue
		}
		even := st.clipEvenOdd
		if v, ok := p["clip-rule"]; ok {
			even = v == "evenodd"
		}
		c.shapes = append(c.shapes, clipArea{segs: segs, m: km, even: even, in: in})
	}
	return c
}

// key is the clip-path as text, for telling a change of it.
func (cs *clipSpec) key(r *renderer, m icon.Affine, st state, bbox func() ([4]float64, bool)) []any {
	if cs.node == nil {
		b, _ := bbox()
		return []any{cs.shape.String(), m, b, st.strokeW}
	}
	out := []any{r.measure.nodeKey(r, cs.node), m, st.clipEvenOdd}
	if cs.node.attr["clipPathUnits"] == "objectBoundingBox" || cs.node.attr["clip-path"] != "" {
		b, _ := bbox()
		out = append(out, b)
	}
	return out
}

// Cover adds to a mask of c's the coverage of what's inside, by m.
func (cl *Clip) Cover(c *icon.Canvas, m icon.Affine) []float32 {
	cov := c.Mask()
	for _, a := range cl.shapes {
		one := c.Mask()
		c.CoverageInto(one, a.segs, m.Mul(a.m), a.even)
		if a.in != nil {
			in := a.in.Cover(c, m)
			for i := range one {
				one[i] *= in[i]
			}
			c.Release(in)
		}
		c.UnionInto(cov, one)
		c.Release(one)
	}
	if cl.within != nil {
		in := cl.within.Cover(c, m)
		for i := range cov {
			cov[i] *= in[i]
		}
		c.Release(in)
	}
	return cov
}

// Has says whether a point is inside.
func (cl *Clip) Has(x, y float64) bool {
	if cl.within != nil && !cl.within.Has(x, y) {
		return false
	}
	for i := range cl.shapes {
		a := &cl.shapes[i]
		if a.polys == nil {
			if a.polys = icon.FillPolygons(a.segs, a.m); a.polys == nil {
				a.polys = [][]icon.Point{}
			}
		}
		if icon.Inside(a.polys, x, y, a.even) && (a.in == nil || a.in.Has(x, y)) {
			return true
		}
	}
	return false
}

// Box is the box round what's inside, by m: x0, y0, x1, y1 (false:
// nothing is).
func (cl *Clip) Box(m icon.Affine) (b [4]float64, ok bool) {
	b = [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, a := range cl.shapes {
		x0, y0, x1, y1 := bbox(moved(a.segs, m.Mul(a.m)))
		b = [4]float64{min(b[0], x0), min(b[1], y0), max(b[2], x1), max(b[3], y1)}
	}
	return b, b[2] > b[0] && b[3] > b[1]
}

// ClipOf is the document's <clipPath> id as it clips a w×h box of a page,
// from its top left (nil: there's none).
func (d *Doc) ClipOf(id string, w, h float64) *Clip {
	n := d.ids[id]
	if n == nil || n.name != "clipPath" {
		return nil
	}
	r := &renderer{d: d, used: map[*node]bool{}, vp: [2]float64{w, h}, px: 1}
	c := r.clip(&clipSpec{node: n}, icon.Identity, defaultState(), func() ([4]float64, bool) { return [4]float64{0, 0, w, h}, w > 0 && h > 0 })
	c.settle()
	return c
}

// settle makes what Has needs now, for a clip then only read.
func (cl *Clip) settle() {
	for ; cl != nil; cl = cl.within {
		for i := range cl.shapes {
			a := &cl.shapes[i]
			a.polys = append([][]icon.Point{}, icon.FillPolygons(a.segs, a.m)...)
			a.in.settle()
		}
	}
}
