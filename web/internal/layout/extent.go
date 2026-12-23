package layout

import (
	"math"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// How far boxes paint: whether any of one, with all that's in it, may be
// in view. Painting passes over those that can't be, and an animation of
// one needs no frames. What's said to be in view may not be; what's said
// not to be isn't.

// inkBox is a rectangle round all a box, and what's in it, paints, in
// the document before what it's in moves it. all: it isn't known, or has
// no bounds; none: nothing is painted.
type inkBox struct {
	x0, y0, x1, y1 float32
	all, any       bool
}

func (e *inkBox) add(x, y, w, h, by float32) {
	e.join(inkBox{x0: x - by, y0: y - by, x1: x + w + by, y1: y + h + by, any: true})
}

func (e *inkBox) join(o inkBox) {
	switch {
	case o.all:
		*e = o
	case e.all || !o.any:
	case !e.any:
		*e = o
	default:
		e.x0, e.y0, e.x1, e.y1 = min(e.x0, o.x0), min(e.y0, o.y0), max(e.x1, o.x1), max(e.y1, o.y1)
	}
}

func (e inkBox) grown(by float32) inkBox {
	if e.any {
		e.x0, e.y0, e.x1, e.y1 = e.x0-by, e.y0-by, e.x1+by, e.y1+by
	}
	return e
}

func (e inkBox) moved(dx, dy float32) inkBox {
	e.x0, e.y0, e.x1, e.y1 = e.x0+dx, e.y0+dy, e.x1+dx, e.y1+dy
	return e
}

func (e inkBox) clipped(x, y, w, h float32) inkBox {
	if e.all {
		return inkBox{x0: x, y0: y, x1: x + w, y1: y + h, any: w > 0 && h > 0}
	}
	if w <= 0 || h <= 0 {
		return inkBox{}
	}
	x, y, w, h = x-1, y-1, w+2, h+2 // (rounding)
	e.x0, e.y0, e.x1, e.y1 = max(e.x0, x), max(e.y0, y), min(e.x1, x+w), min(e.y1, y+h)
	e.any = e.any && e.x1 > e.x0 && e.y1 > e.y0
	return e
}

// turned is where b's transform puts it.
func (e inkBox) turned(b *Box) inkBox {
	m, _, ok := transformOf(b)
	if !ok || e.all || !e.any {
		return e
	}
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range [4][2]float32{{e.x0, e.y0}, {e.x1, e.y0}, {e.x0, e.y1}, {e.x1, e.y1}} {
		x, y, ok := m.apply(float64(p[0]), float64(p[1]))
		if !ok || // (some of it's behind the eye)
			math.IsNaN(x) || math.IsNaN(y) {
			return inkBox{all: true}
		}
		x0, y0, x1, y1 = math.Min(x0, x), math.Min(y0, y), math.Max(x1, x), math.Max(y1, y)
	}
	return inkBox{x0: float32(x0), y0: float32(y0), x1: float32(x1), y1: float32(y1), any: true}
}

// inkRoom is how far past its box a box styled s paints.
func inkRoom(s *style.Style) float32 {
	by := float32(1)
	for _, w := range s.BoxShadow {
		if !w.Inset {
			by = max(by, max(w.X, -w.X, w.Y, -w.Y)+max(0, w.Spread)+2*w.Blur)
		}
	}
	if s.Outline.Visible() {
		by = max(by, s.Outline.Width+max(0, s.OutlineOffset)+4)
	}
	return by
}

// filterRoom is how far a style's filters spread what they're of.
func filterRoom(s *style.Style) float32 {
	by := float32(0)
	for _, f := range s.Filters {
		switch f.Name {
		case "blur":
			by += 3 * float32(f.Amount)
		case "drop-shadow":
			w := f.Shadow
			by += max(w.X, -w.X, w.Y, -w.Y) + 3*w.Blur
		}
	}
	return by
}

// extentOf is b's extent, its own transform and sticking left out (kept
// till b, or what's in it, is restyled).
func (pg *Page) extentOf(b *Box) inkBox {
	if e, ok := pg.extents[b]; ok {
		return e
	}
	e := pg.measureExtent(b)
	if pg.extents == nil {
		pg.extents = map[*Box]inkBox{}
	}
	pg.extents[b] = e
	return e
}

func (pg *Page) measureExtent(b *Box) inkBox {
	s := b.Style
	if s == nil || b.cols != nil || b.foreign != nil || b.vwrap || b.vstyle != nil || s.BorderImage != nil ||
		b.Node != nil && pg.Controls[b.Node] != 0 || b.Replaced != nil && s.OverflowX == "visible" && isSVG(b) {
		return inkBox{all: true}
	}
	var e inkBox
	if !s.Hidden() && b.Kind != Inline && b.Kind != Text {
		e.add(b.X, b.Y, b.W, b.H, inkRoom(s))
	}
	if skips(b) {
		return e.grown(filterRoom(s))
	}
	var in inkBox
	pg.extentLines(b, &in)
	if b.Marker != nil {
		pg.extentLines(b.Marker, &in)
	}
	pg.extentKids(b, b, &in)
	if b.Kind != Inline && pg.clips(b) && !in.all && (s.Positioned() || HoldsFixed(s)) {
		// Nothing in it gets out, however it's scrolled.
		if in.any && !e.any {
			e.add(b.X, b.Y, b.W, b.H, 1) // (hidden, what's in it not)
		}
	} else {
		// (Clipped and not positioned, what's placed by a box further
		// out isn't clipped, or scrolled; the rest is inside.)
		if in.any && !e.any && pg.clips(b) {
			e.add(b.X, b.Y, b.W, b.H, 1)
		}
		e.join(in)
	}
	return e.grown(filterRoom(s))
}

func (pg *Page) extentLines(b *Box, e *inkBox) {
	for _, ln := range b.Lines {
		for i := range ln.Frags {
			f := &ln.Frags[i]
			s := f.Box.Style
			switch f.Kind {
			case FragAtomic:
				pg.extentIn(b, f.Box, e)
			case FragText:
				if s == nil {
					e.all = true
				} else if !s.Hidden() {
					by := max(16, 2*s.Font.Size)
					for _, w := range s.TextShadow {
						by = max(by, max(w.X, -w.X, w.Y, -w.Y)+2*w.Blur+2*s.Font.Size)
					}
					e.add(f.X, f.Y, f.W, f.H, by)
				}
			case FragBox:
				if s == nil {
					e.all = true
				} else if !s.Hidden() {
					e.add(f.X, f.Y, f.W, f.H, inkRoom(s))
				}
			}
		}
	}
}

func (pg *Page) extentKids(b, in *Box, e *inkBox) {
	for _, c := range in.Children {
		if e.all {
			return
		}
		switch c.Kind {
		case Block:
			pg.extentIn(b, c, e)
		case Inline:
			if c.Style != nil && c.Style.BorderImage != nil {
				e.all = true
			}
			pg.extentKids(b, c, e)
		}
	}
}

// extentIn joins what c, in b, paints to e.
func (pg *Page) extentIn(b, c *Box, e *inkBox) {
	if c.Style == nil || c.Style.Position == "fixed" {
		e.all = true // (wherever the view is)
		return
	}
	k := pg.extentOf(c).turned(c)
	if c.Style.Position == "sticky" && k.any {
		// (as far as what it's in lets it)
		k = k.grown(max(b.W, b.H))
	}
	e.join(k)
}

func isSVG(b *Box) bool { return b.Node != nil && b.Node.Namespace == "svg" }

// restyled forgets b's extent, and those of all it's in.
func (pg *Page) restyled(b *Box) {
	if pg.extents == nil {
		return
	}
	for ; b != nil; b = b.Parent {
		delete(pg.extents, b)
	}
}

// inReach says whether b, with all that's in it, may be in view: its
// extent moved, scrolled and clipped by what it's in, as frame has it.
func (pt *painter) inReach(b *Box) bool {
	const by = 8 // (rounding, and edges' softness)
	e := pt.pg.extentOf(b)
	if e.all {
		return true
	}
	if !e.any {
		return false
	}
	stick := func(b *Box) {
		if b.Style != nil && b.Style.Position == "sticky" {
			e = e.moved(pt.sticky(b))
		}
	}
	e = e.turned(b)
	stick(b)
	for cur := b; ; {
		if viewFixed(cur) {
			break
		}
		a := cur.Parent
		if isAbs(cur) {
			a = containingBlock(cur)
		}
		if a == nil {
			e = e.moved(-pt.sx, -pt.sy)
			break
		}
		cur = a
		if a.Kind == Inline || a.Style == nil {
			continue
		}
		if a.cols != nil || a.vwrap {
			return true
		}
		if pt.clips(a) {
			ox, oy := pt.pg.scrollOf(a)
			x, y, w, h := paddingBox(a)
			e = e.moved(-ox, -oy).clipped(x, y, w, h)
			if !e.any {
				return false
			}
		}
		e = e.grown(filterRoom(a.Style)).turned(a)
		stick(a)
		if e.all {
			return true
		}
	}
	return e.x1 >= -by && e.y1 >= -by && e.x0 <= pt.vw+by && e.y0 <= pt.vh+by
}

// Shows says whether any of n's box, or of what's in it, may be seen
// with the page scrolled down by sy: it isn't out of view, clipped away,
// hidden, or in something at opacity 0. (What isn't certain may be.)
func (pg *Page) Shows(n *dom.Node, sy float32) bool {
	if pg.Root == nil || pg.Grab != nil || len(pg.TopLayer) > 0 {
		return true
	}
	bs := pg.restyleBoxes()[n]
	for len(bs) == 0 && n != nil && n.Namespace == "svg" {
		n = n.Parent // (drawn in the <svg>'s box)
		bs = pg.restyleBoxes()[n]
	}
	if len(bs) == 0 {
		return true
	}
	pt := &painter{pg: pg, sy: sy, dy: -sy, sx: pg.SX, dx: -pg.SX, vw: pg.W, vh: pg.H}
	for _, b := range bs {
		for b.Kind == Inline || b.Kind == Text {
			if b = b.Parent; b == nil {
				return true // (its block's lines have it)
			}
		}
		if b == pg.Root || !clear0(pg, b) && pt.inReach(b) {
			return true
		}
	}
	return false
}

// clear0 says whether b is at opacity 0, or in what is.
func clear0(pg *Page, b *Box) bool {
	for ; b != nil && b != pg.Root; b = b.Parent {
		if s := b.Style; s != nil && b.Kind != Inline && b.Kind != Text && s.Opacity <= 0 {
			return true
		}
	}
	return false
}
