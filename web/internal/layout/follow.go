package layout

import (
	"strings"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// What's positioned by an anchor follows it as that scrolls: it's laid
// out where its default anchor is seen, by how far what that's in was
// scrolled then, and moved when it's painted (or asked where it is) as far
// as it has scrolled since.

// following is how anchor positioned box b goes with its default anchor.
type following struct {
	to   *Box
	was  [2]float32 // where it was seen, at the layout, and how big
	size [2]float32
	axes [2]bool // which way b goes by it
}

// drifts says whether b is painted away from where it was laid out:
// it sticks, or follows an anchor.
func drifts(b *Box) bool { return isSticky(b) || b.follow != nil }

// anchorWalk goes from an anchor out to the containing block of what's
// placed by it.
type anchorWalk struct {
	// scrolled is how far what's in a box is scrolled, and sx and sy the
	// page.
	scrolled func(*Box) (x, y float32)
	sx, sy   float32
	stuck    func(*Box) (x, y float32) // if set, how far a box that drifts is moved
	clips    func(*Box) bool           // if set, whether a box clips what's in it
}

// rect is the rectangle round where anchor a is seen, in the coordinates b
// is laid out in, as what's between them scrolls, turns and splits it into
// columns; not any if it's clipped away (or has no pieces).
func (w *anchorWalk) rect(a, b *Box) (e inkBox) {
	e = inkBox{x0: a.X, y0: a.Y, x1: a.X + a.W, y1: a.Y + a.H, any: true}
	if a.Kind == Inline {
		r, ok := piecesRound(a)
		if !ok {
			return inkBox{}
		}
		e = inkBox{x0: r[0], y0: r[1], x1: r[0] + r[2], y1: r[1] + r[3], any: true}
	}
	cb := containingBlock(b)
	to := cb
	for to != nil && to.Kind == Inline {
		to = to.Parent // (blocks in it are beside its pieces)
	}
	for cur := a; ; {
		if cur != a && cur.Kind != Inline && cur.Style != nil {
			if cur.cols != nil {
				e = e.inColumns(cur)
			}
			x, y := w.scrolled(cur)
			e = e.moved(-x, -y)
			if w.clips != nil && w.clips(cur) {
				cx, cy, cw, ch, _ := clipArea(cur)
				flat := e.x1 <= e.x0 || e.y1 <= e.y0
				e.x0, e.y0, e.x1, e.y1 = max(e.x0, cx), max(e.y0, cy), min(e.x1, cx+cw), min(e.y1, cy+ch)
				if e.x1 < e.x0 || e.y1 < e.y0 || !flat && (e.x1 == e.x0 || e.y1 == e.y0) {
					return inkBox{}
				}
			}
		}
		e = e.turned(cur)
		if w.stuck != nil && cur.Style != nil && drifts(cur) {
			e = e.moved(w.stuck(cur))
		}
		if e.all {
			return e
		}
		if cur.Kind != Inline && viewFixed(cur) {
			break
		}
		next := cur.Parent
		if isAbs(cur) {
			next = containingBlock(cur)
			for p := cur.Parent; p != nil && p != next; p = p.Parent {
				if p.vwrap {
					e = e.turned(p)
				}
			}
		}
		if next == nil {
			if viewFixed(b) {
				e = e.moved(-w.sx, -w.sy)
			}
			break
		}
		if cur = next; cur == to {
			break
		}
	}
	if turnedBlock(b) != nil {
		x, y, w, h := rectIn(b.Parent, cb, e.x0, e.y0, e.x1-e.x0, e.y1-e.y0)
		e.x0, e.y0, e.x1, e.y1 = x, y, x+w, y+h
	}
	return e
}

// inColumns is the rectangle round where the columns of b show what's in e.
func (e inkBox) inColumns(b *Box) (o inkBox) {
	ps := b.cols.pieces
	for k, p := range ps {
		y0, y1 := e.y0, e.y1
		if k > 0 {
			y0 = max(y0, b.Y+p.start)
		}
		if k+1 < len(ps) {
			y1 = min(y1, b.Y+ps[k+1].start)
		}
		if y1 < y0 || y1 == y0 && (e.y1 > e.y0 || o.any) {
			continue
		}
		o.join(inkBox{x0: e.x0 + p.x, y0: y0 + p.out - p.start, x1: e.x1 + p.x, y1: y1 + p.out - p.start, any: true})
	}
	if !o.any {
		return e
	}
	return o
}

// scrollNow is how far what's in b is scrolled as it's laid out.
func (l *Layout) scrollNow(b *Box) (x, y float32) {
	if b.Node == nil || len(l.Scroll) == 0 || viewports(b) || b.Parent == nil || !scrolls(b) {
		return 0, 0
	}
	if o := l.Scroll[b.scrollNode()]; o != [2]float32{} {
		return ofFlow(b, o[0], o[1])
	}
	return 0, 0
}

// anchorAt is where anchor a is seen as b, placed by it, is laid out.
func (l *Layout) anchorAt(a, b *Box) (x, y, w, h float32, ok bool) {
	e := (&anchorWalk{scrolled: l.scrollNow, sx: l.ScrollX, sy: l.ScrollY}).rect(a, b)
	if e.all {
		return a.X, a.Y, a.W, a.H, true // (some of it's behind the eye)
	}
	return e.x0, e.y0, e.x1 - e.x0, e.y1 - e.y0, e.any
}

// followed notes that b, laid out as s has it, follows its default
// anchor a.
func (l *Layout) followed(b, a *Box, s *style.Style) {
	f := &following{to: a}
	f.was[0], f.was[1], f.size[0], f.size[1], _ = l.anchorAt(a, b)
	if s.PositionArea != "" && s.PositionArea != "none" {
		f.axes = [2]bool{true, true}
	}
	f.axes[0] = f.axes[0] || lastWord(s.JustifySelf) == "anchor-center"
	f.axes[1] = f.axes[1] || lastWord(s.AlignSelf) == "anchor-center"
	for i := range 4 {
		s.Inset[i].Anchored(func(r style.AnchorRef) (float32, bool) {
			if !r.Size && (r.Name == "" || r.Name == s.PositionAnchor) {
				f.axes[(i+1)%2] = true
			}
			return 0, true
		})
	}
	b.follow = f
	followed.Store(true)
}

// byDefault says whether style s places its box by its default anchor.
func byDefault(s *style.Style) bool {
	if s.PositionArea != "" && s.PositionArea != "none" || lastWord(s.JustifySelf) == "anchor-center" || lastWord(s.AlignSelf) == "anchor-center" {
		return true
	}
	for _, x := range []style.Length{s.Inset[0], s.Inset[1], s.Inset[2], s.Inset[3], s.Width, s.Height,
		s.MinWidth, s.MinHeight, s.MaxWidth, s.MaxHeight, s.Margin[0], s.Margin[1], s.Margin[2], s.Margin[3]} {
		by := false
		x.Anchored(func(r style.AnchorRef) (float32, bool) {
			by = by || r.Name == ""
			return 0, true
		})
		if by {
			return true
		}
	}
	return false
}

// showIf hides b, laid out as s has it, if its position-visibility asks for
// that: it doesn't fit, or it's placed by an anchor there isn't.
func (l *Layout) showIf(b *Box, s *style.Style, fits bool) {
	v := s.PositionVisibility
	b.hidden = !fits && strings.Contains(v, "no-overflow") ||
		strings.Contains(v, "anchor-valid") && b.follow == nil && byDefault(s)
	if b.hidden {
		followed.Store(true)
	}
}

// followed is that some page has had something follow an anchor.
var followed atomic.Bool

// followers are pg's boxes that follow an anchor, or are hidden for how
// they're placed.
func (pg *Page) followers() []*Box {
	if !followed.Load() || pg.Root == nil {
		return nil
	}
	if !pg.followed {
		pg.followed = true
		seen := map[*Box]bool{}
		var walk func(b *Box)
		walk = func(b *Box) {
			if seen[b] {
				return
			}
			seen[b] = true
			if b.follow != nil || b.hidden {
				pg.follows = append(pg.follows, b)
			}
			for _, c := range b.Children {
				walk(c)
			}
			for _, ln := range b.Lines {
				for i := range ln.Frags {
					if f := &ln.Frags[i]; f.Kind == FragAtomic {
						walk(f.Box)
					}
				}
			}
		}
		walk(pg.Root)
	}
	return pg.follows
}

// scrollRoom is the containing block (x, y, w, h) of b, which has an
// anchor to go by: all of what scrolls in it, if it does, by what's in its
// flow.
func scrollRoom(b *Box, x, y, w, h float32) (float32, float32, float32, float32) {
	if turnedBlock(b) != nil || viewFixed(b) {
		return x, y, w, h
	}
	var a extents
	fromRight, fromBottom := false, false
	cb := containingBlock(b)
	px, py, pw, ph := x, y, w, h
	if cb == nil {
		r := b
		for r.Parent != nil {
			r = r.Parent
		}
		fromRight = rtl(r)
		a = extents{r.X - r.M[3], r.Y - r.M[0], r.X + r.W + r.M[1], r.Y + r.H + r.M[2]}
	} else {
		if !scrolls(cb) || viewports(cb) {
			return x, y, w, h
		}
		var ok bool
		if a, ok = inflow(cb); !ok {
			return x, y, w, h
		}
		a = extents{a.l - cb.P[3], a.t - cb.P[0], a.r + cb.P[1], a.b + cb.P[2]}
		px, py, pw, ph = paddingBox(cb)
	}
	// (from where it starts to scroll; a grid area's own edges stay)
	if cb != nil {
		fromRight, fromBottom = startsAt(cb)
	}
	x1, y1 := x+w, y+h
	if fromRight && x == px {
		x = min(x, a.l)
	} else if !fromRight && x1 == px+pw {
		x1 = max(x1, a.r)
	}
	if fromBottom && y == py {
		y = min(y, a.t)
	} else if !fromBottom && y1 == py+ph {
		y1 = max(y1, a.b)
	}
	return x, y, x1 - x, y1 - y
}

// follow is how far b is moved from where it was laid out, to stay with
// its anchor.
func (pt *painter) follow(b *Box) (dx, dy float32) {
	f := b.follow
	if pt.pg.Paged != nil || pt.follows > 20 {
		return 0, 0 // (round and round: two that are each other's)
	}
	pt.follows++
	defer func() { pt.follows-- }()
	e := pt.anchorNow(false).rect(f.to, b)
	if !e.any || e.all {
		return 0, 0
	}
	dx, dy = e.x0-f.was[0], e.y0-f.was[1]
	if !f.axes[0] {
		dx = 0
	}
	if !f.axes[1] {
		dy = 0
	}
	return dx, dy
}

// anchorNow finds where anchors are seen now (shown: if they are).
func (pt *painter) anchorNow(shown bool) *anchorWalk {
	pt.pg.settled() // (they may be anywhere)
	w := &anchorWalk{scrolled: pt.pg.movedBy, sx: pt.sx, sy: pt.sy, stuck: pt.sticky}
	if shown {
		w.clips = pt.pg.clips
	}
	return w
}

// gone says whether b, or something it's in, is hidden by its
// position-visibility.
func (pt *painter) gone(b *Box) bool {
	if !followed.Load() {
		return false
	}
	if pt.hides == nil {
		pt.hides = pt.hiding()
	}
	if len(pt.hides) == 0 {
		return false
	}
	return pt.goneIn(b)
}

func (pt *painter) goneIn(b *Box) bool {
	for ; b != nil; b = b.Parent {
		if pt.hides[b] {
			return true
		}
		if topmost(b) {
			return false
		}
	}
	return false
}

// hiding are the boxes that position-visibility hides: those that don't fit
// or have no anchor, and those whose anchor can't be seen, being hidden, or
// clipped by what it's in and they aren't.
func (pt *painter) hiding() map[*Box]bool {
	pt.hides = map[*Box]bool{}
	fs := pt.pg.followers()
	for more := true; more; {
		more = false
		for _, b := range fs {
			if pt.hides[b] {
				continue
			}
			hide := b.hidden
			if f := b.follow; !hide && f != nil && strings.Contains(b.Style.PositionVisibility, "anchor-visible") {
				hide = f.to.Style != nil && f.to.Style.Visibility != "visible" && f.to.Style.Visibility != "" ||
					!pt.anchorNow(true).rect(f.to, b).any || pt.goneIn(f.to)
			}
			if hide {
				pt.hides[b], more = true, true // (and what's placed by it)
			}
		}
	}
	return pt.hides
}

// Strained are the anchor positioned elements that no longer go where
// following their anchors takes them: the anchor's size has changed, or
// they have fallbacks (or are hidden) if they don't fit. They're to be
// laid out again.
func (v *View) Strained() (ns []*dom.Node) {
	v.on.settled()
	for _, b := range v.on.followers() {
		f, s := b.follow, b.Style
		if f == nil || b.Node == nil {
			continue
		}
		if e := v.pt.anchorNow(false).rect(f.to, b); e.any && !e.all && (abs32(e.x1-e.x0-f.size[0]) > 0.1 || abs32(e.y1-e.y0-f.size[1]) > 0.1) {
			ns = append(ns, b.Node)
			continue
		}
		dx, dy := v.pt.follow(b)
		if dx == 0 && dy == 0 {
			continue
		}
		if strings.Contains(s.PositionVisibility, "no-overflow") || b.tried != "" {
			ns = append(ns, b.Node)
			continue
		}
		if s.PositionTryFallbacks == "" || s.PositionTryFallbacks == "none" {
			continue
		}
		cx, cy, cw, ch := cbRect(b, v.on.W, v.on.H)
		cx, cy, cw, ch = scrollRoom(b, cx, cy, cw, ch)
		x, y := b.X-b.M[3]+dx, b.Y-b.M[0]+dy
		const slack = 0.5
		if x < cx-slack || y < cy-slack || x+b.W+b.M[1]+b.M[3] > cx+cw+slack || y+b.H+b.M[0]+b.M[2] > cy+ch+slack {
			ns = append(ns, b.Node)
		}
	}
	return ns
}
