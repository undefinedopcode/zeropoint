package layout

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Layout shifts (Layout Instability): what shows that's somewhere else
// than it was when the page was last painted, though neither scrolling nor
// a transform took it there, and how much of the view that makes, as
// Chrome reckons it.

// Shifts is where a page's boxes and texts were at its last frame.
type Shifts struct {
	frame  uint32
	page   *Page
	sx, sy float32
	scroll map[*dom.Node][2]float32
	// Held is how far scrollers (nil: the page) were scrolled since to keep
	// what shows where it was (scroll anchoring).
	Held map[*dom.Node][2]float32
}

// Shift is a box or text that's moved: where it showed and shows, as much
// of it as is in view.
type Shift struct {
	Node     *dom.Node // nil: a pseudo-element's
	Was, Now [4]float32
}

// shiftLeast is how far something has to have gone to count.
const shiftLeast = 3

// shiftWalk is a walk of the page for its shifts.
type shiftWalk struct {
	pt      painter
	s       *Shifts
	side    bool // lines run up and down: across is the block direction
	maybe   []strayed
	out     []Shift
	dist    float32
	visible [4]float32
}

// shiftIn is what the boxes round one have to say of its moving: how far
// they've been scrolled, scrolled to keep what shows (Shifts.Held), and moved
// by transforms, since.
type shiftIn struct {
	scroll, held, trans [2]float32
	// at is the frame what's in it was last looked at, 0 if it wasn't there
	// at the last.
	at uint32
	// slid is how far it's gone since with what it's in, that wasn't looked into.
	slid [2]float32
}

// shiftExt is what a box takes up with what's in it, seen or not: but for
// what's placed in it, and what's transformed.
type shiftExt struct {
	r     [4]float32
	any   bool // r's set
	loose bool // something in it isn't in r
}

func (e *shiftExt) add(r [4]float32) {
	if r[2] <= 0 && r[3] <= 0 {
		return
	}
	if e.any {
		r = round4(e.r, r)
	}
	e.r, e.any = r, true
}

// strayed is something that's not where it was, that may be seen to have
// moved: in the document, was where it was and now where it is.
type strayed struct {
	b        *Box // it, or the block the text's in
	node     *dom.Node
	text     bool
	was, now [4]float32
	from, to [2]float32 // where it starts
	trans    [2]float32
	flat     bool // what it's in is turned: where it is, is as the page has it
}

func (x *strayed) by() (dx, dy float32) { return x.to[0] - x.from[0], x.to[1] - x.from[1] }

func stillBy(x, y float32) bool { return abs32(x) < shiftLeast && abs32(y) < shiftLeast }

// Look compares pg, scrolled to (sx, sy), with what was there at the last
// frame, which it then is. It gives what shifted, the share of the view
// that was unstable times how far (of its longer side) the farthest went.
func (s *Shifts) Look(pg *Page, sx, sy float32) (out []Shift, score float64) {
	if pg == nil || pg.Root == nil {
		return nil, 0
	}
	if pg == s.page { // (not laid out since)
		s.keep(pg, sx, sy)
		return nil, 0
	}
	w := &shiftWalk{pt: painter{pg: pg, sx: sx, sy: sy, vh: pg.H}, s: s,
		visible: [4]float32{0, 0, pg.W, pg.H}}
	if st := pg.RootStyle(); st != nil && st.WritingMode != "" && st.WritingMode != "horizontal-tb" {
		w.side = true
	}
	var in shiftIn
	in.at = s.frame
	s.frame++
	in.scroll, in.held = [2]float32{sx - s.sx, sy - s.sy}, s.Held[nil]
	w.box(pg.Root, in)
	for i := range w.maybe {
		w.judge(&w.maybe[i])
	}
	s.page, s.Held = pg, nil
	s.keep(pg, sx, sy)
	if len(w.out) == 0 || w.dist == 0 || pg.W <= 0 || pg.H <= 0 {
		return nil, 0
	}
	rects := make([][4]float32, 0, 2*len(w.out))
	for _, x := range w.out {
		rects = append(rects, x.Was, x.Now)
	}
	far := min(1, float64(w.dist)/float64(max(pg.W, pg.H)))
	return w.out, covers(rects) / (float64(pg.W) * float64(pg.H)) * far
}

func (s *Shifts) keep(pg *Page, sx, sy float32) {
	s.sx, s.sy = sx, sy
	if len(pg.Scroll) == 0 && len(s.scroll) == 0 {
		return
	}
	if s.scroll == nil {
		s.scroll = map[*dom.Node][2]float32{}
	}
	clear(s.scroll)
	for n, at := range pg.Scroll {
		s.scroll[n] = at
	}
}

// box looks at b and what's in it: what it takes up, for what it's in.
func (w *shiftWalk) box(b *Box, in shiftIn) (e shiftExt) {
	st := b.Style
	if st == nil {
		b.settle()
		w.inside(b, in, &e)
		return e
	}
	if st.Opacity <= 0 {
		e.add([4]float32{b.X, b.Y, b.W, b.H})
		return e
	}
	if viewFixed(b) {
		in.scroll, in.held = [2]float32{}, [2]float32{}
	}
	rec := spotOf(b)
	if rec != nil && in.slid != ([2]float32{}) {
		d := in.slid
		rec.At, rec.Ext, rec.Start = slid(rec.At, d), slid(rec.Ext, d), [2]float32{rec.Start[0] + d[0], rec.Start[1] + d[1]}
		rec.Corner = [2]float32{rec.Corner[0] + d[0], rec.Corner[1] + d[1]}
		rec.Slid = [2]float32{rec.Slid[0] + d[0], rec.Slid[1] + d[1]}
	}
	if rec != nil && !b.stirred && in.at != 0 && rec.Seen == in.at {
		if !b.slid { // (nothing in it's moved)
			rec.Seen = w.s.frame
			return shiftExt{rec.Ext, rec.Ext != [4]float32{}, rec.Loose}
		}
		if rec.Counts && !rec.Loose && rec.Ext != ([4]float32{}) && rec.Moved == ([2]float32{}) { // (it has, and all that's in it with it)
			b.slid = false
			d := [2]float32{b.X - rec.Corner[0], b.Y - rec.Corner[1]}
			was := rec.At
			x := strayed{b: b, now: slid(was, d), to: [2]float32{rec.Start[0] + d[0], rec.Start[1] + d[1]}, trans: in.trans}
			if b.Pseudo == "" {
				x.node = b.Node
			}
			if w.thing(rec, &x, &in, in.at) {
				w.maybe = append(w.maybe, x)
			}
			rec.Ext, rec.Corner = slid(rec.Ext, d), [2]float32{b.X, b.Y}
			rec.Slid[0] += d[0]
			rec.Slid[1] += d[1]
			return shiftExt{rec.Ext, true, false}
		}
	}
	if rec != nil {
		defer func() { rec.Ext, rec.Loose, rec.Corner = e.r, e.loose, [2]float32{b.X, b.Y} }()
	}
	b.settle() // (what's in it is looked at now)
	b.stirred, b.slid = false, false
	m, moves, turned := transformOf(b)
	if rec != nil {
		var at [2]float32
		if turned && moves {
			at = [2]float32{float32(m[2]), float32(m[5])}
		}
		if st.Position == "sticky" || b.follow != nil { // (as far as a transform would move it)
			dx, dy := w.pt.sticky(b)
			at[0], at[1] = at[0]+dx, at[1]+dy
		}
		if !turned || moves {
			in.trans[0] += at[0] - rec.Moved[0]
			in.trans[1] += at[1] - rec.Moved[1]
		}
		rec.Moved = at
	}
	kids, was := in, in.at
	if rec != nil { // (what's in it goes by when it was last looked at)
		if kids.at = 0; rec.Seen == was && was != 0 {
			kids.at = rec.Looked
		}
		kids.slid, rec.Slid = rec.Slid, [2]float32{}
	}
	root := b == w.pt.pg.Root
	from := len(w.maybe)
	e.add([4]float32{b.X, b.Y, b.W, b.H})
	look, shows := decorated(b)
	if shows {
		e.add(look)
	}
	// (a box counts if there's anything in it at all, to be seen or not)
	shows = shows || !root && w.pt.clips(b) ||
		slices.ContainsFunc(b.Children, func(c *Box) bool { return c.Kind != Text }) || slices.ContainsFunc(b.Lines, func(l *Line) bool { return !l.Empty })
	if !skips(b) {
		var inner shiftExt
		kids.trans = in.trans
		clips := !root && w.pt.clips(b)
		if clips && b.Node != nil {
			now, was, held := w.pt.pg.Scroll[b.Node], w.s.scroll[b.Node], w.s.Held[b.Node]
			for i := range 2 {
				kids.scroll[i] += now[i] - was[i]
				kids.held[i] += held[i]
			}
		}
		w.inside(b, kids, &inner)
		if clips && inner.any {
			inner.r = overlap(inner.r, w.padding(b))
		}
		if cs := columnsOf(b); cs != nil { // (as they're seen, side by side)
			inner = shiftExt{}
			for _, c := range cs {
				inner.add([4]float32{b.X + c[0], b.Y + c[1], c[2], c[3]})
			}
		}
		if inner.any {
			e.add(inner.r)
		}
		e.loose = inner.loose
	}
	if !root && (!b.Anonymous || b.Pseudo != "") && shows && st.Visibility == "visible" && st.Position != "sticky" && !isSVG(b) {
		if rec != nil {
			start := [2]float32{b.X, b.Y}
			if s := seenStyle(b); s.Direction == "rtl" || s.WritingMode == "vertical-rl" {
				start[0] += b.W
			}
			x := strayed{b: b, now: e.r, to: start, trans: in.trans}
			if b.Pseudo == "" {
				x.node = b.Node
			}
			if w.thing(rec, &x, &in, was) {
				// (what's in it and goes with it adds nothing)
				dx, dy := x.by()
				cx, cy, _ := Clips(b)
				all := colsBox(b).cols != nil || cx && cy && w.pt.clips(b)
				w.maybe = append(w.maybe[:from], slices.DeleteFunc(w.maybe[from:], func(o strayed) bool {
					ox, oy := o.by()
					return stillBy(ox-dx, oy-dy) && (all || spotIn(o.was, x.was) && spotIn(o.now, x.now))
				})...)
				w.maybe = append(w.maybe, x)
			}
		}
	}
	if rec != nil {
		if rec.Seen != w.s.frame { // (not one to count, for now)
			rec.Counts = false
		}
		rec.Seen, rec.Looked = w.s.frame, w.s.frame
	}
	if turned || isAbs(b) {
		return shiftExt{loose: true}
	}
	return e
}

// inside looks at b's lines and the boxes in it.
func (w *shiftWalk) inside(b *Box, in shiftIn, e *shiftExt) {
	var text *Box
	var at [4]float32
	var start [2]float32
	done := func() {
		if text != nil {
			e.add(at)
		}
		if text != nil && text.Style != nil && text.Style.Visibility == "visible" && text.Node != nil {
			n := text.Node
			if n.Type != dom.TextNode || text.Pseudo != "" {
				text = nil
				return
			}
			if n.Spot == nil {
				n.Spot = &dom.Spot{}
			}
			// (as wide as its lines may be)
			if in.slid != ([2]float32{}) {
				n.Spot.At, n.Spot.Start[0], n.Spot.Start[1] = slid(n.Spot.At, in.slid), n.Spot.Start[0]+in.slid[0], n.Spot.Start[1]+in.slid[1]
			}
			at[0], at[2] = b.X+b.B[3]+b.P[3], b.W-b.B[1]-b.B[3]-b.P[1]-b.P[3]
			if x := (strayed{b: b, node: n, text: true, now: at, to: start, trans: in.trans}); w.thing(n.Spot, &x, &in, in.at) {
				w.maybe = append(w.maybe, x)
			}
		}
		text = nil
	}
	join := func(c *Box) {
		k := w.box(c, in)
		if k.any {
			e.add(k.r)
		}
		e.loose = e.loose || k.loose
	}
	for _, ln := range b.Lines {
		for i := range ln.Frags {
			f := &ln.Frags[i]
			switch {
			case f.Kind == FragAtomic:
				join(f.Box)
			case f.Kind == FragText && f.Box != nil && f.W > 0:
				r := [4]float32{f.X, f.Y, f.W, f.H}
				if f.Box != text {
					done()
					text, at, start = f.Box, r, [2]float32{f.X, f.Y}
				} else {
					at = round4(at, r)
				}
			}
		}
	}
	done()
	if b.Marker != nil {
		for _, ln := range b.Marker.Lines {
			for i := range ln.Frags {
				if f := &ln.Frags[i]; f.Kind == FragText {
					e.add([4]float32{f.X, f.Y, f.W, f.H})
				}
			}
		}
	}
	var kids func(p *Box)
	kids = func(p *Box) {
		for _, c := range p.Children {
			if isAbs(c) || c.Kind == Block {
				join(c)
			} else if c.Kind == Inline {
				kids(c)
			}
		}
	}
	kids(b)
}

// spotOf is what's remembered of b: nil, for an anonymous one.
func spotOf(b *Box) *dom.Spot {
	n := b.Node
	if b.Pseudo == "" {
		if n == nil || b.Anonymous {
			return nil
		}
		if n.Spot == nil {
			n.Spot = &dom.Spot{}
		}
		return n.Spot
	}
	for p := b.Parent; n == nil && p != nil; p = p.Parent {
		n = p.Node
	}
	if n == nil {
		return nil
	}
	if n.Spot == nil {
		n.Spot = &dom.Spot{}
	}
	if n.Spot.Parts == nil {
		n.Spot.Parts = map[string]*dom.Spot{}
	}
	s := n.Spot.Parts[b.Pseudo]
	if s == nil {
		s = &dom.Spot{}
		n.Spot.Parts[b.Pseudo] = s
	}
	return s
}

// thing notes where x is, and says whether it's moved: not as what it's in
// was scrolled or transformed. at is the frame it has to have been there.
func (w *shiftWalk) thing(rec *dom.Spot, x *strayed, in *shiftIn, at uint32) bool {
	was := *rec
	if way, _ := turnedIn(x.b); way != 0 {
		// (boxes in a turned block have their places before it's turned, which
		// go by its size: where they are on the page is what's compared)
		x.flat = true
		on := (&painter{pg: w.pt.pg, unscrolled: true}).where(x.b, x.text, x.now[1])
		x.now = on.rect(x.now[0], x.now[1], x.now[2], x.now[3])
		x.to = [2]float32{x.now[0], x.now[1]}
		if s := seenStyle(x.b); s != nil && (s.Direction == "rtl") != (s.WritingMode == "vertical-rl") {
			x.to[0] += x.now[2]
		}
	}
	rec.Seen, rec.Counts, rec.At, rec.Start, rec.Fixed = w.s.frame, true, x.now, x.to, !x.text && viewFixed(x.b)
	if x.node != nil && !x.text {
		rec.In = x.node.Parent
	}
	if at == 0 || was.Seen != at || !was.Counts || was.Fixed != rec.Fixed || was.In != rec.In ||
		was.At[2] <= 0 || was.At[3] <= 0 || x.now[2] <= 0 || x.now[3] <= 0 {
		return false
	}
	x.was, x.from = was.At, was.Start
	dx, dy := x.by()
	if h := in.held; h != ([2]float32{}) && stillBy(dx-h[0], dy-h[1]) {
		return false
	}
	t, s := in.trans, in.scroll
	return !(stillBy(dx, dy) || stillBy(dx+t[0], dy+t[1]) || stillBy(dx-s[0], dy-s[1]) || stillBy(dx+t[0]-s[0], dy+t[1]-s[1]))
}

// judge has x be a shift, if it's one to be seen.
func (w *shiftWalk) judge(x *strayed) {
	r, t := x.now, x.trans
	at := w.pt.where(x.b, x.text, r[1])
	if x.flat {
		at = where{dx: -w.pt.sx, dy: -w.pt.sy}
	}
	s := Shift{Node: x.node, Was: at.rect(x.was[0]-t[0], x.was[1]-t[1], x.was[2], x.was[3]), Now: at.rect(r[0], r[1], r[2], r[3])}
	a0, a1 := at.rect(x.from[0]-t[0], x.from[1]-t[1], 0, 0), at.rect(x.to[0], x.to[1], 0, 0)
	dx, dy := a1[0]-a0[0], a1[1]-a0[1]
	if stillBy(dx, dy) {
		return
	}
	clip := w.clip(x.b, x.text)
	s.Was, s.Now = overlap(s.Was, clip), overlap(s.Now, clip)
	came, went := s.Was[2] <= 0, s.Now[2] <= 0
	if came && went {
		return
	}
	// (not what came into view, or left it, along the lines: a carousel's)
	if came || went {
		if w.side && abs32(dx) < shiftLeast || !w.side && abs32(dy) < shiftLeast {
			return
		}
	}
	w.dist = max(w.dist, abs32(dx), abs32(dy))
	w.out = append(w.out, s)
}

// padding is b's padding box, without bounds where b doesn't clip.
func (w *shiftWalk) padding(b *Box) [4]float32 {
	bs := Borders(b)
	r := [4]float32{b.X + bs[3], b.Y + bs[0], max(0, b.W-bs[1]-bs[3]), max(0, b.H-bs[0]-bs[2])}
	const far = 1e7
	if cx, cy, _ := Clips(b); cx != cy && !holdsPaint(b.Style) {
		if !cx {
			r[0], r[2] = -far, 2*far
		} else {
			r[1], r[3] = -far, 2*far
		}
	}
	return r
}

// clip is what of the view b's seen in (inside: what's in b).
func (w *shiftWalk) clip(b *Box, inside bool) [4]float32 {
	c := w.visible
	if !inside {
		b = Holder(b)
	}
	for ; b != nil; b = Holder(b) {
		if b == w.pt.pg.Root || b.Style == nil || !w.pt.clips(b) {
			continue
		}
		p := w.padding(b)
		c = overlap(c, w.pt.where(b, false, b.Y).rect(p[0], p[1], p[2], p[3]))
	}
	return c
}

// decorated is how far what b itself has to show goes, if it has anything:
// a background, a border (if not to be seen through), an outline, a shadow
// or what's in its place.
func decorated(b *Box) (r [4]float32, ok bool) {
	s := b.Style
	r = [4]float32{b.X, b.Y, b.W, b.H}
	ok = b.Replaced != nil || !s.Background.Color.Invisible() || len(s.Background.Layers) > 0 || isControl(b)
	for _, w := range b.B {
		ok = ok || w > 0
	}
	grow := func(l, t, rt, bt float32) {
		r = round4(r, [4]float32{b.X - l, b.Y - t, b.W + l + rt, b.H + t + bt})
		ok = true
	}
	if s.Outlined() {
		o := max(0, s.Outline.Width+s.OutlineOffset)
		grow(o, o, o, o)
	}
	for _, sh := range s.BoxShadow {
		if sh.Inset {
			ok = true
			continue
		}
		o := sh.Spread + sh.Blur
		grow(o-sh.X, o-sh.Y, o+sh.X, o+sh.Y)
	}
	return r, ok
}

// slid is r moved by d.
func slid(r [4]float32, d [2]float32) [4]float32 {
	return [4]float32{r[0] + d[0], r[1] + d[1], r[2], r[3]}
}

// overlap is where a and b are both.
func overlap(a, b [4]float32) [4]float32 {
	x0, y0 := max(a[0], b[0]), max(a[1], b[1])
	x1, y1 := min(a[0]+a[2], b[0]+b[2]), min(a[1]+a[3], b[1]+b[3])
	if x1 <= x0 || y1 <= y0 {
		return [4]float32{}
	}
	return [4]float32{x0, y0, x1 - x0, y1 - y0}
}

func round4(a, b [4]float32) [4]float32 {
	x0, y0 := min(a[0], b[0]), min(a[1], b[1])
	return [4]float32{x0, y0, max(a[0]+a[2], b[0]+b[2]) - x0, max(a[1]+a[3], b[1]+b[3]) - y0}
}

func spotIn(a, b [4]float32) bool {
	const by = 0.01
	return a[0] >= b[0]-by && a[1] >= b[1]-by && a[0]+a[2] <= b[0]+b[2]+by && a[1]+a[3] <= b[1]+b[3]+by
}

// Cover is the area two rectangles cover together.
func Cover(a, b [4]float32) float64 { return covers([][4]float32{a, b}) }

// Holds says whether what o is was in x, and is.
func (x Shift) Holds(o Shift) bool { return spotIn(o.Was, x.Was) && spotIn(o.Now, x.Now) }

// covers is the area rectangles cover together.
func covers(rs [][4]float32) float64 {
	rs = slices.DeleteFunc(rs, func(r [4]float32) bool { return r[2] <= 0 || r[3] <= 0 })
	slices.SortFunc(rs, func(a, b [4]float32) int {
		switch {
		case a[0] < b[0]:
			return -1
		case a[0] > b[0]:
			return 1
		}
		return 0
	})
	ys := make([]float32, 0, 2*len(rs))
	for _, r := range rs {
		ys = append(ys, r[1], r[1]+r[3])
	}
	slices.Sort(ys)
	ys = slices.Compact(ys)
	var area float64
	for i := 0; i+1 < len(ys); i++ {
		y, h := ys[i], ys[i+1]-ys[i]
		var wide, to float32
		began := false
		for _, r := range rs {
			if r[1] > y || r[1]+r[3] < ys[i+1] {
				continue
			}
			if x0, x1 := r[0], r[0]+r[2]; !began || x0 > to {
				wide, to, began = wide+x1-x0, x1, true
			} else if x1 > to {
				wide, to = wide+x1-to, x1
			}
		}
		area += float64(wide) * float64(h)
	}
	return area
}

// LookWhole has the next Look go into all of pg (tests: it finds the same).
func LookWhole(pg *Page) {
	var in func(b *Box)
	in = func(b *Box) {
		b.stirred = true
		for _, c := range b.Children {
			in(c)
		}
		for _, l := range b.Lines {
			for i := range l.Frags {
				if f := &l.Frags[i]; f.Kind == FragAtomic && f.Box != nil {
					in(f.Box)
				}
			}
		}
	}
	in(pg.Root)
}
