package layout

import (
	"fmt"
	"math"
	"slices"

	"golang.org/x/net/html/atom"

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
	// ctl: there's a control in it, which the toolkit draws: painting has to
	// come to it, out of view or not (extentOf), though the pointer needn't.
	ctl bool
}

func (e *inkBox) add(x, y, w, h, by float32) {
	e.join(inkBox{x0: x - by, y0: y - by, x1: x + w + by, y1: y + h + by, any: true})
}

func (e *inkBox) join(o inkBox) {
	ctl := e.ctl || o.ctl
	defer func() { e.ctl = ctl }()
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
	return inkBox{x0: float32(x0), y0: float32(y0), x1: float32(x1), y1: float32(y1), any: true, ctl: e.ctl}
}

// inkRoom is how far past its box a box styled s paints.
func inkRoom(s *style.Style) float32 {
	by := float32(1)
	for _, w := range s.BoxShadow {
		if !w.Inset {
			by = max(by, max(w.X, -w.X, w.Y, -w.Y)+max(0, w.Spread)+2*w.Blur)
		}
	}
	if s.Outlined() {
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

// extentOf is how far painting b goes: inkOf, without bounds where there's
// a control in it.
func (pg *Page) extentOf(b *Box) inkBox {
	e := pg.inkOf(b)
	if e.ctl {
		return inkBox{all: true}
	}
	return e
}

// extent is how far what pt wants of b goes.
func (pt *painter) extent(b *Box) inkBox {
	if pt.hit != nil {
		e := pt.pg.inkOf(b)
		e.ctl = false
		return e
	}
	return pt.pg.extentOf(b)
}

// inkOf is b's extent, its own transform and sticking left out (kept
// till b, or what's in it, is restyled).
func (pg *Page) inkOf(b *Box) inkBox {
	if b.inked {
		return b.ink.moved(b.X, b.Y)
	}
	e := pg.measureExtent(b)
	b.ink = e.moved(-b.X, -b.Y)
	// (what clips the body goes by the root; an inline box isn't placed)
	b.inked = b != pg.Root && b.Parent != pg.Root && b.Kind != Inline
	return e
}

// isControl says whether b may be a form control the toolkit draws (as
// Page.Controls says, which isn't known yet as the page is laid out):
// where it is, is wanted out of view too.
func isControl(b *Box) bool {
	if b.Node == nil {
		return false
	}
	switch b.Node.Atom {
	case atom.Input, atom.Textarea, atom.Select:
		return true
	}
	return b.Replaced != nil && b.Replaced.Control != ""
}

// unseen forgets what's kept of how b, and all it's in, is painted.
func unseen(b *Box) {
	for ; b != nil; b = b.Parent {
		b.inked, b.farOK, b.kidsAt, b.stirred = false, false, nil, true
	}
}

const (
	layersNone = 1 + iota
	layersSome
)

// hasLayers says whether anything in b is painted as a layer of its own.
func hasLayers(b *Box) bool {
	if b.layers == 0 {
		b.layers = layersNone
		for _, c := range b.Children {
			if c.Kind != Text && c.Kind != Break && (c.Kind != Inline && layer(c) || inlineLayer(c) || hasLayers(c)) {
				b.layers = layersSome
				break
			}
		}
	}
	return b.layers == layersSome
}

func (pg *Page) measureExtent(b *Box) inkBox {
	b.settle()
	s := b.Style
	if s == nil || b.cols != nil && !b.colsBounded() || b.foreign != nil || b.vwrap || b.vstyle != nil || s.BorderImage != nil ||
		spills(b) || urlFilters(s) {
		return inkBox{all: true}
	}
	e := inkBox{ctl: isControl(b)}
	if !s.Hidden() && b.Kind != Inline && b.Kind != Text {
		by := max(inkRoom(s), ringRoom(b))
		if b.Replaced != nil && b.Replaced.Symbol != "" {
			by = max(by, s.Font.Size) // (a marker's shape, round its box)
		}
		e.add(b.X, b.Y, b.W, b.H, by)
	}
	if skips(b) {
		if b.Marker != nil { // (it's painted)
			pg.extentLines(b.Marker, &e)
		}
		return e.grown(filterRoom(s))
	}
	var in inkBox
	pg.extentLines(b, &in)
	if b.Marker != nil {
		pg.extentLines(b.Marker, &in)
	}
	pg.extentKids(b, b, &in)
	if b.cols != nil && in.any && !in.all {
		ctl := in.ctl
		x, _, _, _ := b.ContentBox() // (the pointer's on a line all across its column: recordLines)
		in.x0, in.x1 = min(in.x0, x), max(in.x1, x+b.cols.w)
		in = in.inColumns(b)
		in.ctl = ctl
	}
	if b.Kind != Inline && pg.clips(b) && tight(b) && !in.all && (s.Positioned() || HoldsFixed(s)) {
		// Nothing in it gets out, however it's scrolled.
		if in.any && !e.any {
			e.add(b.X, b.Y, b.W, b.H, 1) // (hidden, what's in it not)
		}
		e.ctl = e.ctl || in.ctl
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

// colsBounded says whether what b, which has columns, paints is what's in
// it, put in them: nothing's drawn between them or goes on after it ends,
// or is placed (which may be by what b is in, or take more columns).
func (b *Box) colsBounded() bool {
	n := len(b.cols.pieces)
	if b.Style.HasRules() && (b.Style.RuleLines(false, n) != nil || b.Style.RuleLines(true, n) != nil) {
		return false
	}
	return b.sig != 0 && !b.abs && !slices.ContainsFunc(b.cols.pieces, func(p piece) bool { return p.tailed() })
}

func (pg *Page) extentLines(b *Box, e *inkBox) {
	for _, ln := range b.Lines {
		for i := range ln.Frags {
			f := &ln.Frags[i]
			s := f.drawn().Style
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
					by += 4 * s.TextStroke // (mitred corners stick out)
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
	if c.Style == nil || c.Style.Position == "fixed" || c.follow != nil {
		e.all = true // (wherever the view is)
		return
	}
	k := pg.inkOf(c).turned(c)
	if c.Style.Position == "sticky" && k.any {
		// (as far as what it's in lets it)
		if in := stickyIn(c); in != nil {
			k = k.grown(max(in.W, in.H))
		}
	}
	e.join(k)
}

func isSVG(b *Box) bool { return b.Node != nil && b.Node.Namespace == "svg" }

// stale says which box, if any, is kept an extent, reach or layers other
// than it has (a check: checkLay).
func (pg *Page) stale() string {
	type was struct {
		b            *Box
		ink          inkBox
		reach        extents
		inked, farOK bool
		layers       uint8
	}
	var all []was
	var walk func(b *Box)
	walk = func(b *Box) {
		all = append(all, was{b, b.ink, b.reach, b.inked, b.farOK, b.layers})
		b.inked, b.farOK, b.layers = false, false, 0
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(pg.Root)
	off := func(a, b float32) bool { return abs32(a-b) > 0.01 }
	for _, w := range all {
		if b := w.b; b.Kind != Inline && b.Kind != Text && (!b.placed || b.X != b.px || b.Y != b.py) {
			continue // (what it's in left it out this time: it isn't shown)
		}
		what := ""
		if w.inked {
			if e, o := pg.inkOf(w.b), w.ink.moved(w.b.X, w.b.Y); e.all != o.all || e.ctl != o.ctl || !e.all && e.any != o.any ||
				!e.all && e.any && (off(e.x0, o.x0) || off(e.y0, o.y0) || off(e.x1, o.x1) || off(e.y1, o.y1)) {
				what = fmt.Sprintf("paints in %+v, kept %+v", e, o)
			}
		}
		if w.farOK {
			if r, o := new(overflow).whole(w.b), w.reach.moved(w.b.X, w.b.Y); off(r.l, o.l) || off(r.t, o.t) || off(r.r, o.r) || off(r.b, o.b) {
				what = fmt.Sprintf("reaches %+v, kept %+v", r, o)
			}
		}
		if hasLayers(w.b); w.layers != 0 && w.layers != w.b.layers {
			what = "has layers, or none, kept otherwise"
		}
		if what != "" {
			if n := w.b.Element(); n != nil {
				what = n.Tag + "#" + n.Attr("id") + "." + n.Attr("class") + " " + what
			}
			return what
		}
	}
	return ""
}

// restyled forgets b's extent, and those of all it's in.
func (pg *Page) restyled(b *Box) {
	unseen(b)
	for ; b != nil; b = b.Parent {
		b.layers = 0
	}
}

// inReach says whether b, with all that's in it, may be in view: its
// extent moved, scrolled and clipped by what it's in, as frame has it.
func (pt *painter) inReach(b *Box) bool {
	const by = reachBy
	e := pt.extent(b)
	if e.all {
		return true
	}
	if !e.any {
		return false
	}
	if pt.seen != 0 && (!b.abs && b.sig != 0 || holds(b)) {
		// Painting asks of each layer: what each box they're in shows of
		// them is worked out once.
		e = e.turned(b)
		if b.Style != nil && drifts(b) {
			e = e.moved(pt.sticky(b))
		}
		return e.meets(pt.viewRound(b))
	}
	stick := func(b *Box) {
		if b.Style != nil && drifts(b) {
			e = e.moved(pt.sticky(b))
		}
	}
	// (loose: something in b may be placed by a box further out than
	// those come to so far, which don't clip or scroll it)
	loose := (b.abs || b.sig == 0) && !holds(b)
	e = e.turned(b)
	stick(b)
	for cur := b; ; {
		if viewFixed(cur) {
			break
		}
		a := cur.Parent
		if isAbs(cur) {
			a = containingBlock(cur)
			if way, _ := turnedIn(cur); way != 0 {
				return true // (vertical text turns it, not holding it)
			}
		}
		if a == nil {
			e = e.moved(-pt.sx, -pt.sy)
			break
		}
		cur = a
		if a.Kind == Inline || a.Style == nil {
			stick(a)
			continue
		}
		if a.cols != nil || a.vwrap {
			return true
		}
		loose = loose && !holds(a)
		if pt.clips(a) {
			ox, oy := pt.pg.movedBy(a)
			if loose {
				if ox != 0 || oy != 0 {
					return true
				}
				continue // (it neither turns nor sticks, not holding what's placed)
			}
			x, y, w, h, _ := clipArea(a)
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
	if h := pt.hit; h != nil {
		return e.x1 >= h.vx-by && e.y1 >= h.vy-by && e.x0 <= h.vx+by && e.y0 <= h.vy+by
	}
	return e.x1 >= -by && e.y1 >= -by && e.x0 <= pt.vw+by && e.y0 <= pt.vh+by
}

const reachBy = 8 // (rounding, and edges' softness)

// holds says whether b holds what's absolutely positioned in it.
func holds(b *Box) bool { return !b.Anonymous && (b.Style.Positioned() || HoldsFixed(b.Style)) }

// meets says whether e and o may overlap.
func (e inkBox) meets(o inkBox) bool {
	if e.all || o.all {
		return e.all && (o.all || o.any) || o.all && e.any
	}
	return e.any && o.any && e.x1 >= o.x0 && e.y1 >= o.y0 && e.x0 <= o.x1 && e.y0 <= o.y1
}

// viewRound is the view, as what b's in (what it's placed by, if it's
// positioned) is before that's moved, turned and clipped: what's of b
// out of it isn't seen.
func (pt *painter) viewRound(b *Box) inkBox {
	view := inkBox{x0: -reachBy, y0: -reachBy, x1: pt.vw + reachBy, y1: pt.vh + reachBy, any: true}
	if viewFixed(b) {
		return view
	}
	a := b.Parent
	if isAbs(b) {
		a = containingBlock(b)
		if way, _ := turnedIn(b); way != 0 {
			return inkBox{all: true} // (vertical text turns it, not holding it)
		}
	}
	if a == nil {
		return view.moved(pt.sx, pt.sy)
	}
	if b.legend && pt.clips(a) {
		return inkBox{all: true} // (not scrolled, nor cut off)
	}
	return pt.viewIn(a)
}

// viewIn is viewRound for what's in b.
func (pt *painter) viewIn(b *Box) inkBox {
	if b.viewOf == pt.seen {
		return b.view
	}
	v := inkBox{all: true}
	switch {
	case b.Kind == Inline || b.Style == nil:
		v = pt.viewRound(b)
		if b.Style != nil && drifts(b) && !v.all {
			dx, dy := pt.sticky(b)
			v = v.moved(-dx, -dy)
		}
	case b.cols != nil || b.vwrap:
	default:
		v = pt.viewRound(b)
		if drifts(b) && !v.all {
			dx, dy := pt.sticky(b)
			v = v.moved(-dx, -dy)
		}
		v = v.unturned(b).grown(filterRoom(b.Style))
		if pt.clips(b) {
			x, y, w, h, _ := clipArea(b)
			ox, oy := pt.pg.movedBy(b)
			v = v.clipped(x, y, w, h).moved(ox, oy)
		}
	}
	b.view, b.viewOf = v, pt.seen
	return v
}

// unturned is where what b's transform puts in e comes from.
func (e inkBox) unturned(b *Box) inkBox {
	m, _, ok := transformOf(b)
	if !ok || e.all || !e.any {
		return e
	}
	if d := m.det(); !m.affine() || math.IsNaN(d) || math.Abs(d) < 1e-6 {
		return inkBox{all: true}
	}
	m = m.inv()
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range [4][2]float32{{e.x0, e.y0}, {e.x1, e.y0}, {e.x0, e.y1}, {e.x1, e.y1}} {
		x, y, ok := m.apply(float64(p[0]), float64(p[1]))
		if !ok || math.IsNaN(x) || math.IsNaN(y) {
			return inkBox{all: true}
		}
		x0, y0, x1, y1 = math.Min(x0, x), math.Min(y0, y), math.Max(x1, x), math.Max(y1, y)
	}
	return inkBox{x0: float32(x0), y0: float32(y0), x1: float32(x1), y1: float32(y1), any: true}
}

// Shows says whether any of n's box, or of what's in it, may be seen
// with the page scrolled down by sy: it isn't out of view, clipped away,
// hidden, or in something at opacity 0. (What isn't certain may be.)
func (pg *Page) Shows(n *dom.Node, sy float32) bool {
	pg.settled()
	if pg.Root == nil || pg.Grab != nil || len(pg.TopLayer) > 0 {
		return true
	}
	bs := pg.styledBy(n)
	for len(bs) == 0 && n != nil && n.Namespace == "svg" {
		n = n.Parent // (drawn in the <svg>'s box)
		bs = pg.styledBy(n)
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
		if s := b.Style; s != nil && b.Kind != Text && s.Opacity <= 0 {
			return true
		}
	}
	return false
}
