package svg

import (
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// Hit testing (zeropoint): which of a document's elements are at a point
// of its picture. What it draws is walked as it is to be drawn (a
// renderer with hits), listing each shape's outline, a text's characters'
// cells and an image's box, once for each size it's asked at.

// Target is a shape, text or image at a point: the element's place among
// the document's elements (the root is 0, in the source's order) and its
// name; whether the point's in its fill's area and in its stroke's; and
// whether it's filled, stroked and visible (the areas are its geometry's
// whether it is or not: pointer-events may ask for either).
type Target struct {
	Elem                     int
	Name                     string
	InFill, InStroke         bool
	Filled, Stroked, Visible bool
}

// hits is what a renderer lists for hit testing.
type hits struct {
	w, h  int
	items []*hitItem
	clips []*Clip // those being drawn in, outermost first
	as    *node   // the <use> what's drawn is an instance of
}

type hitItem struct {
	elem  *node
	segs  []icon.Seg
	m     icon.Affine
	even  bool
	line  bool // a <line>: it has no fill
	cell  bool // an image's box: as its fill
	char  bool // a character's cell: as its fill and its stroke
	clips []*Clip

	filled, stroked, visible bool

	style  icon.StrokeStyle
	box    [4]float64 // what it could be hit in
	fill   [][]icon.Point
	stroke [][]icon.Point
	filld  bool // fill is made
	struck bool // stroke is made
}

// At is what's at (x, y) of the document drawn at w×h, topmost first.
// (Not for use by two goroutines at once.)
func (d *Doc) At(w, h int, x, y float64) []Target {
	if w <= 0 || h <= 0 {
		return nil
	}
	if d.hit == nil || d.hit.w != w || d.hit.h != h {
		d.hit = &hits{w: w, h: h}
		d.render(&renderer{d: d, used: map[*node]bool{}, hits: d.hit}, w, h)
	}
	var out []Target
next:
	for i := len(d.hit.items) - 1; i >= 0; i-- {
		it := d.hit.items[i]
		if x < it.box[0] || y < it.box[1] || x > it.box[2] || y > it.box[3] {
			continue
		}
		for _, c := range it.clips {
			if !c.Has(x, y) {
				continue next
			}
		}
		t := Target{Elem: it.elem.idx, Name: it.elem.name, Filled: it.filled, Stroked: it.stroked, Visible: it.visible}
		if !it.line {
			if !it.filld {
				it.fill, it.filld = icon.FillPolygons(it.segs, it.m), true
			}
			t.InFill = icon.Inside(it.fill, x, y, it.even)
		}
		if it.char {
			t.InStroke = t.InFill
		} else if !it.cell {
			if !it.struck {
				it.stroke, it.struck = icon.StrokePolygons(it.segs, it.m, it.style), true
			}
			t.InStroke = icon.Inside(it.stroke, x, y, false)
		}
		if t.InFill || t.InStroke {
			out = append(out, t)
		}
	}
	return out
}

// shape lists a shape drawn (n its element).
func (hs *hits) shape(r *renderer, n *node, segs []icon.Seg, m icon.Affine, st state) {
	if hs.as != nil {
		n = hs.as
	}
	it := &hitItem{elem: n, segs: segs, m: m, even: st.evenOdd, line: n.name == "line", clips: hs.clips[:len(hs.clips):len(hs.clips)],
		filled: !st.fill.none, stroked: !st.stroke.none && st.strokeW > 0, visible: st.visible,
		style: icon.StrokeStyle{Width: st.strokeW, Cap: st.cap, Join: st.join, MiterLimit: st.miter, Dashes: st.dashes, DashOffset: st.dashOff}}
	if st.fixedStroke && m.Scale() > 0 {
		it.style.Width *= max(r.px, 1e-6) / m.Scale()
	}
	reach := 1.5 // (as icon.Canvas has it)
	if st.join == icon.JoinMiter {
		reach = max(reach, st.miter, 4)
	}
	it.bound(1 + it.style.Width*m.Scale()/2*reach)
	hs.items = append(hs.items, it)
}

// cell lists a character's cell (char), or an image's box: hit anywhere
// in it.
func (hs *hits) cell(n *node, char bool, x, y, w, h float64, m icon.Affine, st state) {
	if hs.as != nil {
		n = hs.as
	}
	it := &hitItem{elem: n, segs: icon.RectPath(x, y, w, h, 0, 0), m: m, cell: true, clips: hs.clips[:len(hs.clips):len(hs.clips)],
		char: char, filled: !char || !st.fill.none, stroked: char && !st.stroke.none && st.strokeW > 0, visible: st.visible}
	it.bound(0)
	hs.items = append(hs.items, it)
}

// bound sets it.box, by round its outline.
func (it *hitItem) bound(by float64) {
	b := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, s := range it.segs {
		n := 1
		switch s.Op {
		case icon.CubeTo:
			n = 3
		case icon.Close:
			n = 0
		}
		for _, p := range s.P[:n] {
			q := it.m.Apply(p)
			b = union(b, [4]float64{q.X, q.Y, q.X, q.Y})
		}
	}
	it.box = [4]float64{b[0] - by, b[1] - by, b[2] + by, b[3] + by}
}

// unclip ends what's hit only in the last clip path.
func (hs *hits) unclip() { hs.clips = hs.clips[:len(hs.clips)-1] }

// hitImage lists an <image>'s box, whatever its picture is (or if it's
// not come yet).
func (hs *hits) image(r *renderer, n *node, p map[string]string, m icon.Affine, st state) {
	auto := func(v string) bool { v = strings.TrimSpace(v); return v == "" || v == "auto" }
	x, y := r.length(p["x"], r.vp[0]), r.length(p["y"], r.vp[1])
	w, h := r.length(p["width"], r.vp[0]), r.length(p["height"], r.vp[1])
	if aw, ah := auto(p["width"]), auto(p["height"]); aw || ah {
		var nw, nh float64
		if r.d.Image != nil {
			if pic := r.d.Image(strings.TrimSpace(p["href"])); pic != nil {
				nw, nh = float64(pic.W), float64(pic.H)
				if pic.Doc != nil {
					nw, nh, _ = pic.Doc.Size()
				}
			}
		}
		if nw <= 0 || nh <= 0 {
			return
		}
		switch {
		case aw && ah:
			w, h = nw, nh
		case aw:
			w = h * nw / nh
		default:
			h = w * nh / nw
		}
	}
	if w > 0 && h > 0 {
		hs.cell(n, false, x, y, w, h, m, st)
	}
}

// StrokeOutline is a shape's stroke (props its stroke's properties), as
// polygons of the space m leads to.
func StrokeOutline(segs []icon.Seg, m icon.Affine, props map[string]string) [][]icon.Point {
	st := (&renderer{}).inherit(defaultState(), props)
	return icon.StrokePolygons(segs, m, icon.StrokeStyle{Width: st.strokeW, Cap: st.cap, Join: st.join, MiterLimit: st.miter, Dashes: st.dashes, DashOffset: st.dashOff})
}

// Inside says whether (x, y) of a shape's user space is in its outline's
// fill, or its stroke (its stroke's and fill's properties are props), in
// a viewport w by h.
func Inside(segs []icon.Seg, props map[string]string, w, h, x, y float64, stroke bool) bool {
	r := &renderer{vp: [2]float64{w, h}}
	st := r.inherit(defaultState(), props)
	if !stroke {
		return icon.Inside(icon.FillPolygons(segs, icon.Identity), x, y, st.evenOdd)
	}
	style := icon.StrokeStyle{Width: st.strokeW, Cap: st.cap, Join: st.join, MiterLimit: st.miter, Dashes: st.dashes, DashOffset: st.dashOff}
	// (a stroke that doesn't scale is that much thinner here; a path with a
	// pathLength has its dashes in that)
	if k := num(props["zp-stroke-scale"]); k > 0 {
		style.Width *= k
	}
	if k := num(props["zp-dash-scale"]); k > 0 {
		style.DashOffset *= k
		style.Dashes = append([]float64(nil), style.Dashes...)
		for i := range style.Dashes {
			style.Dashes[i] *= k
		}
	}
	return icon.Inside(icon.StrokePolygons(segs, icon.Identity, style), x, y, false)
}
