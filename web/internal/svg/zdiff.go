package svg

import (
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// Redrawing a document after it's changed (a chart, on a hover: a line
// and some dots), only where it has: what each version paints is listed
// (Paints), each shape with a key of all that its pixels depend on (its
// outline where it's drawn, its paints and stroke, the clips and group
// opacities it's in) and the box of pixels it could touch; the boxes of
// those one version has and the other hasn't are the part to draw again
// (Changed), over the last version's pixels (RenderOver).

// Painted is what a document paints at a size.
type Painted struct {
	w, h  int
	items []paintItem
}

type paintItem struct {
	key uint64
	box [4]float64 // x0, y0, x1, y1 in pixels
}

// Paints lists what the document paints at w×h.
func (d *Doc) Paints(w, h int) *Painted {
	ms := &measurer{w: w, h: h, keys: map[*node]string{}}
	hs := fnv.New64a()
	fmt.Fprint(hs, d.rules) // (they change everything's paint)
	ms.base = hs.Sum64()
	d.render(&renderer{d: d, used: map[*node]bool{}, measure: ms}, w, h)
	return &Painted{w: w, h: h, items: ms.items}
}

// Rect is a part of a picture, [X0, X1) × [Y0, Y1) in pixels.
type Rect struct{ X0, Y0, X1, Y1 int }

// Changed is the parts of the picture p differs from old's in, if it can
// tell: not if they're of different sizes, or if anything both have is
// painted in another order. None is no change.
func (p *Painted) Changed(old *Painted) ([]Rect, bool) {
	if old == nil || p.w != old.w || p.h != old.h {
		return nil, false
	}
	count := map[uint64]int{}
	for _, it := range p.items {
		count[it.key]++
	}
	for _, it := range old.items {
		count[it.key]--
	}
	// The same, in the same order (but for those that came or went),
	// wherever those that came or went are.
	var same []uint64
	var boxes [][4]float64
	for _, it := range p.items {
		if count[it.key] == 0 {
			same = append(same, it.key)
		} else {
			boxes = append(boxes, it.box)
		}
	}
	i := 0
	for _, it := range old.items {
		if count[it.key] != 0 {
			boxes = append(boxes, it.box)
			continue
		}
		if i >= len(same) || same[i] != it.key {
			return nil, false // reordered
		}
		i++
	}
	if i != len(same) {
		return nil, false
	}
	return p.rects(boxes), true
}

// rects is boxes as parts of the picture: those that touch (or nearly)
// as one, and all as one if there are many.
func (p *Painted) rects(boxes [][4]float64) []Rect {
	const near, most = 8, 8
	var out []Rect
	clampTo := func(v float64, hi int) int { return int(math.Max(0, math.Min(float64(hi), v))) }
	for _, b := range boxes {
		r := Rect{clampTo(math.Floor(b[0]), p.w), clampTo(math.Floor(b[1]), p.h), clampTo(math.Ceil(b[2]), p.w), clampTo(math.Ceil(b[3]), p.h)}
		if r.X0 >= r.X1 || r.Y0 >= r.Y1 {
			continue
		}
		// Merged with any it touches, and those with any they touch.
		for merged := true; merged; {
			merged = false
			for i, o := range out {
				if r.X0 <= o.X1+near && o.X0 <= r.X1+near && r.Y0 <= o.Y1+near && o.Y0 <= r.Y1+near {
					r = Rect{min(r.X0, o.X0), min(r.Y0, o.Y0), max(r.X1, o.X1), max(r.Y1, o.Y1)}
					out = append(out[:i], out[i+1:]...)
					merged = true
					break
				}
			}
		}
		out = append(out, r)
	}
	if len(out) > most {
		all := out[0]
		for _, o := range out[1:] {
			all = Rect{min(all.X0, o.X0), min(all.Y0, o.Y0), max(all.X1, o.X1), max(all.Y1, o.Y1)}
		}
		out = []Rect{all}
	}
	return out
}

// Area is how many pixels the parts are (counting those in two twice).
func Area(rs []Rect) int {
	n := 0
	for _, r := range rs {
		n += (r.X1 - r.X0) * (r.Y1 - r.Y0)
	}
	return n
}

func union(a, b [4]float64) [4]float64 {
	return [4]float64{math.Min(a[0], b[0]), math.Min(a[1], b[1]), math.Max(a[2], b[2]), math.Max(a[3], b[3])}
}

// RenderOver is Render, but only of the parts rs, drawn over prev (a
// rendering at w×h of a version Changed says differs from this only
// there).
func (d *Doc) RenderOver(w, h int, prev []byte, rs []Rect) []byte {
	out := slices.Clone(prev)
	var c *icon.Canvas
	for _, r := range rs {
		if r.X0 >= r.X1 || r.Y0 >= r.Y1 {
			continue
		}
		if c == nil {
			c, _ = canvases.Get().(*icon.Canvas)
			if c == nil || c.W != w || c.H != h {
				c = icon.NewCanvas(w, h)
			}
		}
		// (Only the window's pixels are drawn in, or read: those outside
		// it, from parts or drawings before, are left as they are.)
		c.SetWindow(r.X0, r.Y0, r.X1, r.Y1)
		c.ClearWindow()
		d.render(&renderer{d: d, c: c, used: map[*node]bool{}}, w, h)
		c.BytesInto(out)
	}
	if c != nil {
		canvases.Put(c)
	}
	return out
}

// canvases are RenderOver's, to draw in again (a chart hovered over is
// drawn again and again, a part at a time, at the same size).
var canvases sync.Pool

// measurer is told what a renderer would paint (renderer.measure).
type measurer struct {
	// boxing: it measures only the bounding box of what's drawn, in the
	// space inv takes the device's to.
	boxing bool
	// stroked: and its strokes.
	stroked bool
	inv     icon.Affine
	box     [4]float64
	w, h    int
	base    uint64   // the document's rules' hash
	stack   []string // the clips and groups being drawn in
	items   []paintItem
	keys    map[*node]string
}

func (ms *measurer) push(s string) { ms.stack = append(ms.stack, s) }
func (ms *measurer) pop()          { ms.stack = ms.stack[:len(ms.stack)-1] }

// nodeKey is an element and all in it, and what it refers to, as text
// (a gradient, a clip path).
func (ms *measurer) nodeKey(r *renderer, n *node) string {
	if k, ok := ms.keys[n]; ok {
		return k
	}
	ms.keys[n] = "(loop)"
	var b strings.Builder
	b.WriteString("<" + n.name)
	names := make([]string, 0, len(n.attr))
	for k := range n.attr {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		fmt.Fprintf(&b, " %s=%q", k, n.attr[k])
		if k == "href" {
			if ref := r.d.ids[strings.TrimPrefix(n.attr[k], "#")]; ref != nil {
				b.WriteString(ms.nodeKey(r, ref))
			}
		}
	}
	b.WriteString(">")
	for _, k := range n.kids {
		b.WriteString(ms.nodeKey(r, k))
	}
	b.WriteString("</>")
	ms.keys[n] = b.String()
	return b.String()
}

// paintKey is a fill or stroke, as text.
func (ms *measurer) paintKey(r *renderer, p paint, st state) string {
	switch {
	case p.none:
		return "none"
	case p.current:
		return fmt.Sprint("current ", st.color)
	case p.pat != nil:
		k := "pat " + ms.nodeKey(r, p.pat)
		if c := r.patContent(p.pat); c != nil {
			k += ms.nodeKey(r, c)
		}
		if p.fallback != nil {
			k += fmt.Sprint(" or ", *p.fallback)
		}
		return k
	case p.img != nil:
		return fmt.Sprint("img ", p.img.key, p.img.m, p.img.nearest)
	case p.grad != nil:
		k := "grad " + ms.nodeKey(r, p.grad)
		if p.fallback != nil {
			k += fmt.Sprint(" or ", *p.fallback)
		}
		return k
	}
	return fmt.Sprint(p.color)
}

// shape is told of a shape that would be painted.
func (ms *measurer) shape(r *renderer, segs []icon.Seg, name string, m icon.Affine, st state) {
	if ms.boxing {
		t, by := ms.inv.Mul(m), 0.0
		if ms.stroked && !st.stroke.none {
			by = st.strokeW / 2 * t.Scale()
		}
		for _, s := range segs {
			n := 1
			switch s.Op {
			case icon.CubeTo:
				n = 3
			case icon.Close:
				n = 0
			}
			for _, p := range s.P[:n] {
				q := t.Apply(p)
				ms.box = union(ms.box, [4]float64{q.X - by, q.Y - by, q.X + by, q.Y + by})
			}
		}
		return
	}
	filled := !st.fill.none && name != "line"
	stroked := !st.stroke.none && st.strokeW > 0
	if !filled && !stroked {
		return
	}
	hs := fnv.New64a()
	fmt.Fprint(hs, ms.base, ms.stack, name, m, filled, stroked)
	if filled {
		fmt.Fprint(hs, "fill", ms.paintKey(r, st.fill, st), st.fillOp, st.evenOdd)
	}
	margin := 1.0
	if stroked {
		fmt.Fprint(hs, "stroke", ms.paintKey(r, st.stroke, st), st.strokeOp, st.strokeW,
			st.cap, st.join, st.miter, st.dashes, st.dashOff)
		reach := 1.5 // (as icon.Canvas has it)
		if st.join == icon.JoinMiter {
			reach = max(reach, st.miter, 4)
		}
		margin += st.strokeW * m.Scale() / 2 * reach
	}
	box := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	var buf [8]byte
	for _, s := range segs {
		n := 1
		switch s.Op {
		case icon.CubeTo:
			n = 3
		case icon.Close:
			n = 0
		}
		hs.Write([]byte{byte(s.Op)})
		for _, p := range s.P[:n] {
			q := m.Apply(p)
			for _, v := range [2]float64{q.X, q.Y} {
				bits := math.Float64bits(v)
				for i := range buf {
					buf[i] = byte(bits >> (8 * i))
				}
				hs.Write(buf[:])
			}
			box = union(box, [4]float64{q.X, q.Y, q.X, q.Y})
		}
	}
	box = [4]float64{box[0] - margin, box[1] - margin, box[2] + margin, box[3] + margin}
	if math.IsNaN(box[0]) || math.IsNaN(box[1]) || math.IsNaN(box[2]) || math.IsNaN(box[3]) {
		box = [4]float64{0, 0, float64(ms.w), float64(ms.h)}
	}
	ms.items = append(ms.items, paintItem{key: hs.Sum64(), box: box})
}

// collapse makes the items painted since the first from one: a filter's
// (key), all in its region (box), which what it filters changes all of.
func (ms *measurer) collapse(from int, key string, box [4]float64) {
	if from >= len(ms.items) {
		return
	}
	hs := fnv.New64a()
	fmt.Fprint(hs, ms.base, key, ms.stack)
	for _, it := range ms.items[from:] {
		fmt.Fprint(hs, it.key)
	}
	ms.items = append(ms.items[:from], paintItem{key: hs.Sum64(), box: box})
}
