package layout

import (
	"fmt"
	"math"
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Where things are: an element's boxes, where they're laid out in the
// document, and where they show in the view.
//
// What a script asks is of one element at a time, often after each of its
// changes, so it's found from the element's own box (Lay keeps it on the
// node) and not from a map of the page's: those are made only when much
// has been asked of one layout, or there's nothing kept to go by.

// ------------------------------------------------------ boxes by element --

// indexes are the page by element, all of it (made as they're wanted).
type indexes struct {
	boxes  map[*dom.Node]*Box
	styled map[*dom.Node][]*Box
	pieces map[*dom.Node][]part
	places map[*dom.Node]Place
	asked  int // boxes visited, finding what was asked for one at a time
}

// direct says whether what's asked is found from the nodes' own boxes.
func (pg *Page) direct() bool {
	return pg.nodes && pg.Root != nil && pg.index.asked < 4*pg.Root.count+1000
}

// noted says whether b is the box its element has on its node: all that's
// of the element is b, or in it, and nothing in it is of what's outside.
func noted(b *Box) bool {
	return b.Node != nil && !b.Anonymous && b.Pseudo == "" && b.Node.Box == any(b)
}

// own is n's box, if it's all n has.
func (pg *Page) own(n *dom.Node) *Box {
	b, _ := n.Box.(*Box)
	for a := b; a != nil; a = a.Parent {
		if a == pg.Root {
			return b
		}
	}
	return nil
}

// holder is the box all n's are in (or n's own), nil if it has none.
func (pg *Page) holder(n *dom.Node) *Box {
	for ; n != nil; n = dom.FlatParent(n) {
		if b := pg.own(n); b != nil {
			return b
		}
	}
	return nil
}

// inside calls f with h and the boxes in it, but for those in other
// elements' own boxes, till f says it's enough.
func (pg *Page) inside(h *Box, f func(*Box) (done bool)) {
	var walk func(b *Box) bool
	walk = func(b *Box) bool {
		pg.index.asked++
		if f(b) {
			return true
		}
		if b != h && noted(b) {
			return false
		}
		for _, c := range b.Children {
			if walk(c) {
				return true
			}
		}
		return false
	}
	walk(h)
}

// BoxOf is the box element n made in pg (its first, for an inline split
// across lines), or nil.
func (pg *Page) BoxOf(n *dom.Node) *Box {
	if n == nil || pg.Root == nil {
		return nil
	}
	if dom.IsCarousel(n) {
		return pg.to(pg.PartBox(n))
	}
	if !pg.direct() {
		return pg.to(pg.boxesAll()[n])
	}
	var out *Box
	if h := pg.holder(n); h != nil && h.Node == n {
		out = h
	} else if h != nil {
		pg.inside(h, func(b *Box) bool {
			if b.Node == n && !b.Anonymous && b.Pseudo == "" {
				out = b
			}
			return out != nil
		})
	}
	if pg.check {
		if b := pg.boxesAll()[n]; b != out {
			mismatch("BoxOf", pg.Root, out, b)
		}
	}
	return pg.to(out)
}

// BoxBefore is BoxOf for a node that may have been moved, or taken out,
// since the page was laid out: the box it had then, if that was in p's.
// (nil: it had none, or it was elsewhere.)
func (pg *Page) BoxBefore(n, p *dom.Node) *Box {
	if n == nil || pg.Root == nil {
		return nil
	}
	if pg.nodes {
		if b := pg.own(n); b != nil {
			return pg.to(b)
		}
		if p != nil {
			if h := pg.own(p); h != nil {
				var out *Box
				pg.inside(h, func(b *Box) bool {
					if b.Node == n && !b.Anonymous && b.Pseudo == "" {
						out = b
					}
					return out != nil
				})
				return pg.to(out)
			}
		}
	}
	return pg.to(pg.boxesAll()[n])
}

func (pg *Page) boxesAll() map[*dom.Node]*Box {
	if pg.index.boxes == nil {
		all := map[*dom.Node]*Box{}
		var walk func(b *Box)
		walk = func(b *Box) {
			if b.Node != nil && !b.Anonymous && b.Pseudo == "" {
				if _, ok := all[b.Node]; !ok {
					all[b.Node] = b
				}
			}
			for _, c := range b.Children {
				walk(c)
			}
		}
		walk(pg.Root)
		pg.index.boxes = all
	}
	return pg.index.boxes
}

// styledBy are the boxes that have n's style (boxKey's).
func (pg *Page) styledBy(n *dom.Node) []*Box {
	if !pg.direct() {
		return pg.styledAll()[n]
	}
	var out []*Box
	if h := pg.holder(n); h != nil {
		pg.inside(h, func(b *Box) bool {
			if boxKey(b).n == n {
				out = append(out, b)
			}
			return false
		})
	}
	if pg.check {
		if bs := pg.styledAll()[n]; fmt.Sprintf("%p", bs) != fmt.Sprintf("%p", out) && !sameBoxes(bs, out) {
			mismatch("styledBy", pg.Root, len(out), len(bs))
		}
	}
	return out
}

func sameBoxes(a, b []*Box) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (pg *Page) styledAll() map[*dom.Node][]*Box {
	if pg.index.styled == nil {
		all := map[*dom.Node][]*Box{}
		var walk func(b *Box)
		walk = func(b *Box) {
			if k := boxKey(b); k.n != nil {
				all[k.n] = append(all[k.n], b)
			}
			for _, c := range b.Children {
				walk(c)
			}
		}
		walk(pg.Root)
		pg.index.styled = all
	}
	return pg.index.styled
}

// --------------------------------------------------------------- pieces --

// part is a rectangle of an element's, or of a text's (f), as it's laid
// out in the document: box b itself, or (inside) one of what's in it.
type part struct {
	b          *Box
	inside     bool
	run        bool // a splitRun's, in b: it goes on from column to column
	x, y, w, h float32
	f          *Frag
	on         *Box // the inline box it's of, or in
}

// piecesOf are n's: one, or more for an inline box (or a text) on more
// than one line.
func (pg *Page) piecesOf(n *dom.Node) []part {
	if pg.Root == nil || n == nil {
		return nil
	}
	if !pg.direct() {
		return pg.piecesAll()[n]
	}
	var out []part
	if h := pg.to(pg.holder(n)); h != nil && pg.reached(h) {
		put := func(m *dom.Node, p part) {
			if m == n {
				out = append(out, p)
			}
		}
		if h.Node == n {
			itself(h, put)
		} else {
			w := walker{pg: pg, from: h, put: put}
			w.walk(h)
		}
	}
	if pg.check {
		if all := pg.piecesAll()[n]; !slices.Equal(all, out) {
			mismatch("piecesOf", pg.Root, len(out), len(all))
		}
	}
	return out
}

func (pg *Page) piecesAll() map[*dom.Node][]part {
	if pg.index.pieces == nil {
		all := map[*dom.Node][]part{}
		w := walker{pg: pg, put: func(n *dom.Node, p part) { all[n] = append(all[n], p) }}
		if pg.Root != nil {
			w.walk(pg.Root)
		}
		pg.index.pieces = all
	}
	return pg.index.pieces
}

// reached says whether b is placed in the page: what's in lines cut short
// (line-clamp) isn't.
func (pg *Page) reached(b *Box) bool {
	for ; b != pg.Root; b = b.Parent {
		if b.Kind == Atomic && (!b.placed || b.X != b.px || b.Y != b.py) {
			return false
		}
	}
	return true
}

// walker finds pieces, in the order of the boxes.
type walker struct {
	pg  *Page
	put func(n *dom.Node, p part)
	// from, if set, is the box one element's are in: other elements' own
	// boxes aren't gone into.
	from *Box
}

// itself puts b, as its element's.
func itself(b *Box, put func(*dom.Node, part)) {
	if b.Node != nil && (b.cols != nil || (b.Kind == Block || b.Kind == Atomic) && b.Pseudo == "" && !b.Anonymous) {
		put(b.Node, part{b: b, x: b.X, y: b.Y, w: b.W, h: b.H})
	}
}

func (w *walker) walk(b *Box) {
	b.settle()
	other := false
	if w.from != nil {
		w.pg.index.asked++
		other = b != w.from && noted(b)
	}
	if !other {
		itself(b, w.put)
	}
	if other {
		return
	}
	for _, ln := range b.Lines {
		for i := range ln.Frags {
			f := &ln.Frags[i]
			n := f.Box.Node
			switch {
			case f.Kind == FragAtomic:
				w.walk(f.Box)
			case n == nil:
			case f.Kind == FragBox && f.Box.Pseudo == "" && !f.Box.Anonymous:
				w.put(n, part{b: b, inside: true, x: f.X, y: f.Y, w: f.W, h: f.H, on: f.Box})
			case f.Kind == FragBreak && f.Src == nil && f.Box.Kind == Break:
				w.put(n, part{b: b, inside: true, x: f.X, y: f.Y, h: f.H, on: f.Box.Parent})
			case (f.Kind == FragText || f.Kind == FragBreak) && len(f.Src) > 0:
				w.put(n, part{b: b, inside: true, x: f.X, y: f.Y, w: f.W, h: f.H, f: f, on: f.Box.Parent})
			}
		}
	}
	w.kids(b)
}

// splitRun is a run of blocks in an inline element, with nothing between
// them: one line of it, as wide as what they're all in.
type splitRun struct {
	n          *dom.Node
	on         *Box // its box, a piece of it
	from       int  // the first of them, of the box's children
	x, y, w, h float32
}

// between says whether b's child i is only what's left, nothing, between
// two blocks an inline element holds.
func between(b *Box, i int) bool {
	return i > 0 && i+1 < len(b.Children) && len(b.Children[i-1].inInline) > 0 && len(b.Children[i+1].inInline) > 0 &&
		collapsible(b.Children[i].Children) && !holdsBox(b.Children[i])
}

// holdsBox says whether there's a box out of the flow in b's lines.
func holdsBox(b *Box) bool {
	return slices.ContainsFunc(b.Children, func(c *Box) bool { return c.Kind == Block || holdsBox(c) })
}

// splitRuns are the runs in b, in order, an outer element's before those
// in it.
func splitRuns(b *Box) (out []splitRun) {
	for i, c := range b.Children {
		if len(c.inInline) == 0 {
			continue
		}
		x, _, w, h := b.ContentBox()
		if b.vwrap {
			w = h // (as it lies on its side)
		} else if b.cols != nil {
			w = b.cols.w
		}
		for _, in := range c.inPieces {
			dx, _ := relOffset(in, w, -1)
			x += dx
		}
		_, dy := relOffset(c, w, inlineH(b))
		y0, y1 := c.Y-dy, c.Y-dy+c.H
		for k := len(c.inInline) - 1; k >= 0; k-- {
			n, had := c.inInline[k], false
			for j := len(out) - 1; j >= 0 && !had; j-- {
				if r := &out[j]; r.n == n {
					if p := b.Children[i-1]; slices.Contains(p.inInline, n) || i > 1 && between(b, i-1) && slices.Contains(b.Children[i-2].inInline, n) {
						r.h, had = max(r.h, y1-r.y), true
					}
					break
				}
			}
			if !had {
				var on *Box
				for _, in := range c.inPieces {
					if in.Node == n {
						on = in
					}
				}
				out = append(out, splitRun{n, on, i, x, y0, w, y1 - y0})
			}
		}
	}
	return out
}

func (w *walker) kids(b *Box) {
	runs := splitRuns(b)
	for i, c := range b.Children {
		for len(runs) > 0 && runs[0].from == i {
			r := &runs[0]
			w.put(r.n, part{b: b, inside: true, run: true, x: r.x, y: r.y, w: r.w, h: r.h, on: r.on})
			runs = runs[1:]
		}
		switch c.Kind {
		case Block:
			if c.Anonymous && c.H == 0 && between(b, i) {
				put, over, on := w.put, b.Children[i-1].inInline, b.Children[i+1].inInline
				w.put = func(n *dom.Node, p part) {
					if !slices.Contains(over, n) || !slices.Contains(on, n) {
						put(n, p)
					}
				}
				w.walk(c)
				w.put = put
				continue
			}
			w.walk(c)
		case Inline:
			if w.from != nil {
				w.pg.index.asked++
			}
			w.kids(c)
		}
	}
}

// Rects are each element's border box in the document, its transforms
// (and columns) taken in: what getBoundingClientRect gives, but for
// scrolling. An inline element's is the box round its pieces. Elements
// without boxes are left out.
func (pg *Page) Rects() map[*dom.Node][4]float32 {
	pg.settled()
	out := map[*dom.Node][4]float32{}
	for n, ps := range pg.piecesAll() {
		if r, ok := pg.document().round(ps); ok {
			out[n] = r
		}
	}
	return out
}

// RectOf is element n's border box in the document, as in Rects.
func (pg *Page) RectOf(n *dom.Node) (r [4]float32, ok bool) {
	return pg.document().round(pg.piecesOf(n))
}

// FirstOf is where an inline element's first piece is laid out (ok false: n's
// box is no inline one).
func (pg *Page) FirstOf(n *dom.Node) (x, y float32, ok bool) {
	if b := pg.BoxOf(n); b == nil || b.Kind != Inline {
		return 0, 0, false
	}
	v := pg.Laid()
	ps := parted(pg.piecesOf(n))
	for i := range ps {
		if ps[i].f == nil {
			r := v.at(&ps[i])
			return r[0], r[1], true
		}
	}
	return 0, 0, false
}

// Split are the pieces element n's box is laid out in, if columns part it,
// before any transform (nil: it's whole, or an inline one).
func (pg *Page) Split(n *dom.Node) [][4]float32 {
	b := pg.BoxOf(n)
	if b == nil || b.Kind == Inline {
		return nil
	}
	for a := b.Parent; a != nil; a = a.Parent {
		if a.cols != nil && len(a.cols.pieces) > 1 {
			if ps := pg.Laid().Boxes(n); len(ps) > 1 {
				return ps
			}
			break
		}
	}
	return nil
}

// PlaceOf is where n's box (its first part) is laid out, before any
// transform, as in Places.
func (pg *Page) PlaceOf(n *dom.Node) (Place, bool) {
	if pg.Root == nil || n == nil {
		return Place{}, false
	}
	if pg.nodes {
		if b := pg.to(pg.own(n)); b != nil && pg.reached(b) {
			p := Place{b.X, b.Y, b.W, b.H}
			if pg.check && pg.Places()[n] != p {
				mismatch("PlaceOf", b, p, pg.Places()[n])
			}
			return p, true
		}
	}
	p, ok := pg.Places()[n]
	return p, ok
}

// ----------------------------------------------------------- in the view --

// where takes what's in a box, as it's laid out in the document, to where
// it shows in the view: moved (dx, dy), or else as m maps it.
type where struct {
	dx, dy float32
	turned bool
	m      homog
}

func (at *where) move(dx, dy float32) {
	if !at.turned {
		at.dx, at.dy = at.dx+dx, at.dy+dy
	} else if dx != 0 || dy != 0 {
		at.m = homog{1, 0, float64(dx), 0, 1, float64(dy), 0, 0, 1}.mul(at.m).norm()
	}
}

func (at *where) turn(m homog) {
	if !at.turned {
		at.turned, at.m = true, homog{1, 0, float64(at.dx), 0, 1, float64(at.dy), 0, 0, 1}
	}
	at.m = m.mul(at.m).norm()
}

// rect is where a rectangle shows (the box round it, if it's turned).
func (at where) rect(x, y, w, h float32) [4]float32 {
	if at.turned {
		x, y, w, h = at.m.round(x, y, w, h)
		return [4]float32{x, y, w, h}
	}
	return [4]float32{x + at.dx, y + at.dy, w, h}
}

// where says where box b shows, or (inside) what's in it, in the view pt
// has: through what it's in, from the innermost out, as painting has it
// (frame and effects); but if pt's unscrolled, only turned, and in its
// columns: where it is in the document. y is how far down the document it's laid out: which
// column it's in goes by that.
func (pt *painter) where(b *Box, inside bool, y float32) where {
	var at where
	var up, from *Box // from: what it's reached from
	for ; b != nil; b, inside, from = up, true, b {
		up = Holder(b)
		if b.Style == nil {
			continue
		}
		if inside {
			if b.cols != nil && (from == nil || inColumn(b, from)) {
				dx, dy := b.colShift(y)
				at.move(dx, dy)
				y += dy
			}
			if !pt.unscrolled && pt.clips(b) && !(from != nil && from.legend) {
				ox, oy := pt.pg.movedBy(b)
				at.move(-ox, -oy)
				y -= oy
			}
		}
		if m, moves, ok := pt.turns(b); ok && moves {
			at.move(float32(m[2]), float32(m[5]))
			y += float32(m[5])
		} else if ok {
			at.turn(m)
			y = b.Y
		}
		if !pt.unscrolled {
			dx, dy := pt.sticky(b)
			at.move(dx, dy)
			y += dy
		}
		if isAbs(b) {
			// (what turns vertical text turns what's placed from further
			// out too)
			for a := b.Parent; a != nil && a != up; a = a.Parent {
				if m, _, ok := pt.turns(a); ok {
					at.turn(m)
					y = a.Y
				}
			}
			if !pt.unscrolled && viewFixed(b) {
				return at
			}
		}
	}
	at.move(-pt.sx, -pt.sy)
	return at
}

// turns is transformOf, for where.
func (pt *painter) turns(b *Box) (homog, bool, bool) {
	if pt.flat && !b.vwrap {
		return identityH, false, false
	}
	return transformOf(b)
}

// View is where a page's elements show: in the view, scrolled to
// somewhere, or in the document.
type View struct {
	on *Page
	pt painter
}

// View is pg's view, vh tall, scrolled to (sx, sy), for what's in page on:
// pg, or a part of it measured since (Measure).
func (pg *Page) View(on *Page, sx, sy, vh float32) *View {
	return &View{on: on, pt: painter{pg: pg, sx: sx, sy: sy, vh: vh}}
}

// Laid is a view of all the page as it's laid out: nothing in it scrolled,
// stuck or transformed (but for what turns vertical text), as offsetLeft
// and its like have it.
func (pg *Page) Laid() *View {
	return &View{on: pg, pt: painter{pg: pg, unscrolled: true, flat: true}}
}

func (pg *Page) document() *View { return &View{on: pg, pt: painter{pg: pg, unscrolled: true}} }

// Affine is the transform from what's in element n's first box (from the
// corner of its content) to where it shows.
func (v *View) Affine(n *dom.Node) (m [6]float64, ok bool) {
	ps := v.on.piecesOf(n)
	if len(ps) == 0 || ps[0].b == nil {
		return m, false
	}
	b := ps[0].b
	x, y := b.X+b.B[3]+b.P[3], b.Y+b.B[0]+b.P[0]
	at := v.pt.where(b, true, b.Y)
	if !at.turned {
		return [6]float64{1, 0, 0, 1, float64(x + at.dx), float64(y + at.dy)}, true
	}
	h := at.m.norm()
	fx, fy := float64(x), float64(y)
	return [6]float64{h[0], h[3], h[1], h[4], h[0]*fx + h[1]*fy + h[2], h[3]*fx + h[4]*fy + h[5]}, true
}

// Local is where (x, y) in the view is in n's padding box, before any
// transform it's in (an inline element's: in that of the block it's in, but
// for n's borders). ok is false if nothing round it is transformed.
func (v *View) Local(n *dom.Node, x, y float64) (lx, ly float64, ok bool) {
	b := v.on.BoxOf(n)
	if b == nil {
		return 0, 0, false
	}
	own := b
	for b.Kind == Inline && b.Parent != nil {
		b = b.Parent
	}
	if way, _ := turnedIn(b); way != 0 {
		return 0, 0, false
	}
	at := v.pt.where(b, false, b.Y)
	if !at.turned {
		return 0, 0, false
	}
	m := at.m.inv()
	w := m[6]*x + m[7]*y + m[8]
	if w == 0 || math.IsNaN(w) || math.IsInf(w, 0) {
		return 0, 0, false
	}
	return (m[0]*x+m[1]*y+m[2])/w - float64(b.X+own.B[3]), (m[3]*x+m[4]*y+m[5])/w - float64(b.Y+own.B[0]), true
}

// BoxOf is n's box on the page the view is of.
func (v *View) BoxOf(n *dom.Node) *Box { return v.on.BoxOf(n) }

// LayerOf is what n is, or is in, that has a layer as Chrome's layerX has
// it: placed, or painted as one (nil: the page's).
func (v *View) LayerOf(n *dom.Node) *dom.Node {
	for b := v.on.BoxOf(n); b != nil && b.Parent != nil; b = b.Parent {
		if b.Style == nil || b.Node == nil || b.Anonymous {
			continue
		}
		if _, context := layered(b); context || b.Style.Positioned() {
			return b.Node
		}
	}
	return nil
}

// Rect is where element n shows (getBoundingClientRect).
func (v *View) Rect(n *dom.Node) ([4]float32, bool) {
	if dom.IsCarousel(n) {
		b := v.on.PartBox(n)
		if b == nil {
			return [4]float32{}, false
		}
		return v.pt.where(b, false, b.Y).rect(b.X, b.Y, b.W, b.H), true
	}
	return v.round(v.on.piecesOf(n))
}

// round is the box round pieces of an element where they show.
func (v *View) round(ps []part) (r [4]float32, ok bool) {
	ps = parted(ps)
	for i := range ps {
		if ps[i].f != nil {
			continue
		}
		o := v.at(&ps[i])
		if !ok || r[2] <= 0 || r[3] <= 0 { // (what's empty isn't in it, if anything else is; else it's the last)
			r, ok = o, true
			continue
		} else if o[2] <= 0 || o[3] <= 0 {
			continue
		}
		x0, y0 := min(r[0], o[0]), min(r[1], o[1])
		x1, y1 := max(r[0]+r[2], o[0]+o[2]), max(r[1]+r[3], o[1]+o[3])
		r = [4]float32{x0, y0, x1 - x0, y1 - y0}
	}
	return r, ok
}

func (v *View) at(p *part) [4]float32 {
	dx, dy := v.stuckOn(p)
	y := p.y
	if p.inside {
		y += p.h / 2 // (it can be taller than its line, which is what's in a column)
	}
	return v.pt.where(p.b, p.inside, y).rect(p.x+dx, p.y+dy, p.w, p.h)
}

// stuckOn is how far p's moved on its line by the inline boxes it's in,
// that stick.
func (v *View) stuckOn(p *part) (dx, dy float32) {
	if v.pt.unscrolled || p.on == nil {
		return 0, 0
	}
	return v.pt.stuckInline(p.on)
}

// Boxes are where element n's border boxes show: one for each piece of an
// inline box.
func (v *View) Boxes(n *dom.Node) (out [][4]float32) {
	ps := parted(v.on.piecesOf(n))
	for i := range ps {
		if ps[i].f == nil {
			out = append(out, v.at(&ps[i]))
		}
	}
	return out
}

// held is where a caret at offset o of a text laid out as ps is: among
// white space that collapsed, at the start of what's after it, or at the
// end of what's before if the line ended there.
func held(ps []part, o int32) int32 {
	for i := range ps {
		switch f := ps[i].f; {
		case o >= f.Src[0] && o <= f.SrcEnd && f.Kind == FragText:
			return o
		case o > f.Src[0]:
			continue
		case f.Kind == FragText:
			return f.Src[0]
		case i > 0 && ps[i-1].f.Kind == FragText:
			return ps[i-1].f.SrcEnd
		}
		return o
	}
	if n := len(ps); n > 0 && ps[n-1].f.Kind == FragText {
		return ps[n-1].f.SrcEnd
	}
	return o
}

// astral says whether s's rune i takes two in UTF-16.
func astral(s string, i int) bool {
	for _, r := range s {
		if i == 0 {
			return r > 0xffff
		}
		i--
	}
	return false
}

// Text are where the text of node n from UTF-16 offset a to b shows: a
// rectangle for each piece of it on a line, as high as its font. If a is
// b, one with no width there (a caret's).
func (v *View) Text(n *dom.Node, a, b int) [][4]float32 {
	v.on.settled()
	ps := v.on.piecesOf(n)
	var out [][4]float32
	from, to := int32(a), int32(b)
	if from == to {
		from = held(ps, from)
		to = from
	}
	for i, t := range ps {
		f := t.f
		dx, dy := v.stuckOn(&ps[i])
		if from == to {
			// In the piece it's in, or at the end of the last on the line
			// that ends there (a new line that's kept has none).
			if f.Kind == FragBreak || from < f.Src[0] || from > f.SrcEnd ||
				from == f.SrcEnd && i+1 < len(ps) && ps[i+1].f.Src[0] == from && ps[i+1].f.Kind == FragText && ps[i+1].f.Baseline == f.Baseline {
				continue
			}
			return [][4]float32{v.pt.where(t.b, true, f.Y+f.H/2).rect(f.X+dx+runeX(f, runeOf(f, from)), f.Y+dy, 0, f.H)}
		}
		if to <= f.Src[0] || from >= f.SrcEnd {
			continue
		}
		// (from inside a surrogate pair, from its start)
		k := runeOf(f, from)
		if k > 0 && (k == len(f.Src) || f.Src[k] > from) && f.Src[k-1] == from-1 && astral(f.Text, k-1) {
			k--
		}
		x0, x1 := runeX(f, k), runeX(f, letterStart(f.Text, runeOf(f, to), true))
		if x1 < x0 {
			x0, x1 = x1, x0
		}
		out = append(out, v.pt.where(t.b, true, f.Y+f.H/2).rect(f.X+dx+x0, f.Y+dy, x1-x0, f.H))
	}
	return out
}

// round is the box round a rectangle as m maps it.
func (m homog) round(x, y, w, h float32) (float32, float32, float32, float32) {
	x0, y0 := math.Inf(1), math.Inf(1)
	x1, y1 := math.Inf(-1), math.Inf(-1)
	for _, p := range [4][2]float32{{x, y}, {x + w, y}, {x, y + h}, {x + w, y + h}} {
		qx, qy, ok := m.project(float64(p[0]), float64(p[1]))
		if !ok {
			continue
		}
		x0, y0, x1, y1 = math.Min(x0, qx), math.Min(y0, qy), math.Max(x1, qx), math.Max(y1, qy)
	}
	if math.IsInf(x0, 1) {
		return 0, 0, 0, 0 // (all at w = 0)
	}
	return float32(x0), float32(y0), float32(x1 - x0), float32(y1 - y0)
}

// Generated are where inline element n's ::before or ::after (pseudo) shows,
// if it's an inline box too: one for each piece.
func (v *View) Generated(n *dom.Node, pseudo string) (out [][4]float32) {
	b := v.on.BoxOf(n)
	if b == nil || b.Kind != Inline {
		return nil
	}
	i := slices.IndexFunc(b.Children, func(c *Box) bool { return c.Pseudo == pseudo && c.Kind == Inline })
	in := b.block()
	if i < 0 || in == nil {
		return nil
	}
	for _, ln := range in.Lines {
		for j := range ln.Frags {
			if f := &ln.Frags[j]; f.Kind == FragBox && f.Box == b.Children[i] {
				out = append(out, v.at(&part{b: in, inside: true, x: f.X, y: f.Y, w: f.W, h: f.H, on: f.Box}))
			}
		}
	}
	return out
}
